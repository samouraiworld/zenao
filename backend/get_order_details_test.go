package main

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/samouraiworld/zenao/backend/payment/zpstripe"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v84"
	"go.uber.org/zap"
)

func TestGetOrderDetailsBuyerAccess(t *testing.T) {
	db, _, orderID, sessionID, checkoutAuth := setupPaymentConfirmationFixtureWithAttendees(
		t,
		[]string{"buyer@example.com", "guest@example.com"},
	)

	originalStripeGet := zpstripe.CheckoutSessionGet
	zpstripe.CheckoutSessionGet = func(id string, params *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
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
		AppBaseURL:       "https://zenao.test",
		StripeSecretKey:  "sk_test_123",
		PaymentProviders: testPaymentProviders("sk_test_123"),
	}

	_, err := server.ConfirmTicketPayment(
		context.Background(),
		connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
			OrderId:           orderID,
			CheckoutSessionId: sessionID,
		}),
	)
	require.NoError(t, err)

	resp, err := server.GetOrderDetails(
		context.Background(),
		connect.NewRequest(&zenaov1.GetOrderDetailsRequest{OrderId: orderID}),
	)
	require.NoError(t, err)
	require.NotNil(t, resp.Msg.Order)
	require.Equal(t, orderID, resp.Msg.Order.OrderId)
	require.Equal(t, string(zeni.OrderStatusSuccess), resp.Msg.Order.Status)
	require.Len(t, resp.Msg.Tickets, 2)
}

func TestGetOrderDetailsRejectsNonBuyer(t *testing.T) {
	db, _, orderID, sessionID, checkoutAuth := setupPaymentConfirmationFixtureWithAttendees(
		t,
		[]string{"buyer@example.com"},
	)

	originalStripeGet := zpstripe.CheckoutSessionGet
	zpstripe.CheckoutSessionGet = func(id string, params *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
		return &stripe.CheckoutSession{
			ID:                id,
			Metadata:          map[string]string{"order_id": orderID},
			ClientReferenceID: orderID,
			AmountTotal:       2500,
			Currency:          stripe.CurrencyEUR,
			PaymentStatus:     stripe.CheckoutSessionPaymentStatusPaid,
			PaymentIntent:     &stripe.PaymentIntent{ID: "pi_test_456"},
		}, nil
	}
	t.Cleanup(func() { zpstripe.CheckoutSessionGet = originalStripeGet })

	buyerServer := &ZenaoServer{
		Logger:           zap.NewNop(),
		Auth:             checkoutAuth,
		DB:               db,
		AppBaseURL:       "https://zenao.test",
		StripeSecretKey:  "sk_test_123",
		PaymentProviders: testPaymentProviders("sk_test_123"),
	}

	_, err := buyerServer.ConfirmTicketPayment(
		context.Background(),
		connect.NewRequest(&zenaov1.ConfirmTicketPaymentRequest{
			OrderId:           orderID,
			CheckoutSessionId: sessionID,
		}),
	)
	require.NoError(t, err)

	intruderAuth := &ticketPaymentStubAuth{}
	intruderAuth.user = intruderAuth.ensureAuthUser("intruder@example.com")
	_, err = db.CreateUser(intruderAuth.user.ID)
	require.NoError(t, err)

	intruderServer := &ZenaoServer{
		Logger:           zap.NewNop(),
		Auth:             intruderAuth,
		DB:               db,
		AppBaseURL:       "https://zenao.test",
		StripeSecretKey:  "sk_test_123",
		PaymentProviders: testPaymentProviders("sk_test_123"),
	}

	_, err = intruderServer.GetOrderDetails(
		context.Background(),
		connect.NewRequest(&zenaov1.GetOrderDetailsRequest{OrderId: orderID}),
	)
	require.Error(t, err)
}

func TestGetOrderDetailsTeamActorCanReadBuyerOrder(t *testing.T) {
	db, _, orderID, _, auth := setupPaymentConfirmationFixture(t)
	order, err := db.GetOrder(orderID)
	require.NoError(t, err)
	team, err := db.CreateTeam(order.BuyerID, "Ticket buyers")
	require.NoError(t, err)
	server := &ZenaoServer{DB: db, Auth: auth, Logger: zap.NewNop()}
	req := connect.NewRequest(&zenaov1.GetOrderDetailsRequest{OrderId: orderID})
	req.Header().Set(TeamActorHeader, team.ID)
	resp, err := server.GetOrderDetails(context.Background(), req)
	require.NoError(t, err)
	require.Equal(t, order.BuyerID, resp.Msg.Order.BuyerId)
	require.Equal(t, string(zeni.OrderStatusPending), resp.Msg.Order.Status)
}
