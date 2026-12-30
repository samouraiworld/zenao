package czauth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/authn"
	"github.com/clerk/clerk-sdk-go/v2"
	"github.com/clerk/clerk-sdk-go/v2/jwks"
	"github.com/clerk/clerk-sdk-go/v2/jwt"
	"github.com/clerk/clerk-sdk-go/v2/user"
	"github.com/samouraiworld/zenao/backend/mapsl"
	"github.com/samouraiworld/zenao/backend/zeni"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
	"golang.org/x/sync/singleflight"
)

// czauth means clerk zenao auth and is a clerk client wrapper implementing the zeni.Auth interface

type clerkZenaoAuth struct {
	logger            *zap.Logger
	client            *user.Client
	store             *JWKStore
	userCache         *clerkUserCache
	authorizedParties map[string]struct{}
}

// Option customizes the clerk auth setup.
type Option func(*clerkZenaoAuth)

// WithAuthorizedParties restricts accepted session tokens to the given 'azp'
// (authorized party) values, typically the frontend origins such as
// "https://zenao.io". When no party is configured the 'azp' claim is not
// checked, which preserves the historical behavior.
func WithAuthorizedParties(parties ...string) Option {
	return func(c *clerkZenaoAuth) {
		for _, p := range parties {
			p = strings.TrimRight(strings.TrimSpace(p), "/")
			if p == "" {
				continue
			}
			if c.authorizedParties == nil {
				c.authorizedParties = make(map[string]struct{})
			}
			c.authorizedParties[p] = struct{}{}
		}
	}
}

func SetupAuth(clerkSecretKey string, logger *zap.Logger, opts ...Option) (zeni.Auth, error) {
	httpClient := &http.Client{
		Timeout:   30 * time.Second,
		Transport: otelhttp.NewTransport(http.DefaultTransport),
	}

	config := &clerk.ClientConfig{}
	config.Key = &clerkSecretKey
	config.HTTPClient = httpClient
	client := user.NewClient(config)
	jwksClient := jwks.NewClient(config)
	auth := &clerkZenaoAuth{
		logger: logger,
		client: client,
		store:  NewJWKStore(ClerkJWKSFetcher(jwksClient), DefaultJWKTTL),
		userCache: newClerkUserCache(func(fetchCtx context.Context, id string) (*clerk.User, error) {
			return client.Get(fetchCtx, id)
		}, defaultUserCacheTTL, maxUserCacheEntries),
	}
	for _, opt := range opts {
		opt(auth)
	}
	auth.store.logger = logger
	return auth, nil
}

// GetUser implements zeni.Auth.
func (c *clerkZenaoAuth) GetUser(ctx context.Context) *zeni.AuthUser {
	iUser := authn.GetInfo(ctx)
	if iUser == nil {
		return nil
	}
	clerkUser := iUser.(*clerk.User)
	return toAuthUser(clerkUser)
}

// GetUsersFromIDs implements zeni.Auth.
func (c *clerkZenaoAuth) GetUsersFromIDs(ctx context.Context, ids []string) ([]*zeni.AuthUser, error) {
	if len(ids) == 0 {
		return []*zeni.AuthUser{}, nil
	}

	// ids set to keep track of the ids that have been processed
	pending := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		pending[id] = struct{}{}
	}

	// Map of returned users - used to rebuild slice ordered as given
	limit := 500
	found := make(map[string]*zeni.AuthUser)

	for len(pending) > 0 {
		chunk := make([]string, 0, limit)
		for id := range pending {
			chunk = append(chunk, id)
			if len(chunk) >= limit {
				break
			}
		}

		params := &user.ListParams{
			UserIDs: chunk,
		}
		params.Limit = clerk.Int64(int64(limit))

		userList, err := c.client.List(ctx, params)
		if err != nil {
			return nil, err
		}

		// Mark all queried IDs processed so missing/deleted Clerk accounts do not
		// abort entire admin/participant batches.
		for _, id := range chunk {
			delete(pending, id)
		}
		if len(userList.Users) < len(chunk) && c.logger != nil {
			c.logger.Warn("clerk-users-not-found", zap.Int("requested", len(chunk)), zap.Int("returned", len(userList.Users)))
		}

		for _, u := range userList.Users {
			found[u.ID] = toAuthUser(u)
		}
	}

	// Preserve original order
	var ordered []*zeni.AuthUser
	for _, id := range ids {
		if u, ok := found[id]; ok {
			ordered = append(ordered, u)
		}
	}

	return ordered, nil
}

// EnsureUserExists implements zeni.Auth.
func (c *clerkZenaoAuth) EnsureUserExists(ctx context.Context, email string) (*zeni.AuthUser, error) {
	users, err := c.EnsureUsersExists(ctx, []string{email})
	if err != nil {
		return nil, err
	}
	return users[0], nil
}

// EnsureUserExists implements zeni.Auth.
func (c *clerkZenaoAuth) EnsureUsersExists(ctx context.Context, emails []string) ([]*zeni.AuthUser, error) {
	if len(emails) == 0 {
		return nil, nil
	}

	spanCtx, span := otel.Tracer("czauth").Start(
		ctx,
		"czauth.EnsureUsersExists",
		trace.WithSpanKind(trace.SpanKindClient),
	)
	defer span.End()
	ctx = spanCtx

	emails = mapsl.Map(emails, strings.ToLower)

	existingByEmail, err := c.listUsersByEmailBatches(ctx, emails)
	if err != nil {
		return nil, err
	}

	return mapsl.MapErr(emails, func(email string) (*zeni.AuthUser, error) {
		if existingUser, ok := existingByEmail[email]; ok {
			return existingUser, nil
		}

		passwordBz := make([]byte, 32)
		if _, err := rand.Read(passwordBz); err != nil {
			return nil, err
		}
		password := base64.RawURLEncoding.EncodeToString(passwordBz)

		clerkUser, err := c.client.Create(ctx, &user.CreateParams{
			EmailAddresses: &[]string{email},
			Password:       &password,
		})
		if err != nil {
			return nil, err
		}

		authUser := toAuthUser(clerkUser)
		existingByEmail[email] = authUser
		return authUser, nil
	})
}

func (c *clerkZenaoAuth) listUsersByEmailBatches(ctx context.Context, normalizedEmails []string) (map[string]*zeni.AuthUser, error) {
	unique := make([]string, 0, len(normalizedEmails))
	seen := make(map[string]struct{}, len(normalizedEmails))
	for _, email := range normalizedEmails {
		e := strings.ToLower(strings.TrimSpace(email))
		if e == "" {
			continue
		}
		if _, dup := seen[e]; dup {
			continue
		}
		seen[e] = struct{}{}
		unique = append(unique, e)
	}

	found := make(map[string]*zeni.AuthUser, len(unique))
	const batchSize = 100
	for start := 0; start < len(unique); start += batchSize {
		end := min(start+batchSize, len(unique))
		chunk := unique[start:end]
		params := &user.ListParams{EmailAddresses: chunk}
		params.Limit = clerk.Int64(int64(min(max(len(chunk)*2, 100), 500)))

		existing, err := c.client.List(ctx, params)
		if err != nil {
			return nil, err
		}
		for _, u := range existing.Users {
			authUser := toAuthUser(u)
			for _, cm := range u.EmailAddresses {
				if cm.Verification == nil || cm.Verification.Status != "verified" {
					continue
				}
				found[strings.ToLower(cm.EmailAddress)] = authUser
			}
		}
	}
	return found, nil
}

// GetUsersFromEmails implements zeni.Auth.
func (c *clerkZenaoAuth) GetUsersFromEmails(ctx context.Context, emails []string) (map[string]*zeni.AuthUser, error) {
	if len(emails) == 0 {
		return map[string]*zeni.AuthUser{}, nil
	}

	spanCtx, span := otel.Tracer("czauth").Start(
		ctx,
		"czauth.GetUsersFromEmails",
		trace.WithSpanKind(trace.SpanKindClient),
	)
	defer span.End()
	ctx = spanCtx

	emails = mapsl.Map(emails, strings.ToLower)

	found, err := c.listUsersByEmailBatches(ctx, emails)
	if err != nil {
		return nil, err
	}

	// Keep only the requested emails (a Clerk user may carry extra addresses).
	result := make(map[string]*zeni.AuthUser, len(emails))
	for _, email := range emails {
		if authUser, ok := found[email]; ok {
			result[email] = authUser
		}
	}
	return result, nil
}

// WithAuth implements zeni.Auth.
func (c *clerkZenaoAuth) WithAuth() func(http.Handler) http.Handler {
	return authn.NewMiddleware(func(_ context.Context, req *http.Request) (any, error) {
		ctx, span := otel.Tracer("czauth").Start(
			req.Context(),
			"czauth.WithAuth",
			trace.WithSpanKind(trace.SpanKindClient),
		)
		defer span.End()

		authHeader := req.Header.Get("Authorization")
		if authHeader == "" {
			return nil, nil
		}

		sessionToken := strings.TrimPrefix(authHeader, "Bearer ")

		claims, err := c.verifySessionToken(ctx, sessionToken)
		if err != nil {
			if errors.Is(err, errUnauthorized) {
				return nil, authn.Errorf("unauthorized")
			}
			return nil, err
		}

		usr, err := c.userCache.Get(ctx, claims.Subject)
		if err != nil {
			return nil, err
		}
		return usr, nil
	}).Wrap
}

// verifySessionToken resolves the signing key from the token's 'kid' header
// (fetching the JWKS on cache miss or expiry) and verifies the token.
func (c *clerkZenaoAuth) verifySessionToken(ctx context.Context, sessionToken string) (*clerk.SessionClaims, error) {
	// Decode (without verifying) only to learn which key signed the token.
	unsafeClaims, err := jwt.Decode(ctx, &jwt.DecodeParams{Token: sessionToken})
	if err != nil {
		return nil, errUnauthorized
	}
	if unsafeClaims.KeyID == "" {
		return nil, errUnauthorized
	}

	jwk, err := c.store.Get(ctx, unsafeClaims.KeyID)
	if err != nil {
		if c.logger != nil {
			c.logger.Warn("jwk-lookup-failed", zap.String("kid", unsafeClaims.KeyID), zap.Error(err))
		}
		return nil, errUnauthorized
	}

	params := &jwt.VerifyParams{
		Token: sessionToken,
		JWK:   jwk,
	}
	if len(c.authorizedParties) > 0 {
		params.AuthorizedPartyHandler = func(azp string) bool {
			_, ok := c.authorizedParties[strings.TrimRight(azp, "/")]
			return ok
		}
	}

	claims, err := jwt.Verify(ctx, params)
	if err != nil {
		return nil, errUnauthorized
	}
	return claims, nil
}

var errUnauthorized = errors.New("unauthorized")

func toAuthUser(clerkUser *clerk.User) *zeni.AuthUser {
	var selected *clerk.EmailAddress
	if clerkUser.PrimaryEmailAddressID != nil {
		emailIdx := slices.IndexFunc(clerkUser.EmailAddresses, func(cm *clerk.EmailAddress) bool {
			return cm.ID == *clerkUser.PrimaryEmailAddressID
		})
		if emailIdx != -1 {
			selected = clerkUser.EmailAddresses[emailIdx]
		}
	}
	if selected == nil && len(clerkUser.EmailAddresses) > 0 {
		selected = clerkUser.EmailAddresses[0]
	}

	email := ""
	emailUnverified := false
	if selected != nil {
		email = selected.EmailAddress
		emailUnverified = selected.Verification == nil || selected.Verification.Status != "verified"
	}

	return &zeni.AuthUser{
		ID:              clerkUser.ID,
		Banned:          clerkUser.Banned,
		Email:           email,
		EmailUnverified: emailUnverified,
	}
}

const (
	defaultUserCacheTTL = 30 * time.Second
	maxUserCacheEntries = 4096
)

type cachedClerkUser struct {
	user      *clerk.User
	expiresAt time.Time
}

type clerkUserCache struct {
	mu      sync.RWMutex
	entries map[string]cachedClerkUser
	sf      singleflight.Group
	fetch   func(context.Context, string) (*clerk.User, error)
	ttl     time.Duration
	maxSize int
	now     func() time.Time
}

func newClerkUserCache(
	fetch func(context.Context, string) (*clerk.User, error),
	ttl time.Duration,
	maxSize int,
) *clerkUserCache {
	return &clerkUserCache{
		entries: make(map[string]cachedClerkUser),
		fetch:   fetch,
		ttl:     ttl,
		maxSize: maxSize,
		now:     time.Now,
	}
}

func (c *clerkUserCache) Get(ctx context.Context, userID string) (*clerk.User, error) {
	if c == nil || c.fetch == nil {
		return nil, errors.New("clerk user cache uninitialized")
	}
	now := c.now()
	c.mu.RLock()
	entry, ok := c.entries[userID]
	c.mu.RUnlock()
	if ok && now.Before(entry.expiresAt) {
		return entry.user, nil
	}

	val, err, _ := c.sf.Do(userID, func() (any, error) {
		fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		u, err := c.fetch(fetchCtx, userID)
		if err != nil {
			return nil, err
		}
		fetchedAt := c.now()
		c.mu.Lock()
		if c.maxSize > 0 && len(c.entries) >= c.maxSize {
			for k, v := range c.entries {
				if !fetchedAt.Before(v.expiresAt) {
					delete(c.entries, k)
				}
			}
			for k := range c.entries {
				if len(c.entries) < c.maxSize {
					break
				}
				delete(c.entries, k)
			}
		}
		c.entries[userID] = cachedClerkUser{
			user:      u,
			expiresAt: fetchedAt.Add(c.ttl),
		}
		c.mu.Unlock()
		return u, nil
	})
	if err != nil {
		return nil, err
	}
	return val.(*clerk.User), nil
}

const (
	// DefaultJWKTTL is how long a fetched JSON Web Key is trusted before the
	// JWKS is fetched again.
	DefaultJWKTTL = 15 * time.Minute

	// defaultMaxStaleDuration limits how long an expired cached key can still
	// verify tokens when Clerk JWKS cannot be reached.
	defaultMaxStaleDuration = 4 * time.Hour

	// defaultMinRefreshInterval bounds how often a cache miss can trigger a
	// JWKS fetch, so tokens carrying random/unknown 'kid' values cannot be
	// used to hammer the Clerk API.
	defaultMinRefreshInterval = 10 * time.Second

	// jwksFetchTimeout bounds a single JWKS fetch. The fetch is detached from
	// the triggering request's cancellation because concurrent callers share it.
	jwksFetchTimeout = 10 * time.Second
)

// JWKSFetcher returns the full current JSON Web Key Set.
type JWKSFetcher func(ctx context.Context) ([]*clerk.JSONWebKey, error)

// ClerkJWKSFetcher fetches the JSON Web Key Set from the Clerk API.
func ClerkJWKSFetcher(client *jwks.Client) JWKSFetcher {
	return func(ctx context.Context) ([]*clerk.JSONWebKey, error) {
		set, err := client.Get(ctx, &jwks.GetParams{})
		if err != nil {
			return nil, err
		}
		if set == nil {
			return nil, errors.New("no jwks found")
		}
		return set.Keys, nil
	}
}

type cachedJWK struct {
	jwk       *clerk.JSONWebKey
	fetchedAt time.Time
	expiresAt time.Time
}

// JWKStore is a concurrency-safe JSON Web Key cache keyed by 'kid'.
//
// A lookup that misses (unknown kid, e.g. after a Clerk key rotation) or hits
// an expired entry triggers a JWKS refresh. Concurrent refreshes are collapsed
// into a single upstream call, and refreshes caused by unknown kids or failed
// attempts are rate limited by minRefreshInterval.
type JWKStore struct {
	fetch              JWKSFetcher
	ttl                time.Duration
	maxStale           time.Duration
	minRefreshInterval time.Duration
	now                func() time.Time
	logger             *zap.Logger

	mu                 sync.RWMutex
	keys               map[string]cachedJWK
	lastRefresh        time.Time
	lastRefreshAttempt time.Time

	group singleflight.Group
}

// NewJWKStore builds a JWK cache that uses fetch to load the key set.
// A non-positive ttl falls back to DefaultJWKTTL.
func NewJWKStore(fetch JWKSFetcher, ttl time.Duration) *JWKStore {
	if ttl <= 0 {
		ttl = DefaultJWKTTL
	}
	return &JWKStore{
		fetch:              fetch,
		ttl:                ttl,
		maxStale:           defaultMaxStaleDuration,
		minRefreshInterval: defaultMinRefreshInterval,
		now:                time.Now,
		keys:               make(map[string]cachedJWK),
	}
}

var (
	errUnknownKID          = errors.New("unknown jwk kid")
	errJWKSRefreshCooldown = errors.New("jwks refresh in cooldown")
)

// Get returns the JSON Web Key for kid, refreshing the key set when needed.
func (s *JWKStore) Get(ctx context.Context, kid string) (*clerk.JSONWebKey, error) {
	if kid == "" {
		return nil, errors.New("missing jwt kid header")
	}

	if jwk, fresh, _ := s.lookup(kid); jwk != nil && fresh {
		return jwk, nil
	}

	// All refreshes share one flight key: the whole set is fetched at once, so
	// concurrent misses for different kids collapse into a single upstream call.
	// Waiters honor their own context cancellation and only retry once when the
	// shared call short-circuited without fetching.
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		ch := s.group.DoChan("jwks", func() (any, error) {
			if jwk, fresh, _ := s.lookup(kid); jwk != nil && fresh {
				return false, nil
			}
			return s.refresh(ctx, kid)
		})
		var res singleflight.Result
		select {
		case res = <-ch:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if jwk, fresh, _ := s.lookup(kid); jwk != nil && fresh {
			return jwk, nil
		}
		lastErr = res.Err
		didFetch, _ := res.Val.(bool)
		if didFetch || !res.Shared {
			break
		}
	}

	if lastErr != nil && !errors.Is(lastErr, errUnknownKID) {
		// Upstream unavailable: serve a recently trusted key only within the
		// bounded stale window so withdrawn/compromised keys cannot persist indefinitely.
		if jwk, _, staleValid := s.lookup(kid); jwk != nil && staleValid {
			if s.logger != nil {
				s.logger.Warn("jwks-refresh-failed-serving-stale-key", zap.String("kid", kid), zap.Error(lastErr))
			}
			return jwk, nil
		}
		return nil, lastErr
	}
	return nil, errUnknownKID
}

// lookup returns the cached key for kid (nil when absent), whether it is
// within its fresh TTL, and whether it is still within the bounded stale window.
func (s *JWKStore) lookup(kid string) (*clerk.JSONWebKey, bool, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	entry, ok := s.keys[kid]
	if !ok {
		return nil, false, false
	}
	now := s.now()
	fresh := now.Before(entry.expiresAt)
	staleValid := s.maxStale > 0 && now.Sub(entry.fetchedAt) <= s.maxStale
	return entry.jwk, fresh, staleValid
}

// refresh replaces the cached key set with the upstream one. Must only be
// called from within the singleflight group.
func (s *JWKStore) refresh(ctx context.Context, kid string) (bool, error) {
	now := s.now()
	s.mu.RLock()
	_, known := s.keys[kid]
	recentlyAttempted := !s.lastRefreshAttempt.IsZero() && now.Sub(s.lastRefreshAttempt) < s.minRefreshInterval
	s.mu.RUnlock()
	if recentlyAttempted {
		if !known {
			return false, errUnknownKID
		}
		return false, errJWKSRefreshCooldown
	}

	fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), jwksFetchTimeout)
	defer cancel()
	keys, err := s.fetch(fetchCtx)
	attemptAt := s.now()
	if err != nil {
		s.mu.Lock()
		s.lastRefreshAttempt = attemptAt
		s.mu.Unlock()
		return true, fmt.Errorf("fetch jwks: %w", err)
	}

	next := make(map[string]cachedJWK, len(keys))
	for _, k := range keys {
		if k == nil || k.KeyID == "" {
			continue
		}
		next[k.KeyID] = cachedJWK{
			jwk:       k,
			fetchedAt: attemptAt,
			expiresAt: attemptAt.Add(s.ttl),
		}
	}

	s.mu.Lock()
	// Keys absent from the new set (revoked/rotated out) are dropped.
	s.keys = next
	s.lastRefresh = attemptAt
	s.lastRefreshAttempt = attemptAt
	s.mu.Unlock()
	return true, nil
}
