package zpstripe

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/samouraiworld/zenao/backend/payment"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v84"
)

func TestComputeApplicationFeeMinor(t *testing.T) {
	tests := []struct {
		name       string
		totalMinor int64
		feeBps     int
		expected   int64
	}{
		{name: "zero bps", totalMinor: 2500, feeBps: 0, expected: 0},
		{name: "negative bps", totalMinor: 2500, feeBps: -50, expected: 0},
		{name: "zero total", totalMinor: 0, feeBps: 200, expected: 0},
		{name: "negative total", totalMinor: -100, feeBps: 200, expected: 0},
		{name: "single minor unit clamped to zero", totalMinor: 1, feeBps: 1000, expected: 0},
		{name: "100 bps exact", totalMinor: 2500, feeBps: 100, expected: 25},
		{name: "150 bps half-up down", totalMinor: 1033, feeBps: 150, expected: 15},
		{name: "150 bps exact half rounds up", totalMinor: 1034, feeBps: 150, expected: 16},
		{name: "200 bps exact", totalMinor: 5000, feeBps: 200, expected: 100},
		{name: "ceiling above max clamps to 10%", totalMinor: 10000, feeBps: 5000, expected: 1000},
		{name: "large overflow-safe total", totalMinor: math.MaxInt64 / 2, feeBps: 150, expected: (math.MaxInt64/2)/10000*150 + ((math.MaxInt64/2)%10000*150+5000)/10000},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.expected, ComputeApplicationFeeMinor(tc.totalMinor, tc.feeBps))
		})
	}
}

func TestBuildCheckoutSessionParamsApplicationFee(t *testing.T) {
	input := payment.CheckoutSessionInput{
		EventTitle:        "Zenao Night",
		OrderID:           "ord_123",
		CustomerEmail:     "buyer@example.com",
		Currency:          "EUR",
		Now:               1700000000,
		LineItems:         []payment.LineItem{{Quantity: 2, AmountMinor: 2500}, {Quantity: 1, AmountMinor: 1000}},
		SuccessURL:        "https://zenao.io/success",
		CancelURL:         "https://zenao.io/cancel",
		ProviderAccountID: "acct_seller",
	}

	t.Run("zero fee omits ApplicationFeeAmount", func(t *testing.T) {
		p := NewStripeWithFee("sk_test_zero", 0)
		params, err := p.buildCheckoutSessionParams(input)
		require.NoError(t, err)
		require.Nil(t, params.PaymentIntentData.ApplicationFeeAmount)
		require.Empty(t, params.Metadata["zenao_platform_fee_bps"])
		require.NotNil(t, params.ExpiresAt)
		require.Equal(t, input.Now+int64((35*time.Minute).Seconds()), *params.ExpiresAt)
	})

	t.Run("non-zero fee sets exact ApplicationFeeAmount and metadata", func(t *testing.T) {
		p := NewStripeWithFee("sk_test_fee", 150)
		var captured *stripe.CheckoutSessionParams
		prev := CheckoutSessionNew
		CheckoutSessionNew = func(params *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error) {
			captured = params
			return &stripe.CheckoutSession{ID: "cs_fee", URL: "https://checkout.stripe.com/pay/cs_fee"}, nil
		}
		t.Cleanup(func() { CheckoutSessionNew = prev })

		sess, err := p.CreateCheckoutSession(context.Background(), input)
		require.NoError(t, err)
		require.Equal(t, "cs_fee", sess.ID)
		require.NotNil(t, captured)
		require.NotNil(t, captured.PaymentIntentData.ApplicationFeeAmount)
		// 6000 minor * 150 bps = 90 minor units
		require.Equal(t, int64(90), *captured.PaymentIntentData.ApplicationFeeAmount)
		require.Equal(t, "150", captured.Metadata["zenao_platform_fee_bps"])
		require.Equal(t, "ord_123", captured.Metadata["order_id"])
		require.Equal(t, "ticket_checkout", captured.Metadata["zenao_source"])
		require.NotNil(t, captured.StripeAccount)
		require.Equal(t, "acct_seller", *captured.StripeAccount)

		createParams := toCheckoutSessionCreateParams(captured)
		require.NotNil(t, createParams.PaymentIntentData)
		require.NotNil(t, createParams.PaymentIntentData.ApplicationFeeAmount)
		require.Equal(t, int64(90), *createParams.PaymentIntentData.ApplicationFeeAmount)
		require.Equal(t, "150", createParams.Metadata["zenao_platform_fee_bps"])
		require.Equal(t, "acct_seller", *createParams.StripeAccount)
	})
}

func TestNewStripeWithFeeDoesNotMutateGlobalKey(t *testing.T) {
	old := stripe.Key
	stripe.Key = "sk_test_untouched"
	t.Cleanup(func() { stripe.Key = old })

	provider := NewStripeWithFee("sk_test_isolated_instance", 200)
	require.NotNil(t, provider)
	require.NotNil(t, provider.client)
	require.Equal(t, "sk_test_untouched", stripe.Key)
}
