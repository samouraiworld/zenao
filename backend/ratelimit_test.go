package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
)

func callRateLimitedMiddleware(t *testing.T, mw func(http.Handler) http.Handler, proc, remoteAddr, authHeader string, authCalled *int, extraHeaders ...[2]string) int {
	t.Helper()

	authSimulator := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "" && authCalled != nil {
				*authCalled++
			}
			next.ServeHTTP(w, r)
		})
	}

	connectHandler := connect.NewUnaryHandler(
		proc,
		func(ctx context.Context, req *connect.Request[zenaov1.HealthRequest]) (*connect.Response[zenaov1.HealthResponse], error) {
			return connect.NewResponse(&zenaov1.HealthResponse{}), nil
		},
	)

	h := middlewares(connectHandler, mw, authSimulator)

	req := httptest.NewRequest(http.MethodPost, proc, bytes.NewBufferString("{}"))
	req.Header.Set("Content-Type", "application/json")
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	for _, hpair := range extraHeaders {
		req.Header.Add(hpair[0], hpair[1])
	}
	req.RemoteAddr = remoteAddr

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

func TestRateLimitMiddlewareHealthExempt(t *testing.T) {
	limiter := NewRateLimiter(0.01, 1, time.Minute)
	t.Cleanup(limiter.Close)
	mw := withConnectRateLimit(limiter, nil, clientIPHeaderXFF)

	for i := 0; i < 5; i++ {
		if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/Health", "203.0.113.10:1234", "", nil); code != http.StatusOK {
			t.Fatalf("health call %d returned status %d, expected 200", i, code)
		}
	}

	// Ensure Health did not consume the single bucket token
	if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/Participate", "203.0.113.10:1234", "", nil); code != http.StatusOK {
		t.Fatalf("first RPC after anonymous health checks returned status %d, expected 200", code)
	}
}

func TestRateLimitMiddlewareAllRPCsEnforced(t *testing.T) {
	procs := []string{
		"/zenao.v1.ZenaoService/Participate",
		"/zenao.v1.ZenaoService/StartTicketPayment",
		"/zenao.v1.ZenaoService/ValidatePassword",
		"/zenao.v1.ZenaoService/GetCommunityPayoutStatus",
		"/zenao.v1.ZenaoService/ExportParticipants",
		"/zenao.v1.ZenaoService/GetEvent",
		"/zenao.v1.ZenaoService/ListEvents",
		"/zenao.v1.ZenaoService/GetCommunity",
		"/zenao.v1.ZenaoService/EntityRoles",
		"/zenao.v1.ZenaoService/ListCommunities",
		"/zenao.v1.ZenaoService/EntitiesWithRoles",
		"/zenao.v1.ZenaoService/GetUsersProfile",
		"/zenao.v1.ZenaoService/UnknownRPC",
	}

	for _, proc := range procs {
		t.Run(proc, func(t *testing.T) {
			limiter := NewRateLimiter(0.01, 2, time.Minute)
			t.Cleanup(limiter.Close)
			mw := withConnectRateLimit(limiter, nil, clientIPHeaderXFF)

			for i := 0; i < 2; i++ {
				if code := callRateLimitedMiddleware(t, mw, proc, "198.51.100.20:5555", "", nil); code != http.StatusOK {
					t.Fatalf("%s call %d expected 200, got %d", proc, i, code)
				}
			}
			if code := callRateLimitedMiddleware(t, mw, proc, "198.51.100.20:5555", "", nil); code != http.StatusTooManyRequests {
				t.Fatalf("%s exceeded burst: expected 429, got %d", proc, code)
			}
		})
	}
}

func TestRateLimitMiddlewareShortCircuitsBeforeAuth(t *testing.T) {
	limiter := NewRateLimiter(0.01, 2, time.Minute)
	t.Cleanup(limiter.Close)
	mw := withConnectRateLimit(limiter, nil, clientIPHeaderXFF)

	authCalls := 0
	for i := 0; i < 2; i++ {
		if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "198.51.100.25:5555", "Bearer test-token", &authCalls); code != http.StatusOK {
			t.Fatalf("authenticated GetEvent %d expected 200, got %d", i, code)
		}
	}
	if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "198.51.100.25:5555", "Bearer test-token", &authCalls); code != http.StatusTooManyRequests {
		t.Fatalf("authenticated GetEvent 3rd call expected 429, got %d", code)
	}
	if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/Health", "198.51.100.25:5555", "Bearer test-token", &authCalls); code != http.StatusTooManyRequests {
		t.Fatalf("authenticated Health call expected 429, got %d", code)
	}
	if authCalls != 2 {
		t.Fatalf("expected auth middleware called only twice (rate-limited requests must short-circuit before WithAuth), got %d", authCalls)
	}
}

func TestRateLimitMiddlewareNilLimiterFailsClosed(t *testing.T) {
	failClosed := withConnectRateLimit(nil, nil, clientIPHeaderXFF)
	if code := callRateLimitedMiddleware(t, failClosed, "/zenao.v1.ZenaoService/Participate", "198.51.100.41:7777", "", nil); code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 when limiter is nil, got %d", code)
	}
}

func TestParseTrustedProxiesAndHeaderConfig(t *testing.T) {
	if prefixes, err := parseTrustedProxies("   "); err != nil || prefixes != nil {
		t.Fatalf("expected nil, nil for empty config, got (%v, %v)", prefixes, err)
	}

	prefixes, err := parseTrustedProxies("127.0.0.1/32, ::1, 172.18.0.1")
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	if len(prefixes) != 3 {
		t.Fatalf("expected 3 prefixes, got %d", len(prefixes))
	}

	for _, invalid := range []string{"127.0.0.1,", "not-an-ip", "10.0.0.1/99"} {
		if _, err := parseTrustedProxies(invalid); err == nil {
			t.Fatalf("expected error for invalid trusted proxy %q", invalid)
		}
	}

	if h, err := validateClientIPHeader(""); err != nil || h != clientIPHeaderXFF {
		t.Fatalf("empty clientIPHeader expected %s, got (%s, %v)", clientIPHeaderXFF, h, err)
	}
	if h, err := validateClientIPHeader(" X-Real-IP "); err != nil || h != clientIPHeaderRealIP {
		t.Fatalf("expected %s, got (%s, %v)", clientIPHeaderRealIP, h, err)
	}
	if _, err := validateClientIPHeader("forwarded"); err == nil {
		t.Fatal("expected error for unsupported client IP header")
	}
}

func TestRateLimitMiddlewareTrustedProxyClientIP(t *testing.T) {
	trusted, err := parseTrustedProxies("127.0.0.1/32, 172.18.0.0/24")
	if err != nil {
		t.Fatalf("parseTrustedProxies failed: %v", err)
	}

	t.Run("untrusted peer ignores spoofed forwarded headers", func(t *testing.T) {
		limiter := NewRateLimiter(0.01, 1, time.Minute)
		t.Cleanup(limiter.Close)
		mw := withConnectRateLimit(limiter, trusted, clientIPHeaderXFF)

		if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "198.51.100.10:1234", "", nil, [2]string{"X-Forwarded-For", "203.0.113.1"}); code != http.StatusOK {
			t.Fatalf("first call expected 200, got %d", code)
		}
		if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "198.51.100.10:1234", "", nil, [2]string{"X-Forwarded-For", "203.0.113.2"}, [2]string{"X-Real-IP", "203.0.113.3"}); code != http.StatusTooManyRequests {
			t.Fatalf("spoofed header from untrusted peer bypassed limiter: expected 429, got %d", code)
		}
	})

	t.Run("xff mode picks right-most untrusted hop, ignores X-Real-IP even when XFF is all trusted", func(t *testing.T) {
		limiter := NewRateLimiter(0.01, 1, time.Minute)
		t.Cleanup(limiter.Close)
		mw := withConnectRateLimit(limiter, trusted, clientIPHeaderXFF)

		// True client is 203.0.113.5, attacker spoofed left-most XFF + X-Real-IP
		if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "172.18.0.1:5000", "", nil, [2]string{"X-Forwarded-For", "198.51.100.99, 203.0.113.5, 172.18.0.2"}, [2]string{"X-Real-IP", "198.51.100.77"}); code != http.StatusOK {
			t.Fatalf("first client behind proxy expected 200, got %d", code)
		}
		if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "172.18.0.1:5001", "", nil, [2]string{"X-Forwarded-For", "198.51.100.88, 203.0.113.5"}, [2]string{"X-Real-IP", "198.51.100.78"}); code != http.StatusTooManyRequests {
			t.Fatalf("same right-most client bypassed limiter: expected 429, got %d", code)
		}
		// Distinct client gets its own bucket
		if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "172.18.0.1:5002", "", nil, [2]string{"X-Forwarded-For", "203.0.113.6"}); code != http.StatusOK {
			t.Fatalf("second distinct client behind proxy should not be throttled: expected 200, got %d", code)
		}

		// Present XFF with only trusted hops returns peer bucket (never falls through to spoofed X-Real-IP)
		if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "172.18.0.1:5003", "", nil, [2]string{"X-Forwarded-For", "172.18.0.2"}, [2]string{"X-Real-IP", "203.0.113.200"}); code != http.StatusOK {
			t.Fatalf("first trusted-only XFF expected 200 on peer bucket, got %d", code)
		}
		if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "172.18.0.1:5004", "", nil, [2]string{"X-Forwarded-For", "172.18.0.2"}, [2]string{"X-Real-IP", "203.0.113.201"}); code != http.StatusTooManyRequests {
			t.Fatalf("trusted-only XFF fell through to X-Real-IP spoof: expected 429, got %d", code)
		}
	})

	t.Run("x-real-ip mode ignores spoofed X-Forwarded-For", func(t *testing.T) {
		limiter := NewRateLimiter(0.01, 1, time.Minute)
		t.Cleanup(limiter.Close)
		mw := withConnectRateLimit(limiter, trusted, clientIPHeaderRealIP)

		if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "172.18.0.1:6000", "", nil, [2]string{"X-Real-IP", "203.0.113.20"}, [2]string{"X-Forwarded-For", "198.51.100.1"}); code != http.StatusOK {
			t.Fatalf("first X-Real-IP call expected 200, got %d", code)
		}
		if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "172.18.0.1:6001", "", nil, [2]string{"X-Real-IP", "203.0.113.20"}, [2]string{"X-Forwarded-For", "198.51.100.2"}); code != http.StatusTooManyRequests {
			t.Fatalf("second X-Real-IP call expected 429 despite varying XFF, got %d", code)
		}
	})

	t.Run("ipv6 clients bucket by /64 prefix and entry map stays capped", func(t *testing.T) {
		limiter := NewRateLimiter(0.01, 1, time.Minute)
		t.Cleanup(limiter.Close)
		mw := withConnectRateLimit(limiter, trusted, clientIPHeaderRealIP)

		if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "172.18.0.1:6010", "", nil, [2]string{"X-Real-IP", "2001:db8:abcd:0012::1"}); code != http.StatusOK {
			t.Fatalf("first ipv6 /64 call expected 200, got %d", code)
		}
		if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "172.18.0.1:6011", "", nil, [2]string{"X-Real-IP", "2001:db8:abcd:0012::dead:beef"}); code != http.StatusTooManyRequests {
			t.Fatalf("same ipv6 /64 should share bucket: expected 429, got %d", code)
		}

		capped := NewRateLimiter(1, 1, time.Minute)
		t.Cleanup(capped.Close)
		for i := 0; i < maxRateLimitEntries+20000; i++ {
			capped.getLimiter(fmt.Sprintf("k-%d", i))
			if i == maxRateLimitEntries {
				// Refresh an existing surviving key before further churn to verify LRU ordering.
				capped.getLimiter(fmt.Sprintf("k-%d", i))
			}
		}
		if len(capped.entries) != maxRateLimitEntries || capped.lru.Len() != maxRateLimitEntries {
			t.Fatalf("rate limiter map/lru size mismatch: entries=%d lru=%d (expected %d)", len(capped.entries), capped.lru.Len(), maxRateLimitEntries)
		}
		if _, exists := capped.entries["k-0"]; exists {
			t.Fatalf("expected oldest key k-0 to be evicted")
		}
	})
}

func TestHTTPRateLimitShortCircuitsBeforeAuth(t *testing.T) {
	limiter := NewRateLimiter(0.01, 1, time.Minute)
	t.Cleanup(limiter.Close)
	trusted, _ := parseTrustedProxies("172.18.0.0/24")

	authCalls := 0
	authSim := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "" {
				authCalls++
			}
			next.ServeHTTP(w, r)
		})
	}
	handler := middlewares(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}), withHTTPRateLimit(limiter, trusted, clientIPHeaderRealIP), authSim)

	req1 := httptest.NewRequest(http.MethodPost, uploadFilePath, nil)
	req1.RemoteAddr = "172.18.0.1:7000"
	req1.Header.Set("Authorization", "Bearer tok")
	req1.Header.Set("X-Real-IP", "203.0.113.70")
	req1.Header.Set("X-Forwarded-For", "198.51.100.1")
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("first upload limit call expected 200, got %d", rec1.Code)
	}

	req2 := httptest.NewRequest(http.MethodPost, uploadFilePath, nil)
	req2.RemoteAddr = "172.18.0.1:7001"
	req2.Header.Set("Authorization", "Bearer tok")
	req2.Header.Set("X-Real-IP", "203.0.113.70")
	req2.Header.Set("X-Forwarded-For", "198.51.100.2")
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusTooManyRequests {
		t.Fatalf("second upload limit call expected 429, got %d", rec2.Code)
	}
	if authCalls != 1 {
		t.Fatalf("expected auth called once before upload rate limit short-circuited, got %d", authCalls)
	}

	nilHandler := withHTTPRateLimit(nil, nil, clientIPHeaderXFF)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	reqNil := httptest.NewRequest(http.MethodPost, uploadFilePath, nil)
	reqNil.RemoteAddr = "198.51.100.90:8000"
	recNil := httptest.NewRecorder()
	nilHandler.ServeHTTP(recNil, reqNil)
	if recNil.Code != http.StatusTooManyRequests {
		t.Fatalf("expected nil HTTP limiter to fail closed with 429, got %d", recNil.Code)
	}
}

func TestInjectStartEnvRateLimit(t *testing.T) {
	origConf := conf
	t.Cleanup(func() { conf = origConf })

	resetWithDefaults := func() {
		conf = config{}
		flset := flag.NewFlagSet("test", flag.ContinueOnError)
		conf.RegisterFlags(flset)
	}

	t.Run("defaults when unset", func(t *testing.T) {
		resetWithDefaults()
		t.Setenv("ZENAO_RATE_LIMIT_RPS", "")
		t.Setenv("ZENAO_RATE_LIMIT_BURST", "")
		if err := injectStartEnv(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if conf.rateLimitRPS != 10 || conf.rateLimitBurst != 20 {
			t.Fatalf("expected default 10/20, got %d/%d", conf.rateLimitRPS, conf.rateLimitBurst)
		}
	})

	t.Run("valid env overrides", func(t *testing.T) {
		resetWithDefaults()
		t.Setenv("ZENAO_RATE_LIMIT_RPS", "100")
		t.Setenv("ZENAO_RATE_LIMIT_BURST", "200")
		if err := injectStartEnv(); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if conf.rateLimitRPS != 100 || conf.rateLimitBurst != 200 {
			t.Fatalf("expected 100/200, got %d/%d", conf.rateLimitRPS, conf.rateLimitBurst)
		}
	})

	for _, invalid := range []string{"0", "-1", "abc", "10001"} {
		t.Run("invalid rps "+invalid, func(t *testing.T) {
			resetWithDefaults()
			t.Setenv("ZENAO_RATE_LIMIT_RPS", invalid)
			t.Setenv("ZENAO_RATE_LIMIT_BURST", "20")
			if err := injectStartEnv(); err == nil {
				t.Fatalf("expected error for ZENAO_RATE_LIMIT_RPS=%q", invalid)
			}
		})
		t.Run("invalid burst "+invalid, func(t *testing.T) {
			resetWithDefaults()
			t.Setenv("ZENAO_RATE_LIMIT_RPS", "10")
			t.Setenv("ZENAO_RATE_LIMIT_BURST", invalid)
			if err := injectStartEnv(); err == nil {
				t.Fatalf("expected error for ZENAO_RATE_LIMIT_BURST=%q", invalid)
			}
		})
	}
}
