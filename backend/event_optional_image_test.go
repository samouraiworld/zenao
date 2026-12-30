package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/samouraiworld/zenao/backend/ztesting"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestCreateEventOptionalImageURIAndFallbacks(t *testing.T) {
	db, _ := ztesting.SetupTestDB(t)
	auth := &ticketPaymentStubAuth{}
	orgAuth := auth.ensureAuthUser("posterless@example.com")
	auth.user = orgAuth
	_, err := db.CreateUser(orgAuth.ID)
	require.NoError(t, err)

	server := &ZenaoServer{
		Logger: zap.NewNop(),
		Auth:   auth,
		DB:     db,
	}

	startUTC := uint64(time.Date(2026, 8, 12, 19, 0, 0, 0, time.UTC).Unix())
	endUTC := uint64(time.Date(2026, 8, 12, 22, 0, 0, 0, time.UTC).Unix())

	createResp, err := server.CreateEvent(context.Background(), connect.NewRequest(&zenaov1.CreateEventRequest{
		Title:       "Coverless Architectural Salon",
		Description: "An architectural salon hosted with a deterministic cover.",
		ImageUri:    "",
		StartDate:   startUTC,
		EndDate:     endUTC,
		Capacity:    40,
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
			},
		},
	}))
	require.NoError(t, err)

	evt, err := db.GetEvent(createResp.Msg.Id)
	require.NoError(t, err)
	require.Equal(t, "", evt.ImageURI)

	for _, fn := range []func() (string, error){
		func() (string, error) {
			html, _, err := ticketsConfirmationMailContent(evt, "Welcome", nil)
			return html, err
		},
		func() (string, error) {
			html, _, err := purchaseConfirmationMailContent(evt, purchaseTestOrder(), purchaseTestSeller(), "Confirmed")
			return html, err
		},
		func() (string, error) {
			html, _, err := eventBroadcastMailContent(evt, "Hello attendees, doors open at 19:00 UTC!")
			return html, err
		},
		func() (string, error) {
			html, _, err := communityNewEventMailContent(evt, &zeni.Community{DisplayName: "Studio"})
			return html, err
		},
		func() (string, error) {
			html, _, err := eventCancelledMailContent(evt)
			return html, err
		},
	} {
		html, renderErr := fn()
		require.NoError(t, renderErr)
		require.NotContains(t, html, `src="?img-width=`)
		require.True(t, strings.Contains(html, "https://zenao.io/zenao-logo.png"))
	}

	ticket, err := zeni.NewTicket()
	require.NoError(t, err)
	pdfBytes, err := GeneratePDFTicket(evt, ticket.Secret(), "Alice", "alice@example.com", time.Unix(int64(startUTC), 0), nil, zap.NewNop())
	require.NoError(t, err)
	require.True(t, len(pdfBytes) > 100)
}

func TestEditEventClearsOptionalImageURI(t *testing.T) {
	db, _ := ztesting.SetupTestDB(t)
	auth := &ticketPaymentStubAuth{}
	orgAuth := auth.ensureAuthUser("cover-clear@example.com")
	auth.user = orgAuth
	_, err := db.CreateUser(orgAuth.ID)
	require.NoError(t, err)

	server := &ZenaoServer{
		Logger: zap.NewNop(),
		Auth:   auth,
		DB:     db,
	}

	startUTC := uint64(time.Date(2026, 9, 10, 18, 0, 0, 0, time.UTC).Unix())
	endUTC := uint64(time.Date(2026, 9, 10, 21, 0, 0, 0, time.UTC).Unix())

	createResp, err := server.CreateEvent(context.Background(), connect.NewRequest(&zenaov1.CreateEventRequest{
		Title:       "Event With Cover",
		Description: "An event that initially has a cover image and later clears it.",
		ImageUri:    "https://zenao.io/zenao-logo.png",
		StartDate:   startUTC,
		EndDate:     endUTC,
		Capacity:    25,
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
			},
		},
	}))
	require.NoError(t, err)

	created, err := db.GetEvent(createResp.Msg.Id)
	require.NoError(t, err)
	require.Equal(t, "https://zenao.io/zenao-logo.png", created.ImageURI)

	_, err = server.EditEvent(context.Background(), connect.NewRequest(&zenaov1.EditEventRequest{
		EventId:      createResp.Msg.Id,
		Title:        "Event With Cover",
		Description:  "An event that cleared its cover image back to the generative poster.",
		ImageUri:     "",
		StartDate:    startUTC,
		EndDate:      endUTC,
		Capacity:     25,
		Discoverable: true,
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
			},
		},
	}))
	require.NoError(t, err)

	cleared, err := db.GetEvent(createResp.Msg.Id)
	require.NoError(t, err)
	require.Equal(t, "", cleared.ImageURI)

	getResp, err := server.GetEvent(context.Background(), connect.NewRequest(&zenaov1.GetEventRequest{
		EventId: createResp.Msg.Id,
	}))
	require.NoError(t, err)
	require.Equal(t, "", getResp.Msg.Event.ImageUri)
}

func TestEditEventPreservesVenueNameAndInstructionsWhileClearingCover(t *testing.T) {
	db, sqlDB := ztesting.SetupTestDB(t)
	auth := &ticketPaymentStubAuth{}
	orgAuth := auth.ensureAuthUser("venue-preserve@example.com")
	auth.user = orgAuth
	_, err := db.CreateUser(orgAuth.ID)
	require.NoError(t, err)

	gkAuth := auth.ensureAuthUser("venue-gk@example.com")
	_, err = db.CreateUser(gkAuth.ID)
	require.NoError(t, err)

	server := &ZenaoServer{
		Logger: zap.NewNop(),
		Auth:   auth,
		DB:     db,
	}

	startUTC := uint64(time.Date(2026, 10, 15, 18, 0, 0, 0, time.UTC).Unix())
	endUTC := uint64(time.Date(2026, 10, 15, 21, 0, 0, 0, time.UTC).Unix())

	cases := []struct {
		name     string
		location *zenaov1.EventLocation
		editLoc  *zenaov1.EventLocation
	}{
		{
			name: "virtual",
			location: &zenaov1.EventLocation{
				VenueName:    "Main Auditorium Stream",
				Instructions: "Join 10 minutes early with audio muted.",
				Address: &zenaov1.EventLocation_Virtual{
					Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io/live"},
				},
			},
			editLoc: &zenaov1.EventLocation{
				Address: &zenaov1.EventLocation_Virtual{
					Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io/live"},
				},
			},
		},
		{
			name: "geo",
			location: &zenaov1.EventLocation{
				VenueName:    "Pavillon Kodera",
				Instructions: "Ring buzzer #4 at the courtyard gate.",
				Address: &zenaov1.EventLocation_Geo{
					Geo: &zenaov1.AddressGeo{Address: "10 Rue de Rivoli, Paris", Lat: 48.8566, Lng: 2.3522},
				},
			},
			editLoc: &zenaov1.EventLocation{
				Address: &zenaov1.EventLocation_Geo{
					Geo: &zenaov1.AddressGeo{Address: "10 Rue de Rivoli, Paris", Lat: 48.8566, Lng: 2.3522},
				},
			},
		},
		{
			name: "custom",
			location: &zenaov1.EventLocation{
				VenueName:    "Atelier Nord",
				Instructions: "Enter via the rear staircase.",
				Address: &zenaov1.EventLocation_Custom{
					Custom: &zenaov1.AddressCustom{Address: "42 Harbor Way", Timezone: "Europe/Paris"},
				},
			},
			editLoc: &zenaov1.EventLocation{
				Address: &zenaov1.EventLocation_Custom{
					Custom: &zenaov1.AddressCustom{Address: "42 Harbor Way", Timezone: "Europe/Paris"},
				},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			createResp, err := server.CreateEvent(context.Background(), connect.NewRequest(&zenaov1.CreateEventRequest{
				Title:       "Venue Metadata Event " + tc.name,
				Description: "Testing venue metadata preservation.",
				ImageUri:    "https://zenao.io/zenao-logo.png",
				StartDate:   startUTC,
				EndDate:     endUTC,
				Capacity:    30,
				Location:    tc.location,
			}))
			require.NoError(t, err)

			// Title + gatekeeper + cover-clear edit omitting VenueName and Instructions
			// (mirroring the frontend event form serializer).
			_, err = server.EditEvent(context.Background(), connect.NewRequest(&zenaov1.EditEventRequest{
				EventId:      createResp.Msg.Id,
				Title:        "Venue Metadata Event Updated " + tc.name,
				Description:  "Testing venue metadata preservation.",
				ImageUri:     "",
				StartDate:    startUTC,
				EndDate:      endUTC,
				Capacity:     30,
				Discoverable: true,
				Gatekeepers:  []string{"venue-gk@example.com"},
				Location:     tc.editLoc,
			}))
			require.NoError(t, err)

			updated, err := db.GetEvent(createResp.Msg.Id)
			require.NoError(t, err)
			require.Equal(t, "", updated.ImageURI, "intentional cover removal must still clear image_uri")
			require.Equal(t, tc.location.VenueName, updated.Location.VenueName, "venueName must be preserved on unrelated edits")
			require.Equal(t, tc.location.Instructions, updated.Location.Instructions, "instructions must be preserved on unrelated edits")
		})
	}

	t.Run("zero_coordinates_unlisting_and_password_removal_persist", func(t *testing.T) {
		createResp, err := server.CreateEvent(context.Background(), connect.NewRequest(&zenaov1.CreateEventRequest{
			Title:        "Paris To Greenwich And Equator",
			Description:  "Testing zero-valued coordinates, discoverable=false, and password clearing.",
			ImageUri:     "https://zenao.io/zenao-logo.png",
			StartDate:    startUTC,
			EndDate:      endUTC,
			Capacity:     30,
			Discoverable: true,
			Password:     "secret-123",
			Location: &zenaov1.EventLocation{
				VenueName:    "Observatory",
				Instructions: "North entrance",
				Address: &zenaov1.EventLocation_Geo{
					Geo: &zenaov1.AddressGeo{Address: "Paris", Lat: 48.8566, Lng: 2.3522},
				},
			},
		}))
		require.NoError(t, err)

		// Transition longitude to 0 (Greenwich), unlist event, clear password, clear cover.
		_, err = server.EditEvent(context.Background(), connect.NewRequest(&zenaov1.EditEventRequest{
			EventId:        createResp.Msg.Id,
			Title:          "Greenwich Event",
			Description:    "Longitude zero must persist.",
			ImageUri:       "",
			StartDate:      startUTC,
			EndDate:        endUTC,
			Capacity:       30,
			Discoverable:   false,
			UpdatePassword: true,
			Password:       "",
			Location: &zenaov1.EventLocation{
				Address: &zenaov1.EventLocation_Geo{
					Geo: &zenaov1.AddressGeo{Address: "Greenwich", Lat: 51.48, Lng: 0},
				},
			},
		}))
		require.NoError(t, err)

		afterGreenwich, err := db.GetEvent(createResp.Msg.Id)
		require.NoError(t, err)
		require.InDelta(t, 51.48, float64(afterGreenwich.Location.GetGeo().Lat), 1e-4)
		require.Equal(t, float32(0), afterGreenwich.Location.GetGeo().Lng)
		require.False(t, afterGreenwich.Discoverable)
		require.Equal(t, "", afterGreenwich.PasswordHash)
		require.Equal(t, "", afterGreenwich.ImageURI)
		require.Equal(t, "Observatory", afterGreenwich.Location.VenueName)
		require.Equal(t, "North entrance", afterGreenwich.Location.Instructions)

		// Transition latitude to 0 (Equator).
		_, err = server.EditEvent(context.Background(), connect.NewRequest(&zenaov1.EditEventRequest{
			EventId:      createResp.Msg.Id,
			Title:        "Equator Event",
			Description:  "Latitude zero must persist.",
			ImageUri:     "",
			StartDate:    startUTC,
			EndDate:      endUTC,
			Capacity:     30,
			Discoverable: false,
			Location: &zenaov1.EventLocation{
				Address: &zenaov1.EventLocation_Geo{
					Geo: &zenaov1.AddressGeo{Address: "Equator", Lat: 0, Lng: 36.1},
				},
			},
		}))
		require.NoError(t, err)

		afterEquator, err := db.GetEvent(createResp.Msg.Id)
		require.NoError(t, err)
		require.Equal(t, float32(0), afterEquator.Location.GetGeo().Lat)
		require.InDelta(t, 36.1, float64(afterEquator.Location.GetGeo().Lng), 1e-4)
		require.Equal(t, "Observatory", afterEquator.Location.VenueName)
		require.Equal(t, "North entrance", afterEquator.Location.Instructions)

		// Transition custom (with LocTimezone) -> geo must clear LocTimezone.
		customResp, err := server.CreateEvent(context.Background(), connect.NewRequest(&zenaov1.CreateEventRequest{
			Title:       "Custom To Geo",
			Description: "Testing loc_timezone clearing on location kind change.",
			ImageUri:    "",
			StartDate:   startUTC,
			EndDate:     endUTC,
			Capacity:    20,
			Location: &zenaov1.EventLocation{
				Address: &zenaov1.EventLocation_Custom{
					Custom: &zenaov1.AddressCustom{Address: "Custom Place", Timezone: "Europe/Paris"},
				},
			},
		}))
		require.NoError(t, err)
		_, err = server.EditEvent(context.Background(), connect.NewRequest(&zenaov1.EditEventRequest{
			EventId:     customResp.Msg.Id,
			Title:       "Custom To Geo Updated",
			Description: "Now using Greenwich geo coordinates.",
			ImageUri:    "",
			StartDate:   startUTC,
			EndDate:     endUTC,
			Capacity:    20,
			Location: &zenaov1.EventLocation{
				Address: &zenaov1.EventLocation_Geo{
					Geo: &zenaov1.AddressGeo{Address: "Greenwich", Lat: 51.48, Lng: 0},
				},
			},
		}))
		require.NoError(t, err)
		afterKindChange, err := db.GetEvent(customResp.Msg.Id)
		require.NoError(t, err)
		require.Equal(t, "Greenwich", afterKindChange.Location.GetGeo().Address)
		require.Equal(t, float32(0), afterKindChange.Location.GetGeo().Lng)
		require.Nil(t, afterKindChange.Location.GetCustom())
		var persistedLocTimezone string
		err = sqlDB.QueryRow("SELECT loc_timezone FROM events WHERE id = ?", customResp.Msg.Id).Scan(&persistedLocTimezone)
		require.NoError(t, err)
		require.Equal(t, "", persistedLocTimezone, "custom->geo edit must clear loc_timezone column")
	})
}
