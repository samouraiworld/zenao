package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/resend/resend-go/v2"
	pollsv1 "github.com/samouraiworld/zenao/backend/polls/v1"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/samouraiworld/zenao/backend/ztesting"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestQualityAuditFixes(t *testing.T) {
	t.Run("CancelParticipation rejects paid ticket and allows free ticket", func(t *testing.T) {
		db, sqlDB := ztesting.SetupTestDB(t)
		auth := &ticketPaymentStubAuth{}
		orgAuth := auth.ensureAuthUser("org@example.com")
		freeAuth := auth.ensureAuthUser("free@example.com")
		paidAuth := auth.ensureAuthUser("paid@example.com")

		_, err := db.CreateUser(orgAuth.ID)
		require.NoError(t, err)
		freeUser, err := db.CreateUser(freeAuth.ID)
		require.NoError(t, err)
		paidUser, err := db.CreateUser(paidAuth.ID)
		require.NoError(t, err)

		orgServer := &ZenaoServer{Logger: zap.NewNop(), Auth: &ticketPaymentStubAuth{user: orgAuth, knownAuth: auth.knownAuth}, DB: db}
		createResp, err := orgServer.CreateEvent(context.Background(), connect.NewRequest(&zenaov1.CreateEventRequest{
			Title:       "Cancel Policy Event",
			Description: "Testing paid vs free self-cancellation.",
			ImageUri:    "ipfs://image",
			StartDate:   uint64(time.Now().Add(48 * time.Hour).Unix()),
			EndDate:     uint64(time.Now().Add(50 * time.Hour).Unix()),
			Capacity:    50,
			Location: &zenaov1.EventLocation{
				Address: &zenaov1.EventLocation_Virtual{
					Virtual: &zenaov1.AddressVirtual{Uri: "https://example.com"},
				},
			},
		}))
		require.NoError(t, err)

		freeTkt, err := zeni.NewTicket()
		require.NoError(t, err)
		require.NoError(t, db.Participate(createResp.Msg.Id, freeUser.ID, freeUser.ID, freeTkt.Secret(), "", true))

		paidTkt, err := zeni.NewTicket()
		require.NoError(t, err)
		require.NoError(t, db.Participate(createResp.Msg.Id, paidUser.ID, paidUser.ID, paidTkt.Secret(), "", true))
		_, err = sqlDB.Exec("UPDATE sold_tickets SET amount_minor = 1500, currency_code = 'EUR' WHERE user_id = ?", paidUser.ID)
		require.NoError(t, err)

		paidServer := &ZenaoServer{Logger: zap.NewNop(), Auth: &ticketPaymentStubAuth{user: paidAuth, knownAuth: auth.knownAuth}, DB: db}
		_, err = paidServer.CancelParticipation(context.Background(), connect.NewRequest(&zenaov1.CancelParticipationRequest{
			EventId: createResp.Msg.Id,
		}))
		require.Error(t, err)
		require.Contains(t, err.Error(), "paid ticket")

		freeServer := &ZenaoServer{Logger: zap.NewNop(), Auth: &ticketPaymentStubAuth{user: freeAuth, knownAuth: auth.knownAuth}, DB: db}
		_, err = freeServer.CancelParticipation(context.Background(), connect.NewRequest(&zenaov1.CancelParticipationRequest{
			EventId: createResp.Msg.Id,
		}))
		require.NoError(t, err)
	})

	t.Run("BroadcastEvent delivers to human guest participants with attachment", func(t *testing.T) {
		db, _ := ztesting.SetupTestDB(t)
		auth := &ticketPaymentStubAuth{}
		orgAuth := auth.ensureAuthUser("organizer@example.com")
		auth.user = orgAuth
		_, err := db.CreateUser(orgAuth.ID)
		require.NoError(t, err)

		orgServer := &ZenaoServer{Logger: zap.NewNop(), Auth: auth, DB: db}
		createResp, err := orgServer.CreateEvent(context.Background(), connect.NewRequest(&zenaov1.CreateEventRequest{
			Title:       "Guest Broadcast Event",
			Description: "Guest email broadcast check.",
			ImageUri:    "ipfs://image",
			StartDate:   uint64(time.Now().Add(24 * time.Hour).Unix()),
			EndDate:     uint64(time.Now().Add(26 * time.Hour).Unix()),
			Capacity:    50,
			Location: &zenaov1.EventLocation{
				Address: &zenaov1.EventLocation_Virtual{
					Virtual: &zenaov1.AddressVirtual{Uri: "https://example.com"},
				},
			},
		}))
		require.NoError(t, err)

		// Anonymous guest registration creates a human guest user (AuthID == "", Email != "").
		guestServer := &ZenaoServer{Logger: zap.NewNop(), Auth: &ticketPaymentStubAuth{knownAuth: auth.knownAuth}, DB: db}
		_, err = guestServer.Participate(context.Background(), connect.NewRequest(&zenaov1.ParticipateRequest{
			EventId: createResp.Msg.Id,
			Email:   "guest-attendee@example.com",
		}))
		require.NoError(t, err)

		var capturedBodies []string
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			raw, readErr := io.ReadAll(r.Body)
			require.NoError(t, readErr)
			capturedBodies = append(capturedBodies, string(raw))
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"email_guest"}`))
		}))
		t.Cleanup(srv.Close)

		mailClient := resend.NewCustomClient(srv.Client(), "re_test")
		parsedURL, err := url.Parse(srv.URL + "/")
		require.NoError(t, err)
		mailClient.BaseURL = parsedURL

		bcastServer := &ZenaoServer{
			FreeTeamsBroadcast: true,
			Logger:             zap.NewNop(),
			Auth:               auth,
			DB:                 db,
			MailClient:         mailClient,
			MailSender:         "noreply@zenao.io",
			broadcastNow:       func() time.Time { return time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC) },
		}
		_, err = bcastServer.BroadcastEvent(context.Background(), connect.NewRequest(&zenaov1.BroadcastEventRequest{
			EventId:      createResp.Msg.Id,
			Message:      "Hello guest attendee! Doors open at 18:00 tomorrow.",
			AttachTicket: true,
		}))
		require.NoError(t, err)
		require.Equal(t, int32(1), hits.Load())

		var payload map[string]any
		require.NoError(t, json.Unmarshal([]byte(capturedBodies[0]), &payload))
		require.Equal(t, []any{"guest-attendee@example.com"}, payload["to"])
	})

	t.Run("EditEvent with empty Organizers preserves existing co-organizers", func(t *testing.T) {
		db, _ := ztesting.SetupTestDB(t)
		auth := &ticketPaymentStubAuth{}
		org1Auth := auth.ensureAuthUser("org1@example.com")
		org2Auth := auth.ensureAuthUser("org2@example.com")
		auth.user = org1Auth

		org1, err := db.CreateUser(org1Auth.ID)
		require.NoError(t, err)
		org2, err := db.CreateUser(org2Auth.ID)
		require.NoError(t, err)

		server := &ZenaoServer{Logger: zap.NewNop(), Auth: auth, DB: db}
		createResp, err := server.CreateEvent(context.Background(), connect.NewRequest(&zenaov1.CreateEventRequest{
			Title:       "Co-Org Preservation Event",
			Description: "Initial description.",
			ImageUri:    "ipfs://image",
			StartDate:   1_900_000_000,
			EndDate:     1_900_003_600,
			Capacity:    50,
			Organizers:  []string{"org2@example.com"},
			Location: &zenaov1.EventLocation{
				Address: &zenaov1.EventLocation_Virtual{
					Virtual: &zenaov1.AddressVirtual{Uri: "https://example.com"},
				},
			},
		}))
		require.NoError(t, err)

		_, err = server.EditEvent(context.Background(), connect.NewRequest(&zenaov1.EditEventRequest{
			EventId:     createResp.Msg.Id,
			Title:       "Edited Title",
			Description: "Edited description.",
			ImageUri:    "ipfs://image",
			StartDate:   1_900_000_000,
			EndDate:     1_900_003_600,
			Capacity:    50,
			Organizers:  []string{},
			Location: &zenaov1.EventLocation{
				Address: &zenaov1.EventLocation_Virtual{
					Virtual: &zenaov1.AddressVirtual{Uri: "https://example.com"},
				},
			},
		}))
		require.NoError(t, err)

		orgs, err := db.GetOrgUsersWithRoles(zeni.EntityTypeEvent, createResp.Msg.Id, []string{zeni.RoleOrganizer})
		require.NoError(t, err)
		orgIDs := make([]string, 0, len(orgs))
		for _, o := range orgs {
			orgIDs = append(orgIDs, o.ID)
		}
		require.Contains(t, orgIDs, org1.ID)
		require.Contains(t, orgIDs, org2.ID)
	})

	t.Run("VotePoll enforces poll duration deadline", func(t *testing.T) {
		db, sqlDB := ztesting.SetupTestDB(t)
		orgUser, err := db.CreateUser("poll-org")
		require.NoError(t, err)
		voterUser, err := db.CreateUser("poll-voter")
		require.NoError(t, err)

		evt, err := db.CreateEvent(orgUser.ID, []string{orgUser.ID}, []string{}, &zenaov1.CreateEventRequest{
			Title:       "Poll Deadline Event",
			Description: "Testing poll deadline enforcement.",
			StartDate:   1_900_000_000,
			EndDate:     1_900_003_600,
			Capacity:    10,
			Location: &zenaov1.EventLocation{
				Address: &zenaov1.EventLocation_Custom{
					Custom: &zenaov1.AddressCustom{Address: "Paris"},
				},
			},
		})
		require.NoError(t, err)
		feed, err := db.CreateFeed(zeni.EntityTypeEvent, evt.ID, "default")
		require.NoError(t, err)

		poll, err := db.CreatePoll(orgUser.ID, feed.ID, "", &zenaov1.CreatePollRequest{
			OrgType:  zeni.EntityTypeEvent,
			OrgId:    evt.ID,
			Question: "Preferred slot?",
			Options:  []string{"Morning", "Afternoon"},
			Duration: 900, // 15 minutes in seconds
			Kind:     pollsv1.PollKind_POLL_KIND_SINGLE_CHOICE,
		})
		require.NoError(t, err)

		// Active poll accepts vote.
		require.NoError(t, db.VotePoll(voterUser.ID, &zenaov1.VotePollRequest{
			PollId: poll.ID,
			Option: "Morning",
		}))

		// Backdate created_at beyond CreatedAt + Duration (15m).
		expiredAt := time.Now().Add(-2 * time.Hour).UTC().Format("2006-01-02 15:04:05.999999-07:00")
		_, err = sqlDB.Exec("UPDATE polls SET created_at = ? WHERE id = ?", expiredAt, poll.ID)
		require.NoError(t, err)

		err = db.VotePoll(orgUser.ID, &zenaov1.VotePollRequest{
			PollId: poll.ID,
			Option: "Afternoon",
		})
		require.Error(t, err)
		require.Contains(t, err.Error(), "ended")
	})
}
