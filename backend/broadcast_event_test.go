package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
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

func TestBroadcastEventAttachesTicketsOnlyToBuyer(t *testing.T) {
	const validMessage = "Important venue update for everyone attending tomorrow evening!"

	db, auth, eventID := setupBroadcastFixture(t)

	// Buyer registers themselves AND invites a distinct guest attendee.
	buyerAuth := auth.ensureAuthUser("buyer@example.com")
	_, err := db.CreateUser(buyerAuth.ID)
	require.NoError(t, err)

	buyerServer := &ZenaoServer{
		Logger: zap.NewNop(),
		Auth:   &ticketPaymentStubAuth{user: buyerAuth, knownAuth: auth.knownAuth},
		DB:     db,
	}
	_, err = buyerServer.Participate(context.Background(), connect.NewRequest(&zenaov1.ParticipateRequest{
		EventId: eventID,
		Guests:  []string{"guest@example.com"},
	}))
	require.NoError(t, err)

	type capturedAttachment struct {
		Filename    string `json:"filename"`
		ContentType string `json:"content_type"`
		Content     any    `json:"content"`
	}
	type capturedEmail struct {
		To          []string             `json:"to"`
		Subject     string               `json:"subject"`
		Html        string               `json:"html"`
		Text        string               `json:"text"`
		Attachments []capturedAttachment `json:"attachments"`
	}

	var (
		mu       sync.Mutex
		captured = make(map[string]capturedEmail)
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		var email capturedEmail
		require.NoError(t, json.NewDecoder(r.Body).Decode(&email))
		require.Len(t, email.To, 1)
		mu.Lock()
		captured[email.To[0]] = email
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"email_broadcast_1"}`))
	}))
	t.Cleanup(srv.Close)

	mailClient := resend.NewCustomClient(srv.Client(), "re_test")
	parsedURL, err := url.Parse(srv.URL + "/")
	require.NoError(t, err)
	mailClient.BaseURL = parsedURL

	orgServer := &ZenaoServer{
		FreeTeamsBroadcast: true,
		Logger:             zap.NewNop(),
		Auth:               auth,
		DB:                 db,
		MailClient:         mailClient,
		MailSender:         "noreply@zenao.io",
	}

	_, err = orgServer.BroadcastEvent(context.Background(), connect.NewRequest(&zenaov1.BroadcastEventRequest{
		EventId:      eventID,
		Message:      validMessage,
		AttachTicket: true,
	}))
	require.NoError(t, err)

	mu.Lock()
	defer mu.Unlock()
	require.Len(t, captured, 2)

	buyerEmail, ok := captured["buyer@example.com"]
	require.True(t, ok, "buyer must receive broadcast email")
	require.Contains(t, buyerEmail.Text, validMessage)
	require.Len(t, buyerEmail.Attachments, 2, "buyer must receive PDF attachments for both buyer and invited guest tickets")
	for _, att := range buyerEmail.Attachments {
		require.Equal(t, "application/pdf", att.ContentType)
		require.NotEmpty(t, att.Filename)
		require.NotEmpty(t, att.Content)
	}

	guestEmail, ok := captured["guest@example.com"]
	require.True(t, ok, "invited guest must receive broadcast text email")
	require.Contains(t, guestEmail.Text, validMessage)
	require.Empty(t, guestEmail.Attachments, "non-buyer guest must receive 0 ticket PDF attachments")
}
