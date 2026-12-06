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

func callRateLimitedMiddleware(t *testing.T, mw func(http.Handler) http.Handler, proc, remoteAddr, authHeader string, authCalled *int) int {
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
	req.RemoteAddr = remoteAddr

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

func TestRateLimitMiddlewareHealthExempt(t *testing.T) {
	mutLimiter := NewRateLimiter(0.01, 1, time.Minute)
	readLimiter := NewRateLimiter(0.01, 1, time.Minute)
	t.Cleanup(mutLimiter.Close)
	t.Cleanup(readLimiter.Close)
	mw := withConnectRateLimit(mutLimiter, readLimiter)

	for i := 0; i < 5; i++ {
		if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/Health", "203.0.113.10:1234", "", nil); code != http.StatusOK {
			t.Fatalf("health call %d returned status %d, expected 200", i, code)
		}
	}

	// Ensure Health did not consume the single mutation token
	if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/Participate", "203.0.113.10:1234", "", nil); code != http.StatusOK {
		t.Fatalf("first mutation call after health checks returned status %d, expected 200", code)
	}
}

func TestRateLimitMiddlewareMutationsAndSensitiveFailClosed(t *testing.T) {
	procs := []string{
		"/zenao.v1.ZenaoService/Participate",
		"/zenao.v1.ZenaoService/StartTicketPayment",
		"/zenao.v1.ZenaoService/ValidatePassword",
		"/zenao.v1.ZenaoService/GetCommunityPayoutStatus",
		"/zenao.v1.ZenaoService/ExportParticipants",
		"/zenao.v1.ZenaoService/GetEventTickets",
		"/zenao.v1.ZenaoService/GetOrderDetails",
		"/zenao.v1.ZenaoService/GetCommunityAdministrators",
		"/zenao.v1.ZenaoService/GetEventGatekeepers",
		"/zenao.v1.ZenaoService/GetTeamMembers",
		"/zenao.v1.ZenaoService/GetUserTeams",
		"/zenao.v1.ZenaoService/GetUserInfo",
		"/zenao.v1.ZenaoService/GetUserOrders",
		"/zenao.v1.ZenaoService/ListEventsByUserRoles",
		"/zenao.v1.ZenaoService/GetPost",
		"/zenao.v1.ZenaoService/GetFeedPosts",
		"/zenao.v1.ZenaoService/GetChildrenPosts",
		"/zenao.v1.ZenaoService/GetPoll",
		"/zenao.v1.ZenaoService/EntitiesWithRoles",
		"/zenao.v1.ZenaoService/ListCommunities",
		"/zenao.v1.ZenaoService/ListCommunitiesByEvent",
		"/zenao.v1.ZenaoService/ListCommunitiesByUserRoles",
		"/zenao.v1.ZenaoService/GetUsersProfile",
		"/zenao.v1.ZenaoService/UnknownRPC",
	}

	for _, proc := range procs {
		t.Run(proc, func(t *testing.T) {
			mutLimiter := NewRateLimiter(0.01, 2, time.Minute)
			readLimiter := NewRateLimiter(100, 50, time.Minute)
			t.Cleanup(mutLimiter.Close)
			t.Cleanup(readLimiter.Close)
			mw := withConnectRateLimit(mutLimiter, readLimiter)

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

func TestRateLimitMiddlewareAuthenticatedReadsUseStrictAndShortCircuitAuth(t *testing.T) {
	mutLimiter := NewRateLimiter(0.01, 2, time.Minute)
	readLimiter := NewRateLimiter(100, 50, time.Minute)
	t.Cleanup(mutLimiter.Close)
	t.Cleanup(readLimiter.Close)
	mw := withConnectRateLimit(mutLimiter, readLimiter)

	authCalls := 0
	for i := 0; i < 2; i++ {
		if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "198.51.100.25:5555", "Bearer test-token", &authCalls); code != http.StatusOK {
			t.Fatalf("authenticated GetEvent %d expected 200, got %d", i, code)
		}
	}
	if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "198.51.100.25:5555", "Bearer test-token", &authCalls); code != http.StatusTooManyRequests {
		t.Fatalf("authenticated GetEvent 3rd call expected 429 on strict limiter, got %d", code)
	}
	if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/Health", "198.51.100.25:5555", "Bearer test-token", &authCalls); code != http.StatusTooManyRequests {
		t.Fatalf("authenticated Health call expected 429 on strict limiter, got %d", code)
	}
	if authCalls != 2 {
		t.Fatalf("expected auth middleware called only twice (rate-limited request must short-circuit before WithAuth), got %d", authCalls)
	}
}

func TestRateLimitMiddlewareReadOnlyIsolation(t *testing.T) {
	mutLimiter := NewRateLimiter(0.01, 1, time.Minute)
	readLimiter := NewRateLimiter(0.01, 5, time.Minute)
	t.Cleanup(mutLimiter.Close)
	t.Cleanup(readLimiter.Close)
	mw := withConnectRateLimit(mutLimiter, readLimiter)

	readProcs := []string{
		"/zenao.v1.ZenaoService/GetEvent",
		"/zenao.v1.ZenaoService/ListEvents",
		"/zenao.v1.ZenaoService/GetCommunity",
		"/zenao.v1.ZenaoService/EntityRoles",
		"/zenao.v1.ZenaoService/GetEvent",
	}

	for i, proc := range readProcs {
		if code := callRateLimitedMiddleware(t, mw, proc, "198.51.100.30:4444", "", nil); code != http.StatusOK {
			t.Fatalf("read call %d (%s) expected 200, got %d", i, proc, code)
		}
	}

	// Read burst exhausted on 6th call
	if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "198.51.100.30:4444", "", nil); code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 when read limiter exhausted, got %d", code)
	}

	// Mutation limiter for the same IP was not drained by anonymous read traffic
	if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/Participate", "198.51.100.30:4444", "", nil); code != http.StatusOK {
		t.Fatalf("expected mutation limiter untouched by reads (200), got %d", code)
	}
}

func TestRateLimitMiddlewareNilFallbacks(t *testing.T) {
	mutLimiter := NewRateLimiter(0.01, 1, time.Minute)
	t.Cleanup(mutLimiter.Close)
	mw := withConnectRateLimit(mutLimiter, nil)

	if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "198.51.100.40:7777", "", nil); code != http.StatusOK {
		t.Fatalf("expected 200 when readLimiter is nil within mutation burst, got %d", code)
	}
	if code := callRateLimitedMiddleware(t, mw, "/zenao.v1.ZenaoService/GetEvent", "198.51.100.40:7777", "", nil); code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on fallback mutationLimiter exhaustion, got %d", code)
	}

	// Nil both limiters fails closed rather than panicking
	failClosed := withConnectRateLimit(nil, nil)
	if code := callRateLimitedMiddleware(t, failClosed, "/zenao.v1.ZenaoService/Participate", "198.51.100.41:7777", "", nil); code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 when limiters are nil, got %d", code)
	}
}
