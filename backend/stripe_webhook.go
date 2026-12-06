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
	if strings.TrimSpace(s.StripeWebhookSecret) == "" {
		http.Error(w, "webhook unavailable", http.StatusServiceUnavailable)
		return
	}
	payload, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		http.Error(w, "invalid webhook payload", http.StatusBadRequest)
		return
	}
	event, err := webhook.ConstructEvent(payload, r.Header.Get("Stripe-Signature"), s.StripeWebhookSecret)
	if err != nil {
		http.Error(w, "invalid webhook", http.StatusBadRequest)
		return
	}
	switch event.Type {
	case stripe.EventTypeCheckoutSessionCompleted, stripe.EventTypeCheckoutSessionAsyncPaymentSucceeded:
		var session stripe.CheckoutSession
		if event.Data == nil || json.Unmarshal(event.Data.Raw, &session) != nil || session.ID == "" || session.Metadata["order_id"] == "" {
			http.Error(w, "invalid checkout session", http.StatusBadRequest)
			return
		}
		// Retrieve the session under the order's persisted connected account.
		if _, err := s.confirmAndIssueOrder(r.Context(), session.Metadata["order_id"], session.ID); err != nil {
			s.Logger.Error("confirm-stripe-webhook", zap.String("event-id", event.ID), zap.Error(err))
			http.Error(w, "checkout confirmation failed", http.StatusInternalServerError)
			return
		}
	}
	w.WriteHeader(http.StatusOK)
}
