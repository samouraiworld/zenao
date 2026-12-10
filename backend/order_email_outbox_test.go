package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/resend/resend-go/v2"
	"github.com/samouraiworld/zenao/backend/payment"
	"github.com/samouraiworld/zenao/backend/payment/zpstripe"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v84"
	"go.uber.org/zap"
)

type controllableMailTransport struct {
	failNext  atomic.Bool
	purchases atomic.Int64
	tickets   atomic.Int64
}

func (m *controllableMailTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	bodyBytes, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	var message struct {
		Subject string `json:"subject"`
	}
	if err := json.Unmarshal(bodyBytes, &message); err != nil {
		return nil, err
	}
	if m.failNext.Load() {
		return &http.Response{
			StatusCode: http.StatusServiceUnavailable,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"message":"temporary outage"}`)),
		}, nil
	}
	switch {
	case strings.Contains(message.Subject, "Purchase confirmed"):
		m.purchases.Add(1)
	case strings.Contains(message.Subject, "Your tickets"):
		m.tickets.Add(1)
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(`{"id":"email_ok"}`)),
	}, nil
}

func TestOrderEmailOutboxEnqueueIdempotentAndLeaseExclusion(t *testing.T) {
	db, sqlDB, orderID, _, _ := setupPaymentConfirmationFixture(t)
	now := int64(1700000000)

	require.NoError(t, db.EnqueueOrderEmail(orderID, zeni.OrderEmailKindOrderTickets, now))
	require.NoError(t, db.EnqueueOrderEmail(orderID, zeni.OrderEmailKindOrderTickets, now+5))

	var count int64
	require.NoError(t, sqlDB.QueryRow("SELECT COUNT(*) FROM order_email_outbox WHERE order_id = ?", orderID).Scan(&count))
	require.Equal(t, int64(1), count)

	// First claim acquires lease; concurrent claim while leased gets nothing.
	claimed, err := db.ClaimDueOrderEmails(now, 60*time.Second, 10)
	require.NoError(t, err)
	require.Len(t, claimed, 1)
	require.Equal(t, now+60, claimed[0].LeaseUntil)

	secondClaim, err := db.ClaimDueOrderEmails(now+10, 60*time.Second, 10)
	require.NoError(t, err)
	require.Empty(t, secondClaim)

	// Single-key claim also respects active lease and picks up once expired.
	keyClaim, err := db.ClaimOrderEmailByKey(orderID, zeni.OrderEmailKindOrderTickets, now+10, 60*time.Second)
	require.NoError(t, err)
	require.Nil(t, keyClaim)

	expiredClaim, err := db.ClaimOrderEmailByKey(orderID, zeni.OrderEmailKindOrderTickets, now+61, 60*time.Second)
	require.NoError(t, err)
	require.NotNil(t, expiredClaim)
}

func TestOrderEmailOutboxRetriesAndRecoversAfterTransientFailure(t *testing.T) {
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
			PaymentIntent:     &stripe.PaymentIntent{ID: "pi_outbox_1"},
		}, nil
	}
	t.Cleanup(func() { zpstripe.CheckoutSessionGet = originalStripeGet })

	transport := &controllableMailTransport{}
	transport.failNext.Store(true)
	mailClient := resend.NewCustomClient(&http.Client{Transport: transport}, "test-key")

	now := time.Unix(1700000000, 0).UTC()
	server := &ZenaoServer{
		Logger:                zap.NewNop(),
		Auth:                  checkoutAuth,
		DB:                    db,
		MailClient:            mailClient,
		MailSender:            "contact@mail.zenao.io",
		StripeSecretKey:       "sk_test_123",
		PaymentProviders:      map[string]payment.Payment{zeni.PaymentPlatformStripeConnect: zpstripe.NewStripe("sk_test_123")},
		StripeOnboardingClock: func() time.Time { return now },
	}

	resp, err := server.ConfirmTicketPayment(context.Background(), connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
		OrderId:           orderID,
		CheckoutSessionId: sessionID,
	}))
	require.NoError(t, err)
	require.Equal(t, string(zeni.OrderStatusSuccess), resp.Msg.Status)
	require.Equal(t, int64(0), transport.purchases.Load())
	require.Equal(t, int64(0), transport.tickets.Load())

	require.Eventually(t, func() bool {
		var pendingCount int64
		if err := sqlDB.QueryRow("SELECT COUNT(*) FROM order_email_outbox WHERE order_id = ? AND status = 'pending' AND attempts = 1 AND lease_until = 0", orderID).Scan(&pendingCount); err != nil {
			return false
		}
		return pendingCount == 2
	}, 2*time.Second, 10*time.Millisecond)
	require.Equal(t, int64(0), transport.purchases.Load())
	require.Equal(t, int64(0), transport.tickets.Load())

	// Too early: worker sweep skips scheduled backoff window.
	require.NoError(t, server.processOrderEmailOutboxOnce(context.Background()))
	require.Equal(t, int64(0), transport.purchases.Load())
	require.Equal(t, int64(0), transport.tickets.Load())

	// Recover mail service and advance clock past 30s backoff.
	transport.failNext.Store(false)
	now = now.Add(35 * time.Second)
	require.NoError(t, server.processOrderEmailOutboxOnce(context.Background()))
	require.Equal(t, int64(1), transport.purchases.Load())
	require.Equal(t, int64(1), transport.tickets.Load())

	var sentCount int64
	require.NoError(t, sqlDB.QueryRow("SELECT COUNT(*) FROM order_email_outbox WHERE order_id = ? AND status = 'sent' AND sent_at IS NOT NULL", orderID).Scan(&sentCount))
	require.Equal(t, int64(2), sentCount)

	// Re-running worker never double-sends.
	now = now.Add(time.Minute)
	require.NoError(t, server.processOrderEmailOutboxOnce(context.Background()))
	require.Equal(t, int64(1), transport.purchases.Load())
	require.Equal(t, int64(1), transport.tickets.Load())
}

func TestOrderEmailOutboxExhaustedAttemptsMarksFailed(t *testing.T) {
	db, sqlDB, orderID, _, checkoutAuth := setupPaymentConfirmationFixture(t)

	transport := &controllableMailTransport{}
	transport.failNext.Store(true)
	mailClient := resend.NewCustomClient(&http.Client{Transport: transport}, "test-key")

	now := time.Unix(1700000000, 0).UTC()
	server := &ZenaoServer{
		Logger:                zap.NewNop(),
		Auth:                  checkoutAuth,
		DB:                    db,
		MailClient:            mailClient,
		MailSender:            "contact@mail.zenao.io",
		StripeOnboardingClock: func() time.Time { return now },
	}

	require.NoError(t, db.EnqueueOrderEmail(orderID, zeni.OrderEmailKindPurchaseConfirmation, now.Unix()))
	_, err := sqlDB.Exec("UPDATE order_email_outbox SET attempts = ? WHERE order_id = ?", orderEmailMaxAttempts-1, orderID)
	require.NoError(t, err)

	require.NoError(t, server.processOrderEmailOutboxOnce(context.Background()))

	var status, lastError string
	var attempts int
	require.NoError(t, sqlDB.QueryRow("SELECT status, attempts, last_error FROM order_email_outbox WHERE order_id = ? AND email_kind = ?", orderID, string(zeni.OrderEmailKindPurchaseConfirmation)).Scan(&status, &attempts, &lastError))
	require.Equal(t, string(zeni.OrderEmailStatusFailed), status)
	require.Equal(t, orderEmailMaxAttempts, attempts)
	require.NotEmpty(t, lastError)
}

func TestOrderEmailOutboxStaleLeaseDoesNotOverwrite(t *testing.T) {
	db, sqlDB, orderID, _, _ := setupPaymentConfirmationFixture(t)
	now := int64(1700000000)

	require.NoError(t, db.EnqueueOrderEmail(orderID, zeni.OrderEmailKindOrderTickets, now))

	// Worker 1 claims a lease, then stalls past lease expiry.
	firstClaim, err := db.ClaimOrderEmailByKey(orderID, zeni.OrderEmailKindOrderTickets, now, 60*time.Second)
	require.NoError(t, err)
	require.NotNil(t, firstClaim)

	// Worker 2 reclaims once Worker 1's lease expires.
	secondClaim, err := db.ClaimOrderEmailByKey(orderID, zeni.OrderEmailKindOrderTickets, now+61, 60*time.Second)
	require.NoError(t, err)
	require.NotNil(t, secondClaim)
	require.NotEqual(t, firstClaim.LeaseUntil, secondClaim.LeaseUntil)

	// Worker 1 wakes up late and fails: its stale lease token must NOT overwrite Worker 2's lease.
	require.NoError(t, db.MarkOrderEmailRetryOrFail(orderID, zeni.OrderEmailKindOrderTickets, firstClaim.LeaseUntil, 1, now+120, orderEmailMaxAttempts, "stale error"))
	var status string
	var leaseUntil int64
	require.NoError(t, sqlDB.QueryRow("SELECT status, lease_until FROM order_email_outbox WHERE order_id = ? AND email_kind = ?", orderID, string(zeni.OrderEmailKindOrderTickets)).Scan(&status, &leaseUntil))
	require.Equal(t, string(zeni.OrderEmailStatusPending), status)
	require.Equal(t, secondClaim.LeaseUntil, leaseUntil)

	// Worker 2 marks the item sent using its valid lease token.
	require.NoError(t, db.MarkOrderEmailSent(orderID, zeni.OrderEmailKindOrderTickets, secondClaim.LeaseUntil, now+65))

	// Any stale retry update must NOT flip a sent row back to pending.
	require.NoError(t, db.MarkOrderEmailRetryOrFail(orderID, zeni.OrderEmailKindOrderTickets, secondClaim.LeaseUntil, 1, now+120, orderEmailMaxAttempts, "late retry"))
	require.NoError(t, sqlDB.QueryRow("SELECT status FROM order_email_outbox WHERE order_id = ? AND email_kind = ?", orderID, string(zeni.OrderEmailKindOrderTickets)).Scan(&status))
	require.Equal(t, string(zeni.OrderEmailStatusSent), status)
}
