package czauth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/clerk/clerk-sdk-go/v2"
	"github.com/clerk/clerk-sdk-go/v2/user"
	jose "github.com/go-jose/go-jose/v4"
	josejwt "github.com/go-jose/go-jose/v4/jwt"
	"github.com/stretchr/testify/require"
)

// fakeClock is a goroutine-safe controllable clock.
type fakeClock struct {
	nanos atomic.Int64
}

func newFakeClock() *fakeClock {
	c := &fakeClock{}
	c.nanos.Store(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).UnixNano())
	return c
}

func (c *fakeClock) Now() time.Time          { return time.Unix(0, c.nanos.Load()).UTC() }
func (c *fakeClock) Advance(d time.Duration) { c.nanos.Add(int64(d)) }

// fakeJWKS serves a mutable key set and counts upstream fetches.
type fakeJWKS struct {
	mu      sync.Mutex
	keys    []*clerk.JSONWebKey
	err     error
	delay   time.Duration
	fetches atomic.Int32
}

func (f *fakeJWKS) set(keys ...*clerk.JSONWebKey) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keys = keys
	f.err = nil
}

func (f *fakeJWKS) fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *fakeJWKS) fetch(ctx context.Context) ([]*clerk.JSONWebKey, error) {
	f.fetches.Add(1)
	f.mu.Lock()
	keys, err, delay := append([]*clerk.JSONWebKey(nil), f.keys...), f.err, f.delay
	f.mu.Unlock()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return keys, err
}

type testKey struct {
	priv *rsa.PrivateKey
	jwk  *clerk.JSONWebKey
}

func newTestKey(t *testing.T, kid string) *testKey {
	t.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	return &testKey{
		priv: priv,
		jwk: &clerk.JSONWebKey{
			Key:       &priv.PublicKey,
			KeyID:     kid,
			Algorithm: string(jose.RS256),
			Use:       "sig",
		},
	}
}

func newTestStore(f *fakeJWKS, clock *fakeClock) *JWKStore {
	s := NewJWKStore(f.fetch, DefaultJWKTTL)
	s.now = clock.Now
	return s
}

func TestJWKStoreConcurrentReadsSingleFetch(t *testing.T) {
	keyA := newTestKey(t, "kid-A")
	f := &fakeJWKS{delay: 20 * time.Millisecond}
	f.set(keyA.jwk)
	s := newTestStore(f, newFakeClock())

	const workers = 64
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			jwk, err := s.Get(context.Background(), "kid-A")
			if err != nil {
				errs <- err
				return
			}
			if jwk.KeyID != "kid-A" {
				errs <- errors.New("wrong key returned: " + jwk.KeyID)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	require.Equal(t, int32(1), f.fetches.Load(), "concurrent cold misses must collapse into one JWKS fetch")

	// Warm reads never hit upstream.
	for i := 0; i < 100; i++ {
		_, err := s.Get(context.Background(), "kid-A")
		require.NoError(t, err)
	}
	require.Equal(t, int32(1), f.fetches.Load())
}

func TestJWKStoreTTLExpiry(t *testing.T) {
	keyA := newTestKey(t, "kid-A")
	f := &fakeJWKS{}
	f.set(keyA.jwk)
	clock := newFakeClock()
	s := newTestStore(f, clock)

	_, err := s.Get(context.Background(), "kid-A")
	require.NoError(t, err)
	require.Equal(t, int32(1), f.fetches.Load())

	clock.Advance(DefaultJWKTTL - time.Second)
	_, err = s.Get(context.Background(), "kid-A")
	require.NoError(t, err)
	require.Equal(t, int32(1), f.fetches.Load(), "key still within TTL must be served from cache")

	clock.Advance(2 * time.Second)
	_, err = s.Get(context.Background(), "kid-A")
	require.NoError(t, err)
	require.Equal(t, int32(2), f.fetches.Load(), "expired key must trigger a refetch")
}

func TestJWKStoreKeyRotation(t *testing.T) {
	keyA := newTestKey(t, "kid-A")
	keyB := newTestKey(t, "kid-B")
	f := &fakeJWKS{}
	f.set(keyA.jwk)
	clock := newFakeClock()
	s := newTestStore(f, clock)

	jwk, err := s.Get(context.Background(), "kid-A")
	require.NoError(t, err)
	require.Same(t, keyA.jwk, jwk)

	// Clerk rotates: B is published, A is withdrawn.
	f.set(keyB.jwk)
	clock.Advance(defaultMinRefreshInterval + time.Second)

	jwk, err = s.Get(context.Background(), "kid-B")
	require.NoError(t, err, "unknown kid must trigger a refetch that picks up the new key")
	require.Same(t, keyB.jwk, jwk)
	require.Equal(t, int32(2), f.fetches.Load())

	// A was dropped by the refresh and must no longer verify anything.
	_, err = s.Get(context.Background(), "kid-A")
	require.ErrorIs(t, err, errUnknownKID)
}

func TestJWKStoreConcurrentRotation(t *testing.T) {
	keyA := newTestKey(t, "kid-A")
	keyB := newTestKey(t, "kid-B")
	f := &fakeJWKS{delay: 5 * time.Millisecond}
	f.set(keyA.jwk)
	clock := newFakeClock()
	s := newTestStore(f, clock)

	_, err := s.Get(context.Background(), "kid-A")
	require.NoError(t, err)

	// Rotation in progress: both keys published, and the cached A expires so
	// readers of A and B race on the refresh.
	f.set(keyA.jwk, keyB.jwk)
	clock.Advance(DefaultJWKTTL + time.Second)

	const workers = 100
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		kid, want := "kid-A", keyA.jwk
		if i%2 == 1 {
			kid, want = "kid-B", keyB.jwk
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			jwk, err := s.Get(context.Background(), kid)
			if err != nil {
				errs <- err
				return
			}
			if jwk != want {
				errs <- errors.New("got key " + jwk.KeyID + " for " + kid)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	// One initial fetch plus a small, bounded number of refreshes.
	require.LessOrEqual(t, f.fetches.Load(), int32(3))
}

func TestJWKStoreUnknownKIDIsRateLimited(t *testing.T) {
	keyA := newTestKey(t, "kid-A")
	f := &fakeJWKS{}
	f.set(keyA.jwk)
	clock := newFakeClock()
	s := newTestStore(f, clock)

	_, err := s.Get(context.Background(), "kid-A")
	require.NoError(t, err)
	require.Equal(t, int32(1), f.fetches.Load())

	for i := 0; i < 50; i++ {
		_, err := s.Get(context.Background(), "attacker-kid")
		require.ErrorIs(t, err, errUnknownKID)
	}
	require.Equal(t, int32(1), f.fetches.Load(), "unknown kids right after a refresh must not hit upstream")

	clock.Advance(defaultMinRefreshInterval + time.Second)
	_, err = s.Get(context.Background(), "attacker-kid")
	require.ErrorIs(t, err, errUnknownKID)
	require.Equal(t, int32(2), f.fetches.Load())

	_, err = s.Get(context.Background(), "")
	require.Error(t, err)
}

func TestJWKStoreServesStaleKeyWhenUpstreamFails(t *testing.T) {
	keyA := newTestKey(t, "kid-A")
	f := &fakeJWKS{}
	f.set(keyA.jwk)
	clock := newFakeClock()
	s := newTestStore(f, clock)

	_, err := s.Get(context.Background(), "kid-A")
	require.NoError(t, err)
	require.Equal(t, int32(1), f.fetches.Load())

	f.fail(errors.New("clerk down"))
	clock.Advance(DefaultJWKTTL + time.Second)

	jwk, err := s.Get(context.Background(), "kid-A")
	require.NoError(t, err)
	require.Same(t, keyA.jwk, jwk)
	require.Equal(t, int32(2), f.fetches.Load())

	// Failed refresh enters cooldown so immediate retries do not hammer upstream.
	jwk, err = s.Get(context.Background(), "kid-A")
	require.NoError(t, err)
	require.Same(t, keyA.jwk, jwk)
	require.Equal(t, int32(2), f.fetches.Load())

	_, err = s.Get(context.Background(), "kid-never-seen")
	require.Error(t, err)

	// Past the bounded stale window, an expired key is rejected instead of trusted indefinitely.
	clock.Advance(defaultMaxStaleDuration)
	_, err = s.Get(context.Background(), "kid-A")
	require.Error(t, err)
	require.Equal(t, int32(3), f.fetches.Load())
}

func TestJWKStoreGetHonorsCallerContextCancellation(t *testing.T) {
	keyA := newTestKey(t, "kid-A")
	f := &fakeJWKS{delay: 100 * time.Millisecond}
	f.set(keyA.jwk)
	clock := newFakeClock()
	s := newTestStore(f, clock)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	_, err := s.Get(ctx, "kid-A")
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func signToken(t *testing.T, key *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	signer, err := jose.NewSigner(
		jose.SigningKey{Algorithm: jose.RS256, Key: key},
		(&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", kid),
	)
	require.NoError(t, err)
	tok, err := josejwt.Signed(signer).Claims(claims).Serialize()
	require.NoError(t, err)
	return tok
}

func sessionClaims(azp string) map[string]any {
	now := time.Now()
	claims := map[string]any{
		"iss": "https://clerk.zenao.test",
		"sub": "user_123",
		"iat": now.Add(-time.Minute).Unix(),
		"nbf": now.Add(-time.Minute).Unix(),
		"exp": now.Add(5 * time.Minute).Unix(),
		"sid": "sess_123",
	}
	if azp != "" {
		claims["azp"] = azp
	}
	return claims
}

func newTestAuth(f *fakeJWKS, opts ...Option) *clerkZenaoAuth {
	a := &clerkZenaoAuth{store: NewJWKStore(f.fetch, DefaultJWKTTL)}
	for _, opt := range opts {
		opt(a)
	}
	return a
}

func TestVerifySessionTokenRotationAndForgery(t *testing.T) {
	keyA := newTestKey(t, "kid-A")
	keyB := newTestKey(t, "kid-B")
	f := &fakeJWKS{}
	f.set(keyA.jwk)
	a := newTestAuth(f)
	ctx := context.Background()

	claims, err := a.verifySessionToken(ctx, signToken(t, keyA.priv, "kid-A", sessionClaims("")))
	require.NoError(t, err)
	require.Equal(t, "user_123", claims.Subject)

	// Signed with B's private key but claiming kid A: signature must not verify.
	_, err = a.verifySessionToken(ctx, signToken(t, keyB.priv, "kid-A", sessionClaims("")))
	require.ErrorIs(t, err, errUnauthorized)

	// Rotation to B is picked up without restarting (cache miss on kid-B).
	f.set(keyA.jwk, keyB.jwk)
	a.store.mu.Lock()
	a.store.lastRefresh = time.Time{} // allow an immediate refresh
	a.store.lastRefreshAttempt = time.Time{}
	a.store.mu.Unlock()
	claims, err = a.verifySessionToken(ctx, signToken(t, keyB.priv, "kid-B", sessionClaims("")))
	require.NoError(t, err)
	require.Equal(t, "user_123", claims.Subject)

	// Malformed / kid-less tokens.
	_, err = a.verifySessionToken(ctx, "not-a-jwt")
	require.ErrorIs(t, err, errUnauthorized)
	_, err = a.verifySessionToken(ctx, signToken(t, keyA.priv, "", sessionClaims("")))
	require.ErrorIs(t, err, errUnauthorized)

	// Expired token.
	expired := sessionClaims("")
	expired["exp"] = time.Now().Add(-time.Hour).Unix()
	_, err = a.verifySessionToken(ctx, signToken(t, keyA.priv, "kid-A", expired))
	require.ErrorIs(t, err, errUnauthorized)
}

func TestVerifySessionTokenAuthorizedParty(t *testing.T) {
	keyA := newTestKey(t, "kid-A")
	f := &fakeJWKS{}
	f.set(keyA.jwk)
	ctx := context.Background()

	// Not configured: azp is not enforced (historical behavior).
	open := newTestAuth(f)
	_, err := open.verifySessionToken(ctx, signToken(t, keyA.priv, "kid-A", sessionClaims("https://evil.example")))
	require.NoError(t, err)

	strict := newTestAuth(f, WithAuthorizedParties(" https://zenao.io/ ", "", "http://localhost:3000"))
	_, err = strict.verifySessionToken(ctx, signToken(t, keyA.priv, "kid-A", sessionClaims("https://zenao.io")))
	require.NoError(t, err)
	_, err = strict.verifySessionToken(ctx, signToken(t, keyA.priv, "kid-A", sessionClaims("http://localhost:3000")))
	require.NoError(t, err)
	_, err = strict.verifySessionToken(ctx, signToken(t, keyA.priv, "kid-A", sessionClaims("https://evil.example")))
	require.ErrorIs(t, err, errUnauthorized)
	_, err = strict.verifySessionToken(ctx, signToken(t, keyA.priv, "kid-A", sessionClaims("")))
	require.ErrorIs(t, err, errUnauthorized, "missing azp must be rejected when parties are configured")
}

func TestVerifySessionTokenConcurrent(t *testing.T) {
	keyA := newTestKey(t, "kid-A")
	keyB := newTestKey(t, "kid-B")
	f := &fakeJWKS{delay: 2 * time.Millisecond}
	f.set(keyA.jwk, keyB.jwk)
	a := newTestAuth(f)

	tokA := signToken(t, keyA.priv, "kid-A", sessionClaims(""))
	tokB := signToken(t, keyB.priv, "kid-B", sessionClaims(""))
	forged := signToken(t, keyA.priv, "kid-B", sessionClaims(""))

	var wg sync.WaitGroup
	var failures atomic.Int32
	for i := 0; i < 60; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			switch i % 3 {
			case 0:
				if _, err := a.verifySessionToken(context.Background(), tokA); err != nil {
					failures.Add(1)
				}
			case 1:
				if _, err := a.verifySessionToken(context.Background(), tokB); err != nil {
					failures.Add(1)
				}
			default:
				if _, err := a.verifySessionToken(context.Background(), forged); err == nil {
					failures.Add(1)
				}
			}
		}(i)
	}
	wg.Wait()
	require.Zero(t, failures.Load())
	require.Equal(t, int32(1), f.fetches.Load())
}

func TestWithAuthInvalidTokenReturns401(t *testing.T) {
	key := newTestKey(t, "kid-A")
	f := &fakeJWKS{}
	f.set(key.jwk)
	a := newTestAuth(f)

	called := false
	handler := a.WithAuth()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/files", nil)
	req.Header.Set("Authorization", "Bearer not-a-jwt")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	require.False(t, called)
	require.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestClerkUserCacheDeduplicatesAndExpires(t *testing.T) {
	clock := newFakeClock()
	var fetches atomic.Int32
	cache := newClerkUserCache(func(_ context.Context, userID string) (*clerk.User, error) {
		fetches.Add(1)
		time.Sleep(15 * time.Millisecond)
		return &clerk.User{ID: userID}, nil
	}, 30*time.Second, 16)
	cache.now = clock.Now

	const workers = 12
	var wg sync.WaitGroup
	var errs atomic.Int32
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			u, err := cache.Get(context.Background(), "user_123")
			if err != nil || u.ID != "user_123" {
				errs.Add(1)
			}
		}()
	}
	wg.Wait()
	require.Zero(t, errs.Load())
	require.Equal(t, int32(1), fetches.Load())

	clock.Advance(31 * time.Second)
	u, err := cache.Get(context.Background(), "user_123")
	require.NoError(t, err)
	require.Equal(t, "user_123", u.ID)
	require.Equal(t, int32(2), fetches.Load())
}

func TestToAuthUserEmailVerification(t *testing.T) {
	primID := "em_1"
	unverifiedUser := &clerk.User{
		ID:                    "u_unverified",
		PrimaryEmailAddressID: &primID,
		EmailAddresses: []*clerk.EmailAddress{
			{ID: "em_1", EmailAddress: "victim@example.com"},
		},
	}
	au := toAuthUser(unverifiedUser)
	require.True(t, au.EmailUnverified)

	verifiedUser := &clerk.User{
		ID:                    "u_verified",
		PrimaryEmailAddressID: &primID,
		EmailAddresses: []*clerk.EmailAddress{
			{
				ID:           "em_1",
				EmailAddress: "victim@example.com",
				Verification: &clerk.Verification{Status: "verified"},
			},
		},
	}
	au2 := toAuthUser(verifiedUser)
	require.False(t, au2.EmailUnverified)
}

func TestListUsersByEmailBatchesOnlyMapsVerifiedEmails(t *testing.T) {
	var seenLimits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/count") {
			_, _ = w.Write([]byte(`{"object":"total_count","total_count":2}`))
			return
		}
		seenLimits = append(seenLimits, r.URL.Query().Get("limit"))
		_, _ = w.Write([]byte(`[
			{
				"id": "user_attacker",
				"primary_email_address_id": "em_att_1",
				"email_addresses": [
					{
						"id": "em_att_1",
						"email_address": "attacker@example.com",
						"verification": {"status": "verified"}
					},
					{
						"id": "em_att_2",
						"email_address": "victim@example.com",
						"verification": {"status": "unverified"}
					},
					{
						"id": "em_att_3",
						"email_address": "noverif@example.com"
					}
				]
			},
			{
				"id": "user_legit",
				"primary_email_address_id": "em_legit_1",
				"email_addresses": [
					{
						"id": "em_legit_1",
						"email_address": "legit@example.com",
						"verification": {"status": "verified"}
					}
				]
			}
		]`))
	}))
	defer srv.Close()

	key := "sk_test_123"
	cfg := &clerk.ClientConfig{}
	cfg.Key = &key
	cfg.URL = &srv.URL
	cfg.HTTPClient = srv.Client()

	auth := &clerkZenaoAuth{client: user.NewClient(cfg)}
	got, err := auth.GetUsersFromEmails(context.Background(), []string{
		"attacker@example.com",
		"victim@example.com",
		"noverif@example.com",
		"legit@example.com",
	})
	require.NoError(t, err)
	require.Equal(t, []string{"100"}, seenLimits, "small batches must request at least 100 users so unverified duplicates cannot crowd out verified owners")
	require.Contains(t, got, "attacker@example.com")
	require.Equal(t, "user_attacker", got["attacker@example.com"].ID)
	require.Contains(t, got, "legit@example.com")
	require.Equal(t, "user_legit", got["legit@example.com"].ID)
	require.NotContains(t, got, "victim@example.com", "unverified email must not map to attacker account")
	require.NotContains(t, got, "noverif@example.com", "email without verification must not map")
}
