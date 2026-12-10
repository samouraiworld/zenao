package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/stripe/stripe-go/v84"
	"github.com/stripe/stripe-go/v84/webhook"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

func (s *ZenaoServer) handleStripeWebhook(w http.ResponseWriter, r *http.Request) {
	if s.Maintenance || strings.TrimSpace(s.StripeWebhookSecret) == "" {
		http.Error(w, "webhook unavailable", http.StatusServiceUnavailable)
		return
	}
	payload, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		http.Error(w, "invalid webhook payload", http.StatusBadRequest)
		return
	}
	event, err := webhook.ConstructEventWithOptions(
		payload,
		r.Header.Get("Stripe-Signature"),
		s.StripeWebhookSecret,
		webhook.ConstructEventOptions{IgnoreAPIVersionMismatch: true},
	)
	if err != nil {
		http.Error(w, "invalid webhook", http.StatusBadRequest)
		return
	}
	if event.APIVersion != "" && event.APIVersion != stripe.APIVersion && s.Logger != nil {
		s.Logger.Warn("stripe-webhook-api-version-mismatch",
			zap.String("event-id", event.ID),
			zap.String("event-type", string(event.Type)),
			zap.String("event-api-version", event.APIVersion),
			zap.String("sdk-api-version", stripe.APIVersion),
		)
	}

	switch event.Type {
	case stripe.EventTypeCheckoutSessionCompleted, stripe.EventTypeCheckoutSessionAsyncPaymentSucceeded:
		var session stripe.CheckoutSession
		if event.Data == nil || json.Unmarshal(event.Data.Raw, &session) != nil || session.ID == "" {
			http.Error(w, "invalid checkout session", http.StatusBadRequest)
			return
		}
		orderID := strings.TrimSpace(session.Metadata["order_id"])
		if orderID == "" {
			// Connected accounts are Standard and may run checkout sessions unrelated to Zenao.
			w.WriteHeader(http.StatusOK)
			return
		}
		belongs, statusCode, err := s.orderMatchesWebhookSession(r.Context(), &event, &session, orderID, session.Metadata["zenao_source"] != "ticket_checkout")
		if err != nil {
			s.Logger.Error("lookup-stripe-webhook-order", zap.String("event-id", event.ID), zap.Error(err))
			http.Error(w, "checkout confirmation failed", statusCode)
			return
		}
		if !belongs {
			w.WriteHeader(http.StatusOK)
			return
		}
		// Retrieve the session under the order's persisted connected account.
		if _, err := s.confirmAndIssueOrder(r.Context(), orderID, session.ID); err != nil {
			s.Logger.Error("confirm-stripe-webhook", zap.String("event-id", event.ID), zap.Error(err))
			http.Error(w, "checkout confirmation failed", http.StatusInternalServerError)
			return
		}

	case stripe.EventTypeCheckoutSessionExpired:
		var session stripe.CheckoutSession
		if event.Data == nil || json.Unmarshal(event.Data.Raw, &session) != nil || session.ID == "" {
			http.Error(w, "invalid checkout session", http.StatusBadRequest)
			return
		}
		orderID := strings.TrimSpace(session.Metadata["order_id"])
		if orderID == "" {
			w.WriteHeader(http.StatusOK)
			return
		}
		belongs, statusCode, err := s.orderMatchesWebhookSession(r.Context(), &event, &session, orderID, true)
		if err != nil {
			s.Logger.Error("lookup-stripe-expired-order", zap.String("event-id", event.ID), zap.Error(err))
			http.Error(w, "checkout expiration failed", statusCode)
			return
		}
		if !belongs {
			w.WriteHeader(http.StatusOK)
			return
		}
		expired, err := s.DB.WithContext(r.Context()).ExpirePendingOrderAndReleaseHolds(orderID, session.ID)
		if err != nil {
			s.Logger.Error("expire-stripe-webhook-order", zap.String("event-id", event.ID), zap.String("order-id", orderID), zap.Error(err))
			http.Error(w, "checkout expiration failed", http.StatusInternalServerError)
			return
		}
		if expired && s.Logger != nil {
			s.Logger.Info("stripe-webhook-checkout-expired", zap.String("event-id", event.ID), zap.String("order-id", orderID))
		}

	case stripe.EventTypeAccountUpdated:
		var acct stripe.Account
		if event.Data == nil || json.Unmarshal(event.Data.Raw, &acct) != nil || strings.TrimSpace(acct.ID) == "" {
			http.Error(w, "invalid account payload", http.StatusBadRequest)
			return
		}
		if strings.TrimSpace(event.Account) != "" && event.Account != acct.ID {
			if s.Logger != nil {
				s.Logger.Warn("stripe-webhook-account-event-mismatch",
					zap.String("event-id", event.ID),
					zap.String("event-account", event.Account),
					zap.String("object-account-id", acct.ID),
				)
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		if s.DB == nil {
			http.Error(w, "account refresh failed", http.StatusInternalServerError)
			return
		}
		accountData, err := s.DB.WithContext(r.Context()).GetPaymentAccountByPlatformAccountID(zeni.PaymentPlatformStripeConnect, acct.ID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			w.WriteHeader(http.StatusOK)
			return
		}
		if errors.Is(err, zeni.ErrOnboardingReconciliation) {
			if s.Logger != nil {
				s.Logger.Warn("stripe-webhook-account-reconciliation",
					zap.String("event-id", event.ID),
					zap.String("account-id", acct.ID),
				)
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		if err != nil {
			s.Logger.Error("lookup-stripe-webhook-account", zap.String("event-id", event.ID), zap.Error(err))
			http.Error(w, "account refresh failed", http.StatusInternalServerError)
			return
		}
		if s.StripeSecretKey == "" && s.StripeOnboardingGateway == nil {
			http.Error(w, "webhook unavailable", http.StatusServiceUnavailable)
			return
		}
		_, applied, refreshErr, err := s.refreshPaymentAccountFromStripe(r.Context(), accountData)
		if err != nil {
			if errors.Is(err, zeni.ErrOnboardingReconciliation) {
				if s.Logger != nil {
					s.Logger.Warn("stripe-webhook-account-reconciliation",
						zap.String("event-id", event.ID),
						zap.String("community-id", accountData.CommunityID),
						zap.String("account-id", acct.ID),
					)
				}
				w.WriteHeader(http.StatusOK)
				return
			}
			s.Logger.Error("refresh-stripe-webhook-account",
				zap.String("event-id", event.ID),
				zap.String("community-id", accountData.CommunityID),
				zap.String("refresh-error", refreshErr),
				zap.Error(err),
			)
			http.Error(w, "account refresh failed", http.StatusInternalServerError)
			return
		}
		if !applied {
			if s.Logger != nil {
				s.Logger.Warn("stripe-webhook-account-stale-fence",
					zap.String("event-id", event.ID),
					zap.String("community-id", accountData.CommunityID),
					zap.String("account-id", acct.ID),
				)
			}
			http.Error(w, "account refresh lost verification fence", http.StatusInternalServerError)
			return
		}

	case stripe.EventTypeChargeRefunded:
		var charge struct {
			ID            string            `json:"id"`
			PaymentIntent string            `json:"payment_intent"`
			Metadata      map[string]string `json:"metadata"`
		}
		if event.Data == nil || json.Unmarshal(event.Data.Raw, &charge) != nil || charge.ID == "" {
			http.Error(w, "invalid charge payload", http.StatusBadRequest)
			return
		}
		if s.Logger != nil {
			s.Logger.Warn("stripe-webhook-charge-refunded",
				zap.String("event-id", event.ID),
				zap.String("connected-account", event.Account),
				zap.String("charge-id", charge.ID),
				zap.String("payment-intent-id", charge.PaymentIntent),
				zap.String("order-id", charge.Metadata["order_id"]),
			)
		}

	case stripe.EventTypeChargeDisputeCreated:
		var dispute struct {
			ID            string            `json:"id"`
			Charge        string            `json:"charge"`
			PaymentIntent string            `json:"payment_intent"`
			Metadata      map[string]string `json:"metadata"`
		}
		if event.Data == nil || json.Unmarshal(event.Data.Raw, &dispute) != nil || dispute.ID == "" {
			http.Error(w, "invalid dispute payload", http.StatusBadRequest)
			return
		}
		if s.Logger != nil {
			s.Logger.Warn("stripe-webhook-charge-dispute-created",
				zap.String("event-id", event.ID),
				zap.String("connected-account", event.Account),
				zap.String("dispute-id", dispute.ID),
				zap.String("charge-id", dispute.Charge),
				zap.String("payment-intent-id", dispute.PaymentIntent),
				zap.String("order-id", dispute.Metadata["order_id"]),
			)
		}
	}
	w.WriteHeader(http.StatusOK)
}

func (s *ZenaoServer) orderMatchesWebhookSession(
	ctx context.Context,
	event *stripe.Event,
	session *stripe.CheckoutSession,
	orderID string,
	requireDBSessionMatch bool,
) (bool, int, error) {
	if !requireDBSessionMatch && strings.TrimSpace(event.Account) == "" {
		return true, http.StatusOK, nil
	}
	if s.DB == nil {
		return false, http.StatusInternalServerError, errors.New("database is nil")
	}
	db := s.DB.WithContext(ctx)
	order, err := db.GetOrder(orderID)
	if err != nil {
		return false, http.StatusInternalServerError, err
	}
	if order == nil || order.PaymentSessionID != session.ID {
		return false, http.StatusOK, nil
	}
	if strings.TrimSpace(event.Account) != "" {
		account, err := db.GetOrderPaymentAccount(orderID)
		if err != nil {
			return false, http.StatusInternalServerError, err
		}
		if account == nil || account.PlatformAccountID != event.Account {
			if s.Logger != nil {
				s.Logger.Warn("stripe-webhook-account-mismatch",
					zap.String("event-id", event.ID),
					zap.String("order-id", orderID),
					zap.String("event-account", event.Account),
				)
			}
			return false, http.StatusOK, nil
		}
	}
	return true, http.StatusOK, nil
}
