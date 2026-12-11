package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/resend/resend-go/v2"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/samouraiworld/zenao/backend/ztesting"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func setupBroadcastFixture(t *testing.T, participantEmails ...string) (zeni.DB, *ticketPaymentStubAuth, string) {
	t.Helper()

	db, _ := ztesting.SetupTestDB(t)
	auth := &ticketPaymentStubAuth{}
	orgAuth := auth.ensureAuthUser("organizer@example.com")
	auth.user = orgAuth

	if _, err := db.CreateUser(orgAuth.ID); err != nil {
		require.NoError(t, err)
	}

	orgServer := &ZenaoServer{
		Logger: zap.NewNop(),
		Auth:   auth,
		DB:     db,
	}
	createResp, err := orgServer.CreateEvent(
		context.Background(),
		connect.NewRequest(&zenaov1.CreateEventRequest{
			Title:       "Community Gathering",
			Description: "An open community meetup event description.",
			ImageUri:    "ipfs://image",
			StartDate:   uint64(time.Now().Add(24 * time.Hour).Unix()),
			EndDate:     uint64(time.Now().Add(26 * time.Hour).Unix()),
			Capacity:    100,
			Location: &zenaov1.EventLocation{
				Address: &zenaov1.EventLocation_Virtual{
					Virtual: &zenaov1.AddressVirtual{Uri: "https://example.com"},
				},
			},
		}),
	)
	require.NoError(t, err)

	for _, email := range participantEmails {
		pAuth := auth.ensureAuthUser(email)
		if _, err := db.CreateUser(pAuth.ID); err != nil {
			require.NoError(t, err)
		}
		pServer := &ZenaoServer{
			Logger: zap.NewNop(),
			Auth:   &ticketPaymentStubAuth{user: pAuth, knownAuth: auth.knownAuth},
			DB:     db,
		}
		_, err := pServer.Participate(
			context.Background(),
			connect.NewRequest(&zenaov1.ParticipateRequest{
				EventId: createResp.Msg.Id,
			}),
		)
		require.NoError(t, err)
	}

	return db, auth, createResp.Msg.Id
}

func newMockResendClient(t *testing.T, hits *atomic.Int32) *resend.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"email_1"}]}`))
	}))
	t.Cleanup(srv.Close)

	client := resend.NewCustomClient(srv.Client(), "re_test")
	parsedURL, err := url.Parse(srv.URL + "/")
	require.NoError(t, err)
	client.BaseURL = parsedURL
	return client
}

func TestBroadcastEventFreeTeamsBroadcastPolicy(t *testing.T) {
	const validMessage = "Hello attendees! Looking forward to welcoming everyone tomorrow night."

	t.Run("free organizer allowed and cooldown enforced", func(t *testing.T) {
		db, auth, eventID := setupBroadcastFixture(t, "alice@example.com")
		var resendHits atomic.Int32
		now := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)

		server := &ZenaoServer{
			FreeTeamsBroadcast: true,
			Logger:             zap.NewNop(),
			Auth:               auth,
			DB:                 db,
			MailClient:         newMockResendClient(t, &resendHits),
			MailSender:         "noreply@zenao.io",
			broadcastNow:       func() time.Time { return now },
		}

		_, err := server.BroadcastEvent(context.Background(), connect.NewRequest(&zenaov1.BroadcastEventRequest{
			EventId: eventID,
			Message: validMessage,
		}))
		require.NoError(t, err)
		require.Equal(t, int32(1), resendHits.Load())

		_, err = server.BroadcastEvent(context.Background(), connect.NewRequest(&zenaov1.BroadcastEventRequest{
			EventId: eventID,
			Message: validMessage,
		}))
		require.ErrorContains(t, err, "cooldown")

		now = now.Add(broadcastCooldown + time.Second)
		_, err = server.BroadcastEvent(context.Background(), connect.NewRequest(&zenaov1.BroadcastEventRequest{
			EventId: eventID,
			Message: validMessage,
		}))
		require.NoError(t, err)
		require.Equal(t, int32(2), resendHits.Load())
	})

	t.Run("free organizer blocked when FreeTeamsBroadcast=false", func(t *testing.T) {
		db, auth, eventID := setupBroadcastFixture(t, "alice@example.com")
		var resendHits atomic.Int32
		server := &ZenaoServer{
			FreeTeamsBroadcast: false,
			Logger:             zap.NewNop(),
			Auth:               auth,
			DB:                 db,
			MailClient:         newMockResendClient(t, &resendHits),
			MailSender:         "noreply@zenao.io",
		}

		_, err := server.BroadcastEvent(context.Background(), connect.NewRequest(&zenaov1.BroadcastEventRequest{
			EventId: eventID,
			Message: validMessage,
		}))
		require.ErrorContains(t, err, "pro users")
		require.Equal(t, int32(0), resendHits.Load())
	})

	t.Run("non-organizer and banned organizer rejected", func(t *testing.T) {
		db, auth, eventID := setupBroadcastFixture(t, "bob@example.com")
		var resendHits atomic.Int32
		bobAuth := auth.knownAuth["bob@example.com"]
		nonOrgServer := &ZenaoServer{
			FreeTeamsBroadcast: true,
			Logger:             zap.NewNop(),
			Auth:               &ticketPaymentStubAuth{user: bobAuth, knownAuth: auth.knownAuth},
			DB:                 db,
			MailClient:         newMockResendClient(t, &resendHits),
			MailSender:         "noreply@zenao.io",
		}
		_, err := nonOrgServer.BroadcastEvent(context.Background(), connect.NewRequest(&zenaov1.BroadcastEventRequest{
			EventId: eventID,
			Message: validMessage,
		}))
		require.ErrorContains(t, err, "not organizer")

		auth.user.Banned = true
		bannedServer := &ZenaoServer{
			FreeTeamsBroadcast: true,
			Logger:             zap.NewNop(),
			Auth:               auth,
			DB:                 db,
			MailClient:         newMockResendClient(t, &resendHits),
			MailSender:         "noreply@zenao.io",
		}
		_, err = bannedServer.BroadcastEvent(context.Background(), connect.NewRequest(&zenaov1.BroadcastEventRequest{
			EventId: eventID,
			Message: validMessage,
		}))
		require.ErrorContains(t, err, "banned")
		require.Equal(t, int32(0), resendHits.Load())
	})

	t.Run("enforces recipient cap", func(t *testing.T) {
		db, auth, eventID := setupBroadcastFixture(t, "a@example.com", "b@example.com")
		var resendHits atomic.Int32
		server := &ZenaoServer{
			FreeTeamsBroadcast:     true,
			Logger:                 zap.NewNop(),
			Auth:                   auth,
			DB:                     db,
			MailClient:             newMockResendClient(t, &resendHits),
			MailSender:             "noreply@zenao.io",
			maxBroadcastRecipients: 1,
		}

		_, err := server.BroadcastEvent(context.Background(), connect.NewRequest(&zenaov1.BroadcastEventRequest{
			EventId: eventID,
			Message: validMessage,
		}))
		require.ErrorContains(t, err, "cap exceeded")
		require.Equal(t, int32(0), resendHits.Load())
	})
}
