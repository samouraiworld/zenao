package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/resend/resend-go/v2"
	"github.com/samouraiworld/zenao/backend/payment"
	"github.com/samouraiworld/zenao/backend/payment/zpstripe"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/samouraiworld/zenao/backend/ztesting"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v84"
	"go.uber.org/zap"
)

func setupPaymentConfirmationFixture(t *testing.T) (zeni.DB, *sql.DB, string, string, *ticketPaymentStubAuth) {
	return setupPaymentConfirmationFixtureWithAttendees(t, []string{"buyer@example.com"})
}

// registeredAttendees lists attendee emails that should have an auth account
// (i.e. resolved as registered users instead of guests) before checkout runs.
func setupPaymentConfirmationFixtureWithAttendees(t *testing.T, attendeeEmails []string, registeredAttendees ...string) (zeni.DB, *sql.DB, string, string, *ticketPaymentStubAuth) {
	db, sqlDB := ztesting.SetupTestDB(t)
	organizerAuth := &ticketPaymentStubAuth{}
	organizerAuth.user = organizerAuth.ensureAuthUser("org@example.com")
	organizerServer := &ZenaoServer{
		PaidEventsEnabled: true,

		Logger:           zap.NewNop(),
		Auth:             organizerAuth,
		DB:               db,
		AppBaseURL:       "https://zenao.test",
		StripeSecretKey:  "sk_test_123",
		PaymentProviders: testPaymentProviders("sk_test_123"),
	}

	organizer, err := db.CreateUser(organizerAuth.user.ID)
	require.NoError(t, err)

	community, err := db.CreateCommunity(
		organizer.ID,
		[]string{organizer.ID},
		[]string{},
		[]string{},
		&zenaov1.CreateCommunityRequest{DisplayName: "Test community"},
	)
	require.NoError(t, err)

	now := time.Now().UTC()
	_, err = db.UpsertPaymentAccount(&zeni.PaymentAccount{
		CommunityID:       community.ID,
		PlatformType:      zeni.PaymentPlatformStripeConnect,
		PlatformAccountID: "acct_123",
		OnboardingState:   zeni.PaymentOnboardingStateCompleted,
		StartedAt:         now,
		VerificationState: zeni.PaymentVerificationStateVerified,
		LastVerifiedAt:    &now,
	})
	require.NoError(t, err)

	createResp, err := organizerServer.CreateEvent(
		context.Background(),
		connect.NewRequest(&zenaov1.CreateEventRequest{
			Title:       "Paid event",
			Description: "test description",
			ImageUri:    "ipfs://image",
			StartDate:   1,
			EndDate:     2,
			Capacity:    100,
			Location: &zenaov1.EventLocation{
				Address: &zenaov1.EventLocation_Virtual{
					Virtual: &zenaov1.AddressVirtual{Uri: "https://example.com"},
				},
			},
			CommunityId:  community.ID,
			Discoverable: true,
			PricesGroups: []*zenaov1.EventPriceGroup{
				{
					Prices: []*zenaov1.EventPrice{{
						AmountMinor:  2500,
						CurrencyCode: "EUR",
					}},
				},
			},
		}),
	)
	require.NoError(t, err)

	priceGroups, err := db.GetPriceGroupsByEvent(createResp.Msg.Id)
	require.NoError(t, err)
	require.Len(t, priceGroups, 1)
	require.Len(t, priceGroups[0].Prices, 1)
	priceID := priceGroups[0].Prices[0].ID

	originalStripeNew := zpstripe.CheckoutSessionNew
	zpstripe.CheckoutSessionNew = func(params *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
		requireStripeAccountParam(t, params, "acct_123")
		return &stripe.CheckoutSession{ID: "cs_test_123", URL: "https://checkout.test"}, nil
	}
	t.Cleanup(func() { zpstripe.CheckoutSessionNew = originalStripeNew })

	checkoutAuth := &ticketPaymentStubAuth{}
	checkoutAuth.user = checkoutAuth.ensureAuthUser("actor@example.com")
	_, err = db.CreateUser(checkoutAuth.user.ID)
	require.NoError(t, err)
	checkoutServer := &ZenaoServer{
		PaidEventsEnabled: true,

		Logger:           zap.NewNop(),
		Auth:             checkoutAuth,
		DB:               db,
		AppBaseURL:       "https://zenao.test",
		StripeSecretKey:  "sk_test_123",
		PaymentProviders: testPaymentProviders("sk_test_123"),
	}

	if len(attendeeEmails) == 0 {
		attendeeEmails = []string{"buyer@example.com"}
	}

	// Pre-register selected attendees so they resolve as registered users (with an
	// auth account) rather than guests during checkout.
	for _, email := range registeredAttendees {
		checkoutAuth.ensureAuthUser(email)
	}

	lineItems := make([]*zenaov1.StartTicketPaymentLineItem, 0, len(attendeeEmails))
	for _, email := range attendeeEmails {
		lineItems = append(lineItems, &zenaov1.StartTicketPaymentLineItem{
			PriceId:       priceID,
			AttendeeEmail: email,
		})
	}

	resp, err := checkoutServer.StartTicketPayment(
		context.Background(),
		connect.NewRequest(&zenaov1.StartTicketPaymentRequest{
			EventId:     createResp.Msg.Id,
			LineItems:   lineItems,
			SuccessPath: "/events/paid-event",
			CancelPath:  "/events/paid-event",
		}),
	)
	require.NoError(t, err)

	orderID := resp.Msg.OrderId
	row := sqlDB.QueryRow("SELECT payment_session_id FROM orders WHERE id = ?", orderID)
	var sessionID sql.NullString
	require.NoError(t, row.Scan(&sessionID))
	require.True(t, sessionID.Valid)

	buyerRow := sqlDB.QueryRow("SELECT buyer_id FROM orders WHERE id = ?", orderID)
	var buyerID int64
	require.NoError(t, buyerRow.Scan(&buyerID))
	users, err := db.GetUsersByIDs([]string{fmt.Sprintf("%d", buyerID)})
	require.NoError(t, err)
	require.NotEmpty(t, users)
	authUsers, err := checkoutAuth.GetUsersFromIDs(context.Background(), []string{users[0].AuthID})
	require.NoError(t, err)
	require.NotEmpty(t, authUsers)
	require.NotEmpty(t, authUsers[0].Email)

	account, err := db.GetOrderPaymentAccount(orderID)
	require.NoError(t, err)
	require.NotNil(t, account)
	require.Equal(t, "acct_123", account.PlatformAccountID)

	return db, sqlDB, orderID, sessionID.String, checkoutAuth
}

type recordedMail struct {
	purchases atomic.Int64
	tickets   atomic.Int64
}

func (m *recordedMail) RoundTrip(req *http.Request) (*http.Response, error) {
	defer req.Body.Close()
	var message struct{ Subject string }
	if err := json.NewDecoder(req.Body).Decode(&message); err != nil {
		return nil, err
	}
	switch {
	case strings.HasSuffix(message.Subject, " - Your tickets"):
		m.tickets.Add(1)
	case strings.HasSuffix(message.Subject, " - Purchase confirmed"):
		m.purchases.Add(1)
	default:
		return nil, fmt.Errorf("unexpected email subject %q", message.Subject)
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"id":"email_123"}`))}, nil
}

func newTestResendClient() (*resend.Client, *recordedMail) {
	mail := &recordedMail{}
	return resend.NewCustomClient(&http.Client{Transport: mail}, "test-key"), mail
}

func TestConfirmTicketPaymentSuccessUpdatesOrderAndSendsEmailOnce(t *testing.T) {
	db, sqlDB, orderID, sessionID, checkoutAuth := setupPaymentConfirmationFixture(t)
	mailClient, sendCount := newTestResendClient()

	originalStripeGet := zpstripe.CheckoutSessionGet
	zpstripe.CheckoutSessionGet = func(id string, params *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
		require.Equal(t, sessionID, id)
		require.NotNil(t, params)
		require.NotNil(t, params.StripeAccount)
		require.Equal(t, "acct_123", *params.StripeAccount)
		return &stripe.CheckoutSession{
			ID:                id,
			Metadata:          map[string]string{"order_id": orderID},
			ClientReferenceID: orderID,
			AmountTotal:       2500,
			Currency:          stripe.CurrencyEUR,
			PaymentStatus:     stripe.CheckoutSessionPaymentStatusPaid,
			PaymentIntent:     &stripe.PaymentIntent{ID: "pi_test_123"},
		}, nil
	}
	t.Cleanup(func() { zpstripe.CheckoutSessionGet = originalStripeGet })

	server := &ZenaoServer{
		Logger:           zap.NewNop(),
		Auth:             checkoutAuth,
		DB:               db,
		MailClient:       mailClient,
		MailSender:       "contact@mail.zenao.io",
		StripeSecretKey:  "sk_test_123",
		PaymentProviders: map[string]payment.Payment{zeni.PaymentPlatformStripeConnect: zpstripe.NewStripe("sk_test_123")},
	}

	resp, err := server.ConfirmTicketPayment(
		context.Background(),
		connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
			OrderId:           orderID,
			CheckoutSessionId: sessionID,
		}),
	)
	require.NoError(t, err)
	require.Equal(t, string(zeni.OrderStatusSuccess), resp.Msg.Status)
	require.Equal(t, "pi_test_123", resp.Msg.ReceiptReference)

	row := sqlDB.QueryRow("SELECT status, payment_intent_id, confirmed_at FROM orders WHERE id = ?", orderID)
	var status string
	var intent sql.NullString
	var confirmed sql.NullInt64
	require.NoError(t, row.Scan(&status, &intent, &confirmed))
	require.Equal(t, string(zeni.OrderStatusSuccess), status)
	require.Equal(t, "pi_test_123", intent.String)
	require.True(t, confirmed.Valid)
	// 1 purchase confirmation email (sent synchronously) + 1 ticket email
	// bundling the order (sent from a background goroutine, hence Eventually).
	require.Eventually(t, func() bool { return sendCount.purchases.Load() == 1 && sendCount.tickets.Load() == 1 }, 2*time.Second, 10*time.Millisecond)

	_, err = server.ConfirmTicketPayment(
		context.Background(),
		connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
			OrderId:           orderID,
			CheckoutSessionId: sessionID,
		}),
	)
	require.NoError(t, err)
	// Re-confirming must not resend the purchase or ticket emails.
	require.Never(t, func() bool { return sendCount.purchases.Load() != 1 || sendCount.tickets.Load() != 1 }, 200*time.Millisecond, 20*time.Millisecond)
}

func TestConfirmTicketPaymentPendingSkipsEmail(t *testing.T) {
	db, sqlDB, orderID, sessionID, checkoutAuth := setupPaymentConfirmationFixture(t)
	mailClient, sendCount := newTestResendClient()

	originalStripeGet := zpstripe.CheckoutSessionGet
	zpstripe.CheckoutSessionGet = func(id string, params *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
		require.Equal(t, sessionID, id)
		require.NotNil(t, params)
		require.NotNil(t, params.StripeAccount)
		require.Equal(t, "acct_123", *params.StripeAccount)
		return &stripe.CheckoutSession{ID: id, PaymentStatus: stripe.CheckoutSessionPaymentStatusUnpaid}, nil
	}
	t.Cleanup(func() { zpstripe.CheckoutSessionGet = originalStripeGet })

	server := &ZenaoServer{
		Logger:           zap.NewNop(),
		Auth:             checkoutAuth,
		DB:               db,
		MailClient:       mailClient,
		MailSender:       "contact@mail.zenao.io",
		StripeSecretKey:  "sk_test_123",
		PaymentProviders: map[string]payment.Payment{zeni.PaymentPlatformStripeConnect: zpstripe.NewStripe("sk_test_123")},
	}

	resp, err := server.ConfirmTicketPayment(
		context.Background(),
		connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
			OrderId:           orderID,
			CheckoutSessionId: sessionID,
		}),
	)
	require.NoError(t, err)
	require.Equal(t, string(zeni.OrderStatusPending), resp.Msg.Status)
	require.Empty(t, resp.Msg.ReceiptReference)

	row := sqlDB.QueryRow("SELECT status, confirmed_at FROM orders WHERE id = ?", orderID)
	var status string
	var confirmed sql.NullInt64
	require.NoError(t, row.Scan(&status, &confirmed))
	require.Equal(t, string(zeni.OrderStatusPending), status)
	require.False(t, confirmed.Valid)
	require.Equal(t, int64(0), sendCount.purchases.Load()+sendCount.tickets.Load())
}

func TestConfirmTicketPaymentStripeErrorDoesNotUpdateOrder(t *testing.T) {
	db, sqlDB, orderID, sessionID, checkoutAuth := setupPaymentConfirmationFixture(t)

	originalStripeGet := zpstripe.CheckoutSessionGet
	zpstripe.CheckoutSessionGet = func(id string, params *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
		require.Equal(t, sessionID, id)
		return nil, errTestStripeFailure
	}
	t.Cleanup(func() { zpstripe.CheckoutSessionGet = originalStripeGet })

	server := &ZenaoServer{
		Logger:           zap.NewNop(),
		Auth:             checkoutAuth,
		DB:               db,
		StripeSecretKey:  "sk_test_123",
		PaymentProviders: map[string]payment.Payment{zeni.PaymentPlatformStripeConnect: zpstripe.NewStripe("sk_test_123")},
	}

	_, err := server.ConfirmTicketPayment(
		context.Background(),
		connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
			OrderId:           orderID,
			CheckoutSessionId: sessionID,
		}),
	)
	require.Error(t, err)

	row := sqlDB.QueryRow("SELECT status, confirmed_at FROM orders WHERE id = ?", orderID)
	var status string
	var confirmed sql.NullInt64
	require.NoError(t, row.Scan(&status, &confirmed))
	require.Equal(t, string(zeni.OrderStatusPending), status)
	require.False(t, confirmed.Valid)
}

func TestConfirmTicketPaymentIssuesTicketsForAttendees(t *testing.T) {
	db, sqlDB, orderID, sessionID, checkoutAuth := setupPaymentConfirmationFixtureWithAttendees(
		t,
		[]string{"buyer@example.com", "guest@example.com"},
	)

	originalStripeGet := zpstripe.CheckoutSessionGet
	zpstripe.CheckoutSessionGet = func(id string, params *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
		require.Equal(t, sessionID, id)
		require.NotNil(t, params)
		require.NotNil(t, params.StripeAccount)
		require.Equal(t, "acct_123", *params.StripeAccount)
		return &stripe.CheckoutSession{
			ID:                id,
			Metadata:          map[string]string{"order_id": orderID},
			ClientReferenceID: orderID,
			AmountTotal:       5000,
			Currency:          stripe.CurrencyEUR,
			PaymentStatus:     stripe.CheckoutSessionPaymentStatusPaid,
			PaymentIntent:     &stripe.PaymentIntent{ID: "pi_test_123"},
		}, nil
	}
	t.Cleanup(func() { zpstripe.CheckoutSessionGet = originalStripeGet })

	server := &ZenaoServer{
		Logger:           zap.NewNop(),
		Auth:             checkoutAuth,
		DB:               db,
		StripeSecretKey:  "sk_test_123",
		PaymentProviders: map[string]payment.Payment{zeni.PaymentPlatformStripeConnect: zpstripe.NewStripe("sk_test_123")},
	}

	_, err := server.ConfirmTicketPayment(
		context.Background(),
		connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
			OrderId:           orderID,
			CheckoutSessionId: sessionID,
		}),
	)
	require.NoError(t, err)

	var ticketCount int64
	row := sqlDB.QueryRow("SELECT COUNT(*) FROM sold_tickets WHERE order_id = ?", orderID)
	require.NoError(t, row.Scan(&ticketCount))
	require.Equal(t, int64(2), ticketCount)

	row = sqlDB.QueryRow("SELECT COUNT(DISTINCT order_attendee_id) FROM sold_tickets WHERE order_id = ?", orderID)
	var distinctAttendees int64
	require.NoError(t, row.Scan(&distinctAttendees))
	require.Equal(t, int64(2), distinctAttendees)

	row = sqlDB.QueryRow("SELECT ticket_issue_status FROM orders WHERE id = ?", orderID)
	var issueStatus sql.NullString
	require.NoError(t, row.Scan(&issueStatus))
	require.Equal(t, "issued", issueStatus.String)
}

func TestConfirmTicketPaymentIssuanceIsIdempotent(t *testing.T) {
	db, sqlDB, orderID, sessionID, checkoutAuth := setupPaymentConfirmationFixtureWithAttendees(
		t,
		[]string{"buyer@example.com", "guest@example.com"},
	)

	originalStripeGet := zpstripe.CheckoutSessionGet
	zpstripe.CheckoutSessionGet = func(id string, params *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
		require.Equal(t, sessionID, id)
		require.NotNil(t, params)
		require.NotNil(t, params.StripeAccount)
		require.Equal(t, "acct_123", *params.StripeAccount)
		return &stripe.CheckoutSession{
			ID:                id,
			Metadata:          map[string]string{"order_id": orderID},
			ClientReferenceID: orderID,
			AmountTotal:       5000,
			Currency:          stripe.CurrencyEUR,
			PaymentStatus:     stripe.CheckoutSessionPaymentStatusPaid,
			PaymentIntent:     &stripe.PaymentIntent{ID: "pi_test_123"},
		}, nil
	}
	t.Cleanup(func() { zpstripe.CheckoutSessionGet = originalStripeGet })

	server := &ZenaoServer{
		Logger:           zap.NewNop(),
		Auth:             checkoutAuth,
		DB:               db,
		StripeSecretKey:  "sk_test_123",
		PaymentProviders: map[string]payment.Payment{zeni.PaymentPlatformStripeConnect: zpstripe.NewStripe("sk_test_123")},
	}

	_, err := server.ConfirmTicketPayment(
		context.Background(),
		connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
			OrderId:           orderID,
			CheckoutSessionId: sessionID,
		}),
	)
	require.NoError(t, err)

	_, err = server.ConfirmTicketPayment(
		context.Background(),
		connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
			OrderId:           orderID,
			CheckoutSessionId: sessionID,
		}),
	)
	require.NoError(t, err)

	var ticketCount int64
	row := sqlDB.QueryRow("SELECT COUNT(*) FROM sold_tickets WHERE order_id = ?", orderID)
	require.NoError(t, row.Scan(&ticketCount))
	require.Equal(t, int64(2), ticketCount)
}

func TestConfirmTicketPaymentIssuanceIsIdempotentUnderConcurrency(t *testing.T) {
	db, sqlDB, orderID, sessionID, checkoutAuth := setupPaymentConfirmationFixtureWithAttendees(
		t,
		[]string{"buyer@example.com", "guest@example.com"},
	)

	originalStripeGet := zpstripe.CheckoutSessionGet
	zpstripe.CheckoutSessionGet = func(id string, params *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
		require.Equal(t, sessionID, id)
		require.NotNil(t, params)
		require.NotNil(t, params.StripeAccount)
		require.Equal(t, "acct_123", *params.StripeAccount)
		return &stripe.CheckoutSession{
			ID:                id,
			Metadata:          map[string]string{"order_id": orderID},
			ClientReferenceID: orderID,
			AmountTotal:       5000,
			Currency:          stripe.CurrencyEUR,
			PaymentStatus:     stripe.CheckoutSessionPaymentStatusPaid,
			PaymentIntent:     &stripe.PaymentIntent{ID: "pi_test_123"},
		}, nil
	}
	t.Cleanup(func() { zpstripe.CheckoutSessionGet = originalStripeGet })

	mailClient, sendCount := newTestResendClient()
	server := &ZenaoServer{
		MailClient: mailClient, MailSender: "test@example.com",
		Logger:           zap.NewNop(),
		Auth:             checkoutAuth,
		DB:               db,
		StripeSecretKey:  "sk_test_123",
		PaymentProviders: map[string]payment.Payment{zeni.PaymentPlatformStripeConnect: zpstripe.NewStripe("sk_test_123")},
	}

	req := connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
		OrderId:           orderID,
		CheckoutSessionId: sessionID,
	})

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := server.ConfirmTicketPayment(context.Background(), req)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}

	var ticketCount int64
	row := sqlDB.QueryRow("SELECT COUNT(*) FROM sold_tickets WHERE order_id = ?", orderID)
	require.NoError(t, row.Scan(&ticketCount))
	require.Equal(t, int64(2), ticketCount)
	require.Eventually(t, func() bool { return sendCount.purchases.Load() == 1 && sendCount.tickets.Load() == 1 }, 5*time.Second, 10*time.Millisecond)
	require.Never(t, func() bool { return sendCount.purchases.Load() > 1 || sendCount.tickets.Load() > 1 }, 200*time.Millisecond, 10*time.Millisecond)
}

func TestConfirmTicketPaymentIssuanceFailureFlagsOrder(t *testing.T) {
	db, sqlDB, orderID, sessionID, checkoutAuth := setupPaymentConfirmationFixture(t)

	originalStripeGet := zpstripe.CheckoutSessionGet
	zpstripe.CheckoutSessionGet = func(id string, params *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
		require.Equal(t, sessionID, id)
		require.NotNil(t, params)
		require.NotNil(t, params.StripeAccount)
		require.Equal(t, "acct_123", *params.StripeAccount)
		return &stripe.CheckoutSession{
			ID:                id,
			Metadata:          map[string]string{"order_id": orderID},
			ClientReferenceID: orderID,
			AmountTotal:       2500,
			Currency:          stripe.CurrencyEUR,
			PaymentStatus:     stripe.CheckoutSessionPaymentStatusPaid,
			PaymentIntent:     &stripe.PaymentIntent{ID: "pi_test_123"},
		}, nil
	}
	t.Cleanup(func() { zpstripe.CheckoutSessionGet = originalStripeGet })

	server := &ZenaoServer{
		Logger:           zap.NewNop(),
		Auth:             checkoutAuth,
		DB:               &ticketIssueFailingDB{DB: db},
		StripeSecretKey:  "sk_test_123",
		PaymentProviders: map[string]payment.Payment{zeni.PaymentPlatformStripeConnect: zpstripe.NewStripe("sk_test_123")},
	}

	_, err := server.ConfirmTicketPayment(
		context.Background(),
		connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
			OrderId:           orderID,
			CheckoutSessionId: sessionID,
		}),
	)
	require.ErrorIs(t, err, errTestTicketIssueFailure)

	var ticketCount int64
	row := sqlDB.QueryRow("SELECT COUNT(*) FROM sold_tickets WHERE order_id = ?", orderID)
	require.NoError(t, row.Scan(&ticketCount))
	require.Equal(t, int64(0), ticketCount)

	row = sqlDB.QueryRow("SELECT status, payment_intent_id, confirmed_at, ticket_issue_status, ticket_issue_error FROM orders WHERE id = ?", orderID)
	var status sql.NullString
	var paymentIntentID sql.NullString
	var confirmedAt sql.NullInt64
	var issueStatus sql.NullString
	var issueError sql.NullString
	require.NoError(t, row.Scan(&status, &paymentIntentID, &confirmedAt, &issueStatus, &issueError))
	require.Equal(t, string(zeni.OrderStatusSuccess), status.String)
	require.Equal(t, "pi_test_123", paymentIntentID.String)
	require.True(t, confirmedAt.Valid)
	require.Positive(t, confirmedAt.Int64)
	require.Equal(t, "failed", issueStatus.String)
	require.NotEmpty(t, issueError.String)
}

type ticketIssueFailingDB struct {
	zeni.DB
}

func (t *ticketIssueFailingDB) Tx(cb func(db zeni.DB) error) error {
	return t.DB.Tx(func(db zeni.DB) error {
		return cb(&ticketIssueFailingDB{DB: db})
	})
}

func (t *ticketIssueFailingDB) WithContext(ctx context.Context) zeni.DB {
	return &ticketIssueFailingDB{DB: t.DB.WithContext(ctx)}
}

func (t *ticketIssueFailingDB) TxWithSpan(ctx context.Context, label string, cb func(db zeni.DB) error) error {
	return t.DB.TxWithSpan(ctx, label, func(db zeni.DB) error {
		return cb(&ticketIssueFailingDB{DB: db})
	})
}

func (t *ticketIssueFailingDB) CreateSoldTickets(_ []*zeni.SoldTicket) error {
	return errTestTicketIssueFailure
}

var errTestTicketIssueFailure = &testTicketIssueFailure{}

type testTicketIssueFailure struct{}

func (e *testTicketIssueFailure) Error() string {
	return "ticket issuance failed"
}

var errTestStripeFailure = &testStripeFailure{}

type testStripeFailure struct{}

func (e *testStripeFailure) Error() string {
	return "stripe unavailable"
}
