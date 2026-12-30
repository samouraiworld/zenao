package main

import (
	"context"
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

func TestPasswordRateLimitChargesOnlyFailures(t *testing.T) {
	db, _ := ztesting.SetupTestDB(t)
	srv := &ZenaoServer{Logger: zap.NewNop(), DB: db}

	orgUser, err := db.CreateUser("p5-pw-org")
	require.NoError(t, err)

	// Create 7 events so target event has ID "7" to exercise "7" / "07" / "007".
	var evt *zeni.Event
	for i := 1; i <= 7; i++ {
		evt, err = db.CreateEvent(orgUser.ID, []string{orgUser.ID}, nil, &zenaov1.CreateEventRequest{
			Title:       "Guarded Event",
			Description: "Secret schedule and location details",
			StartDate:   1_900_000_000,
			EndDate:     1_900_003_600,
			Capacity:    20,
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

	// 1. 20 consecutive requests with the CORRECT password from the same IP all succeed
	//    across GetEvent and ValidatePassword (never locked out!).
	for i := range 20 {
		if i%2 == 0 {
			resp, err := srv.GetEvent(context.Background(), connect.NewRequest(&zenaov1.GetEventRequest{
				EventId:  "7",
				Password: "correct-horse-battery",
			}))
			require.NoError(t, err, "valid GetEvent attempt %d must succeed", i+1)
			require.Equal(t, "Secret schedule and location details", resp.Msg.Event.Description)
		} else {
			resp, err := srv.ValidatePassword(context.Background(), connect.NewRequest(&zenaov1.ValidatePasswordRequest{
				EventId:  "07",
				Password: "correct-horse-battery",
			}))
			require.NoError(t, err, "valid ValidatePassword attempt %d must succeed", i+1)
			require.True(t, resp.Msg.Valid)
		}
	}

	// 2. 10 wrong attempts across "7", "07", "007" on GetEvent & ValidatePassword exhaust the failure burst,
	//    and the 11th request returns CodeResourceExhausted.
	for range 4 {
		resp, err := srv.ValidatePassword(context.Background(), connect.NewRequest(&zenaov1.ValidatePasswordRequest{
			EventId:  "07",
			Password: "wrong-password",
		}))
		require.NoError(t, err)
		require.False(t, resp.Msg.Valid)
	}
	for range 3 {
		resp, err := srv.GetEvent(context.Background(), connect.NewRequest(&zenaov1.GetEventRequest{
			EventId:  "007",
			Password: "wrong-password",
		}))
		require.NoError(t, err)
		require.Empty(t, resp.Msg.Event.Description)
	}
	for range 3 {
		resp, err := srv.ValidatePassword(context.Background(), connect.NewRequest(&zenaov1.ValidatePasswordRequest{
			EventId:  "7",
			Password: "wrong-password",
		}))
		require.NoError(t, err)
		require.False(t, resp.Msg.Valid)
	}

	// 11th attempt must hit ResourceExhausted on both GetEvent and ValidatePassword.
	_, err = srv.GetEvent(context.Background(), connect.NewRequest(&zenaov1.GetEventRequest{
		EventId:  "7",
		Password: "wrong-password",
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))

	_, err = srv.ValidatePassword(context.Background(), connect.NewRequest(&zenaov1.ValidatePasswordRequest{
		EventId:  "07",
		Password: "correct-horse-battery",
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))
}

func TestFreeRegistrationCannotStealActivePaidHoldSeat(t *testing.T) {
	db, sqlDB := ztesting.SetupTestDB(t)
	auth := &ticketPaymentStubAuth{}
	orgAuth := auth.ensureAuthUser("hold-org@example.com")
	auth.user = orgAuth

	orgUser, err := db.CreateUser(orgAuth.ID)
	require.NoError(t, err)

	cmt, err := db.CreateCommunity(orgUser.ID, []string{orgUser.ID}, nil, nil, &zenaov1.CreateCommunityRequest{DisplayName: "Hold Community"})
	require.NoError(t, err)

	now := time.Now().UTC()
	_, err = db.UpsertPaymentAccount(&zeni.PaymentAccount{
		CommunityID:       cmt.ID,
		PlatformType:      zeni.PaymentPlatformStripeConnect,
		PlatformAccountID: "acct_hold_1",
		OnboardingState:   zeni.PaymentOnboardingStateCompleted,
		StartedAt:         now,
		VerificationState: zeni.PaymentVerificationStateVerified,
		LastVerifiedAt:    &now,
	})
	require.NoError(t, err)

	prevNew := zpstripe.CheckoutSessionNew
	zpstripe.CheckoutSessionNew = func(params *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
		return &stripe.CheckoutSession{ID: "cs_hold_1", URL: "https://checkout.test/hold"}, nil
	}
	t.Cleanup(func() { zpstripe.CheckoutSessionNew = prevNew })

	srv := &ZenaoServer{
		PaidEventsEnabled: true,
		Logger:            zap.NewNop(),
		Auth:              auth,
		DB:                db,
		AppBaseURL:        "https://zenao.test",
		StripeSecretKey:   "sk_test",
		PaymentProviders:  testPaymentProviders("sk_test"),
	}

	futureStart := uint64(time.Now().Add(72 * time.Hour).Unix())
	futureEnd := futureStart + 3600
	createResp, err := srv.CreateEvent(context.Background(), connect.NewRequest(&zenaov1.CreateEventRequest{
		Title:       "Single Seat Paid Event",
		Description: "Capacity is strictly 1 seat.",
		ImageUri:    "ipfs://image",
		StartDate:   futureStart,
		EndDate:     futureEnd,
		Capacity:    1,
		CommunityId: cmt.ID,
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
			},
		},
		PricesGroups: []*zenaov1.EventPriceGroup{
			{
				Prices: []*zenaov1.EventPrice{
					{AmountMinor: 1500, CurrencyCode: "EUR"},
				},
			},
		},
	}))
	require.NoError(t, err)
	eventID := createResp.Msg.Id

	groups, err := db.GetPriceGroupsByEvent(eventID)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	priceGroupID := groups[0].ID
	priceID := groups[0].Prices[0].ID

	// Buyer creates an active hold on the sole seat (capacity = 1).
	orderResp, err := srv.StartTicketPayment(context.Background(), connect.NewRequest(&zenaov1.StartTicketPaymentRequest{
		EventId: eventID,
		LineItems: []*zenaov1.StartTicketPaymentLineItem{
			{PriceId: priceID, AttendeeEmail: "paying-guest@example.com"},
		},
		SuccessPath: "/ok",
		CancelPath:  "/cancel",
	}))
	require.NoError(t, err)
	require.NotEmpty(t, orderResp.Msg.OrderId)

	// 1. Converting the paid event / price group to free while an active hold exists MUST be rejected.
	_, err = srv.EditEvent(context.Background(), connect.NewRequest(&zenaov1.EditEventRequest{
		EventId:     eventID,
		Title:       "Single Seat Paid Event",
		Description: "Capacity is strictly 1 seat.",
		ImageUri:    "ipfs://image",
		StartDate:   futureStart,
		EndDate:     futureEnd,
		Capacity:    1,
		CommunityId: cmt.ID,
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
			},
		},
		PricesGroups: []*zenaov1.EventPriceGroup{
			{
				Id: priceGroupID,
				Prices: []*zenaov1.EventPrice{
					{Id: priceID, AmountMinor: 0, CurrencyCode: ""},
				},
			},
		},
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	// 2. Direct transactional Participate cannot steal the held seat while the hold is active.
	freeGuest, err := db.CreateGuestUser("free-stealer@example.com")
	require.NoError(t, err)
	tkt, err := zeni.NewTicket()
	require.NoError(t, err)
	err = db.Participate(eventID, freeGuest.ID, freeGuest.ID, tkt.Secret(), "", false)
	require.ErrorContains(t, err, "sold out")

	// 3. Even if capacity increases to 2, the attendee who holds the active checkout reservation
	//    cannot double-book via free Participate while their hold is active.
	_, err = sqlDB.Exec("UPDATE events SET capacity = 2 WHERE id = ?", eventID)
	require.NoError(t, err)
	payingGuest, err := db.GetUserByEmail("paying-guest@example.com")
	require.NoError(t, err)
	require.NotNil(t, payingGuest)
	tkt2, err := zeni.NewTicket()
	require.NoError(t, err)
	err = db.Participate(eventID, payingGuest.ID, payingGuest.ID, tkt2.Secret(), "", false)
	require.ErrorContains(t, err, "active checkout reservation")

	// 4. Once the hold expires, free conversion and free registration succeed cleanly.
	_, err = sqlDB.Exec("UPDATE ticket_holds SET expires_at = ? WHERE order_id = ?", time.Now().Add(-time.Minute).Unix(), orderResp.Msg.OrderId)
	require.NoError(t, err)
	_, err = srv.EditEvent(context.Background(), connect.NewRequest(&zenaov1.EditEventRequest{
		EventId:     eventID,
		Title:       "Single Seat Now Free",
		Description: "Capacity is strictly 1 seat.",
		ImageUri:    "ipfs://image",
		StartDate:   futureStart,
		EndDate:     futureEnd,
		Capacity:    2,
		CommunityId: cmt.ID,
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
			},
		},
		PricesGroups: []*zenaov1.EventPriceGroup{
			{
				Id: priceGroupID,
				Prices: []*zenaov1.EventPrice{
					{Id: priceID, AmountMinor: 0, CurrencyCode: ""},
				},
			},
		},
	}))
	require.NoError(t, err)
	require.NoError(t, db.Participate(eventID, freeGuest.ID, freeGuest.ID, tkt.Secret(), "", false))
}

func TestPaidButUnissuedOrderProtectsPriceGroupAndRecoversAfterSoftDelete(t *testing.T) {
	t.Run("EditEvent refuses removing price group referenced by paid-but-unissued order and recovery enqueues both emails", func(t *testing.T) {
		db, sqlDB, orderID, sessionID, checkoutAuth := setupPaymentConfirmationFixture(t)
		eventID := fetchEventIDForOrder(t, sqlDB, orderID)

		orgs, err := db.GetOrgUsersWithRoles(zeni.EntityTypeEvent, eventID, []string{zeni.RoleOrganizer})
		require.NoError(t, err)
		require.NotEmpty(t, orgs)
		orgAuth := &zeni.AuthUser{ID: orgs[0].AuthID, Email: "org@example.com"}

		cmt, err := db.GetEventCommunity(eventID)
		require.NoError(t, err)
		require.NotNil(t, cmt)

		groups, err := db.GetPriceGroupsByEvent(eventID)
		require.NoError(t, err)
		require.Len(t, groups, 1)
		origGroupID := groups[0].ID
		origPriceID := groups[0].Prices[0].ID

		originalStripeGet := zpstripe.CheckoutSessionGet
		zpstripe.CheckoutSessionGet = func(id string, params *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
			return &stripe.CheckoutSession{
				ID:                id,
				Metadata:          map[string]string{"order_id": orderID},
				ClientReferenceID: orderID,
				AmountTotal:       2500,
				Currency:          stripe.CurrencyEUR,
				PaymentStatus:     stripe.CheckoutSessionPaymentStatusPaid,
				PaymentIntent:     &stripe.PaymentIntent{ID: "pi_unissued_protect"},
			}, nil
		}
		t.Cleanup(func() { zpstripe.CheckoutSessionGet = originalStripeGet })

		mailClient, sendCount := newTestResendClient()

		// Step 1: Payment succeeds on Stripe, but ticket issuance fails.
		failingServer := &ZenaoServer{
			Logger:           zap.NewNop(),
			Auth:             checkoutAuth,
			DB:               &ticketIssueFailingDB{DB: db},
			MailClient:       mailClient,
			MailSender:       "contact@mail.zenao.io",
			StripeSecretKey:  "sk_test_123",
			PaymentProviders: map[string]payment.Payment{zeni.PaymentPlatformStripeConnect: zpstripe.NewStripe("sk_test_123")},
		}
		_, err = failingServer.ConfirmTicketPayment(context.Background(), connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
			OrderId:           orderID,
			CheckoutSessionId: sessionID,
		}))
		require.ErrorIs(t, err, errTestTicketIssueFailure)

		// Step 2: Hold expires.
		_, err = sqlDB.Exec("UPDATE ticket_holds SET expires_at = ? WHERE order_id = ?", time.Now().Add(-time.Hour).Unix(), orderID)
		require.NoError(t, err)

		orgServer := &ZenaoServer{
			PaidEventsEnabled: true,
			Logger:            zap.NewNop(),
			Auth:              &ticketPaymentStubAuth{user: orgAuth, knownAuth: checkoutAuth.knownAuth},
			DB:                db,
		}

		// Step 3: Organizer tries to remove the price group or price via EditEvent -> REJECTED!
		futureStart := uint64(time.Now().Add(72 * time.Hour).Unix())
		futureEnd := futureStart + 3600

		// First add a second group so removing the first group passes non-empty PricesGroups check.
		_, err = orgServer.EditEvent(context.Background(), connect.NewRequest(&zenaov1.EditEventRequest{
			EventId:     eventID,
			Title:       "Paid event",
			Description: "test description",
			ImageUri:    "ipfs://image",
			StartDate:   futureStart,
			EndDate:     futureEnd,
			Capacity:    100,
			CommunityId: cmt.ID,
			Location: &zenaov1.EventLocation{
				Address: &zenaov1.EventLocation_Virtual{
					Virtual: &zenaov1.AddressVirtual{Uri: "https://example.com"},
				},
			},
			PricesGroups: []*zenaov1.EventPriceGroup{
				{
					Id:     origGroupID,
					Prices: []*zenaov1.EventPrice{{Id: origPriceID, AmountMinor: 2500, CurrencyCode: "EUR"}},
				},
				{
					Prices: []*zenaov1.EventPrice{{AmountMinor: 4000, CurrencyCode: "EUR"}},
				},
			},
		}))
		require.NoError(t, err)

		allGroups, err := db.GetPriceGroupsByEvent(eventID)
		require.NoError(t, err)
		require.Len(t, allGroups, 2)
		secondGroup := allGroups[1]

		// Attempting to omit origGroupID must fail with FailedPrecondition.
		_, err = orgServer.EditEvent(context.Background(), connect.NewRequest(&zenaov1.EditEventRequest{
			EventId:     eventID,
			Title:       "Paid event",
			Description: "test description",
			ImageUri:    "ipfs://image",
			StartDate:   futureStart,
			EndDate:     futureEnd,
			Capacity:    100,
			CommunityId: cmt.ID,
			Location: &zenaov1.EventLocation{
				Address: &zenaov1.EventLocation_Virtual{
					Virtual: &zenaov1.AddressVirtual{Uri: "https://example.com"},
				},
			},
			PricesGroups: []*zenaov1.EventPriceGroup{
				{
					Id:     secondGroup.ID,
					Prices: []*zenaov1.EventPrice{{Id: secondGroup.Prices[0].ID, AmountMinor: 4000, CurrencyCode: "EUR"}},
				},
			},
		}))
		require.Error(t, err)
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

		// Even if the historical price group was already soft-deleted (e.g., deleted before payment confirmation
		// arrived after hold expiry), ConfirmTicketPayment recovery STILL succeeds via Unscoped() and sends both emails!
		require.NoError(t, db.DeletePriceGroup(origGroupID))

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

		var ticketCount int64
		require.NoError(t, sqlDB.QueryRow("SELECT COUNT(*) FROM sold_tickets WHERE order_id = ?", orderID).Scan(&ticketCount))
		require.Equal(t, int64(1), ticketCount)

		var outboxCount int64
		require.NoError(t, sqlDB.QueryRow("SELECT COUNT(*) FROM order_email_outbox WHERE order_id = ?", orderID).Scan(&outboxCount))
		require.Equal(t, int64(2), outboxCount)
		require.Eventually(t, func() bool {
			return sendCount.purchases.Load() == 1 && sendCount.tickets.Load() == 1
		}, 3*time.Second, 10*time.Millisecond)
	})
}

func TestCommunityPaymentAccountIntegrityAcrossRPCs(t *testing.T) {
	db, _ := ztesting.SetupTestDB(t)
	auth := &ticketPaymentStubAuth{}
	adminAuth := auth.ensureAuthUser("integrity-admin@example.com")
	coOrgAuth := auth.ensureAuthUser("integrity-coorg@example.com")

	adminUser, err := db.CreateUser(adminAuth.ID)
	require.NoError(t, err)
	coOrgUser, err := db.CreateUser(coOrgAuth.ID)
	require.NoError(t, err)

	// Admin owns both commA and commB; co-org owns commB only.
	commA, err := db.CreateCommunity(adminUser.ID, []string{adminUser.ID}, nil, nil, &zenaov1.CreateCommunityRequest{DisplayName: "Comm A"})
	require.NoError(t, err)
	commB, err := db.CreateCommunity(adminUser.ID, []string{adminUser.ID, coOrgUser.ID}, nil, nil, &zenaov1.CreateCommunityRequest{DisplayName: "Comm B"})
	require.NoError(t, err)

	now := time.Now().UTC()
	acctA, err := db.UpsertPaymentAccount(&zeni.PaymentAccount{
		CommunityID:       commA.ID,
		PlatformType:      zeni.PaymentPlatformStripeConnect,
		PlatformAccountID: "acct_int_a",
		OnboardingState:   zeni.PaymentOnboardingStateCompleted,
		StartedAt:         now,
		VerificationState: zeni.PaymentVerificationStateVerified,
		LastVerifiedAt:    &now,
	})
	require.NoError(t, err)
	acctB, err := db.UpsertPaymentAccount(&zeni.PaymentAccount{
		CommunityID:       commB.ID,
		PlatformType:      zeni.PaymentPlatformStripeConnect,
		PlatformAccountID: "acct_int_b",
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
	}
	coOrgServer := &ZenaoServer{
		PaidEventsEnabled: true,
		Logger:            zap.NewNop(),
		Auth:              &ticketPaymentStubAuth{user: coOrgAuth, knownAuth: auth.knownAuth},
		DB:                db,
	}

	futureStart := uint64(time.Now().Add(72 * time.Hour).Unix())
	futureEnd := futureStart + 3600

	paidResp, err := adminServer.CreateEvent(context.Background(), connect.NewRequest(&zenaov1.CreateEventRequest{
		Title:       "Paid Integrity Event",
		Description: "Testing community payment integrity.",
		ImageUri:    "ipfs://image",
		StartDate:   futureStart,
		EndDate:     futureEnd,
		Capacity:    20,
		CommunityId: commA.ID,
		Organizers:  []string{"integrity-coorg@example.com"},
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
			},
		},
		PricesGroups: []*zenaov1.EventPriceGroup{
			{Prices: []*zenaov1.EventPrice{{AmountMinor: 2000, CurrencyCode: "EUR"}}},
		},
	}))
	require.NoError(t, err)
	paidEventID := paidResp.Msg.Id

	freeResp, err := adminServer.CreateEvent(context.Background(), connect.NewRequest(&zenaov1.CreateEventRequest{
		Title:       "Free Integrity Event",
		Description: "Free event for community attach/detach.",
		ImageUri:    "ipfs://image",
		StartDate:   futureStart,
		EndDate:     futureEnd,
		Capacity:    20,
		CommunityId: commA.ID,
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
			},
		},
	}))
	require.NoError(t, err)
	freeEventID := freeResp.Msg.Id

	// 1. EditEvent: changing community_id of a paid event while omitting PricesGroups MUST fail with FailedPrecondition.
	_, err = adminServer.EditEvent(context.Background(), connect.NewRequest(&zenaov1.EditEventRequest{
		EventId:     paidEventID,
		Title:       "Paid Integrity Event",
		Description: "Testing community payment integrity.",
		ImageUri:    "ipfs://image",
		StartDate:   futureStart,
		EndDate:     futureEnd,
		Capacity:    20,
		CommunityId: commB.ID,
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
			},
		},
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	// Confirm event stayed in commA with acctA intact.
	curCmt, err := db.GetEventCommunity(paidEventID)
	require.NoError(t, err)
	require.Equal(t, commA.ID, curCmt.ID)
	groups, err := db.GetPriceGroupsByEvent(paidEventID)
	require.NoError(t, err)
	require.Equal(t, acctA.ID, groups[0].Prices[0].PaymentAccountID)

	// 2. RemoveEventFromCommunity:
	//    - non-admin co-organizer gets PermissionDenied on paid event.
	_, err = coOrgServer.RemoveEventFromCommunity(context.Background(), connect.NewRequest(&zenaov1.RemoveEventFromCommunityRequest{
		CommunityId: commA.ID,
		EventId:     paidEventID,
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	//    - community admin gets FailedPrecondition while active paid prices exist.
	_, err = adminServer.RemoveEventFromCommunity(context.Background(), connect.NewRequest(&zenaov1.RemoveEventFromCommunityRequest{
		CommunityId: commA.ID,
		EventId:     paidEventID,
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	//    - removing a free event still succeeds cleanly.
	_, err = adminServer.RemoveEventFromCommunity(context.Background(), connect.NewRequest(&zenaov1.RemoveEventFromCommunityRequest{
		CommunityId: commA.ID,
		EventId:     freeEventID,
	}))
	require.NoError(t, err)

	// 3. AddEventToCommunity:
	//    - attaching a paid event already in commA to commB MUST fail with FailedPrecondition.
	_, err = coOrgServer.AddEventToCommunity(context.Background(), connect.NewRequest(&zenaov1.AddEventToCommunityRequest{
		CommunityId: commB.ID,
		EventId:     paidEventID,
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	//    - even if detached at the DB layer, attaching a paid event whose PaymentAccount belongs to commA
	//      into commB MUST fail with FailedPrecondition.
	require.NoError(t, db.RemoveEventFromCommunity(paidEventID, commA.ID))
	_, err = adminServer.AddEventToCommunity(context.Background(), connect.NewRequest(&zenaov1.AddEventToCommunityRequest{
		CommunityId: commB.ID,
		EventId:     paidEventID,
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	// Re-attach to commA (its matching payment account) succeeds.
	_, err = adminServer.AddEventToCommunity(context.Background(), connect.NewRequest(&zenaov1.AddEventToCommunityRequest{
		CommunityId: commA.ID,
		EventId:     paidEventID,
	}))
	require.NoError(t, err)

	//    - attaching a free event to commB succeeds cleanly.
	_, err = adminServer.AddEventToCommunity(context.Background(), connect.NewRequest(&zenaov1.AddEventToCommunityRequest{
		CommunityId: commB.ID,
		EventId:     freeEventID,
	}))
	require.NoError(t, err)

	// 4. EditEvent WITH explicit PricesGroups rebinds prices to commB's verified Stripe account cleanly.
	_, err = adminServer.EditEvent(context.Background(), connect.NewRequest(&zenaov1.EditEventRequest{
		EventId:     paidEventID,
		Title:       "Paid Integrity Event",
		Description: "Testing community payment integrity.",
		ImageUri:    "ipfs://image",
		StartDate:   futureStart,
		EndDate:     futureEnd,
		Capacity:    20,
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
					{Id: groups[0].Prices[0].ID, AmountMinor: 2000, CurrencyCode: "EUR"},
				},
			},
		},
	}))
	require.NoError(t, err)
	reboundGroups, err := db.GetPriceGroupsByEvent(paidEventID)
	require.NoError(t, err)
	require.Equal(t, acctB.ID, reboundGroups[0].Prices[0].PaymentAccountID)
}

func TestListEventsByUserRolesPaginationFiltersGuardedInSQL(t *testing.T) {
	db, _ := ztesting.SetupTestDB(t)
	auth := &ticketPaymentStubAuth{}
	orgAuth := auth.ensureAuthUser("page-org@example.com")
	gkpAuth := auth.ensureAuthUser("page-gkp@example.com")
	outAuth := auth.ensureAuthUser("page-out@example.com")

	orgUser, err := db.CreateUser(orgAuth.ID)
	require.NoError(t, err)
	gkpUser, err := db.CreateUser(gkpAuth.ID)
	require.NoError(t, err)
	_, err = db.CreateUser(outAuth.ID)
	require.NoError(t, err)

	// Create 5 older public events, then 5 newer guarded events (so guarded events
	// sort FIRST in default end_date DESC order and would starve page 1 if filtered in Go).
	publicIDs := make([]string, 0, 5)
	for i := range 5 {
		evt, err := db.CreateEvent(orgUser.ID, []string{orgUser.ID}, nil, &zenaov1.CreateEventRequest{
			Title:        "Public Event",
			Description:  "Public event description.",
			ImageUri:     "ipfs://image",
			StartDate:    uint64(1_900_000_000 + i*1000),
			EndDate:      uint64(1_900_000_500 + i*1000),
			Capacity:     10,
			Discoverable: true,
			Location: &zenaov1.EventLocation{
				Address: &zenaov1.EventLocation_Virtual{
					Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
				},
			},
		})
		require.NoError(t, err)
		publicIDs = append(publicIDs, evt.ID)
	}

	var gkpGuardedID string
	for i := range 5 {
		var gkps []string
		if i == 2 {
			gkps = []string{gkpUser.ID}
		}
		evt, err := db.CreateEvent(orgUser.ID, []string{orgUser.ID}, gkps, &zenaov1.CreateEventRequest{
			Title:        "Guarded Event",
			Description:  "Secret guarded details",
			ImageUri:     "ipfs://image",
			StartDate:    uint64(1_910_000_000 + i*1000),
			EndDate:      uint64(1_910_000_500 + i*1000),
			Capacity:     10,
			Discoverable: true,
			Password:     "top-secret",
			Location: &zenaov1.EventLocation{
				Address: &zenaov1.EventLocation_Virtual{
					Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
				},
			},
		})
		require.NoError(t, err)
		if i == 2 {
			gkpGuardedID = evt.ID
		}
	}

	anonSrv := &ZenaoServer{Logger: zap.NewNop(), DB: db}
	outSrv := &ZenaoServer{Logger: zap.NewNop(), Auth: &ticketPaymentStubAuth{user: outAuth, knownAuth: auth.knownAuth}, DB: db}
	gkpSrv := &ZenaoServer{Logger: zap.NewNop(), Auth: &ticketPaymentStubAuth{user: gkpAuth, knownAuth: auth.knownAuth}, DB: db}
	selfSrv := &ZenaoServer{Logger: zap.NewNop(), Auth: &ticketPaymentStubAuth{user: orgAuth, knownAuth: auth.knownAuth}, DB: db}

	paginateAll := func(srv *ZenaoServer, pageSize uint32) []*zenaov1.EventUser {
		var collected []*zenaov1.EventUser
		for offset := uint32(0); ; offset += pageSize {
			resp, err := srv.ListEventsByUserRoles(context.Background(), connect.NewRequest(&zenaov1.ListEventsByUserRolesRequest{
				UserId:             orgUser.ID,
				Roles:              []string{zeni.RoleOrganizer},
				DiscoverableFilter: zenaov1.DiscoverableFilter_DISCOVERABLE_FILTER_DISCOVERABLE,
				Limit:              pageSize,
				Offset:             offset,
			}))
			require.NoError(t, err)
			collected = append(collected, resp.Msg.Events...)
			if uint32(len(resp.Msg.Events)) < pageSize {
				break
			}
		}
		return collected
	}

	// Anonymous & outsider: page size 2 must return all 5 public events (pages of 2, 2, 1) without early truncation!
	for _, srv := range []*ZenaoServer{anonSrv, outSrv} {
		got := paginateAll(srv, 2)
		require.Len(t, got, 5)
		gotIDs := make([]string, len(got))
		for i, eu := range got {
			gotIDs[i] = eu.Event.Id
		}
		require.ElementsMatch(t, publicIDs, gotIDs)
	}

	// Gatekeeper sees their 1 authorized guarded event (unlocked) + all 5 public events across full pages of 2.
	gkpGot := paginateAll(gkpSrv, 2)
	require.Len(t, gkpGot, 6)
	foundGkpGuarded := false
	for _, eu := range gkpGot {
		if eu.Event.Id == gkpGuardedID {
			foundGkpGuarded = true
			require.Equal(t, "Secret guarded details", eu.Event.Description)
		}
	}
	require.True(t, foundGkpGuarded)

	// Self sees all 10 events.
	selfGot := paginateAll(selfSrv, 3)
	require.Len(t, selfGot, 10)
}

func TestPaidButUnissuedOrderPreservesCapacityAfterHoldExpiry(t *testing.T) {
	db, sqlDB, orderID, sessionID, checkoutAuth := setupPaymentConfirmationFixture(t)
	eventID := fetchEventIDForOrder(t, sqlDB, orderID)

	futureStart := time.Now().Add(72 * time.Hour).UTC()
	_, err := sqlDB.Exec("UPDATE events SET capacity = 1, start_date = ?, end_date = ? WHERE id = ?", futureStart, futureStart.Add(time.Hour), eventID)
	require.NoError(t, err)

	groups, err := db.GetPriceGroupsByEvent(eventID)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	priceGroupID := groups[0].ID
	priceID := groups[0].Prices[0].ID
	require.NoError(t, db.UpdatePriceGroupCapacity(priceGroupID, 1))

	orgs, err := db.GetOrgUsersWithRoles(zeni.EntityTypeEvent, eventID, []string{zeni.RoleOrganizer})
	require.NoError(t, err)
	require.NotEmpty(t, orgs)
	orgAuth := &zeni.AuthUser{ID: orgs[0].AuthID, Email: "org@example.com"}

	cmt, err := db.GetEventCommunity(eventID)
	require.NoError(t, err)
	require.NotNil(t, cmt)

	originalStripeGet := zpstripe.CheckoutSessionGet
	zpstripe.CheckoutSessionGet = func(id string, _ *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
		return &stripe.CheckoutSession{
			ID:                id,
			Metadata:          map[string]string{"order_id": orderID},
			ClientReferenceID: orderID,
			AmountTotal:       2500,
			Currency:          stripe.CurrencyEUR,
			PaymentStatus:     stripe.CheckoutSessionPaymentStatusPaid,
			PaymentIntent:     &stripe.PaymentIntent{ID: "pi_cap_preserve_1"},
		}, nil
	}
	t.Cleanup(func() { zpstripe.CheckoutSessionGet = originalStripeGet })

	originalStripeNew := zpstripe.CheckoutSessionNew
	zpstripe.CheckoutSessionNew = func(_ *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
		return &stripe.CheckoutSession{ID: "cs_second_attempt", URL: "https://checkout.test/second"}, nil
	}
	t.Cleanup(func() { zpstripe.CheckoutSessionNew = originalStripeNew })

	// 1. Original buyer pays, but ticket issuance fails transiently -> status='success', ticket_issue_status='failed'.
	failingServer := &ZenaoServer{
		Logger:           zap.NewNop(),
		Auth:             checkoutAuth,
		DB:               &ticketIssueFailingDB{DB: db},
		StripeSecretKey:  "sk_test_123",
		PaymentProviders: map[string]payment.Payment{zeni.PaymentPlatformStripeConnect: zpstripe.NewStripe("sk_test_123")},
	}
	_, err = failingServer.ConfirmTicketPayment(context.Background(), connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
		OrderId:           orderID,
		CheckoutSessionId: sessionID,
	}))
	require.ErrorIs(t, err, errTestTicketIssueFailure)

	// While the original hold is still unexpired, reserved count MUST be 1 (never double-counted as 2).
	reservedBeforeExpiry, err := db.CountReservedTickets(eventID, "", time.Now().Unix(), "")
	require.NoError(t, err)
	require.Equal(t, uint32(1), reservedBeforeExpiry)
	require.NoError(t, db.UpdatePriceGroupCapacity(priceGroupID, 1))

	// 2. Expire the local checkout hold while the paid order remains unissued.
	_, err = sqlDB.Exec("UPDATE ticket_holds SET expires_at = ? WHERE order_id = ?", time.Now().Add(-time.Hour).Unix(), orderID)
	require.NoError(t, err)

	reservedAfterExpiry, err := db.CountReservedTickets(eventID, "", time.Now().Unix(), "")
	require.NoError(t, err)
	require.Equal(t, uint32(1), reservedAfterExpiry)

	checkoutServer := &ZenaoServer{
		PaidEventsEnabled: true,
		Logger:            zap.NewNop(),
		Auth:              checkoutAuth,
		DB:                db,
		AppBaseURL:        "https://zenao.test",
		StripeSecretKey:   "sk_test_123",
		PaymentProviders:  testPaymentProviders("sk_test_123"),
	}

	// 3. Second paid checkout for another attendee MUST be rejected as sold out.
	_, err = checkoutServer.StartTicketPayment(context.Background(), connect.NewRequest(&zenaov1.StartTicketPaymentRequest{
		EventId: eventID,
		LineItems: []*zenaov1.StartTicketPaymentLineItem{
			{PriceId: priceID, AttendeeEmail: "second-buyer@example.com"},
		},
		SuccessPath: "/ok",
		CancelPath:  "/cancel",
	}))
	require.ErrorContains(t, err, "sold out")

	// 4. Direct free registration MUST be rejected as sold out.
	freeUser, err := db.CreateGuestUser("free-stealer-unissued@example.com")
	require.NoError(t, err)
	freeTicket, err := zeni.NewTicket()
	require.NoError(t, err)
	err = db.Participate(eventID, freeUser.ID, freeUser.ID, freeTicket.Secret(), "", false)
	require.ErrorContains(t, err, "sold out")

	// 5. Capacity reduction to 0 AND paid->free conversion via EditEvent MUST be rejected.
	orgServer := &ZenaoServer{
		PaidEventsEnabled: true,
		Logger:            zap.NewNop(),
		Auth:              &ticketPaymentStubAuth{user: orgAuth, knownAuth: checkoutAuth.knownAuth},
		DB:                db,
	}
	startUnix := uint64(futureStart.Unix())
	endUnix := uint64(futureStart.Add(time.Hour).Unix())

	_, err = orgServer.EditEvent(context.Background(), connect.NewRequest(&zenaov1.EditEventRequest{
		EventId:     eventID,
		Title:       "Paid event",
		Description: "test description",
		ImageUri:    "ipfs://image",
		StartDate:   startUnix,
		EndDate:     endUnix,
		Capacity:    0,
		CommunityId: cmt.ID,
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://example.com"},
			},
		},
	}))
	require.Error(t, err)

	err = db.UpdatePriceGroupCapacity(priceGroupID, 0)
	require.ErrorContains(t, err, "cannot be less than sold tickets plus active holds or unissued paid orders")

	_, err = orgServer.EditEvent(context.Background(), connect.NewRequest(&zenaov1.EditEventRequest{
		EventId:     eventID,
		Title:       "Paid event",
		Description: "test description",
		ImageUri:    "ipfs://image",
		StartDate:   startUnix,
		EndDate:     endUnix,
		Capacity:    1,
		CommunityId: cmt.ID,
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://example.com"},
			},
		},
		PricesGroups: []*zenaov1.EventPriceGroup{
			{
				Id:     priceGroupID,
				Prices: []*zenaov1.EventPrice{{Id: priceID, AmountMinor: 0, CurrencyCode: ""}},
			},
		},
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	// 6. Duplicate-attendee check and EditEvent capacity floor with expired-hold unissued paid order:
	//    bump capacity to 2, verify duplicate attendee is blocked, add a second buyer's active hold
	//    (total reserved = 1 expired-hold unissued paid + 1 active hold = 2), and verify EditEvent
	//    refuses shrinking capacity to 1 with CodeFailedPrecondition.
	_, err = sqlDB.Exec("UPDATE events SET capacity = 2 WHERE id = ?", eventID)
	require.NoError(t, err)
	require.NoError(t, db.UpdatePriceGroupCapacity(priceGroupID, 2))

	_, err = checkoutServer.StartTicketPayment(context.Background(), connect.NewRequest(&zenaov1.StartTicketPaymentRequest{
		EventId: eventID,
		LineItems: []*zenaov1.StartTicketPaymentLineItem{
			{PriceId: priceID, AttendeeEmail: "buyer@example.com"},
		},
		SuccessPath: "/ok",
		CancelPath:  "/cancel",
	}))
	require.ErrorContains(t, err, "active checkout reservation")

	paidAttendee, err := db.GetUserByEmail("buyer@example.com")
	require.NoError(t, err)
	require.NotNil(t, paidAttendee)
	dupTicket, err := zeni.NewTicket()
	require.NoError(t, err)
	err = db.Participate(eventID, paidAttendee.ID, paidAttendee.ID, dupTicket.Secret(), "", false)
	require.ErrorContains(t, err, "active checkout reservation")

	secondOrderResp, err := checkoutServer.StartTicketPayment(context.Background(), connect.NewRequest(&zenaov1.StartTicketPaymentRequest{
		EventId: eventID,
		LineItems: []*zenaov1.StartTicketPaymentLineItem{
			{PriceId: priceID, AttendeeEmail: "second-seat@example.com"},
		},
		SuccessPath: "/ok",
		CancelPath:  "/cancel",
	}))
	require.NoError(t, err)
	_, err = orgServer.EditEvent(context.Background(), connect.NewRequest(&zenaov1.EditEventRequest{
		EventId:     eventID,
		Title:       "Paid event",
		Description: "test description",
		ImageUri:    "ipfs://image",
		StartDate:   startUnix,
		EndDate:     endUnix,
		Capacity:    1,
		CommunityId: cmt.ID,
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://example.com"},
			},
		},
	}))
	require.Error(t, err)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	// Release the second checkout hold and restore capacity=1 before recovering the original order.
	require.NoError(t, db.UpdateOrderSetStatus(secondOrderResp.Msg.OrderId, zeni.OrderStatusFailed))
	require.NoError(t, db.DeleteTicketHoldsByOrderID(secondOrderResp.Msg.OrderId))
	_, err = sqlDB.Exec("UPDATE events SET capacity = 1 WHERE id = ?", eventID)
	require.NoError(t, err)
	require.NoError(t, db.UpdatePriceGroupCapacity(priceGroupID, 1))

	// 7. Original paid order recovery succeeds cleanly and issues the sole ticket.
	healthyServer := &ZenaoServer{
		Logger:           zap.NewNop(),
		Auth:             checkoutAuth,
		DB:               db,
		StripeSecretKey:  "sk_test_123",
		PaymentProviders: map[string]payment.Payment{zeni.PaymentPlatformStripeConnect: zpstripe.NewStripe("sk_test_123")},
	}
	resp, err := healthyServer.ConfirmTicketPayment(context.Background(), connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
		OrderId:           orderID,
		CheckoutSessionId: sessionID,
	}))
	require.NoError(t, err)
	require.Equal(t, string(zeni.OrderStatusSuccess), resp.Msg.Status)

	tickets, err := db.GetOrderTickets(orderID)
	require.NoError(t, err)
	require.Len(t, tickets, 1)

	reservedAfterIssue, err := db.CountReservedTickets(eventID, "", time.Now().Unix(), "")
	require.NoError(t, err)
	require.Zero(t, reservedAfterIssue)
}

func TestCancelEventBlocksUnresolvedPendingOrdersAndAllowsTerminal(t *testing.T) {
	futureStart := time.Now().Add(72 * time.Hour).UTC()

	// 1. Unresolved pending order MUST stay fail-closed and block CancelEvent
	//    both while its hold is active AND after its local hold has expired.
	db, sqlDB, orderID, _, auth := setupPaymentConfirmationFixture(t)
	eventID := fetchEventIDForOrder(t, sqlDB, orderID)
	_, err := sqlDB.Exec("UPDATE events SET start_date = ?, end_date = ? WHERE id = ?", futureStart, futureStart.Add(time.Hour), eventID)
	require.NoError(t, err)

	orgs, err := db.GetOrgUsersWithRoles(zeni.EntityTypeEvent, eventID, []string{zeni.RoleOrganizer})
	require.NoError(t, err)
	require.NotEmpty(t, orgs)
	orgServer := &ZenaoServer{
		Logger: zap.NewNop(),
		Auth:   &ticketPaymentStubAuth{user: &zeni.AuthUser{ID: orgs[0].AuthID, Email: "org@example.com"}, knownAuth: auth.knownAuth},
		DB:     db,
	}

	_, err = orgServer.CancelEvent(context.Background(), connect.NewRequest(&zenaov1.CancelEventRequest{EventId: eventID}))
	require.Error(t, err)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	// Expire local hold while order remains status='pending' -> STILL blocked (fail-closed).
	_, err = sqlDB.Exec("UPDATE ticket_holds SET expires_at = ? WHERE order_id = ?", time.Now().Add(-time.Hour).Unix(), orderID)
	require.NoError(t, err)
	_, err = orgServer.CancelEvent(context.Background(), connect.NewRequest(&zenaov1.CancelEventRequest{EventId: eventID}))
	require.Error(t, err)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	// Once resolved to terminal status='expired', CancelEvent MUST succeed.
	_, err = sqlDB.Exec("UPDATE orders SET status = 'expired' WHERE id = ?", orderID)
	require.NoError(t, err)
	_, err = orgServer.CancelEvent(context.Background(), connect.NewRequest(&zenaov1.CancelEventRequest{EventId: eventID}))
	require.NoError(t, err)

	// 2. Terminal status='failed' order ALSO allows CancelEvent.
	dbFailed, sqlDBFailed, orderIDFailed, _, authFailed := setupPaymentConfirmationFixture(t)
	eventIDFailed := fetchEventIDForOrder(t, sqlDBFailed, orderIDFailed)
	_, err = sqlDBFailed.Exec("UPDATE events SET start_date = ?, end_date = ? WHERE id = ?", futureStart, futureStart.Add(time.Hour), eventIDFailed)
	require.NoError(t, err)
	require.NoError(t, dbFailed.UpdateOrderSetStatus(orderIDFailed, zeni.OrderStatusFailed))

	orgsFailed, err := dbFailed.GetOrgUsersWithRoles(zeni.EntityTypeEvent, eventIDFailed, []string{zeni.RoleOrganizer})
	require.NoError(t, err)
	orgServerFailed := &ZenaoServer{
		Logger: zap.NewNop(),
		Auth:   &ticketPaymentStubAuth{user: &zeni.AuthUser{ID: orgsFailed[0].AuthID, Email: "org@example.com"}, knownAuth: authFailed.knownAuth},
		DB:     dbFailed,
	}
	_, err = orgServerFailed.CancelEvent(context.Background(), connect.NewRequest(&zenaov1.CancelEventRequest{EventId: eventIDFailed}))
	require.NoError(t, err)

	// 3. Confirmed paid order (status='success') with NO holds STILL blocks CancelEvent.
	db2, sqlDB2, orderID2, _, auth2 := setupPaymentConfirmationFixture(t)
	eventID2 := fetchEventIDForOrder(t, sqlDB2, orderID2)
	_, err = sqlDB2.Exec("UPDATE events SET start_date = ?, end_date = ? WHERE id = ?", futureStart, futureStart.Add(time.Hour), eventID2)
	require.NoError(t, err)
	require.NoError(t, db2.DeleteTicketHoldsByOrderID(orderID2))
	require.NoError(t, db2.UpdateOrderConfirmation(orderID2, zeni.OrderStatusSuccess, "pi_confirmed_1", time.Now().Unix()))

	orgs2, err := db2.GetOrgUsersWithRoles(zeni.EntityTypeEvent, eventID2, []string{zeni.RoleOrganizer})
	require.NoError(t, err)
	orgServer2 := &ZenaoServer{
		Logger: zap.NewNop(),
		Auth:   &ticketPaymentStubAuth{user: &zeni.AuthUser{ID: orgs2[0].AuthID, Email: "org@example.com"}, knownAuth: auth2.knownAuth},
		DB:     db2,
	}
	_, err = orgServer2.CancelEvent(context.Background(), connect.NewRequest(&zenaov1.CancelEventRequest{EventId: eventID2}))
	require.Error(t, err)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
}

type prehashSpyDB struct {
	zeni.DB
	createHashCalled bool
	createHashValue  string
	editHashCalled   bool
	editHashValue    string
	directCreate     bool
	directEdit       bool
}

func (s *prehashSpyDB) WithContext(ctx context.Context) zeni.DB {
	return &prehashSpyDB{
		DB:               s.DB.WithContext(ctx),
		createHashCalled: s.createHashCalled,
		createHashValue:  s.createHashValue,
		editHashCalled:   s.editHashCalled,
		editHashValue:    s.editHashValue,
	}
}

func (s *prehashSpyDB) TxWithSpan(ctx context.Context, label string, cb func(db zeni.DB) error) error {
	return s.DB.TxWithSpan(ctx, label, func(tx zeni.DB) error {
		child := &prehashSpyDB{DB: tx}
		err := cb(child)
		if child.createHashCalled {
			s.createHashCalled = true
			s.createHashValue = child.createHashValue
		}
		if child.editHashCalled {
			s.editHashCalled = true
			s.editHashValue = child.editHashValue
		}
		if child.directCreate {
			s.directCreate = true
		}
		if child.directEdit {
			s.directEdit = true
		}
		return err
	})
}

func (s *prehashSpyDB) CreateEvent(creatorID string, organizersIDs []string, gatekeepersIDs []string, req *zenaov1.CreateEventRequest) (*zeni.Event, error) {
	s.directCreate = true
	return s.DB.CreateEvent(creatorID, organizersIDs, gatekeepersIDs, req)
}

func (s *prehashSpyDB) CreateEventWithPasswordHash(creatorID string, organizersIDs []string, gatekeepersIDs []string, req *zenaov1.CreateEventRequest, passwordHash string) (*zeni.Event, error) {
	s.createHashCalled = true
	s.createHashValue = passwordHash
	return s.DB.CreateEventWithPasswordHash(creatorID, organizersIDs, gatekeepersIDs, req, passwordHash)
}

func (s *prehashSpyDB) EditEvent(eventID string, organizersIDs []string, gatekeepersIDs []string, req *zenaov1.EditEventRequest) (*zeni.Event, error) {
	s.directEdit = true
	return s.DB.EditEvent(eventID, organizersIDs, gatekeepersIDs, req)
}

func (s *prehashSpyDB) EditEventWithPasswordHash(eventID string, organizersIDs []string, gatekeepersIDs []string, req *zenaov1.EditEventRequest, passwordHash string) (*zeni.Event, error) {
	s.editHashCalled = true
	s.editHashValue = passwordHash
	return s.DB.EditEventWithPasswordHash(eventID, organizersIDs, gatekeepersIDs, req, passwordHash)
}

func TestCreateAndEditEventPrecomputeArgon2OutsideWriteTx(t *testing.T) {
	db, _ := ztesting.SetupTestDB(t)
	auth := &ticketPaymentStubAuth{}
	orgAuth := auth.ensureAuthUser("prehash-org@example.com")
	auth.user = orgAuth
	_, err := db.CreateUser(orgAuth.ID)
	require.NoError(t, err)

	spy := &prehashSpyDB{DB: db}
	srv := &ZenaoServer{
		Logger: zap.NewNop(),
		Auth:   auth,
		DB:     spy,
	}

	futureStart := uint64(time.Now().Add(48 * time.Hour).Unix())
	futureEnd := futureStart + 3600
	createResp, err := srv.CreateEvent(context.Background(), connect.NewRequest(&zenaov1.CreateEventRequest{
		Title:       "Prehashed Event",
		Description: "Argon2id runs before DB write tx.",
		ImageUri:    "ipfs://image",
		StartDate:   futureStart,
		EndDate:     futureEnd,
		Capacity:    10,
		Password:    "initial-secret",
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
			},
		},
	}))
	require.NoError(t, err)
	require.True(t, spy.createHashCalled)
	require.False(t, spy.directCreate)
	require.True(t, strings.HasPrefix(spy.createHashValue, "$argon2id$"))

	valResp, err := srv.ValidatePassword(context.Background(), connect.NewRequest(&zenaov1.ValidatePasswordRequest{
		EventId:  createResp.Msg.Id,
		Password: "initial-secret",
	}))
	require.NoError(t, err)
	require.True(t, valResp.Msg.Valid)

	_, err = srv.EditEvent(context.Background(), connect.NewRequest(&zenaov1.EditEventRequest{
		EventId:        createResp.Msg.Id,
		Title:          "Prehashed Event Updated",
		Description:    "Argon2id runs before DB write tx.",
		ImageUri:       "ipfs://image",
		StartDate:      futureStart,
		EndDate:        futureEnd,
		Capacity:       10,
		UpdatePassword: true,
		Password:       "rotated-secret",
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
			},
		},
	}))
	require.NoError(t, err)
	require.True(t, spy.editHashCalled)
	require.False(t, spy.directEdit)
	require.True(t, strings.HasPrefix(spy.editHashValue, "$argon2id$"))

	valResp, err = srv.ValidatePassword(context.Background(), connect.NewRequest(&zenaov1.ValidatePasswordRequest{
		EventId:  createResp.Msg.Id,
		Password: "rotated-secret",
	}))
	require.NoError(t, err)
	require.True(t, valResp.Msg.Valid)
}

func TestValidateProfileDetailsCountsBioRunesNotBytes(t *testing.T) {
	// 50,000 two-byte UTF-8 runes = 100,000 bytes, still within 50,000 characters.
	require.NoError(t, validateProfileDetails("Alice", strings.Repeat("é", maxProfileBioLen), ""))
	// 50,001 runes exceeds the character limit.
	require.ErrorContains(t, validateProfileDetails("Alice", strings.Repeat("é", maxProfileBioLen+1), ""), "at most 50000 characters")
}

func TestCompetingPaidUnissuedOrdersResolveDeterministically(t *testing.T) {
	t.Run("capacity_one_competing_orders_before_and_after_replacement_hold_expiry", func(t *testing.T) {
		db, sqlDB, orderA, sessionA, auth := setupPaymentConfirmationFixture(t)
		eventID := fetchEventIDForOrder(t, sqlDB, orderA)

		// Constrain capacity to 1 seat on both event and price group.
		_, err := sqlDB.Exec("UPDATE events SET capacity = 1 WHERE id = ?", eventID)
		require.NoError(t, err)
		_, err = sqlDB.Exec("UPDATE price_groups SET capacity = 1 WHERE event_id = ?", eventID)
		require.NoError(t, err)

		// Step 1: Order A's hold expires on the 1-seat event.
		_, err = sqlDB.Exec("UPDATE ticket_holds SET expires_at = ? WHERE order_id = ?", time.Now().Add(-time.Hour).Unix(), orderA)
		require.NoError(t, err)

		// Step 2: Replacement Order B reserves that seat with a live hold.
		groups, err := db.GetPriceGroupsByEvent(eventID)
		require.NoError(t, err)
		require.NotEmpty(t, groups)
		require.NotEmpty(t, groups[0].Prices)
		priceID := groups[0].Prices[0].ID

		buyerB := auth.ensureAuthUser("buyer-b@example.com")
		_, err = db.CreateUser(buyerB.ID)
		require.NoError(t, err)

		const sessionB = "cs_test_competing_b"
		originalStripeNew := zpstripe.CheckoutSessionNew
		zpstripe.CheckoutSessionNew = func(_ *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
			return &stripe.CheckoutSession{ID: sessionB, URL: "https://checkout.stripe.com/c/pay/" + sessionB}, nil
		}
		t.Cleanup(func() { zpstripe.CheckoutSessionNew = originalStripeNew })

		startSrvB := &ZenaoServer{
			Logger:            zap.NewNop(),
			Auth:              &ticketPaymentStubAuth{user: buyerB, knownAuth: auth.knownAuth},
			DB:                db,
			PaidEventsEnabled: true,
			AppBaseURL:        "https://zenao.io/",
			StripeSecretKey:   "sk_test_123",
			PaymentProviders:  testPaymentProviders("sk_test_123"),
		}
		startRespB, err := startSrvB.StartTicketPayment(context.Background(), connect.NewRequest(&zenaov1.StartTicketPaymentRequest{
			EventId: eventID,
			LineItems: []*zenaov1.StartTicketPaymentLineItem{
				{PriceId: priceID, AttendeeEmail: "buyer-b@example.com"},
			},
			SuccessPath: "/ok",
			CancelPath:  "/cancel",
		}))
		require.NoError(t, err)
		orderB := startRespB.Msg.OrderId

		// Ensure deterministic timestamps: Order A created strictly before Order B.
		_, err = sqlDB.Exec("UPDATE orders SET created_at = 1000 WHERE id = ?", orderA)
		require.NoError(t, err)
		_, err = sqlDB.Exec("UPDATE orders SET created_at = 2000 WHERE id = ?", orderB)
		require.NoError(t, err)

		originalStripeGet := zpstripe.CheckoutSessionGet
		zpstripe.CheckoutSessionGet = func(id string, _ *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
			targetOrder := orderA
			intentID := "pi_competing_a"
			if id == sessionB {
				targetOrder = orderB
				intentID = "pi_competing_b"
			}
			return &stripe.CheckoutSession{
				ID:                id,
				Metadata:          map[string]string{"order_id": targetOrder},
				ClientReferenceID: targetOrder,
				AmountTotal:       2500,
				Currency:          stripe.CurrencyEUR,
				PaymentStatus:     stripe.CheckoutSessionPaymentStatusPaid,
				PaymentIntent:     &stripe.PaymentIntent{ID: intentID},
			}, nil
		}
		t.Cleanup(func() { zpstripe.CheckoutSessionGet = originalStripeGet })

		// Step 3: Order A confirms late while Order B still holds an active hold ->
		// Order A MUST NOT steal Order B's live hold; A records status=success, issue=failed.
		confirmSrv := &ZenaoServer{
			Logger:           zap.NewNop(),
			Auth:             auth,
			DB:               db,
			StripeSecretKey:  "sk_test_123",
			PaymentProviders: testPaymentProviders("sk_test_123"),
		}
		_, err = confirmSrv.ConfirmTicketPayment(context.Background(), connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
			OrderId:           orderA,
			CheckoutSessionId: sessionA,
		}))
		require.ErrorContains(t, err, "sold out")
		savedA, err := db.GetOrder(orderA)
		require.NoError(t, err)
		require.Equal(t, zeni.OrderStatusSuccess, savedA.Status)
		require.Equal(t, zeni.TicketIssueStatusFailed, savedA.TicketIssueStatus)

		// Step 4: Order B also pays, but issuance fails and B's hold later expires too.
		_, err = sqlDB.Exec("UPDATE orders SET status = 'success', ticket_issue_status = 'failed', payment_intent_id = 'pi_competing_b' WHERE id = ?", orderB)
		require.NoError(t, err)
		_, err = sqlDB.Exec("UPDATE ticket_holds SET expires_at = ? WHERE order_id = ?", time.Now().Add(-30*time.Minute).Unix(), orderB)
		require.NoError(t, err)

		// Step 5: Both holds expired. Deterministic (created_at ASC, id ASC) order ensures
		// B cannot steal A's priority, while A recovers cleanly without deadlock!
		_, err = confirmSrv.ConfirmTicketPayment(context.Background(), connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
			OrderId:           orderB,
			CheckoutSessionId: sessionB,
		}))
		require.ErrorContains(t, err, "sold out")

		respA, err := confirmSrv.ConfirmTicketPayment(context.Background(), connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
			OrderId:           orderA,
			CheckoutSessionId: sessionA,
		}))
		require.NoError(t, err)
		require.Equal(t, string(zeni.OrderStatusSuccess), respA.Msg.Status)

		ticketsA, err := db.GetOrderTickets(orderA)
		require.NoError(t, err)
		require.Len(t, ticketsA, 1)
		ticketsB, err := db.GetOrderTickets(orderB)
		require.NoError(t, err)
		require.Empty(t, ticketsB)
	})

	t.Run("overlapping_attendee_competing_orders_resolve_deterministically", func(t *testing.T) {
		db, sqlDB, orderA, sessionA, auth := setupPaymentConfirmationFixture(t)
		eventID := fetchEventIDForOrder(t, sqlDB, orderA)

		// Abundant capacity (10), but same attendee across two late-paid orders.
		_, err := sqlDB.Exec("UPDATE events SET capacity = 10 WHERE id = ?", eventID)
		require.NoError(t, err)
		_, err = sqlDB.Exec("UPDATE price_groups SET capacity = 10 WHERE event_id = ?", eventID)
		require.NoError(t, err)

		// Expire A's hold so replacement Order B can reserve for the same attendee.
		_, err = sqlDB.Exec("UPDATE ticket_holds SET expires_at = ? WHERE order_id = ?", time.Now().Add(-time.Hour).Unix(), orderA)
		require.NoError(t, err)

		groups, err := db.GetPriceGroupsByEvent(eventID)
		require.NoError(t, err)
		priceID := groups[0].Prices[0].ID

		const sessionB = "cs_test_overlap_b"
		originalStripeNew := zpstripe.CheckoutSessionNew
		zpstripe.CheckoutSessionNew = func(_ *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
			return &stripe.CheckoutSession{ID: sessionB, URL: "https://checkout.stripe.com/c/pay/" + sessionB}, nil
		}
		t.Cleanup(func() { zpstripe.CheckoutSessionNew = originalStripeNew })

		startSrv := &ZenaoServer{
			Logger:            zap.NewNop(),
			Auth:              auth,
			DB:                db,
			PaidEventsEnabled: true,
			AppBaseURL:        "https://zenao.io/",
			StripeSecretKey:   "sk_test_123",
			PaymentProviders:  testPaymentProviders("sk_test_123"),
		}
		startRespB, err := startSrv.StartTicketPayment(context.Background(), connect.NewRequest(&zenaov1.StartTicketPaymentRequest{
			EventId: eventID,
			LineItems: []*zenaov1.StartTicketPaymentLineItem{
				{PriceId: priceID, AttendeeEmail: "buyer@example.com"},
			},
			SuccessPath: "/ok",
			CancelPath:  "/cancel",
		}))
		require.NoError(t, err)
		orderB := startRespB.Msg.OrderId

		// Mark both orders paid-unissued with expired holds; A strictly older than B.
		_, err = sqlDB.Exec("UPDATE orders SET created_at = 1000, status = 'success', ticket_issue_status = 'failed', payment_intent_id = 'pi_ov_a' WHERE id = ?", orderA)
		require.NoError(t, err)
		_, err = sqlDB.Exec("UPDATE orders SET created_at = 2000, status = 'success', ticket_issue_status = 'failed', payment_intent_id = 'pi_ov_b' WHERE id = ?", orderB)
		require.NoError(t, err)
		_, err = sqlDB.Exec("UPDATE ticket_holds SET expires_at = ? WHERE order_id = ?", time.Now().Add(-30*time.Minute).Unix(), orderB)
		require.NoError(t, err)

		originalStripeGet := zpstripe.CheckoutSessionGet
		zpstripe.CheckoutSessionGet = func(id string, _ *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
			targetOrder := orderA
			intentID := "pi_ov_a"
			if id == sessionB {
				targetOrder = orderB
				intentID = "pi_ov_b"
			}
			return &stripe.CheckoutSession{
				ID:                id,
				Metadata:          map[string]string{"order_id": targetOrder},
				ClientReferenceID: targetOrder,
				AmountTotal:       2500,
				Currency:          stripe.CurrencyEUR,
				PaymentStatus:     stripe.CheckoutSessionPaymentStatusPaid,
				PaymentIntent:     &stripe.PaymentIntent{ID: intentID},
			}, nil
		}
		t.Cleanup(func() { zpstripe.CheckoutSessionGet = originalStripeGet })

		confirmSrv := &ZenaoServer{
			Logger:           zap.NewNop(),
			Auth:             auth,
			DB:               db,
			StripeSecretKey:  "sk_test_123",
			PaymentProviders: testPaymentProviders("sk_test_123"),
		}

		// Later order B sees earlier order A's reservation.
		_, err = confirmSrv.ConfirmTicketPayment(context.Background(), connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
			OrderId:           orderB,
			CheckoutSessionId: sessionB,
		}))
		require.ErrorContains(t, err, "active checkout reservation")

		// Earlier order A recovers cleanly and issues the ticket without deadlock.
		respA, err := confirmSrv.ConfirmTicketPayment(context.Background(), connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
			OrderId:           orderA,
			CheckoutSessionId: sessionA,
		}))
		require.NoError(t, err)
		require.Equal(t, string(zeni.OrderStatusSuccess), respA.Msg.Status)

		ticketsA, err := db.GetOrderTickets(orderA)
		require.NoError(t, err)
		require.Len(t, ticketsA, 1)
	})
}

func TestConfirmOrderPreservesPaidStateOnOutboxFailure(t *testing.T) {
	db, sqlDB, orderID, sessionID, auth := setupPaymentConfirmationFixture(t)

	// Force EnqueueOrderEmail to fail AFTER issueOrderTickets succeeds inside the tx.
	_, err := sqlDB.Exec(`
		CREATE TRIGGER fail_outbox_insert
		BEFORE INSERT ON order_email_outbox
		BEGIN
			SELECT RAISE(ABORT, 'simulated outbox failure');
		END;
	`)
	require.NoError(t, err)

	originalStripeGet := zpstripe.CheckoutSessionGet
	zpstripe.CheckoutSessionGet = func(id string, _ *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
		return &stripe.CheckoutSession{
			ID:                id,
			Metadata:          map[string]string{"order_id": orderID},
			ClientReferenceID: orderID,
			AmountTotal:       2500,
			Currency:          stripe.CurrencyEUR,
			PaymentStatus:     stripe.CheckoutSessionPaymentStatusPaid,
			PaymentIntent:     &stripe.PaymentIntent{ID: "pi_outbox_fail"},
		}, nil
	}
	t.Cleanup(func() { zpstripe.CheckoutSessionGet = originalStripeGet })

	srv := &ZenaoServer{
		Logger:           zap.NewNop(),
		Auth:             auth,
		DB:               db,
		StripeSecretKey:  "sk_test_123",
		PaymentProviders: testPaymentProviders("sk_test_123"),
	}

	_, err = srv.ConfirmTicketPayment(context.Background(), connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
		OrderId:           orderID,
		CheckoutSessionId: sessionID,
	}))
	require.ErrorContains(t, err, "simulated outbox failure")

	// Even though the main tx rolled back after issueOrderTickets succeeded,
	// the verified paid state MUST be durably recorded as status=success, issue=failed
	// (never reverted to pending!).
	saved, err := db.GetOrder(orderID)
	require.NoError(t, err)
	require.Equal(t, zeni.OrderStatusSuccess, saved.Status)
	require.Equal(t, zeni.TicketIssueStatusFailed, saved.TicketIssueStatus)
	require.Contains(t, saved.TicketIssueError, "simulated outbox failure")

	// Drop the fault trigger and retry -> recovery succeeds and enqueues both emails.
	_, err = sqlDB.Exec("DROP TRIGGER fail_outbox_insert")
	require.NoError(t, err)

	resp, err := srv.ConfirmTicketPayment(context.Background(), connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
		OrderId:           orderID,
		CheckoutSessionId: sessionID,
	}))
	require.NoError(t, err)
	require.Equal(t, string(zeni.OrderStatusSuccess), resp.Msg.Status)

	tickets, err := db.GetOrderTickets(orderID)
	require.NoError(t, err)
	require.Len(t, tickets, 1)

	var outboxCount int
	err = sqlDB.QueryRow("SELECT COUNT(*) FROM order_email_outbox WHERE order_id = ?", orderID).Scan(&outboxCount)
	require.NoError(t, err)
	require.Equal(t, 2, outboxCount)
}

type cancelOnEnqueueDB struct {
	zeni.DB
	cancel context.CancelFunc
}

func (c *cancelOnEnqueueDB) WithContext(ctx context.Context) zeni.DB {
	return &cancelOnEnqueueDB{DB: c.DB.WithContext(ctx), cancel: c.cancel}
}

func (c *cancelOnEnqueueDB) TxWithSpan(ctx context.Context, label string, cb func(db zeni.DB) error) error {
	return c.DB.TxWithSpan(ctx, label, func(tx zeni.DB) error {
		return cb(&cancelOnEnqueueDB{DB: tx, cancel: c.cancel})
	})
}

func (c *cancelOnEnqueueDB) EnqueueOrderEmail(orderID string, kind zeni.OrderEmailKind, nowUnix int64) error {
	if c.cancel != nil {
		c.cancel()
	}
	return context.Canceled
}

func TestConfirmOrderPreservesPaidStateOnRequestCancel(t *testing.T) {
	db, sqlDB, orderID, sessionID, auth := setupPaymentConfirmationFixture(t)

	originalStripeGet := zpstripe.CheckoutSessionGet
	zpstripe.CheckoutSessionGet = func(id string, _ *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
		return &stripe.CheckoutSession{
			ID:                id,
			Metadata:          map[string]string{"order_id": orderID},
			ClientReferenceID: orderID,
			AmountTotal:       2500,
			Currency:          stripe.CurrencyEUR,
			PaymentStatus:     stripe.CheckoutSessionPaymentStatusPaid,
			PaymentIntent:     &stripe.PaymentIntent{ID: "pi_cancel_after_verify"},
		}, nil
	}
	t.Cleanup(func() { zpstripe.CheckoutSessionGet = originalStripeGet })

	reqCtx, cancelReq := context.WithCancel(context.Background())
	defer cancelReq()

	cancellingSrv := &ZenaoServer{
		Logger:           zap.NewNop(),
		Auth:             auth,
		DB:               &cancelOnEnqueueDB{DB: db, cancel: cancelReq},
		StripeSecretKey:  "sk_test_123",
		PaymentProviders: testPaymentProviders("sk_test_123"),
	}

	_, err := cancellingSrv.ConfirmTicketPayment(reqCtx, connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
		OrderId:           orderID,
		CheckoutSessionId: sessionID,
	}))
	require.ErrorIs(t, err, context.Canceled)

	// Despite reqCtx being cancelled mid-confirmation, the cancellation-independent
	// fallback transaction MUST have durably persisted status='success' and issue='failed'.
	saved, err := db.GetOrder(orderID)
	require.NoError(t, err)
	require.Equal(t, zeni.OrderStatusSuccess, saved.Status)
	require.Equal(t, zeni.TicketIssueStatusFailed, saved.TicketIssueStatus)

	// Subsequent idempotent retry with a healthy DB completes ticket issuance and emails.
	healthySrv := &ZenaoServer{
		Logger:           zap.NewNop(),
		Auth:             auth,
		DB:               db,
		StripeSecretKey:  "sk_test_123",
		PaymentProviders: testPaymentProviders("sk_test_123"),
	}
	resp, err := healthySrv.ConfirmTicketPayment(context.Background(), connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
		OrderId:           orderID,
		CheckoutSessionId: sessionID,
	}))
	require.NoError(t, err)
	require.Equal(t, string(zeni.OrderStatusSuccess), resp.Msg.Status)

	tickets, err := db.GetOrderTickets(orderID)
	require.NoError(t, err)
	require.Len(t, tickets, 1)

	var outboxCount int
	err = sqlDB.QueryRow("SELECT COUNT(*) FROM order_email_outbox WHERE order_id = ?", orderID).Scan(&outboxCount)
	require.NoError(t, err)
	require.Equal(t, 2, outboxCount)
}

func TestEditEventReconcilesMixedExplicitAndNewPricesOneToOne(t *testing.T) {
	db, sqlDB, orderID, _, checkoutAuth := setupPaymentConfirmationFixture(t)
	eventID := fetchEventIDForOrder(t, sqlDB, orderID)

	// Clean out the fixture's pending hold/order so we can freely edit prices.
	require.NoError(t, db.DeleteTicketHoldsByOrderID(orderID))
	require.NoError(t, db.UpdateOrderSetStatus(orderID, zeni.OrderStatusFailed))

	groups, err := db.GetPriceGroupsByEvent(eventID)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	groupID := groups[0].ID
	require.Len(t, groups[0].Prices, 1)
	p1 := groups[0].Prices[0]

	cmt, err := db.GetEventCommunity(eventID)
	require.NoError(t, err)
	pa, err := db.GetPaymentAccountByCommunityPlatform(cmt.ID, zeni.PaymentPlatformStripeConnect)
	require.NoError(t, err)

	// Create a second paid price tier p2 so existing prices are [p1, p2].
	p2, err := db.CreatePrice(pa, &zeni.Price{
		PriceGroupID:     groupID,
		AmountMinor:      5000,
		CurrencyCode:     "EUR",
		PaymentAccountID: pa.ID,
	})
	require.NoError(t, err)

	orgs, err := db.GetOrgUsersWithRoles(zeni.EntityTypeEvent, eventID, []string{zeni.RoleOrganizer})
	require.NoError(t, err)
	orgSrv := &ZenaoServer{
		PaidEventsEnabled: true,
		Logger:            zap.NewNop(),
		Auth:              &ticketPaymentStubAuth{user: &zeni.AuthUser{ID: orgs[0].AuthID, Email: "org@example.com"}, knownAuth: checkoutAuth.knownAuth},
		DB:                db,
	}

	futureStart := uint64(time.Now().Add(72 * time.Hour).Unix())
	// Submit explicit p2 at index 0 (5000 EUR) and an ID-less free tier at index 1 (0).
	// Before the 1-to-1 fix, index 1 overwrote existingPrices[1] (p2!) with 0 and deleted p1.
	_, err = orgSrv.EditEvent(context.Background(), connect.NewRequest(&zenaov1.EditEventRequest{
		EventId:     eventID,
		Title:       "Two-tier Event",
		Description: "Testing explicit + ID-less price reconciliation.",
		ImageUri:    "ipfs://image",
		StartDate:   futureStart,
		EndDate:     futureStart + 3600,
		Capacity:    20,
		CommunityId: cmt.ID,
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
			},
		},
		PricesGroups: []*zenaov1.EventPriceGroup{
			{
				Id: groupID,
				Prices: []*zenaov1.EventPrice{
					{Id: p2.ID, AmountMinor: 5000, CurrencyCode: "EUR"},
					{Id: "", AmountMinor: 0, CurrencyCode: ""},
				},
			},
		},
	}))
	require.NoError(t, err)

	updatedGroups, err := db.GetPriceGroupsByEvent(eventID)
	require.NoError(t, err)
	require.Len(t, updatedGroups, 1)
	require.Len(t, updatedGroups[0].Prices, 2)

	byID := map[string]*zeni.Price{}
	for _, pr := range updatedGroups[0].Prices {
		byID[pr.ID] = pr
	}
	require.Contains(t, byID, p2.ID)
	require.Equal(t, int64(5000), byID[p2.ID].AmountMinor)
	require.Equal(t, "EUR", byID[p2.ID].CurrencyCode)
	require.Contains(t, byID, p1.ID)
	require.Equal(t, int64(0), byID[p1.ID].AmountMinor)
}
