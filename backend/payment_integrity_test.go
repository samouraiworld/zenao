package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/samouraiworld/zenao/backend/payment/zpstripe"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v84"
	"github.com/stripe/stripe-go/v84/webhook"
	"go.uber.org/zap"
)

func testCheckoutRequest(eventID, priceID, email string) *connect.Request[zenaov1.StartTicketPaymentRequest] {
	return connect.NewRequest(&zenaov1.StartTicketPaymentRequest{
		EventId: eventID, SuccessPath: "/success", CancelPath: "/cancel",
		LineItems: []*zenaov1.StartTicketPaymentLineItem{{PriceId: priceID, AttendeeEmail: email}},
	})
}

func TestCheckoutLastSeat(t *testing.T) {
	db, sqlDB, orderID, _, auth := setupPaymentConfirmationFixture(t)
	eventID := fetchEventIDForOrder(t, sqlDB, orderID)
	groups, err := db.GetPriceGroupsByEvent(eventID)
	require.NoError(t, err)
	_, err = sqlDB.Exec("UPDATE events SET capacity = 1 WHERE id = ?", eventID)
	require.NoError(t, err)
	require.NoError(t, db.DeleteTicketHoldsByOrderID(orderID))

	server := &ZenaoServer{DB: db, Auth: auth, Logger: zap.NewNop(), PaidEventsEnabled: true, AppBaseURL: "https://example.com", PaymentProviders: testPaymentProviders("sk_test")}
	start := make(chan struct{})
	results := make(chan error, 10)
	// Resolve identities up front so the race is between inventory reservations.
	for i := 0; i < cap(results); i++ {
		email := fmt.Sprintf("seat%d@example.com", i)
		_, err := db.CreateGuestUser(email)
		require.NoError(t, err)
		go func() {
			<-start
			_, err := server.StartTicketPayment(context.Background(), testCheckoutRequest(eventID, groups[0].Prices[0].ID, email))
			results <- err
		}()
	}
	close(start)
	succeeded := 0
	for i := 0; i < cap(results); i++ {
		if err := <-results; err == nil {
			succeeded++
		} else {
			require.ErrorContains(t, err, "sold out")
		}
	}
	require.Equal(t, 1, succeeded)
	held, err := db.CountActiveTicketHolds(eventID, "", time.Now().Unix())
	require.NoError(t, err)
	require.Equal(t, uint32(1), held)
	sold, err := db.CountEventSoldTickets(eventID, "")
	require.NoError(t, err)
	require.Zero(t, sold)
}

func TestCheckoutCapacityIncludesOtherGroups(t *testing.T) {
	db, sqlDB, orderID, _, auth := setupPaymentConfirmationFixture(t)
	eventID := fetchEventIDForOrder(t, sqlDB, orderID)
	_, err := sqlDB.Exec("UPDATE events SET capacity = 1 WHERE id = ?", eventID)
	require.NoError(t, err)
	account, err := db.GetOrderPaymentAccount(orderID)
	require.NoError(t, err)
	group, err := db.CreatePriceGroup(eventID, 5)
	require.NoError(t, err)
	price, err := db.CreatePrice(account, &zeni.Price{PriceGroupID: group.ID, PaymentAccountID: account.ID, AmountMinor: 5000, CurrencyCode: "EUR"})
	require.NoError(t, err)
	server := &ZenaoServer{DB: db, Auth: auth, Logger: zap.NewNop(), PaidEventsEnabled: true, AppBaseURL: "https://example.com", PaymentProviders: testPaymentProviders("sk_test")}
	req := testCheckoutRequest(eventID, price.ID, "second@example.com")
	_, err = server.StartTicketPayment(context.Background(), req)
	require.ErrorContains(t, err, "sold out")
	held, err := db.CountActiveTicketHolds(eventID, group.ID, time.Now().Unix())
	require.NoError(t, err)
	require.Zero(t, held)
}

func TestCheckoutOrdersAreImmutable(t *testing.T) {
	db, sqlDB, orderID, _, auth := setupPaymentConfirmationFixture(t)
	eventID := fetchEventIDForOrder(t, sqlDB, orderID)
	groups, err := db.GetPriceGroupsByEvent(eventID)
	require.NoError(t, err)
	price := groups[0].Prices[0]
	server := &ZenaoServer{DB: db, Auth: auth, Logger: zap.NewNop(), PaidEventsEnabled: true, AppBaseURL: "https://example.com", PaymentProviders: testPaymentProviders("sk_test")}
	account := price.PaymentAccount
	other, err := db.CreatePrice(account, &zeni.Price{PriceGroupID: price.PriceGroupID, PaymentAccountID: account.ID, AmountMinor: 7500, CurrencyCode: "USD"})
	require.NoError(t, err)
	originalNew := zpstripe.CheckoutSessionNew
	originalGet := zpstripe.CheckoutSessionGet
	t.Cleanup(func() {
		zpstripe.CheckoutSessionNew = originalNew
		zpstripe.CheckoutSessionGet = originalGet
	})
	var seq int
	zpstripe.CheckoutSessionNew = func(p *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
		require.Equal(t, "ticket_checkout", p.Metadata["zenao_source"])
		seq++
		return &stripe.CheckoutSession{ID: fmt.Sprintf("cs_immut_%d", seq), URL: fmt.Sprintf("https://checkout.stripe.test/%d", seq)}, nil
	}
	sessions := map[string]*stripe.CheckoutSession{}
	zpstripe.CheckoutSessionGet = func(id string, _ *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
		sess, ok := sessions[id]
		require.True(t, ok, "unexpected session lookup %s", id)
		return sess, nil
	}
	for _, guest := range []bool{false, true} {
		prefix := "auth"
		if guest {
			auth.user = nil
			prefix = "guest"
		}
		firstEmail := prefix + "1@example.com"
		secondEmail := prefix + "2@example.com"
		first, err := server.StartTicketPayment(context.Background(), testCheckoutRequest(eventID, price.ID, firstEmail))
		require.NoError(t, err)
		// Same attendee cannot hold two overlapping checkouts for the same event.
		_, err = server.StartTicketPayment(context.Background(), testCheckoutRequest(eventID, other.ID, firstEmail))
		require.ErrorContains(t, err, "active checkout reservation")
		second, err := server.StartTicketPayment(context.Background(), testCheckoutRequest(eventID, other.ID, secondEmail))
		require.NoError(t, err)
		require.NotEqual(t, first.Msg.OrderId, second.Msg.OrderId)
		for _, tc := range []struct {
			id    string
			price *zeni.Price
		}{{first.Msg.OrderId, price}, {second.Msg.OrderId, other}} {
			order, err := db.GetOrder(tc.id)
			require.NoError(t, err)
			require.Equal(t, tc.price.CurrencyCode, order.CurrencyCode)
			require.Equal(t, tc.price.AmountMinor, order.AmountMinor)
			attendees, err := db.GetOrderAttendees(tc.id)
			require.NoError(t, err)
			require.Len(t, attendees, 1)
			require.Equal(t, tc.price.ID, attendees[0].PriceID)
			sessions[order.PaymentSessionID] = &stripe.CheckoutSession{
				ID:                order.PaymentSessionID,
				Metadata:          map[string]string{"order_id": order.ID},
				ClientReferenceID: order.ID,
				Currency:          stripe.Currency(strings.ToLower(tc.price.CurrencyCode)),
				AmountTotal:       tc.price.AmountMinor,
				PaymentStatus:     stripe.CheckoutSessionPaymentStatusPaid,
				PaymentIntent:     &stripe.PaymentIntent{ID: "pi_" + order.PaymentSessionID},
			}
		}
		for _, id := range []string{first.Msg.OrderId, second.Msg.OrderId} {
			order, err := db.GetOrder(id)
			require.NoError(t, err)
			_, err = server.confirmAndIssueOrder(context.Background(), id, order.PaymentSessionID)
			require.NoError(t, err)
			updated, err := db.GetOrder(id)
			require.NoError(t, err)
			require.Equal(t, zeni.OrderStatusSuccess, updated.Status)
			require.Equal(t, zeni.TicketIssueStatusIssued, updated.TicketIssueStatus)
			tickets, err := db.GetOrderTickets(id)
			require.NoError(t, err)
			require.Len(t, tickets, 1)
		}
	}
	// Once an unpaid hold expires, a replacement checkout reserves the attendee and late confirmation of the stale order cannot steal it.
	staleOrder, err := server.StartTicketPayment(context.Background(), testCheckoutRequest(eventID, price.ID, "retry@example.com"))
	require.NoError(t, err)
	staleRec, err := db.GetOrder(staleOrder.Msg.OrderId)
	require.NoError(t, err)
	_, err = sqlDB.Exec("UPDATE ticket_holds SET expires_at = 0 WHERE order_id = ?", staleRec.ID)
	require.NoError(t, err)
	replacementOrder, err := server.StartTicketPayment(context.Background(), testCheckoutRequest(eventID, other.ID, "retry@example.com"))
	require.NoError(t, err)
	replacementRec, err := db.GetOrder(replacementOrder.Msg.OrderId)
	require.NoError(t, err)
	sessions[staleRec.PaymentSessionID] = &stripe.CheckoutSession{
		ID:                staleRec.PaymentSessionID,
		Metadata:          map[string]string{"order_id": staleRec.ID},
		ClientReferenceID: staleRec.ID,
		Currency:          stripe.CurrencyEUR,
		AmountTotal:       price.AmountMinor,
		PaymentStatus:     stripe.CheckoutSessionPaymentStatusPaid,
		PaymentIntent:     &stripe.PaymentIntent{ID: "pi_" + staleRec.PaymentSessionID},
	}
	sessions[replacementRec.PaymentSessionID] = &stripe.CheckoutSession{
		ID:                replacementRec.PaymentSessionID,
		Metadata:          map[string]string{"order_id": replacementRec.ID},
		ClientReferenceID: replacementRec.ID,
		Currency:          stripe.CurrencyUSD,
		AmountTotal:       other.AmountMinor,
		PaymentStatus:     stripe.CheckoutSessionPaymentStatusPaid,
		PaymentIntent:     &stripe.PaymentIntent{ID: "pi_" + replacementRec.PaymentSessionID},
	}
	_, err = server.confirmAndIssueOrder(context.Background(), staleRec.ID, staleRec.PaymentSessionID)
	require.ErrorContains(t, err, "active checkout reservation")
	failedStale, err := db.GetOrder(staleRec.ID)
	require.NoError(t, err)
	require.Equal(t, zeni.OrderStatusSuccess, failedStale.Status)
	require.Equal(t, zeni.TicketIssueStatusFailed, failedStale.TicketIssueStatus)
	_, err = server.confirmAndIssueOrder(context.Background(), replacementRec.ID, replacementRec.PaymentSessionID)
	require.NoError(t, err)
	issuedReplacement, err := db.GetOrder(replacementRec.ID)
	require.NoError(t, err)
	require.Equal(t, zeni.OrderStatusSuccess, issuedReplacement.Status)
	require.Equal(t, zeni.TicketIssueStatusIssued, issuedReplacement.TicketIssueStatus)
	// A stale failure update cannot overwrite an already issued order.
	require.NoError(t, db.UpdateOrderTicketIssue(replacementRec.ID, zeni.TicketIssueStatusFailed, "stale failure"))
	stillIssued, err := db.GetOrder(replacementRec.ID)
	require.NoError(t, err)
	require.Equal(t, zeni.TicketIssueStatusIssued, stillIssued.TicketIssueStatus)
}

func TestConfirmRejectsSessionMismatch(t *testing.T) {
	db, sqlDB, orderID, sessionID, auth := setupPaymentConfirmationFixture(t)
	server := &ZenaoServer{DB: db, Auth: auth, Logger: zap.NewNop(), PaymentProviders: testPaymentProviders("sk_test")}
	original := zpstripe.CheckoutSessionGet
	t.Cleanup(func() { zpstripe.CheckoutSessionGet = original })
	for _, tc := range []struct {
		name, metadata, reference, currency string
		amount                              int64
	}{
		{"lower priced session", orderID, orderID, "eur", 100},
		{"currency", orderID, orderID, "usd", 2500},
		{"different order", "another-order", orderID, "eur", 2500},
		{"missing order", "", orderID, "eur", 2500},
		{"different reference", orderID, "another-order", "eur", 2500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			zpstripe.CheckoutSessionGet = func(id string, _ *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
				return &stripe.CheckoutSession{ID: id, PaymentStatus: stripe.CheckoutSessionPaymentStatusPaid, AmountTotal: tc.amount, Metadata: map[string]string{"order_id": tc.metadata}, ClientReferenceID: tc.reference, Currency: stripe.Currency(tc.currency)}, nil
			}
			_, err := server.confirmAndIssueOrder(context.Background(), orderID, sessionID)
			require.Error(t, err)
			order, err := db.GetOrder(orderID)
			require.NoError(t, err)
			require.Equal(t, zeni.OrderStatusPending, order.Status)
			require.Nil(t, order.ConfirmedAt)
			tickets, err := db.GetOrderTickets(orderID)
			require.NoError(t, err)
			require.Empty(t, tickets)
		})
	}
	// Even a session matching the order header must match the attendee snapshot.
	_, err := sqlDB.Exec("UPDATE order_attendees SET amount_minor = amount_minor + 1 WHERE order_id = ?", orderID)
	require.NoError(t, err)
	zpstripe.CheckoutSessionGet = func(id string, _ *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
		return &stripe.CheckoutSession{ID: id, PaymentStatus: stripe.CheckoutSessionPaymentStatusPaid, AmountTotal: 2500, Metadata: map[string]string{"order_id": orderID}, Currency: stripe.CurrencyEUR}, nil
	}
	_, err = server.confirmAndIssueOrder(context.Background(), orderID, sessionID)
	require.ErrorContains(t, err, "checkout amount mismatch")
	_, err = server.confirmAndIssueOrder(context.Background(), orderID, "other-session")
	require.ErrorContains(t, err, "checkout session mismatch")
	_, err = sqlDB.Exec("UPDATE orders SET payment_session_id = NULL WHERE id = ?", orderID)
	require.NoError(t, err)
	_, err = server.confirmAndIssueOrder(context.Background(), orderID, sessionID)
	require.ErrorContains(t, err, "no checkout session")
}

func TestStripeWebhook(t *testing.T) {
	db, _, orderID, sessionID, auth := setupPaymentConfirmationFixture(t)
	server := &ZenaoServer{DB: db, Auth: auth, Logger: zap.NewNop(), PaymentProviders: testPaymentProviders("sk_test")}
	payload, err := json.Marshal(map[string]any{
		"id": "evt_fixture", "object": "event", "type": "checkout.session.completed", "api_version": stripe.APIVersion,
		"data": map[string]any{"object": map[string]any{"id": sessionID, "metadata": map[string]string{"order_id": orderID}}},
	})
	require.NoError(t, err)
	const secret = "whsec_fixture"
	header := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: payload, Secret: secret}).Header
	post := func(signature string) int {
		req := httptest.NewRequest(http.MethodPost, "/webhooks/stripe", bytes.NewReader(payload))
		req.Header.Set("Stripe-Signature", signature)
		res := httptest.NewRecorder()
		server.handleStripeWebhook(res, req)
		return res.Code
	}
	require.Equal(t, http.StatusServiceUnavailable, post(header))
	server.StripeWebhookSecret = secret
	require.Equal(t, http.StatusBadRequest, post("invalid"))
	order, err := db.GetOrder(orderID)
	require.NoError(t, err)
	require.Nil(t, order.ConfirmedAt)
	original := zpstripe.CheckoutSessionGet
	t.Cleanup(func() { zpstripe.CheckoutSessionGet = original })
	zpstripe.CheckoutSessionGet = func(id string, p *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
		require.Equal(t, sessionID, id)
		require.Equal(t, "acct_123", *p.StripeAccount)
		require.NotNil(t, p.Context)
		return &stripe.CheckoutSession{ID: id, Metadata: map[string]string{"order_id": orderID}, Currency: stripe.CurrencyEUR, AmountTotal: 2500, PaymentStatus: stripe.CheckoutSessionPaymentStatusPaid}, nil
	}
	for i := 0; i < 2; i++ {
		require.Equal(t, http.StatusOK, post(header))
	}
	order, err = db.GetOrder(orderID)
	require.NoError(t, err)
	require.Equal(t, zeni.OrderStatusSuccess, order.Status)
	require.Equal(t, zeni.TicketIssueStatusIssued, order.TicketIssueStatus)
	tickets, err := db.GetOrderTickets(orderID)
	require.NoError(t, err)
	require.Len(t, tickets, 1)
}

func TestConfirmRechecksCapacityAfterHoldExpires(t *testing.T) {
	db, sqlDB, orderID, sessionID, auth := setupPaymentConfirmationFixture(t)
	eventID := fetchEventIDForOrder(t, sqlDB, orderID)
	groups, err := db.GetPriceGroupsByEvent(eventID)
	require.NoError(t, err)
	_, err = sqlDB.Exec("UPDATE events SET capacity = 1 WHERE id = ?", eventID)
	require.NoError(t, err)
	_, err = sqlDB.Exec("UPDATE ticket_holds SET expires_at = 0 WHERE order_id = ?", orderID)
	require.NoError(t, err)
	server := &ZenaoServer{DB: db, Auth: auth, Logger: zap.NewNop(), PaidEventsEnabled: true, AppBaseURL: "https://example.com", PaymentProviders: testPaymentProviders("sk_test")}
	_, err = server.StartTicketPayment(context.Background(), testCheckoutRequest(eventID, groups[0].Prices[0].ID, "next@example.com"))
	require.NoError(t, err)
	original := zpstripe.CheckoutSessionGet
	t.Cleanup(func() { zpstripe.CheckoutSessionGet = original })
	zpstripe.CheckoutSessionGet = func(id string, _ *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
		return &stripe.CheckoutSession{
			ID:            id,
			Metadata:      map[string]string{"order_id": orderID},
			Currency:      stripe.CurrencyEUR,
			AmountTotal:   2500,
			PaymentStatus: stripe.CheckoutSessionPaymentStatusPaid,
			PaymentIntent: &stripe.PaymentIntent{ID: "pi_expired_hold"},
		}, nil
	}
	_, err = server.confirmAndIssueOrder(context.Background(), orderID, sessionID)
	require.ErrorContains(t, err, "sold out")
	updated, err := db.GetOrder(orderID)
	require.NoError(t, err)
	require.Equal(t, zeni.OrderStatusSuccess, updated.Status)
	require.Equal(t, "pi_expired_hold", updated.PaymentIntentID)
	require.NotNil(t, updated.ConfirmedAt)
	require.Equal(t, zeni.TicketIssueStatusFailed, updated.TicketIssueStatus)
	require.Contains(t, updated.TicketIssueError, "sold out")
	tickets, err := db.GetOrderTickets(orderID)
	require.NoError(t, err)
	require.Empty(t, tickets)
	held, err := db.CountActiveTicketHolds(eventID, "", time.Now().Unix())
	require.NoError(t, err)
	require.Equal(t, uint32(1), held)
}

func TestCheckoutFeatureAndVerificationGates(t *testing.T) {
	db, sqlDB, orderID, _, auth := setupPaymentConfirmationFixture(t)
	eventID := fetchEventIDForOrder(t, sqlDB, orderID)
	groups, err := db.GetPriceGroupsByEvent(eventID)
	require.NoError(t, err)
	price := groups[0].Prices[0]
	server := &ZenaoServer{DB: db, Auth: auth, Logger: zap.NewNop(), AppBaseURL: "https://example.com"}
	req := testCheckoutRequest(eventID, price.ID, "buyer@example.com")
	_, err = server.StartTicketPayment(context.Background(), req)
	require.ErrorContains(t, err, "paid events are disabled")
	_, err = server.StartCommunityStripeOnboarding(context.Background(), connect.NewRequest(&zenaov1.StartCommunityStripeOnboardingRequest{}))
	require.ErrorContains(t, err, "paid events are disabled")
	event, err := db.GetEvent(eventID)
	require.NoError(t, err)
	prices := []*zenaov1.EventPriceGroup{{Prices: []*zenaov1.EventPrice{{AmountMinor: 2500, CurrencyCode: "EUR"}}}}
	_, err = server.CreateEvent(context.Background(), connect.NewRequest(&zenaov1.CreateEventRequest{
		Title: event.Title, Description: event.Description, Location: event.Location, ImageUri: event.ImageURI,
		StartDate: 1, EndDate: 2, Capacity: 10, PricesGroups: prices,
	}))
	require.ErrorContains(t, err, "paid events are disabled")
	_, err = server.EditEvent(context.Background(), connect.NewRequest(&zenaov1.EditEventRequest{
		EventId: eventID, Title: event.Title, Description: event.Description, Location: event.Location, ImageUri: event.ImageURI,
		StartDate: 1, EndDate: 2, Capacity: 10, PricesGroups: prices,
	}))
	require.ErrorContains(t, err, "paid events are disabled")
	server.PaidEventsEnabled = true
	_, err = sqlDB.Exec("UPDATE payment_accounts SET verification_state = ? WHERE id = ?", zeni.PaymentVerificationStatePending, price.PaymentAccountID)
	require.NoError(t, err)
	_, err = server.StartTicketPayment(context.Background(), req)
	require.ErrorContains(t, err, "payment account is not verified")

	tooMany := make([]*zenaov1.StartTicketPaymentLineItem, maxCheckoutLineItems+1)
	for i := range tooMany {
		tooMany[i] = &zenaov1.StartTicketPaymentLineItem{PriceId: price.ID, AttendeeEmail: "buyer@example.com"}
	}
	_, err = server.StartTicketPayment(context.Background(), connect.NewRequest(&zenaov1.StartTicketPaymentRequest{
		EventId: eventID, LineItems: tooMany, SuccessPath: "/ok", CancelPath: "/cancel",
	}))
	require.ErrorContains(t, err, "cannot exceed")
}

func TestStripeWebhookMaintenanceAPIVersionAndNonOrderNoop(t *testing.T) {
	const secret = "whsec_fixture"
	db, _, _, _, auth := setupPaymentConfirmationFixture(t)
	server := &ZenaoServer{DB: db, Auth: auth, Logger: zap.NewNop(), StripeWebhookSecret: secret, Maintenance: true}
	otherPayload, err := json.Marshal(map[string]any{
		"id": "evt_other", "object": "event", "type": "checkout.session.completed", "api_version": "2020-08-27",
		"data": map[string]any{"object": map[string]any{"id": "cs_external", "metadata": map[string]string{}}},
	})
	require.NoError(t, err)
	foreignOrderPayload, err := json.Marshal(map[string]any{
		"id": "evt_foreign", "object": "event", "type": "checkout.session.completed", "api_version": "2020-08-27",
		"data": map[string]any{"object": map[string]any{"id": "cs_foreign", "metadata": map[string]string{"order_id": "foreign-order"}}},
	})
	require.NoError(t, err)
	post := func(payload []byte) int {
		header := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: payload, Secret: secret}).Header
		req := httptest.NewRequest(http.MethodPost, "/webhooks/stripe", bytes.NewReader(payload))
		req.Header.Set("Stripe-Signature", header)
		res := httptest.NewRecorder()
		server.handleStripeWebhook(res, req)
		return res.Code
	}
	require.Equal(t, http.StatusServiceUnavailable, post(otherPayload))
	server.Maintenance = false
	require.Equal(t, http.StatusOK, post(otherPayload))
	require.Equal(t, http.StatusOK, post(foreignOrderPayload))
}
