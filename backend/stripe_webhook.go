package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/stripe/stripe-go/v84"
	"github.com/stripe/stripe-go/v84/webhook"
	"go.uber.org/zap"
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
		if session.Metadata["zenao_source"] != "ticket_checkout" {
			if s.DB == nil {
				http.Error(w, "checkout confirmation failed", http.StatusInternalServerError)
				return
			}
			order, err := s.DB.WithContext(r.Context()).GetOrder(orderID)
			if err != nil {
				s.Logger.Error("lookup-stripe-webhook-order", zap.String("event-id", event.ID), zap.Error(err))
				http.Error(w, "checkout confirmation failed", http.StatusInternalServerError)
				return
			}
			if order == nil || order.PaymentSessionID != session.ID {
				w.WriteHeader(http.StatusOK)
				return
			}
		}
		// Retrieve the session under the order's persisted connected account.
		if _, err := s.confirmAndIssueOrder(r.Context(), orderID, session.ID); err != nil {
			s.Logger.Error("confirm-stripe-webhook", zap.String("event-id", event.ID), zap.Error(err))
			http.Error(w, "checkout confirmation failed", http.StatusInternalServerError)
			return
		}
	}
	w.WriteHeader(http.StatusOK)
}
