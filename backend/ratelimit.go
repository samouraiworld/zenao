package main

import (
	"container/list"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/time/rate"
)

const (
	clientIPHeaderXFF    = "x-forwarded-for"
	clientIPHeaderRealIP = "x-real-ip"
	maxRateLimitEntries  = 65536
)

// rateLimitEntry tracks the key, limiter, and last-seen time for a given IP address or prefix.
type rateLimitEntry struct {
	key      string
	limiter  *rate.Limiter
	lastSeen time.Time
}

// RateLimiter provides per-IP rate limiting for ConnectRPC and HTTP endpoints.
type RateLimiter struct {
	mu       sync.Mutex
	entries  map[string]*list.Element
	lru      *list.List
	rate     rate.Limit
	burst    int
	cleanTTL time.Duration
	stopCh   chan struct{}
	stopOnce sync.Once
}

// NewRateLimiter creates a rate limiter that allows 'r' requests per second
// with a burst capacity of 'b' per unique IP address or prefix.
// Stale entries are cleaned up after 'cleanTTL'.
func NewRateLimiter(r rate.Limit, b int, cleanTTL time.Duration) *RateLimiter {
	rl := &RateLimiter{
		entries:  make(map[string]*list.Element),
		lru:      list.New(),
		rate:     r,
		burst:    b,
		cleanTTL: cleanTTL,
		stopCh:   make(chan struct{}),
	}

	// Background cleanup of stale rate limit entries
	go func() {
		ticker := time.NewTicker(cleanTTL)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				rl.cleanup()
			case <-rl.stopCh:
				return
			}
		}
	}()

	return rl
}

// Close stops the background cleanup goroutine.
func (rl *RateLimiter) Close() {
	if rl == nil {
		return
	}
	rl.stopOnce.Do(func() {
		if rl.stopCh != nil {
			close(rl.stopCh)
		}
	})
}

// getLimiter returns or creates a rate limiter for the given key in O(1) time.
func (rl *RateLimiter) getLimiter(key string) *rate.Limiter {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	if elem, exists := rl.entries[key]; exists {
		entry := elem.Value.(*rateLimitEntry)
		entry.lastSeen = now
		rl.lru.MoveToBack(elem)
		return entry.limiter
	}

	for len(rl.entries) >= maxRateLimitEntries {
		front := rl.lru.Front()
		if front == nil {
			break
		}
		evicted := rl.lru.Remove(front).(*rateLimitEntry)
		delete(rl.entries, evicted.key)
	}

	entry := &rateLimitEntry{
		key:      key,
		limiter:  rate.NewLimiter(rl.rate, rl.burst),
		lastSeen: now,
	}
	elem := rl.lru.PushBack(entry)
	rl.entries[key] = elem
	return entry.limiter
}

// HasTokens reports whether key currently has at least one token available
// without consuming a token or allocating a bucket for unseen keys.
func (rl *RateLimiter) HasTokens(key string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	elem, exists := rl.entries[key]
	if !exists {
		return true
	}
	entry := elem.Value.(*rateLimitEntry)
	entry.lastSeen = time.Now()
	rl.lru.MoveToBack(elem)
	return entry.limiter.Tokens() >= 1.0
}

// Allow consumes one token for key and reports whether the action was allowed.
func (rl *RateLimiter) Allow(key string) bool {
	return rl.getLimiter(key).Allow()
}

// cleanup removes entries that haven't been seen in cleanTTL.
func (rl *RateLimiter) cleanup() {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	rl.cleanupLocked(time.Now().Add(-rl.cleanTTL))
}

func (rl *RateLimiter) cleanupLocked(cutoff time.Time) {
	for front := rl.lru.Front(); front != nil; {
		entry := front.Value.(*rateLimitEntry)
		if !entry.lastSeen.Before(cutoff) {
			break
		}
		next := front.Next()
		rl.lru.Remove(front)
		delete(rl.entries, entry.key)
		front = next
	}
}

// extractIP extracts the IP address from a network peer address.
// Falls back to the raw address if parsing fails.
func extractIP(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	return host
}

// parseTrustedProxies parses a comma-separated list of IP addresses or CIDRs into normalized netip prefixes.
// An empty or whitespace-only string returns nil, nil (proxy headers are ignored).
func parseTrustedProxies(raw string) ([]netip.Prefix, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}

	parts := strings.Split(raw, ",")
	prefixes := make([]netip.Prefix, 0, len(parts))
	for _, part := range parts {
		token := strings.TrimSpace(part)
		if token == "" {
			return nil, net.InvalidAddrError("empty trusted proxy entry")
		}
		if strings.Contains(token, "/") {
			pfx, err := netip.ParsePrefix(token)
			if err != nil {
				return nil, err
			}
			addr := pfx.Addr()
			bits := pfx.Bits()
			if addr.Is4In6() {
				addr = addr.Unmap()
				bits -= 96
				if bits < 0 {
					return nil, net.InvalidAddrError("invalid IPv4-mapped prefix")
				}
			}
			prefixes = append(prefixes, netip.PrefixFrom(addr, bits).Masked())
			continue
		}
		addr, err := netip.ParseAddr(token)
		if err != nil {
			return nil, err
		}
		unmapped := addr.Unmap()
		prefixes = append(prefixes, netip.PrefixFrom(unmapped, unmapped.BitLen()))
	}
	return prefixes, nil
}

// validateClientIPHeader normalizes and validates the single authoritative proxy client-IP header.
// Empty defaults to x-forwarded-for.
func validateClientIPHeader(raw string) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(raw))
	switch normalized {
	case "", clientIPHeaderXFF:
		return clientIPHeaderXFF, nil
	case clientIPHeaderRealIP:
		return clientIPHeaderRealIP, nil
	default:
		return "", net.InvalidAddrError("unsupported client IP header: " + raw)
	}
}

func isTrustedProxy(addr netip.Addr, trusted []netip.Prefix) bool {
	for _, pfx := range trusted {
		if pfx.Contains(addr) {
			return true
		}
	}
	return false
}

func rateLimitBucketKey(addr netip.Addr) string {
	unmapped := addr.Unmap()
	if unmapped.Is6() {
		return netip.PrefixFrom(unmapped, 64).Masked().String()
	}
	return unmapped.String()
}

// clientIP resolves the caller bucket key for rate limiting.
func clientIP(r *http.Request, trusted []netip.Prefix, ipHeader string) string {
	return clientIPFromParts(r.RemoteAddr, r.Header, trusted, ipHeader)
}

// clientIPFromParts resolves the caller bucket key from a peer address and request headers.
// When len(trusted) == 0 or the socket peer is not in trusted, forwarded headers are ignored.
// When trusted, only the single configured authoritative header (ipHeader: x-forwarded-for or x-real-ip)
// is consulted. IPv6 addresses are normalized to /64 prefixes.
func clientIPFromParts(remoteAddr string, headers http.Header, trusted []netip.Prefix, ipHeader string) string {
	rawPeer := extractIP(remoteAddr)
	peerAddr, err := netip.ParseAddr(strings.TrimSpace(rawPeer))
	if err != nil {
		return rawPeer
	}
	peerNorm := peerAddr.Unmap()
	peerKey := rateLimitBucketKey(peerNorm)

	if len(trusted) == 0 || !isTrustedProxy(peerNorm, trusted) {
		return peerKey
	}

	if ipHeader == clientIPHeaderRealIP {
		if realIP := strings.TrimSpace(headers.Get("X-Real-IP")); realIP != "" {
			if addr, parseErr := netip.ParseAddr(realIP); parseErr == nil {
				return rateLimitBucketKey(addr)
			}
		}
		return peerKey
	}

	if xffHeaders := headers.Values("X-Forwarded-For"); len(xffHeaders) > 0 {
		var hops []string
		for _, header := range xffHeaders {
			for _, part := range strings.Split(header, ",") {
				hops = append(hops, strings.TrimSpace(part))
			}
		}
		for i := len(hops) - 1; i >= 0; i-- {
			addr, parseErr := netip.ParseAddr(hops[i])
			if parseErr != nil {
				return peerKey
			}
			norm := addr.Unmap()
			if !isTrustedProxy(norm, trusted) {
				return rateLimitBucketKey(norm)
			}
		}
		// Present XFF chain contained only trusted proxies -> return peerKey without falling through.
		return peerKey
	}

	return peerKey
}

// withConnectRateLimit creates an HTTP middleware that enforces per-IP rate limiting
// BEFORE authentication middleware runs, so rate-limited requests cannot trigger Clerk lookups.
// Anonymous Health probes are exempt; all other requests (including authenticated Health) share the per-IP limiter.
func withConnectRateLimit(limiter *RateLimiter, trustedProxies []netip.Prefix, clientIPHeader string) func(http.Handler) http.Handler {
	errWriter := connect.NewErrorWriter()
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/zenao.v1.ZenaoService/Health" && r.Header.Get("Authorization") == "" {
				next.ServeHTTP(w, r)
				return
			}

			key := clientIP(r, trustedProxies, clientIPHeader)
			if limiter == nil || !limiter.getLimiter(key).Allow() {
				if errWriter.IsSupported(r) {
					_ = errWriter.Write(w, r, connect.NewError(connect.CodeResourceExhausted, nil))
					return
				}
				http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// withHTTPRateLimit enforces pre-auth per-IP rate limiting on plain HTTP endpoints (such as /files).
func withHTTPRateLimit(limiter *RateLimiter, trustedProxies []netip.Prefix, clientIPHeader string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := clientIP(r, trustedProxies, clientIPHeader)
			if limiter == nil || !limiter.getLimiter(key).Allow() {
				writeUploadError(w, http.StatusTooManyRequests, "Too Many Requests")
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}
