package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/samouraiworld/zenao/backend/gzdb"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/samouraiworld/zenao/backend/ztesting"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"google.golang.org/protobuf/proto"
)

func TestEventTimezonePrecedenceAndFallbacks(t *testing.T) {
	locTokyo, err := time.LoadLocation("Asia/Tokyo")
	require.NoError(t, err)
	locParis, err := time.LoadLocation("Europe/Paris")
	require.NoError(t, err)

	explicit := &zeni.Event{
		IANATimezone: "Asia/Tokyo",
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Custom{
				Custom: &zenaov1.AddressCustom{
					Address:  "Paris",
					Timezone: "Europe/Paris",
				},
			},
		},
	}
	tz, err := explicit.Timezone()
	require.NoError(t, err)
	require.Equal(t, locTokyo.String(), tz.String())

	legacyCustom := &zeni.Event{
		IANATimezone: "",
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Custom{
				Custom: &zenaov1.AddressCustom{
					Address:  "Paris",
					Timezone: "Europe/Paris",
				},
			},
		},
	}
	tz, err = legacyCustom.Timezone()
	require.NoError(t, err)
	require.Equal(t, locParis.String(), tz.String())

	legacyVirtual := &zeni.Event{
		IANATimezone: "",
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
			},
		},
	}
	tz, err = legacyVirtual.Timezone()
	require.NoError(t, err)
	require.Equal(t, time.UTC, tz)
}

func TestEventTimezoneMigrationAndCRUDPrivacy(t *testing.T) {
	db, sqlDB := ztesting.SetupTestDB(t)

	// Simulate applying the additive migration SQL to a legacy table lacking `timezone`,
	// verifying existing rows read cleanly with empty string and fallback precedence.
	migBytes, err := os.ReadFile(filepath.Join("..", "migrations", "20261211120000_event_timezone.sql"))
	require.NoError(t, err)
	_, err = sqlDB.Exec(`
		CREATE TABLE legacy_events_replay (
			id integer PRIMARY KEY AUTOINCREMENT,
			title text,
			loc_kind text,
			loc_timezone text
		);
		INSERT INTO legacy_events_replay (title, loc_kind, loc_timezone) VALUES ('Legacy Event', 'custom', 'Europe/Paris');
	`)
	require.NoError(t, err)
	alterReplay := strings.ReplaceAll(string(migBytes), "`events`", "`legacy_events_replay`")
	_, err = sqlDB.Exec(alterReplay)
	require.NoError(t, err)

	var replayedTZ, replayedLocTZ string
	err = sqlDB.QueryRow(`SELECT timezone, loc_timezone FROM legacy_events_replay WHERE id = 1`).Scan(&replayedTZ, &replayedLocTZ)
	require.NoError(t, err)
	require.Equal(t, "", replayedTZ)
	require.Equal(t, "Europe/Paris", replayedLocTZ)

	auth := &ticketPaymentStubAuth{}
	orgAuth := auth.ensureAuthUser("tz-org@example.com")
	auth.user = orgAuth
	_, err = db.CreateUser(orgAuth.ID)
	require.NoError(t, err)

	server := &ZenaoServer{
		Logger: zap.NewNop(),
		Auth:   auth,
		DB:     db,
	}

	startUTC := uint64(time.Date(2026, 7, 10, 18, 0, 0, 0, time.UTC).Unix())
	endUTC := uint64(time.Date(2026, 7, 10, 21, 0, 0, 0, time.UTC).Unix())

	// Reject invalid or "Local" timezone.
	_, err = server.CreateEvent(context.Background(), connect.NewRequest(&zenaov1.CreateEventRequest{
		Title:       "Bad TZ Event",
		Description: "Valid description text for timezone test.",
		ImageUri:    "https://zenao.io/zenao-logo.png",
		StartDate:   startUTC,
		EndDate:     endUTC,
		Capacity:    10,
		Timezone:    proto.String("Mars/Olympus"),
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
			},
		},
	}))
	require.ErrorContains(t, err, "timezone")

	// Create guarded event with explicit IANA timezone ("America/New_York").
	createResp, err := server.CreateEvent(context.Background(), connect.NewRequest(&zenaov1.CreateEventRequest{
		Title:       "NYC Evening Salon",
		Description: "Secret venue meetup in NYC.",
		ImageUri:    "https://zenao.io/zenao-logo.png",
		StartDate:   startUTC,
		EndDate:     endUTC,
		Capacity:    20,
		Password:    "secret-pass-123",
		Timezone:    proto.String("America/New_York"),
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Custom{
				Custom: &zenaov1.AddressCustom{
					Address:  "SoHo Loft",
					Timezone: "UTC",
				},
			},
		},
	}))
	require.NoError(t, err)

	// Organizer (unlocked) sees explicit timezone; anonymous caller gets redacted nil timezone.
	orgGetResp, err := server.GetEvent(context.Background(), connect.NewRequest(&zenaov1.GetEventRequest{
		EventId: createResp.Msg.Id,
	}))
	require.NoError(t, err)
	require.NotNil(t, orgGetResp.Msg.Event.Timezone)
	require.Equal(t, "America/New_York", orgGetResp.Msg.Event.GetTimezone())

	anonServer := &ZenaoServer{
		Logger: zap.NewNop(),
		Auth:   &ticketPaymentStubAuth{},
		DB:     db,
	}
	anonGetResp, err := anonServer.GetEvent(context.Background(), connect.NewRequest(&zenaov1.GetEventRequest{
		EventId: createResp.Msg.Id,
	}))
	require.NoError(t, err)
	require.Nil(t, anonGetResp.Msg.Event.Timezone)
	require.Nil(t, anonGetResp.Msg.Event.Location)

	// Edit omitting Timezone preserves existing America/New_York; explicit "" clears to fallback.
	_, err = server.EditEvent(context.Background(), connect.NewRequest(&zenaov1.EditEventRequest{
		EventId:     createResp.Msg.Id,
		Title:       "NYC Evening Salon",
		Description: "Secret venue meetup in NYC updated.",
		ImageUri:    "https://zenao.io/zenao-logo.png",
		StartDate:   startUTC,
		EndDate:     endUTC,
		Capacity:    25,
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Custom{
				Custom: &zenaov1.AddressCustom{
					Address:  "SoHo Loft",
					Timezone: "Europe/London",
				},
			},
		},
	}))
	require.NoError(t, err)

	afterOmit, err := db.GetEvent(createResp.Msg.Id)
	require.NoError(t, err)
	require.Equal(t, "America/New_York", afterOmit.IANATimezone)

	// Verify confirmation email and PDF ticket render using persisted event timezone.
	_, textBody, err := ticketsConfirmationMailContent(afterOmit, "Please arrive early", nil)
	require.NoError(t, err)
	require.Contains(t, textBody, "Fri Jul 10 14:00:00 2026 - Fri Jul 10 17:00:00 2026")

	ticket, err := zeni.NewTicket()
	require.NoError(t, err)
	pdfBytes, err := GeneratePDFTicket(afterOmit, ticket.Secret(), "Alice", "alice@example.com", time.Unix(int64(startUTC), 0), nil, zap.NewNop())
	require.NoError(t, err)
	require.True(t, len(pdfBytes) > 100)

	// Explicit empty timezone clears DB column so fallback resolves to Europe/London.
	_, err = server.EditEvent(context.Background(), connect.NewRequest(&zenaov1.EditEventRequest{
		EventId:     createResp.Msg.Id,
		Title:       "London Loft",
		Description: "Cleared explicit timezone.",
		ImageUri:    "https://zenao.io/zenao-logo.png",
		StartDate:   startUTC,
		EndDate:     endUTC,
		Capacity:    25,
		Timezone:    proto.String(""),
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Custom{
				Custom: &zenaov1.AddressCustom{
					Address:  "Shoreditch",
					Timezone: "Europe/London",
				},
			},
		},
	}))
	require.NoError(t, err)

	afterClear, err := db.GetEvent(createResp.Msg.Id)
	require.NoError(t, err)
	require.Equal(t, "", afterClear.IANATimezone)
	resolvedLoc, err := afterClear.Timezone()
	require.NoError(t, err)
	require.Equal(t, "Europe/London", resolvedLoc.String())
}

var _ = gzdb.Event{}
