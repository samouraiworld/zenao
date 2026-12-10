package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/samouraiworld/zenao/backend/payment"
	"github.com/samouraiworld/zenao/backend/payment/zpstripe"
	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v84"
	"github.com/stripe/stripe-go/v84/webhook"
	"go.uber.org/zap"
)

const testWebhookSecret = "whsec_test_zenao_phase3a"

func signStripeWebhookRequest(t *testing.T, payload []byte, secret string) *http.Request {
	t.Helper()
	signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{
		Payload:   payload,
		Secret:    secret,
		Timestamp: time.Now(),
	})
	req := httptest.NewRequest(http.MethodPost, "/webhooks/stripe", bytes.NewReader(signed.Payload))
	req.Header.Set("Stripe-Signature", signed.Header)
	return req
}

func TestHandleStripeWebhookGuards(t *testing.T) {
	t.Run("missing webhook secret returns 503", func(t *testing.T) {
		s := &ZenaoServer{Logger: zap.NewNop()}
		rec := httptest.NewRecorder()
		s.handleStripeWebhook(rec, httptest.NewRequest(http.MethodPost, "/webhooks/stripe", bytes.NewReader([]byte(`{}`))))
		require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	})

	t.Run("maintenance mode returns 503", func(t *testing.T) {
		s := &ZenaoServer{Logger: zap.NewNop(), Maintenance: true, StripeWebhookSecret: testWebhookSecret}
		rec := httptest.NewRecorder()
		s.handleStripeWebhook(rec, httptest.NewRequest(http.MethodPost, "/webhooks/stripe", bytes.NewReader([]byte(`{}`))))
		require.Equal(t, http.StatusServiceUnavailable, rec.Code)
	})

	t.Run("bad signature returns 400", func(t *testing.T) {
		s := &ZenaoServer{Logger: zap.NewNop(), StripeWebhookSecret: testWebhookSecret}
		req := httptest.NewRequest(http.MethodPost, "/webhooks/stripe", bytes.NewReader([]byte(`{"id":"evt_1","type":"charge.refunded"}`)))
		req.Header.Set("Stripe-Signature", "t=1,v1=deadbeef")
		rec := httptest.NewRecorder()
		s.handleStripeWebhook(rec, req)
		require.Equal(t, http.StatusBadRequest, rec.Code)
	})
}

func TestHandleStripeWebhookCheckoutCompletedAndExpired(t *testing.T) {
	t.Run("checkout.session.completed confirms order and issues tickets", func(t *testing.T) {
		db, sqlDB, orderID, sessionID, checkoutAuth := setupPaymentConfirmationFixture(t)
		originalStripeGet := zpstripe.CheckoutSessionGet
		zpstripe.CheckoutSessionGet = func(id string, params *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
			return &stripe.CheckoutSession{
				ID:                id,
				Metadata:          map[string]string{"order_id": orderID, "zenao_source": "ticket_checkout"},
				ClientReferenceID: orderID,
				AmountTotal:       2500,
				Currency:          stripe.CurrencyEUR,
				PaymentStatus:     stripe.CheckoutSessionPaymentStatusPaid,
				PaymentIntent:     &stripe.PaymentIntent{ID: "pi_webhook_ok"},
			}, nil
		}
		t.Cleanup(func() { zpstripe.CheckoutSessionGet = originalStripeGet })

		mailClient, sendCount := newTestResendClient()
		s := &ZenaoServer{
			Logger:              zap.NewNop(),
			Auth:                checkoutAuth,
			DB:                  db,
			MailClient:          mailClient,
			MailSender:          "contact@mail.zenao.io",
			StripeSecretKey:     "sk_test_123",
			StripeWebhookSecret: testWebhookSecret,
			PaymentProviders:    map[string]payment.Payment{zeni.PaymentPlatformStripeConnect: zpstripe.NewStripe("sk_test_123")},
		}

		payload := []byte(`{"id":"evt_comp_1","object":"event","api_version":"2025-02-24.acacia","account":"acct_123","type":"checkout.session.completed","data":{"object":{"id":"` + sessionID + `","metadata":{"order_id":"` + orderID + `","zenao_source":"ticket_checkout"}}}}`)
		rec := httptest.NewRecorder()
		s.handleStripeWebhook(rec, signStripeWebhookRequest(t, payload, testWebhookSecret))
		require.Equal(t, http.StatusOK, rec.Code)

		var status string
		require.NoError(t, sqlDB.QueryRow("SELECT status FROM orders WHERE id = ?", orderID).Scan(&status))
		require.Equal(t, string(zeni.OrderStatusSuccess), status)
		require.Eventually(t, func() bool {
			return sendCount.purchases.Load() == 1 && sendCount.tickets.Load() == 1
		}, 2*time.Second, 10*time.Millisecond)
	})

	t.Run("checkout.session.expired marks pending order failed and releases holds", func(t *testing.T) {
		db, sqlDB, orderID, sessionID, _ := setupPaymentConfirmationFixture(t)
		var holdsBefore int64
		require.NoError(t, sqlDB.QueryRow("SELECT COUNT(*) FROM ticket_holds WHERE order_id = ?", orderID).Scan(&holdsBefore))
		require.Equal(t, int64(1), holdsBefore)

		s := &ZenaoServer{Logger: zap.NewNop(), DB: db, StripeWebhookSecret: testWebhookSecret}
		payload := []byte(`{"id":"evt_exp_1","object":"event","account":"acct_123","type":"checkout.session.expired","data":{"object":{"id":"` + sessionID + `","metadata":{"order_id":"` + orderID + `","zenao_source":"ticket_checkout"}}}}`)
		rec := httptest.NewRecorder()
		s.handleStripeWebhook(rec, signStripeWebhookRequest(t, payload, testWebhookSecret))
		require.Equal(t, http.StatusOK, rec.Code)

		var status string
		require.NoError(t, sqlDB.QueryRow("SELECT status FROM orders WHERE id = ?", orderID).Scan(&status))
		require.Equal(t, string(zeni.OrderStatusFailed), status)

		var holdsAfter int64
		require.NoError(t, sqlDB.QueryRow("SELECT COUNT(*) FROM ticket_holds WHERE order_id = ?", orderID).Scan(&holdsAfter))
		require.Equal(t, int64(0), holdsAfter)
	})

	t.Run("checkout.session.expired never downgrades paid order or non-zenao session", func(t *testing.T) {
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
				PaymentIntent:     &stripe.PaymentIntent{ID: "pi_already_paid"},
			}, nil
		}
		t.Cleanup(func() { zpstripe.CheckoutSessionGet = originalStripeGet })

		s := &ZenaoServer{
			Logger:              zap.NewNop(),
			Auth:                checkoutAuth,
			DB:                  db,
			StripeSecretKey:     "sk_test_123",
			StripeWebhookSecret: testWebhookSecret,
			PaymentProviders:    map[string]payment.Payment{zeni.PaymentPlatformStripeConnect: zpstripe.NewStripe("sk_test_123")},
		}
		_, err := s.confirmAndIssueOrder(context.Background(), orderID, sessionID)
		require.NoError(t, err)

		payload := []byte(`{"id":"evt_exp_2","object":"event","account":"acct_123","type":"checkout.session.expired","data":{"object":{"id":"` + sessionID + `","metadata":{"order_id":"` + orderID + `"}}}}`)
		rec := httptest.NewRecorder()
		s.handleStripeWebhook(rec, signStripeWebhookRequest(t, payload, testWebhookSecret))
		require.Equal(t, http.StatusOK, rec.Code)

		var status string
		require.NoError(t, sqlDB.QueryRow("SELECT status FROM orders WHERE id = ?", orderID).Scan(&status))
		require.Equal(t, string(zeni.OrderStatusSuccess), status)

		// Unrelated checkout session with no order_id returns 200 without DB errors.
		unrelated := []byte(`{"id":"evt_exp_other","object":"event","type":"checkout.session.expired","data":{"object":{"id":"cs_other","metadata":{}}}}`)
		recOther := httptest.NewRecorder()
		s.handleStripeWebhook(recOther, signStripeWebhookRequest(t, unrelated, testWebhookSecret))
		require.Equal(t, http.StatusOK, recOther.Code)
	})
}

func TestHandleStripeWebhookAccountUpdatedAndChargeWarnings(t *testing.T) {
	t.Run("account.updated triggers fenced refresh and downgrades restricted seller", func(t *testing.T) {
		s, communityID, _ := onboardingFixture(t)
		now := time.Now().UTC()
		_, err := s.DB.UpsertPaymentAccount(&zeni.PaymentAccount{
			CommunityID:       communityID,
			PlatformType:      zeni.PaymentPlatformStripeConnect,
			PlatformAccountID: "acct_seller",
			OnboardingState:   zeni.PaymentOnboardingStateCompleted,
			StartedAt:         now,
			VerificationState: zeni.PaymentVerificationStateVerified,
			LastVerifiedAt:    &now,
		})
		require.NoError(t, err)

		s.StripeWebhookSecret = testWebhookSecret
		s.StripeOnboardingClock = func() time.Time { return now.Add(time.Minute) }
		s.StripeOnboardingGateway = &fakeStripeGateway{
			get: func(context.Context, string) (*stripe.Account, error) {
				return &stripe.Account{
					ID:               "acct_seller",
					DetailsSubmitted: true,
					Requirements:     &stripe.AccountRequirements{DisabledReason: "requirements.past_due"},
				}, nil
			},
		}

		payload := []byte(`{"id":"evt_acct_1","object":"event","type":"account.updated","data":{"object":{"id":"acct_seller"}}}`)
		rec := httptest.NewRecorder()
		s.handleStripeWebhook(rec, signStripeWebhookRequest(t, payload, testWebhookSecret))
		require.Equal(t, http.StatusOK, rec.Code)

		acct, err := s.DB.GetPaymentAccountByCommunityPlatform(communityID, zeni.PaymentPlatformStripeConnect)
		require.NoError(t, err)
		require.Equal(t, zeni.PaymentVerificationStateFailed, acct.VerificationState)
	})

	t.Run("account.updated transient error returns 500 and unknown account returns 200", func(t *testing.T) {
		s, communityID, _ := onboardingFixture(t)
		now := time.Now().UTC()
		_, err := s.DB.UpsertPaymentAccount(&zeni.PaymentAccount{
			CommunityID:       communityID,
			PlatformType:      zeni.PaymentPlatformStripeConnect,
			PlatformAccountID: "acct_seller",
			OnboardingState:   zeni.PaymentOnboardingStateCompleted,
			StartedAt:         now,
			VerificationState: zeni.PaymentVerificationStateVerified,
		})
		require.NoError(t, err)

		s.StripeWebhookSecret = testWebhookSecret
		s.StripeOnboardingGateway = &fakeStripeGateway{
			get: func(context.Context, string) (*stripe.Account, error) {
				return nil, errors.New("stripe temporary timeout")
			},
		}

		payload := []byte(`{"id":"evt_acct_err","object":"event","type":"account.updated","data":{"object":{"id":"acct_seller"}}}`)
		rec := httptest.NewRecorder()
		s.handleStripeWebhook(rec, signStripeWebhookRequest(t, payload, testWebhookSecret))
		require.Equal(t, http.StatusInternalServerError, rec.Code)

		unknownPayload := []byte(`{"id":"evt_acct_unknown","object":"event","type":"account.updated","data":{"object":{"id":"acct_unrelated"}}}`)
		recUnknown := httptest.NewRecorder()
		s.handleStripeWebhook(recUnknown, signStripeWebhookRequest(t, unknownPayload, testWebhookSecret))
		require.Equal(t, http.StatusOK, recUnknown.Code)
	})

	t.Run("charge.refunded and charge.dispute.created return 200", func(t *testing.T) {
		s := &ZenaoServer{Logger: zap.NewNop(), StripeWebhookSecret: testWebhookSecret}

		refundReq := signStripeWebhookRequest(t, []byte(`{"id":"evt_ref_1","object":"event","account":"acct_123","type":"charge.refunded","data":{"object":{"id":"ch_1","payment_intent":"pi_1","metadata":{"order_id":"ord_1"}}}}`), testWebhookSecret)
		recRef := httptest.NewRecorder()
		s.handleStripeWebhook(recRef, refundReq)
		require.Equal(t, http.StatusOK, recRef.Code)

		disputeReq := signStripeWebhookRequest(t, []byte(`{"id":"evt_disp_1","object":"event","account":"acct_123","type":"charge.dispute.created","data":{"object":{"id":"dp_1","charge":"ch_1","payment_intent":"pi_1","metadata":{"order_id":"ord_1"}}}}`), testWebhookSecret)
		recDisp := httptest.NewRecorder()
		s.handleStripeWebhook(recDisp, disputeReq)
		require.Equal(t, http.StatusOK, recDisp.Code)
	})

	t.Run("account.updated losing verification fence returns 500 for retry", func(t *testing.T) {
		s, communityID, raw := onboardingFixture(t)
		now := time.Now().UTC()
		_, err := s.DB.UpsertPaymentAccount(&zeni.PaymentAccount{
			CommunityID:       communityID,
			PlatformType:      zeni.PaymentPlatformStripeConnect,
			PlatformAccountID: "acct_seller",
			OnboardingState:   zeni.PaymentOnboardingStateCompleted,
			StartedAt:         now,
			VerificationState: zeni.PaymentVerificationStateVerified,
		})
		require.NoError(t, err)

		s.StripeWebhookSecret = testWebhookSecret
		s.StripeOnboardingClock = func() time.Time { return now.Add(time.Minute) }
		s.StripeOnboardingGateway = &fakeStripeGateway{
			get: func(context.Context, string) (*stripe.Account, error) {
				// Simulate a newer verification generation claiming the row while Stripe call was in flight.
				_, e := raw.Exec("UPDATE payment_accounts SET verification_generation = verification_generation + 1 WHERE platform_account_id = 'acct_seller'")
				require.NoError(t, e)
				return &stripe.Account{ID: "acct_seller", DetailsSubmitted: true, Requirements: &stripe.AccountRequirements{DisabledReason: "requirements.past_due"}}, nil
			},
		}

		payload := []byte(`{"id":"evt_acct_stale","object":"event","account":"acct_seller","type":"account.updated","data":{"object":{"id":"acct_seller"}}}`)
		rec := httptest.NewRecorder()
		s.handleStripeWebhook(rec, signStripeWebhookRequest(t, payload, testWebhookSecret))
		require.Equal(t, http.StatusInternalServerError, rec.Code)

		acct, err := s.DB.GetPaymentAccountByCommunityPlatform(communityID, zeni.PaymentPlatformStripeConnect)
		require.NoError(t, err)
		require.Equal(t, zeni.PaymentVerificationStateVerified, acct.VerificationState)
	})
}

func TestHandleStripeWebhookCrossAccountMismatchIgnored(t *testing.T) {
	db, sqlDB, orderID, sessionID, checkoutAuth := setupPaymentConfirmationFixture(t)
	s := &ZenaoServer{
		Logger:              zap.NewNop(),
		Auth:                checkoutAuth,
		DB:                  db,
		StripeSecretKey:     "sk_test_123",
		StripeWebhookSecret: testWebhookSecret,
		PaymentProviders:    map[string]payment.Payment{zeni.PaymentPlatformStripeConnect: zpstripe.NewStripe("sk_test_123")},
	}

	// Spoofed completed event from a different connected account must return 200 without confirming order.
	completedSpoof := []byte(`{"id":"evt_spoof_comp","object":"event","account":"acct_attacker","type":"checkout.session.completed","data":{"object":{"id":"` + sessionID + `","metadata":{"order_id":"` + orderID + `","zenao_source":"ticket_checkout"}}}}`)
	recComp := httptest.NewRecorder()
	s.handleStripeWebhook(recComp, signStripeWebhookRequest(t, completedSpoof, testWebhookSecret))
	require.Equal(t, http.StatusOK, recComp.Code)

	// Spoofed expired event from another account must not fail order or release holds.
	expiredSpoof := []byte(`{"id":"evt_spoof_exp","object":"event","account":"acct_attacker","type":"checkout.session.expired","data":{"object":{"id":"` + sessionID + `","metadata":{"order_id":"` + orderID + `"}}}}`)
	recExp := httptest.NewRecorder()
	s.handleStripeWebhook(recExp, signStripeWebhookRequest(t, expiredSpoof, testWebhookSecret))
	require.Equal(t, http.StatusOK, recExp.Code)

	var status string
	require.NoError(t, sqlDB.QueryRow("SELECT status FROM orders WHERE id = ?", orderID).Scan(&status))
	require.Equal(t, string(zeni.OrderStatusPending), status)

	var holds int64
	require.NoError(t, sqlDB.QueryRow("SELECT COUNT(*) FROM ticket_holds WHERE order_id = ?", orderID).Scan(&holds))
	require.Equal(t, int64(1), holds)

	// Mismatched event.Account vs acct.ID on account.updated must be ignored safely.
	acctMismatch := []byte(`{"id":"evt_acct_mismatch","object":"event","account":"acct_attacker","type":"account.updated","data":{"object":{"id":"acct_123"}}}`)
	recAcct := httptest.NewRecorder()
	s.handleStripeWebhook(recAcct, signStripeWebhookRequest(t, acctMismatch, testWebhookSecret))
	require.Equal(t, http.StatusOK, recAcct.Code)
}
