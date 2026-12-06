package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

// Event images are set by event organizers, so the server must not fetch
// them like any other URL: a fetch could reach internal services. Every
// server-side image fetch goes through an imageFetcher, which only reaches
// the configured IPFS gateway (for /ipfs/ paths) or public addresses.

// errImageURLBlocked marks an image URL refused by the fetch policy.
var errImageURLBlocked = errors.New("image URL refused by fetch policy")

const (
	imageFetchMaxBytes        = 20 << 20
	imageFetchMaxRedirects    = 3
	imageFetchSniffBytes      = 512
	imageFetchDialTimeout     = 5 * time.Second
	imageFetchTLSTimeout      = 5 * time.Second
	imageFetchHeaderTimeout   = 10 * time.Second
	imageFetchTotalTimeout    = 20 * time.Second
	imageFetchGatewayPathRoot = "/ipfs/"
)

// redactURL returns u without userinfo, query string, or fragment so logs and
// error messages never leak signed URL tokens or credentials.
func redactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "<invalid URL>"
	}
	u.User = nil
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	u.RawFragment = ""
	return u.String()
}

// isSupportedImageContentType reports whether sniffed MIME type is an image
// format supported by ticket PDF embedding.
func isSupportedImageContentType(contentType string) bool {
	switch contentType {
	case "image/jpeg", "image/png", "image/gif":
		return true
	default:
		return false
	}
}

// ticketImageFetcher fetches the event image embedded in ticket PDFs. The
// trusted gateway is the one web2URL renders ipfs:// URIs with.
var ticketImageFetcher = newImageFetcher(mustNewImageFetchPolicy(defaultIPFSGatewayURL))

// imageFetchPolicy decides which URLs and addresses an imageFetcher reaches.
type imageFetchPolicy struct {
	gatewayURL string
	// gatewayScheme and gatewayHost (lower-case host:port) identify the IPFS
	// gateway. It is trusted for /ipfs/ paths only, whatever address it
	// resolves to: it can run on a private network. gatewayHostname is the
	// lower-case host name alone.
	gatewayScheme   string
	gatewayHost     string
	gatewayHostname string
	// allowAnyPort lifts the 80/443 port limit on other hosts (tests only).
	allowAnyPort bool
	// allowAddr reports whether an address can be dialed for a host other
	// than the gateway.
	allowAddr func(netip.Addr) bool
}

func newImageFetchPolicy(gatewayURL string) (imageFetchPolicy, error) {
	u, err := url.Parse(gatewayURL)
	if err != nil {
		return imageFetchPolicy{}, fmt.Errorf("parse gateway URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return imageFetchPolicy{}, fmt.Errorf("gateway URL scheme must be http or https: %q", gatewayURL)
	}
	if u.Hostname() == "" || !isASCII(u.Hostname()) {
		return imageFetchPolicy{}, fmt.Errorf("gateway URL host must be non-empty ASCII: %q", gatewayURL)
	}
	return imageFetchPolicy{
		gatewayURL:      strings.TrimSuffix(gatewayURL, "/"),
		gatewayScheme:   u.Scheme,
		gatewayHost:     canonicalHostPort(u),
		gatewayHostname: strings.ToLower(u.Hostname()),
		allowAddr:       isPublicImageAddr,
	}, nil
}

func mustNewImageFetchPolicy(gatewayURL string) imageFetchPolicy {
	policy, err := newImageFetchPolicy(gatewayURL)
	if err != nil {
		panic(err)
	}
	return policy
}

// canonicalHostPort returns the lower-case host:port of an http(s) URL, with
// the default port of its scheme when the URL has none.
func canonicalHostPort(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	return net.JoinHostPort(strings.ToLower(u.Hostname()), port)
}

// checkURL applies the URL part of the policy. The address part is applied
// when dialing, on the address actually dialed.
func (p imageFetchPolicy) checkURL(u *url.URL) error {
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("%w: scheme %q", errImageURLBlocked, u.Scheme)
	}
	if u.Hostname() == "" {
		return fmt.Errorf("%w: no host", errImageURLBlocked)
	}
	// Credentials would reach the host in an Authorization header.
	if u.User != nil {
		return fmt.Errorf("%w: credentials in URL", errImageURLBlocked)
	}
	// net/http dials the IDNA form of a non-ASCII host, which could differ
	// from the host compared here and match the gateway at dial time only.
	if !isASCII(u.Hostname()) {
		return fmt.Errorf("%w: non-ASCII host", errImageURLBlocked)
	}
	// A trailing dot names the same host but would not match the gateway.
	if strings.HasSuffix(u.Hostname(), ".") {
		return fmt.Errorf("%w: host ends with a dot", errImageURLBlocked)
	}

	hostPort := canonicalHostPort(u)
	if hostPort == p.gatewayHost {
		// The escaped path is the one sent on the wire, on the first request
		// and on every redirect, so it is the one checked.
		if u.Scheme != p.gatewayScheme || !isGatewayContentPath(u.EscapedPath()) {
			return fmt.Errorf("%w: gateway path %q", errImageURLBlocked, u.EscapedPath())
		}
		if !isGatewayQuery(u.RawQuery) {
			return fmt.Errorf("%w: gateway query not allowed", errImageURLBlocked)
		}
		return nil
	}
	// The gateway host name on another scheme or port would skip the rules
	// above.
	if strings.ToLower(u.Hostname()) == p.gatewayHostname {
		return fmt.Errorf("%w: gateway host on %s", errImageURLBlocked, hostPort)
	}

	if !p.allowAnyPort {
		if port := u.Port(); port != "" && port != "80" && port != "443" {
			return fmt.Errorf("%w: port %s", errImageURLBlocked, port)
		}
	}
	return nil
}

// isGatewayContentPath reports whether an escaped URL path stays under
// /ipfs/. Only unreserved characters and slashes are accepted, so the path
// sent is the path checked, and no dot segment, escape or backslash can be
// resolved elsewhere by the gateway or a proxy in front of it.
func isGatewayContentPath(p string) bool {
	if !strings.HasPrefix(p, imageFetchGatewayPathRoot) {
		return false
	}
	for i := 0; i < len(p); i++ {
		if c := p[i]; !isUnreserved(c) && c != '/' {
			return false
		}
	}
	for _, segment := range strings.Split(p, "/") {
		if segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

// gatewayQueryKeys are the only query parameters sent to the gateway: the
// image transform that embedImageURL asks for.
var gatewayQueryKeys = map[string]bool{
	"img-width":   true,
	"img-height":  true,
	"img-quality": true,
	"img-fit":     true,
}

// isGatewayQuery reports whether a raw query sent to the gateway holds only
// image transform parameters, each at most once, with alphanumeric values.
// The query goes on the wire as is, so no other parameter, escape or byte
// reaches the gateway or a proxy in front of it.
func isGatewayQuery(q string) bool {
	if q == "" {
		return true
	}
	seen := make(map[string]bool, len(gatewayQueryKeys))
	for _, pair := range strings.Split(q, "&") {
		key, value, ok := strings.Cut(pair, "=")
		if !ok || !gatewayQueryKeys[key] || seen[key] || !isAlphanumeric(value) {
			return false
		}
		seen[key] = true
	}
	return true
}

// isAlphanumeric reports whether s is a non-empty run of ASCII letters and
// digits.
func isAlphanumeric(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

// isUnreserved reports whether c is an RFC 3986 unreserved character.
func isUnreserved(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
		c == '-' || c == '.' || c == '_' || c == '~'
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

var nonPublicImagePrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),       // "this" network
	netip.MustParsePrefix("100.64.0.0/10"),   // shared address space (CGNAT)
	netip.MustParsePrefix("192.0.0.0/24"),    // IETF protocol assignments
	netip.MustParsePrefix("192.0.2.0/24"),    // documentation
	netip.MustParsePrefix("192.88.99.0/24"),  // deprecated 6to4 relay anycast
	netip.MustParsePrefix("198.18.0.0/15"),   // benchmarking
	netip.MustParsePrefix("198.51.100.0/24"), // documentation
	netip.MustParsePrefix("203.0.113.0/24"),  // documentation
	netip.MustParsePrefix("240.0.0.0/4"),     // reserved, broadcast
	netip.MustParsePrefix("2001::/23"),       // IETF protocol assignments (Teredo, benchmarking, ORCHID)
	netip.MustParsePrefix("2001:db8::/32"),   // documentation
	netip.MustParsePrefix("2002::/16"),       // 6to4
	netip.MustParsePrefix("3fff::/20"),       // documentation
}

// globalUnicastIPv6 is the only IPv6 block allocated for global unicast.
var globalUnicastIPv6 = netip.MustParsePrefix("2000::/3")

// isPublicImageAddr reports whether addr is a public unicast address. It
// refuses loopback, private, link-local (including cloud metadata),
// multicast, unspecified and special-purpose addresses, in IPv4, IPv6 and
// IPv4-mapped IPv6 forms.
func isPublicImageAddr(addr netip.Addr) bool {
	addr = addr.Unmap()
	if !addr.IsValid() || !addr.IsGlobalUnicast() || addr.IsPrivate() {
		return false
	}
	// Outside 2000::/3: IPv4-compatible, IPv4-translated, NAT64, discard,
	// site-local and unallocated space.
	if addr.Is6() && !globalUnicastIPv6.Contains(addr) {
		return false
	}
	for _, prefix := range nonPublicImagePrefixes {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}

// imageFetcher downloads images under an imageFetchPolicy.
type imageFetcher struct {
	policy   imageFetchPolicy
	client   *http.Client
	maxBytes int64
}

func newImageFetcher(policy imageFetchPolicy) *imageFetcher {
	f := &imageFetcher{policy: policy, maxBytes: imageFetchMaxBytes}
	transport := &http.Transport{
		// No proxy: the address check must apply to the image host itself.
		Proxy:                 nil,
		DialContext:           f.dialContext,
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   imageFetchTLSTimeout,
		ResponseHeaderTimeout: imageFetchHeaderTimeout,
		MaxIdleConns:          10,
		IdleConnTimeout:       90 * time.Second,
	}
	f.client = &http.Client{
		Transport: transport,
		Timeout:   imageFetchTotalTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > imageFetchMaxRedirects {
				return fmt.Errorf("%w: more than %d redirects", errImageURLBlocked, imageFetchMaxRedirects)
			}
			return f.policy.checkURL(req.URL)
		},
	}
	return f
}

func (f *imageFetcher) dialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return f.dialer(address).DialContext(ctx, network, address)
}

// dialer returns the dialer for address. The gateway is dialed as is. Every
// other address is checked right before connecting, after name resolution,
// so that a host name cannot resolve to a refused address at fetch time.
func (f *imageFetcher) dialer(address string) *net.Dialer {
	d := &net.Dialer{Timeout: imageFetchDialTimeout}
	if strings.ToLower(address) != f.policy.gatewayHost {
		d.Control = func(_, dialed string, _ syscall.RawConn) error {
			return f.policy.checkDialedAddr(dialed)
		}
	}
	return d
}

// checkDialedAddr applies the address part of the policy to the ip:port
// about to be connected, for any host other than the gateway.
func (p imageFetchPolicy) checkDialedAddr(dialed string) error {
	addrPort, err := netip.ParseAddrPort(dialed)
	if err != nil {
		return fmt.Errorf("%w: address %q", errImageURLBlocked, dialed)
	}
	if !p.allowAddr(addrPort.Addr()) {
		return fmt.Errorf("%w: address %s", errImageURLBlocked, addrPort.Addr())
	}
	return nil
}

// fetch downloads rawURL under the policy and returns its body.
func (f *imageFetcher) fetch(ctx context.Context, rawURL string) ([]byte, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid URL", errImageURLBlocked)
	}
	if err := f.policy.checkURL(u); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	resp, err := f.client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			ue.URL = redactURL(ue.URL)
			if ue.Err != nil && strings.Contains(ue.Err.Error(), "Location header") {
				return nil, fmt.Errorf("download image (%s): invalid redirect location", ue.URL)
			}
		}
		return nil, fmt.Errorf("download image: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download image: status %d", resp.StatusCode)
	}
	if resp.ContentLength > f.maxBytes {
		return nil, fmt.Errorf("download image: %d bytes, limit %d", resp.ContentLength, f.maxBytes)
	}

	// Sniff MIME type from at most the first 512 bytes before buffering up to
	// f.maxBytes, so unsupported responses abort early without heap amplification.
	sniffLimit := f.maxBytes + 1
	if int64(imageFetchSniffBytes) < sniffLimit {
		sniffLimit = imageFetchSniffBytes
	}
	var headBuf bytes.Buffer
	if _, err := io.Copy(&headBuf, io.LimitReader(resp.Body, sniffLimit)); err != nil {
		return nil, fmt.Errorf("read image: %w", err)
	}
	head := headBuf.Bytes()
	if int64(len(head)) > f.maxBytes {
		return nil, fmt.Errorf("download image: more than %d bytes", f.maxBytes)
	}
	if len(head) == 0 {
		return nil, fmt.Errorf("unsupported image type: empty body")
	}
	if contentType := http.DetectContentType(head); !isSupportedImageContentType(contentType) {
		return nil, fmt.Errorf("unsupported image type: %s", contentType)
	}

	remaining := f.maxBytes + 1 - int64(len(head))
	rest, err := io.ReadAll(io.LimitReader(resp.Body, remaining))
	if err != nil {
		return nil, fmt.Errorf("read image: %w", err)
	}
	if int64(len(head))+int64(len(rest)) > f.maxBytes {
		return nil, fmt.Errorf("download image: more than %d bytes", f.maxBytes)
	}
	data := make([]byte, len(head)+len(rest))
	copy(data, head)
	copy(data[len(head):], rest)
	return data, nil
}
