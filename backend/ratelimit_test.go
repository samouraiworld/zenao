package main

import (
	"bytes"
	"context"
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
	mw := withConnectRateLimit(limiter, nil)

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
			mw := withConnectRateLimit(limiter, nil)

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
	mw := withConnectRateLimit(limiter, nil)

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
	failClosed := withConnectRateLimit(nil, nil)
	if code := callRateLimitedMiddleware(t, failClosed, "/zenao.v1.ZenaoService/Participate", "198.51.100.41:7777", "", nil); code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 when limiter is nil, got %d", code)
	}
}

func TestParseTrustedProxies(t *testing.T) {
	if prefixes, err := parseTrustedProxies("   "); err != nil || prefixes != nil {
		t.Fatalf("expected nil, nil for empty config, got (%v, %v)", prefixes, err)
	}

	prefixes, err := parseTrustedProxies("127.0.0.1/32, ::1, 172.16.0.0/12")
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
}

func TestRateLimitMiddlewareTrustedProxyClientIP(t *testing.T) {
	trusted, err := parseTrustedProxies("127.0.0.1/32, 172.16.0.0/12")
	if err != nil {
		t.Fatalf("parseTrustedProxies failed: %v", err)
	}

	t.Run("untrusted peer ignores spoofed forwarded headers", func(t *testing.T) {
		limiter := NewRateLimiter(0.01, 1, time.Minute)
		t.Cleanup(limiter.Close)
		mw := withConnectRateLimit(limiter, trusted)

		if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "198.51.100.10:1234", "", nil, [2]string{"X-Forwarded-For", "203.0.113.1"}); code != http.StatusOK {
			t.Fatalf("first call expected 200, got %d", code)
		}
		if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "198.51.100.10:1234", "", nil, [2]string{"X-Forwarded-For", "203.0.113.2"}, [2]string{"X-Real-IP", "203.0.113.3"}); code != http.StatusTooManyRequests {
			t.Fatalf("spoofed header from untrusted peer bypassed limiter: expected 429, got %d", code)
		}
	})

	t.Run("trusted proxy picks right-most untrusted XFF hop and isolates clients", func(t *testing.T) {
		limiter := NewRateLimiter(0.01, 1, time.Minute)
		t.Cleanup(limiter.Close)
		mw := withConnectRateLimit(limiter, trusted)

		// Attacker prepended leftmost 198.51.100.99; true client from nginx is 203.0.113.5
		if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "172.18.0.1:5000", "", nil, [2]string{"X-Forwarded-For", "198.51.100.99, 203.0.113.5, 172.18.0.2"}); code != http.StatusOK {
			t.Fatalf("first client behind proxy expected 200, got %d", code)
		}
		// Same true client changing only spoofed left-most IP must still share 203.0.113.5 bucket -> 429
		if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "172.18.0.1:5001", "", nil, [2]string{"X-Forwarded-For", "198.51.100.88, 203.0.113.5"}); code != http.StatusTooManyRequests {
			t.Fatalf("same right-most client bypassed limiter via left-most spoof: expected 429, got %d", code)
		}
		// Different true client 203.0.113.6 behind same proxy peer must get its own bucket -> 200
		if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "172.18.0.1:5002", "", nil, [2]string{"X-Forwarded-For", "203.0.113.6"}); code != http.StatusOK {
			t.Fatalf("second distinct client behind proxy should not be throttled: expected 200, got %d", code)
		}
	})

	t.Run("trusted proxy falls back to X-Real-IP and fails closed on malformed XFF", func(t *testing.T) {
		limiter := NewRateLimiter(0.01, 1, time.Minute)
		t.Cleanup(limiter.Close)
		mw := withConnectRateLimit(limiter, trusted)

		if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "172.18.0.1:6000", "", nil, [2]string{"X-Real-IP", "203.0.113.20"}); code != http.StatusOK {
			t.Fatalf("first X-Real-IP call expected 200, got %d", code)
		}
		if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "172.18.0.1:6001", "", nil, [2]string{"X-Real-IP", "203.0.113.20"}); code != http.StatusTooManyRequests {
			t.Fatalf("second X-Real-IP call expected 429, got %d", code)
		}

		// Malformed right-most XFF falls back safely to socket peer IP (172.18.0.1)
		if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "172.18.0.1:6002", "", nil, [2]string{"X-Forwarded-For", "203.0.113.21, invalid-ip"}); code != http.StatusOK {
			t.Fatalf("first malformed XFF fallback expected 200 on peer bucket, got %d", code)
		}
		if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "172.18.0.1:6003", "", nil, [2]string{"X-Forwarded-For", "203.0.113.22, invalid-ip"}); code != http.StatusTooManyRequests {
			t.Fatalf("second malformed XFF fallback expected 429 on shared peer bucket, got %d", code)
		}
	})
}

func TestHTTPRateLimitShortCircuitsBeforeAuth(t *testing.T) {
	limiter := NewRateLimiter(0.01, 1, time.Minute)
	t.Cleanup(limiter.Close)
	trusted, _ := parseTrustedProxies("172.16.0.0/12")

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
	}), withHTTPRateLimit(limiter, trusted), authSim)

	req1 := httptest.NewRequest(http.MethodPost, uploadFilePath, nil)
	req1.RemoteAddr = "172.18.0.1:7000"
	req1.Header.Set("Authorization", "Bearer tok")
	req1.Header.Set("X-Forwarded-For", "203.0.113.70")
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("first upload limit call expected 200, got %d", rec1.Code)
	}

	req2 := httptest.NewRequest(http.MethodPost, uploadFilePath, nil)
	req2.RemoteAddr = "172.18.0.1:7001"
	req2.Header.Set("Authorization", "Bearer tok")
	req2.Header.Set("X-Forwarded-For", "203.0.113.70")
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusTooManyRequests {
		t.Fatalf("second upload limit call expected 429, got %d", rec2.Code)
	}
	if authCalls != 1 {
		t.Fatalf("expected auth called once before upload rate limit short-circuited, got %d", authCalls)
	}

	nilHandler := withHTTPRateLimit(nil, nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
