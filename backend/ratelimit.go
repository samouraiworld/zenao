package main

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"golang.org/x/time/rate"
)

// rateLimitEntry tracks the limiter and last-seen time for a given key (IP address).
type rateLimitEntry struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

// RateLimiter provides per-IP rate limiting for ConnectRPC endpoints.
type RateLimiter struct {
	mu       sync.Mutex
	entries  map[string]*rateLimitEntry
	rate     rate.Limit
	burst    int
	cleanTTL time.Duration
	stopCh   chan struct{}
	stopOnce sync.Once
}

// NewRateLimiter creates a rate limiter that allows 'r' requests per second
// with a burst capacity of 'b' per unique IP address.
// Stale entries are cleaned up after 'cleanTTL'.
func NewRateLimiter(r rate.Limit, b int, cleanTTL time.Duration) *RateLimiter {
	rl := &RateLimiter{
		entries:  make(map[string]*rateLimitEntry),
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

// getLimiter returns or creates a rate limiter for the given key.
func (rl *RateLimiter) getLimiter(key string) *rate.Limiter {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	entry, exists := rl.entries[key]
	if !exists {
		entry = &rateLimitEntry{
			limiter: rate.NewLimiter(rl.rate, rl.burst),
		}
		rl.entries[key] = entry
	}
	entry.lastSeen = time.Now()
	return entry.limiter
}

// cleanup removes entries that haven't been seen in cleanTTL.
func (rl *RateLimiter) cleanup() {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	cutoff := time.Now().Add(-rl.cleanTTL)
	for key, entry := range rl.entries {
		if entry.lastSeen.Before(cutoff) {
			delete(rl.entries, key)
		}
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

func isTrustedProxy(addr netip.Addr, trusted []netip.Prefix) bool {
	for _, pfx := range trusted {
		if pfx.Contains(addr) {
			return true
		}
	}
	return false
}

// clientIP resolves the caller IP address for rate limiting.
// When len(trusted) == 0 or the socket peer is not in trusted, forwarded headers are ignored.
// When the socket peer is in trusted, X-Forwarded-For is walked right-to-left (stopping on any
// untrusted valid IP, or failing closed to the peer IP if malformed), with X-Real-IP as fallback.
func clientIP(r *http.Request, trusted []netip.Prefix) string {
	rawPeer := extractIP(r.RemoteAddr)
	peerAddr, err := netip.ParseAddr(strings.TrimSpace(rawPeer))
	if err != nil {
		return rawPeer
	}
	peerNorm := peerAddr.Unmap()
	peerStr := peerNorm.String()

	if len(trusted) == 0 || !isTrustedProxy(peerNorm, trusted) {
		return peerStr
	}

	if xffHeaders := r.Header.Values("X-Forwarded-For"); len(xffHeaders) > 0 {
		var hops []string
		for _, header := range xffHeaders {
			for _, part := range strings.Split(header, ",") {
				hops = append(hops, strings.TrimSpace(part))
			}
		}
		for i := len(hops) - 1; i >= 0; i-- {
			addr, parseErr := netip.ParseAddr(hops[i])
			if parseErr != nil {
				return peerStr
			}
			norm := addr.Unmap()
			if !isTrustedProxy(norm, trusted) {
				return norm.String()
			}
		}
	}

	if realIP := strings.TrimSpace(r.Header.Get("X-Real-IP")); realIP != "" {
		if addr, parseErr := netip.ParseAddr(realIP); parseErr == nil {
			return addr.Unmap().String()
		}
	}

	return peerStr
}

// withConnectRateLimit creates an HTTP middleware that enforces per-IP rate limiting
// BEFORE authentication middleware runs, so rate-limited requests cannot trigger Clerk lookups.
// Anonymous Health probes are exempt; all other requests (including authenticated Health) share the per-IP limiter.
func withConnectRateLimit(limiter *RateLimiter, trustedProxies []netip.Prefix) func(http.Handler) http.Handler {
	errWriter := connect.NewErrorWriter()
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/zenao.v1.ZenaoService/Health" && r.Header.Get("Authorization") == "" {
				next.ServeHTTP(w, r)
				return
			}

			ip := clientIP(r, trustedProxies)
			if limiter == nil || !limiter.getLimiter(ip).Allow() {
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
func withHTTPRateLimit(limiter *RateLimiter, trustedProxies []netip.Prefix) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := clientIP(r, trustedProxies)
			if limiter == nil || !limiter.getLimiter(ip).Allow() {
				writeUploadError(w, http.StatusTooManyRequests, "Too Many Requests")
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}
