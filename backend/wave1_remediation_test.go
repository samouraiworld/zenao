package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/samouraiworld/zenao/backend/payment"
	"github.com/samouraiworld/zenao/backend/payment/zpstripe"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/samouraiworld/zenao/backend/ztesting"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v84"
	"go.uber.org/zap"
)

func TestWave1PasswordRateLimitNormalizationAndInvalidEventID(t *testing.T) {
	db, _ := ztesting.SetupTestDB(t)
	srv := &ZenaoServer{Logger: zap.NewNop(), DB: db}

	orgUser, err := db.CreateUser("wave1-rl-org")
	require.NoError(t, err)

	// Create 7 events so the target event has ID "7" to exercise "7" / "07" / "007".
	var evt *zeni.Event
	for i := 1; i <= 7; i++ {
		evt, err = db.CreateEvent(orgUser.ID, []string{orgUser.ID}, nil, &zenaov1.CreateEventRequest{
			Title:       fmt.Sprintf("Guarded #%d", i),
			Description: "Guarded event details",
			StartDate:   1_900_000_000,
			EndDate:     1_900_003_600,
			Capacity:    10,
			Location: &zenaov1.EventLocation{
				Address: &zenaov1.EventLocation_Virtual{
					Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
				},
			},
			Password: "correct-horse-battery",
		})
		require.NoError(t, err)
	}
	require.Equal(t, "7", evt.ID)

	// Invalid / zero / huge 4 MiB event IDs are rejected with InvalidArgument BEFORE keying the rate limiter.
	hugeID := strings.Repeat("9", 1<<20)
	for _, badID := range []string{"", "0", "00", "-7", "abc", hugeID} {
		_, err := srv.ValidatePassword(context.Background(), connect.NewRequest(&zenaov1.ValidatePasswordRequest{
			EventId:  badID,
			Password: "wrong",
		}))
		require.Error(t, err)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "ValidatePassword badID len=%d", len(badID))

		_, err = srv.GetEvent(context.Background(), connect.NewRequest(&zenaov1.GetEventRequest{
			EventId:  badID,
			Password: "wrong",
		}))
		require.Error(t, err)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "GetEvent badID len=%d", len(badID))
	}
	require.Nil(t, srv.passwordRateLimiter, "invalid/huge event IDs must never allocate rate-limiter entries")

	// Mix "7", "07", and "007" across ValidatePassword and GetEvent: all share the same burst of 10!
	for range 4 {
		_, err := srv.ValidatePassword(context.Background(), connect.NewRequest(&zenaov1.ValidatePasswordRequest{
			EventId:  "07",
			Password: "wrong",
		}))
		require.NoError(t, err)
	}
	for range 3 {
		resp, err := srv.GetEvent(context.Background(), connect.NewRequest(&zenaov1.GetEventRequest{
			EventId:  "007",
			Password: "wrong",
		}))
		require.NoError(t, err)
		require.Empty(t, resp.Msg.Event.Description)
	}
	for range 3 {
		_, err := srv.ValidatePassword(context.Background(), connect.NewRequest(&zenaov1.ValidatePasswordRequest{
			EventId:  "7",
			Password: "wrong",
		}))
		require.NoError(t, err)
	}

	// 11th attempt on GetEvent with "7" (or ValidatePassword with "007") must hit ResourceExhausted.
	_, err = srv.GetEvent(context.Background(), connect.NewRequest(&zenaov1.GetEventRequest{
		EventId:  "7",
		Password: "correct-horse-battery",
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))

	_, err = srv.ValidatePassword(context.Background(), connect.NewRequest(&zenaov1.ValidatePasswordRequest{
		EventId:  "007",
		Password: "correct-horse-battery",
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))

	// Participate also shares the exact same centralized password rate-limiter bucket.
	_, err = srv.Participate(context.Background(), connect.NewRequest(&zenaov1.ParticipateRequest{
		EventId:  "07",
		Email:    "brute@example.com",
		Password: "wrong",
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))
}

func TestWave1BroadcastCooldownNormalizationAndEviction(t *testing.T) {
	now := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	srv := &ZenaoServer{
		broadcastNow: func() time.Time { return now },
	}

	// Invalid / huge IDs are rejected without populating cooldown map.
	require.Error(t, srv.reserveBroadcastCooldown("0"))
	require.Error(t, srv.reserveBroadcastCooldown(strings.Repeat("1", 1<<20)))
	require.Empty(t, srv.broadcastCooldown)

	// "7" and "07" normalize to the same uint64 key.
	require.NoError(t, srv.reserveBroadcastCooldown("7"))
	require.ErrorContains(t, srv.reserveBroadcastCooldown("07"), "cooldown")
	require.ErrorContains(t, srv.reserveBroadcastCooldown("007"), "cooldown")

	// Reserve another event, advance time past cooldown, and verify expired entries are evicted.
	require.NoError(t, srv.reserveBroadcastCooldown("8"))
	require.Len(t, srv.broadcastCooldown, 2)

	now = now.Add(broadcastCooldown + time.Second)
	require.NoError(t, srv.reserveBroadcastCooldown("9"))
	require.Len(t, srv.broadcastCooldown, 1)
	_, has7 := srv.broadcastCooldown[7]
	_, has8 := srv.broadcastCooldown[8]
	_, has9 := srv.broadcastCooldown[9]
	require.False(t, has7)
	require.False(t, has8)
	require.True(t, has9)
}

func TestWave1AppSecInputAndPrivacyHardening(t *testing.T) {
	db, _ := ztesting.SetupTestDB(t)
	auth := &ticketPaymentStubAuth{}
	orgAuth := auth.ensureAuthUser("appsec-org@example.com")
	gkpAuth := auth.ensureAuthUser("appsec-gkp@example.com")
	outAuth := auth.ensureAuthUser("appsec-out@example.com")
	auth.user = orgAuth

	orgUser, err := db.CreateUser(orgAuth.ID)
	require.NoError(t, err)
	gkpUser, err := db.CreateUser(gkpAuth.ID)
	require.NoError(t, err)
	_, err = db.CreateUser(outAuth.ID)
	require.NoError(t, err)

	orgServer := &ZenaoServer{Logger: zap.NewNop(), Auth: auth, DB: db}
	gkpServer := &ZenaoServer{Logger: zap.NewNop(), Auth: &ticketPaymentStubAuth{user: gkpAuth, knownAuth: auth.knownAuth}, DB: db}
	outServer := &ZenaoServer{Logger: zap.NewNop(), Auth: &ticketPaymentStubAuth{user: outAuth, knownAuth: auth.knownAuth}, DB: db}
	anonServer := &ZenaoServer{Logger: zap.NewNop(), DB: db}

	t.Run("CreateCommunity validates administrator email list and cap", func(t *testing.T) {
		tooMany := make([]string, 21)
		for i := range tooMany {
			tooMany[i] = fmt.Sprintf("admin%d@example.com", i)
		}
		_, err := orgServer.CreateCommunity(context.Background(), connect.NewRequest(&zenaov1.CreateCommunityRequest{
			DisplayName:    "Big Admin Community",
			Description:    "Valid description with length > 10",
			AvatarUri:      "https://zenao.io/a.png",
			Administrators: tooMany,
		}))
		require.ErrorContains(t, err, "at most 20 administrators")

		_, err = orgServer.CreateCommunity(context.Background(), connect.NewRequest(&zenaov1.CreateCommunityRequest{
			DisplayName:    "Bad Email Community",
			Description:    "Valid description with length > 10",
			AvatarUri:      "https://zenao.io/a.png",
			Administrators: []string{"Not An Email <bad@example.com>"},
		}))
		require.Error(t, err)
	})

	t.Run("EditUser and EditTeam validate AvatarUri scheme and length caps", func(t *testing.T) {
		team, err := db.CreateTeam(orgUser.ID, "Secure Team")
		require.NoError(t, err)

		// Reject javascript: and data: URIs
		for _, badURI := range []string{"javascript:alert(1)", "data:text/html,<script>", "https://zenao.io/" + strings.Repeat("a", 400)} {
			_, err := orgServer.EditUser(context.Background(), connect.NewRequest(&zenaov1.EditUserRequest{
				DisplayName: "Valid Name",
				AvatarUri:   badURI,
			}))
			require.Error(t, err, "EditUser should reject avatar URI %q", badURI[:min(30, len(badURI))])

			_, err = orgServer.EditTeam(context.Background(), connect.NewRequest(&zenaov1.EditTeamRequest{
				TeamId:      team.ID,
				DisplayName: "Valid Team",
				AvatarUri:   badURI,
			}))
			require.Error(t, err, "EditTeam should reject avatar URI %q", badURI[:min(30, len(badURI))])
		}

		// Rich serialized profiles up to 50000 bytes succeed; > 50000 bytes are rejected.
		richBio := strings.Repeat("r", 20000)
		_, err = orgServer.EditUser(context.Background(), connect.NewRequest(&zenaov1.EditUserRequest{
			DisplayName: "Valid Name",
			Bio:         richBio,
		}))
		require.NoError(t, err)

		longBio := strings.Repeat("x", 50001)
		_, err = orgServer.EditUser(context.Background(), connect.NewRequest(&zenaov1.EditUserRequest{
			DisplayName: "Valid Name",
			Bio:         longBio,
		}))
		require.Error(t, err)

		_, err = orgServer.EditTeam(context.Background(), connect.NewRequest(&zenaov1.EditTeamRequest{
			TeamId:      team.ID,
			DisplayName: "Valid Team",
			Bio:         longBio,
		}))
		require.Error(t, err)

		// Valid https/ipfs URI and empty AvatarUri succeed
		_, err = orgServer.EditUser(context.Background(), connect.NewRequest(&zenaov1.EditUserRequest{
			DisplayName: "Valid Name",
			Bio:         "Short bio",
			AvatarUri:   "ipfs://bafkreiaknq3mxzx5ulryv5tnikjkntmckvz3h4mhjyjle4zbtqkwhyb5xa",
		}))
		require.NoError(t, err)

		_, err = orgServer.EditTeam(context.Background(), connect.NewRequest(&zenaov1.EditTeamRequest{
			TeamId:      team.ID,
			DisplayName: "Valid Team",
			Bio:         "Short team bio",
			AvatarUri:   "",
		}))
		require.NoError(t, err)
	})

	t.Run("GetUsersProfile caps IDs at 100 with InvalidArgument", func(t *testing.T) {
		ids := make([]string, 101)
		for i := range ids {
			ids[i] = fmt.Sprintf("%d", i+1)
		}
		_, err := anonServer.GetUsersProfile(context.Background(), connect.NewRequest(&zenaov1.GetUsersProfileRequest{
			Ids: ids,
		}))
		require.Error(t, err)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})

	t.Run("ListEventsByUserRoles omits guarded events for outsiders but allows self and gatekeeper", func(t *testing.T) {
		guardedEvt, err := db.CreateEvent(orgUser.ID, []string{orgUser.ID}, []string{gkpUser.ID}, &zenaov1.CreateEventRequest{
			Title:        "Secret Guarded Event",
			Description:  "Top secret details",
			ImageUri:     "ipfs://image",
			StartDate:    1_900_000_000,
			EndDate:      1_900_003_600,
			Capacity:     20,
			Discoverable: true,
			Password:     "secret123",
			Location: &zenaov1.EventLocation{
				Address: &zenaov1.EventLocation_Virtual{
					Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
				},
			},
		})
		require.NoError(t, err)

		pubEvt, err := db.CreateEvent(orgUser.ID, []string{orgUser.ID}, nil, &zenaov1.CreateEventRequest{
			Title:        "Open Public Event",
			Description:  "Public details",
			ImageUri:     "ipfs://image",
			StartDate:    1_900_010_000,
			EndDate:      1_900_013_600,
			Capacity:     20,
			Discoverable: true,
			Location: &zenaov1.EventLocation{
				Address: &zenaov1.EventLocation_Virtual{
					Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
				},
			},
		})
		require.NoError(t, err)

		req := &zenaov1.ListEventsByUserRolesRequest{
			UserId:             orgUser.ID,
			Roles:              []string{zeni.RoleOrganizer},
			DiscoverableFilter: zenaov1.DiscoverableFilter_DISCOVERABLE_FILTER_DISCOVERABLE,
			Limit:              10,
		}

		// Anonymous and outsider only see the public event.
		for _, srv := range []*ZenaoServer{anonServer, outServer} {
			resp, err := srv.ListEventsByUserRoles(context.Background(), connect.NewRequest(req))
			require.NoError(t, err)
			require.Len(t, resp.Msg.Events, 1)
			require.Equal(t, pubEvt.ID, resp.Msg.Events[0].Event.Id)
		}

		// Gatekeeper of the guarded event sees both events (with guarded event unlocked).
		gkpResp, err := gkpServer.ListEventsByUserRoles(context.Background(), connect.NewRequest(req))
		require.NoError(t, err)
		require.Len(t, gkpResp.Msg.Events, 2)
		foundGuarded := false
		for _, eu := range gkpResp.Msg.Events {
			if eu.Event.Id == guardedEvt.ID {
				foundGuarded = true
				require.Equal(t, "Top secret details", eu.Event.Description)
			}
		}
		require.True(t, foundGuarded)

		// Self sees both events.
		selfResp, err := orgServer.ListEventsByUserRoles(context.Background(), connect.NewRequest(req))
		require.NoError(t, err)
		require.Len(t, selfResp.Msg.Events, 2)
	})
}

func TestWave1EditEventRevenueRedirectionStalePricesAndCapacityFloor(t *testing.T) {
	db, _ := ztesting.SetupTestDB(t)
	auth := &ticketPaymentStubAuth{}
	adminAuth := auth.ensureAuthUser("comm-admin@example.com")
	coOrgAuth := auth.ensureAuthUser("co-org@example.com")

	adminUser, err := db.CreateUser(adminAuth.ID)
	require.NoError(t, err)
	coOrgUser, err := db.CreateUser(coOrgAuth.ID)
	require.NoError(t, err)

	commA, err := db.CreateCommunity(adminUser.ID, []string{adminUser.ID}, []string{}, []string{}, &zenaov1.CreateCommunityRequest{DisplayName: "Comm A"})
	require.NoError(t, err)
	commB, err := db.CreateCommunity(coOrgUser.ID, []string{coOrgUser.ID}, []string{}, []string{}, &zenaov1.CreateCommunityRequest{DisplayName: "Attacker Comm B"})
	require.NoError(t, err)

	now := time.Now().UTC()
	_, err = db.UpsertPaymentAccount(&zeni.PaymentAccount{
		CommunityID:       commA.ID,
		PlatformType:      zeni.PaymentPlatformStripeConnect,
		PlatformAccountID: "acct_comm_a",
		OnboardingState:   zeni.PaymentOnboardingStateCompleted,
		StartedAt:         now,
		VerificationState: zeni.PaymentVerificationStateVerified,
		LastVerifiedAt:    &now,
	})
	require.NoError(t, err)
	_, err = db.UpsertPaymentAccount(&zeni.PaymentAccount{
		CommunityID:       commB.ID,
		PlatformType:      zeni.PaymentPlatformStripeConnect,
		PlatformAccountID: "acct_comm_b",
		OnboardingState:   zeni.PaymentOnboardingStateCompleted,
		StartedAt:         now,
		VerificationState: zeni.PaymentVerificationStateVerified,
		LastVerifiedAt:    &now,
	})
	require.NoError(t, err)

	adminServer := &ZenaoServer{
		PaidEventsEnabled: true,
		Logger:            zap.NewNop(),
		Auth:              &ticketPaymentStubAuth{user: adminAuth, knownAuth: auth.knownAuth},
		DB:                db,
		AppBaseURL:        "https://zenao.test",
		StripeSecretKey:   "sk_test",
		PaymentProviders:  testPaymentProviders("sk_test"),
	}
	coOrgServer := &ZenaoServer{
		PaidEventsEnabled: true,
		Logger:            zap.NewNop(),
		Auth:              &ticketPaymentStubAuth{user: coOrgAuth, knownAuth: auth.knownAuth},
		DB:                db,
		AppBaseURL:        "https://zenao.test",
		StripeSecretKey:   "sk_test",
		PaymentProviders:  testPaymentProviders("sk_test"),
	}

	futureStart := uint64(time.Now().Add(72 * time.Hour).Unix())
	futureEnd := futureStart + 3600
	createResp, err := adminServer.CreateEvent(context.Background(), connect.NewRequest(&zenaov1.CreateEventRequest{
		Title:       "Paid Summit",
		Description: "Paid summit description.",
		ImageUri:    "ipfs://image",
		StartDate:   futureStart,
		EndDate:     futureEnd,
		Capacity:    10,
		CommunityId: commA.ID,
		Organizers:  []string{"co-org@example.com"},
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
			},
		},
		PricesGroups: []*zenaov1.EventPriceGroup{
			{
				Prices: []*zenaov1.EventPrice{
					{AmountMinor: 1000, CurrencyCode: "EUR"}, // early bird
					{AmountMinor: 2500, CurrencyCode: "EUR"}, // standard
				},
			},
		},
	}))
	require.NoError(t, err)
	eventID := createResp.Msg.Id

	groups, err := db.GetPriceGroupsByEvent(eventID)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.Len(t, groups[0].Prices, 2)
	earlyBirdPriceID := groups[0].Prices[0].ID
	standardPriceID := groups[0].Prices[1].ID

	// 1. Co-organizer (not admin of Comm A) CANNOT redirect event to Comm B (even though co-org is admin of Comm B).
	_, err = coOrgServer.EditEvent(context.Background(), connect.NewRequest(&zenaov1.EditEventRequest{
		EventId:     eventID,
		Title:       "Hijacked Summit",
		Description: "Paid summit description.",
		ImageUri:    "ipfs://image",
		StartDate:   futureStart,
		EndDate:     futureEnd,
		Capacity:    10,
		CommunityId: commB.ID,
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
			},
		},
		PricesGroups: []*zenaov1.EventPriceGroup{
			{
				Id: groups[0].ID,
				Prices: []*zenaov1.EventPrice{
					{Id: standardPriceID, AmountMinor: 2500, CurrencyCode: "EUR"},
				},
			},
		},
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	// 2. Co-organizer CANNOT edit paid prices on Comm A.
	_, err = coOrgServer.EditEvent(context.Background(), connect.NewRequest(&zenaov1.EditEventRequest{
		EventId:     eventID,
		Title:       "Paid Summit",
		Description: "Paid summit description.",
		ImageUri:    "ipfs://image",
		StartDate:   futureStart,
		EndDate:     futureEnd,
		Capacity:    10,
		CommunityId: commA.ID,
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
			},
		},
		PricesGroups: []*zenaov1.EventPriceGroup{
			{
				Id: groups[0].ID,
				Prices: []*zenaov1.EventPrice{
					{Id: standardPriceID, AmountMinor: 100, CurrencyCode: "EUR"},
				},
			},
		},
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	// 3. Co-organizer CAN edit non-price fields when community_id and paid prices are unchanged.
	_, err = coOrgServer.EditEvent(context.Background(), connect.NewRequest(&zenaov1.EditEventRequest{
		EventId:     eventID,
		Title:       "Paid Summit (Updated Title)",
		Description: "Paid summit description.",
		ImageUri:    "ipfs://image",
		StartDate:   futureStart,
		EndDate:     futureEnd,
		Capacity:    10,
		CommunityId: commA.ID,
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
			},
		},
		PricesGroups: []*zenaov1.EventPriceGroup{
			{
				Id: groups[0].ID,
				Prices: []*zenaov1.EventPrice{
					{Id: earlyBirdPriceID, AmountMinor: 1000, CurrencyCode: "EUR"},
					{Id: standardPriceID, AmountMinor: 2500, CurrencyCode: "EUR"},
				},
			},
		},
	}))
	require.NoError(t, err)

	// 4. Community admin removes the cheaper early-bird tier -> it is soft-deleted and CANNOT be purchased!
	_, err = adminServer.EditEvent(context.Background(), connect.NewRequest(&zenaov1.EditEventRequest{
		EventId:     eventID,
		Title:       "Paid Summit (Standard Only)",
		Description: "Paid summit description.",
		ImageUri:    "ipfs://image",
		StartDate:   futureStart,
		EndDate:     futureEnd,
		Capacity:    10,
		CommunityId: commA.ID,
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
			},
		},
		PricesGroups: []*zenaov1.EventPriceGroup{
			{
				Id: groups[0].ID,
				Prices: []*zenaov1.EventPrice{
					{Id: standardPriceID, AmountMinor: 2500, CurrencyCode: "EUR"},
				},
			},
		},
	}))
	require.NoError(t, err)

	updatedGroups, err := db.GetPriceGroupsByEvent(eventID)
	require.NoError(t, err)
	require.Len(t, updatedGroups, 1)
	require.Len(t, updatedGroups[0].Prices, 1)
	require.Equal(t, standardPriceID, updatedGroups[0].Prices[0].ID)

	_, err = adminServer.StartTicketPayment(context.Background(), connect.NewRequest(&zenaov1.StartTicketPaymentRequest{
		EventId: eventID,
		LineItems: []*zenaov1.StartTicketPaymentLineItem{
			{PriceId: earlyBirdPriceID, AttendeeEmail: "buyer@example.com"},
		},
		SuccessPath: "/ok",
		CancelPath:  "/cancel",
	}))
	require.ErrorContains(t, err, "not found")

	// 5. StartTicketPayment creates 2 active holds; EditEvent cannot shrink capacity below sold + activeHolds (2).
	prevNew := zpstripe.CheckoutSessionNew
	zpstripe.CheckoutSessionNew = func(params *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
		return &stripe.CheckoutSession{ID: "cs_cap_floor", URL: "https://checkout.test/cap"}, nil
	}
	t.Cleanup(func() { zpstripe.CheckoutSessionNew = prevNew })

	_, err = adminServer.StartTicketPayment(context.Background(), connect.NewRequest(&zenaov1.StartTicketPaymentRequest{
		EventId: eventID,
		LineItems: []*zenaov1.StartTicketPaymentLineItem{
			{PriceId: standardPriceID, AttendeeEmail: "hold1@example.com"},
			{PriceId: standardPriceID, AttendeeEmail: "hold2@example.com"},
		},
		SuccessPath: "/ok",
		CancelPath:  "/cancel",
	}))
	require.NoError(t, err)

	// Shrinking capacity to 1 (< 2 active holds) must fail with FailedPrecondition.
	_, err = adminServer.EditEvent(context.Background(), connect.NewRequest(&zenaov1.EditEventRequest{
		EventId:     eventID,
		Title:       "Paid Summit",
		Description: "Paid summit description.",
		ImageUri:    "ipfs://image",
		StartDate:   futureStart,
		EndDate:     futureEnd,
		Capacity:    1,
		CommunityId: commA.ID,
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
			},
		},
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	// Direct DB UpdatePriceGroupCapacity also enforces sold + activeHolds floor.
	require.Error(t, db.UpdatePriceGroupCapacity(groups[0].ID, 1))
	require.NoError(t, db.UpdatePriceGroupCapacity(groups[0].ID, 2))
}

func TestWave1StartTicketPaymentRejectsMismatchedCommunityAccount(t *testing.T) {
	db, sqlDB, orderID, _, auth := setupPaymentConfirmationFixture(t)
	eventID := fetchEventIDForOrder(t, sqlDB, orderID)
	groups, err := db.GetPriceGroupsByEvent(eventID)
	require.NoError(t, err)
	priceID := groups[0].Prices[0].ID

	// Detach event from its original community and attach to a different community.
	origCmt, err := db.GetEventCommunity(eventID)
	require.NoError(t, err)
	require.NotNil(t, origCmt)
	otherUser, err := db.CreateUser("other-comm-owner")
	require.NoError(t, err)
	otherCmt, err := db.CreateCommunity(otherUser.ID, []string{otherUser.ID}, nil, nil, &zenaov1.CreateCommunityRequest{DisplayName: "Other"})
	require.NoError(t, err)
	require.NoError(t, db.RemoveEventFromCommunity(eventID, origCmt.ID))
	require.NoError(t, db.AddEventToCommunity(eventID, otherCmt.ID))

	server := &ZenaoServer{
		PaidEventsEnabled: true,
		Logger:            zap.NewNop(),
		Auth:              auth,
		DB:                db,
		AppBaseURL:        "https://zenao.test",
		StripeSecretKey:   "sk_test",
		PaymentProviders:  testPaymentProviders("sk_test"),
	}
	_, err = server.StartTicketPayment(context.Background(), connect.NewRequest(&zenaov1.StartTicketPaymentRequest{
		EventId: eventID,
		LineItems: []*zenaov1.StartTicketPaymentLineItem{
			{PriceId: priceID, AttendeeEmail: "mismatch@example.com"},
		},
		SuccessPath: "/ok",
		CancelPath:  "/cancel",
	}))
	require.ErrorContains(t, err, "does not belong to the event community")
}

func TestWave1CancelEventRejectsPaidOrdersOrTickets(t *testing.T) {
	db, sqlDB, orderID, _, auth := setupPaymentConfirmationFixture(t)
	eventID := fetchEventIDForOrder(t, sqlDB, orderID)

	// Push event start_date far into the future so 24h cancellation window allows cancellation.
	futureStart := time.Now().Add(72 * time.Hour).UTC()
	_, err := sqlDB.Exec("UPDATE events SET start_date = ?, end_date = ? WHERE id = ?", futureStart, futureStart.Add(time.Hour), eventID)
	require.NoError(t, err)

	orgAuth := auth.knownAuth["org@example.com"]
	if orgAuth == nil {
		// Retrieve organizer user auth ID directly from DB.
		orgs, err := db.GetOrgUsersWithRoles(zeni.EntityTypeEvent, eventID, []string{zeni.RoleOrganizer})
		require.NoError(t, err)
		require.NotEmpty(t, orgs)
		orgAuth = &zeni.AuthUser{ID: orgs[0].AuthID, Email: "org@example.com"}
	}
	orgServer := &ZenaoServer{
		Logger: zap.NewNop(),
		Auth:   &ticketPaymentStubAuth{user: orgAuth, knownAuth: auth.knownAuth},
		DB:     db,
	}

	// 1. Event has a pending paid order -> CancelEvent MUST fail with FailedPrecondition.
	_, err = orgServer.CancelEvent(context.Background(), connect.NewRequest(&zenaov1.CancelEventRequest{EventId: eventID}))
	require.Error(t, err)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	// 2. Mark the pending order failed -> now no paid orders or sold paid tickets -> CancelEvent succeeds.
	require.NoError(t, db.UpdateOrderSetStatus(orderID, zeni.OrderStatusFailed))
	_, err = orgServer.CancelEvent(context.Background(), connect.NewRequest(&zenaov1.CancelEventRequest{EventId: eventID}))
	require.NoError(t, err)
}

func TestWave1ConfirmTicketPaymentRecoveryEnqueuesBothEmailsIdempotently(t *testing.T) {
	db, sqlDB, orderID, sessionID, checkoutAuth := setupPaymentConfirmationFixture(t)

	originalStripeGet := zpstripe.CheckoutSessionGet
	zpstripe.CheckoutSessionGet = func(id string, params *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
		return &stripe.CheckoutSession{
			ID:                id,
			Metadata:          map[string]string{"order_id": orderID},
			ClientReferenceID: orderID,
			AmountTotal:       2500,
			Currency:          stripe.CurrencyEUR,
			PaymentStatus:     stripe.CheckoutSessionPaymentStatusPaid,
			PaymentIntent:     &stripe.PaymentIntent{ID: "pi_recovery_123"},
		}, nil
	}
	t.Cleanup(func() { zpstripe.CheckoutSessionGet = originalStripeGet })

	mailClient, sendCount := newTestResendClient()

	// Attempt 1: ticket issuance fails -> order marked success + ticket_issue_status=failed, no emails sent.
	failingServer := &ZenaoServer{
		Logger:           zap.NewNop(),
		Auth:             checkoutAuth,
		DB:               &ticketIssueFailingDB{DB: db},
		MailClient:       mailClient,
		MailSender:       "contact@mail.zenao.io",
		StripeSecretKey:  "sk_test_123",
		PaymentProviders: map[string]payment.Payment{zeni.PaymentPlatformStripeConnect: zpstripe.NewStripe("sk_test_123")},
	}
	_, err := failingServer.ConfirmTicketPayment(context.Background(), connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
		OrderId:           orderID,
		CheckoutSessionId: sessionID,
	}))
	require.ErrorIs(t, err, errTestTicketIssueFailure)

	var outboxCount int64
	require.NoError(t, sqlDB.QueryRow("SELECT COUNT(*) FROM order_email_outbox WHERE order_id = ?", orderID).Scan(&outboxCount))
	require.Zero(t, outboxCount)

	// Attempt 2: recovery with healthy DB -> tickets issued AND BOTH purchase_confirmation and order_tickets emails are enqueued & delivered!
	healthyServer := &ZenaoServer{
		Logger:           zap.NewNop(),
		Auth:             checkoutAuth,
		DB:               db,
		MailClient:       mailClient,
		MailSender:       "contact@mail.zenao.io",
		StripeSecretKey:  "sk_test_123",
		PaymentProviders: map[string]payment.Payment{zeni.PaymentPlatformStripeConnect: zpstripe.NewStripe("sk_test_123")},
	}
	resp, err := healthyServer.ConfirmTicketPayment(context.Background(), connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
		OrderId:           orderID,
		CheckoutSessionId: sessionID,
	}))
	require.NoError(t, err)
	require.Equal(t, string(zeni.OrderStatusSuccess), resp.Msg.Status)

	require.NoError(t, sqlDB.QueryRow("SELECT COUNT(*) FROM order_email_outbox WHERE order_id = ?", orderID).Scan(&outboxCount))
	require.Equal(t, int64(2), outboxCount)
	require.Eventually(t, func() bool {
		return sendCount.purchases.Load() == 1 && sendCount.tickets.Load() == 1
	}, 3*time.Second, 10*time.Millisecond)

	// Attempt 3: re-confirming stays idempotent (still 1 purchase email, 1 ticket email).
	_, err = healthyServer.ConfirmTicketPayment(context.Background(), connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
		OrderId:           orderID,
		CheckoutSessionId: sessionID,
	}))
	require.NoError(t, err)
	require.Never(t, func() bool {
		return sendCount.purchases.Load() != 1 || sendCount.tickets.Load() != 1
	}, 200*time.Millisecond, 20*time.Millisecond)
}
