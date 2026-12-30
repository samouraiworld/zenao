package zpstripe

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/samouraiworld/zenao/backend/payment"
	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/stripe/stripe-go/v84"
)

// MaxPlatformFeeBps caps the configurable platform application fee at 10% (1000 bps).
const MaxPlatformFeeBps = 1000

type Stripe struct {
	client         *stripe.Client
	platformFeeBps int
}

// NewStripe constructs a Stripe provider backed by an isolated stripe.Client
// with no platform fee.
func NewStripe(stripeSecretKey string) *Stripe {
	return NewStripeWithFee(stripeSecretKey, 0)
}

// NewStripeWithFee constructs a Stripe provider backed by an isolated
// stripe.Client and the given platform application fee in basis points.
func NewStripeWithFee(stripeSecretKey string, platformFeeBps int) *Stripe {
	var client *stripe.Client
	if strings.TrimSpace(stripeSecretKey) != "" {
		client = stripe.NewClient(stripeSecretKey)
	}
	return &Stripe{
		client:         client,
		platformFeeBps: platformFeeBps,
	}
}

// ComputeApplicationFeeMinor computes the platform fee in minor currency units
// using overflow-safe half-up rounding against basis points (100 bps = 1%).
func ComputeApplicationFeeMinor(totalMinor int64, feeBps int) int64 {
	if feeBps <= 0 || totalMinor <= 1 {
		return 0
	}
	if feeBps > MaxPlatformFeeBps {
		feeBps = MaxPlatformFeeBps
	}
	q, r := totalMinor/10000, totalMinor%10000
	bps := int64(feeBps)
	fee := q*bps + (r*bps+5000)/10000
	if fee >= totalMinor {
		return totalMinor - 1
	}
	return fee
}

// DefaultHoldTTL returns the Stripe Checkout Session expiry window (35m),
// leaving a 5-minute buffer above Stripe's 30-minute minimum so DB/network
// latency never causes Checkout Session creation to fail. Ticket holds add
// ticketHoldExpiryBuffer (+1m = 36m total).
func (s *Stripe) DefaultHoldTTL() time.Duration {
	return 35 * time.Minute
}

func (s *Stripe) PlatformType() string {
	return zeni.PaymentPlatformStripeConnect
}

func (s *Stripe) CreateCheckoutSession(ctx context.Context, input payment.CheckoutSessionInput) (*payment.CheckoutSession, error) {
	params, err := s.buildCheckoutSessionParams(input)
	if err != nil {
		return nil, err
	}
	params.Context = ctx
	params.AddMetadata("order_id", input.OrderID)
	params.AddMetadata("zenao_source", "ticket_checkout")
	params.PaymentIntentData.AddMetadata("order_id", input.OrderID)
	params.SetIdempotencyKey("checkout-session.order." + input.OrderID)
	params.SetStripeAccount(input.ProviderAccountID)

	var session *stripe.CheckoutSession
	if CheckoutSessionNew != nil {
		session, err = CheckoutSessionNew(params)
	} else {
		if s.client == nil {
			return nil, errors.New("stripe client is not configured")
		}
		session, err = s.client.V1CheckoutSessions.Create(ctx, toCheckoutSessionCreateParams(params))
	}
	if err != nil {
		return nil, err
	}
	if session == nil || session.ID == "" || session.URL == "" {
		return nil, errors.New("incomplete checkout session")
	}
	return &payment.CheckoutSession{
		ID:  session.ID,
		URL: session.URL,
	}, nil
}

func mapStripePaymentStatus(status stripe.CheckoutSessionPaymentStatus) (payment.PaymentStatus, error) {
	switch status {
	case stripe.CheckoutSessionPaymentStatusPaid:
		return payment.PaymentStatusPaid, nil
	case stripe.CheckoutSessionPaymentStatusUnpaid:
		return payment.PaymentStatusUnpaid, nil
	case stripe.CheckoutSessionPaymentStatusNoPaymentRequired:
		return payment.PaymentStatusNoPaymentRequired, nil
	}

	return payment.PaymentStatusUnknown, fmt.Errorf("unknown stripe payment status: %s", status)
}

func (s *Stripe) GetCheckoutSession(ctx context.Context, sessionID string, accountID string) (*payment.CheckoutSessionStatus, error) {
	if strings.TrimSpace(sessionID) == "" {
		return nil, errors.New("checkout session id is required")
	}

	var (
		session *stripe.CheckoutSession
		err     error
	)
	if CheckoutSessionGet != nil {
		params := &stripe.CheckoutSessionParams{}
		params.Context = ctx
		if strings.TrimSpace(accountID) != "" {
			params.SetStripeAccount(accountID)
		}
		session, err = CheckoutSessionGet(sessionID, params)
	} else {
		if s.client == nil {
			return nil, errors.New("stripe client is not configured")
		}
		params := &stripe.CheckoutSessionRetrieveParams{}
		if strings.TrimSpace(accountID) != "" {
			params.SetStripeAccount(accountID)
		}
		session, err = s.client.V1CheckoutSessions.Retrieve(ctx, sessionID, params)
	}
	if err != nil {
		return nil, err
	}
	if session == nil {
		return nil, errors.New("stripe session is nil")
	}

	if session.ID != sessionID {
		return nil, errors.New("checkout session mismatch")
	}

	intentID := ""
	if session.PaymentIntent != nil {
		intentID = session.PaymentIntent.ID
	}

	paymentStatus, err := mapStripePaymentStatus(session.PaymentStatus)
	if err != nil {
		return nil, err
	}

	return &payment.CheckoutSessionStatus{
		OrderID:           session.Metadata["order_id"],
		ClientReferenceID: session.ClientReferenceID,
		AmountTotal:       session.AmountTotal,
		Currency:          string(session.Currency),
		PaymentStatus:     paymentStatus,
		PaymentIntentID:   intentID,
	}, nil
}

func (s *Stripe) CheckPaymentStatus(orderID string) (zeni.OrderStatus, error) {
	if strings.TrimSpace(orderID) == "" {
		return "", errors.New("order id is required")
	}
	return zeni.OrderStatusPending, errors.New("check payment status not implemented")
}

func (s *Stripe) buildCheckoutSessionParams(input payment.CheckoutSessionInput) (*stripe.CheckoutSessionParams, error) {
	currency := strings.ToLower(strings.TrimSpace(input.Currency))
	checkoutLineItems := make([]*stripe.CheckoutSessionLineItemParams, 0, len(input.LineItems))
	var totalMinor int64
	for _, item := range input.LineItems {
		if item.AmountMinor > 0 && item.Quantity > 0 {
			qty := int64(item.Quantity)
			if item.AmountMinor > math.MaxInt64/qty || item.AmountMinor*qty > math.MaxInt64-totalMinor {
				return nil, errors.New("checkout total overflows int64")
			}
			totalMinor += item.AmountMinor * qty
		}
		checkoutLineItems = append(checkoutLineItems, &stripe.CheckoutSessionLineItemParams{
			Quantity: stripe.Int64(int64(item.Quantity)),
			PriceData: &stripe.CheckoutSessionLineItemPriceDataParams{
				Currency:   stripe.String(currency),
				UnitAmount: stripe.Int64(item.AmountMinor),
				ProductData: &stripe.CheckoutSessionLineItemPriceDataProductDataParams{
					Name: stripe.String(fmt.Sprintf("Ticket: %s", input.EventTitle)),
				},
			},
		})
	}
	piData := &stripe.CheckoutSessionPaymentIntentDataParams{}
	params := &stripe.CheckoutSessionParams{
		Mode:              stripe.String(string(stripe.CheckoutSessionModePayment)),
		SuccessURL:        stripe.String(input.SuccessURL),
		CancelURL:         stripe.String(input.CancelURL),
		ClientReferenceID: stripe.String(input.OrderID),
		CustomerEmail:     stripe.String(input.CustomerEmail),
		ExpiresAt:         stripe.Int64(input.Now + int64(s.DefaultHoldTTL().Seconds())),
		PaymentIntentData: piData,
		LineItems:         checkoutLineItems,
	}
	if fee := ComputeApplicationFeeMinor(totalMinor, s.platformFeeBps); fee > 0 {
		piData.ApplicationFeeAmount = stripe.Int64(fee)
		params.AddMetadata("zenao_platform_fee_bps", strconv.Itoa(s.platformFeeBps))
	}
	return params, nil
}

func toCheckoutSessionCreateParams(params *stripe.CheckoutSessionParams) *stripe.CheckoutSessionCreateParams {
	lineItems := make([]*stripe.CheckoutSessionCreateLineItemParams, 0, len(params.LineItems))
	for _, item := range params.LineItems {
		if item == nil {
			continue
		}
		var priceData *stripe.CheckoutSessionCreateLineItemPriceDataParams
		if item.PriceData != nil {
			var productData *stripe.CheckoutSessionCreateLineItemPriceDataProductDataParams
			if item.PriceData.ProductData != nil {
				productData = &stripe.CheckoutSessionCreateLineItemPriceDataProductDataParams{
					Name: item.PriceData.ProductData.Name,
				}
			}
			priceData = &stripe.CheckoutSessionCreateLineItemPriceDataParams{
				Currency:    item.PriceData.Currency,
				UnitAmount:  item.PriceData.UnitAmount,
				ProductData: productData,
			}
		}
		lineItems = append(lineItems, &stripe.CheckoutSessionCreateLineItemParams{
			Quantity:  item.Quantity,
			PriceData: priceData,
		})
	}
	var piData *stripe.CheckoutSessionCreatePaymentIntentDataParams
	if params.PaymentIntentData != nil {
		piData = &stripe.CheckoutSessionCreatePaymentIntentDataParams{
			ApplicationFeeAmount: params.PaymentIntentData.ApplicationFeeAmount,
			Metadata:             params.PaymentIntentData.Metadata,
		}
	}
	out := &stripe.CheckoutSessionCreateParams{
		Params:            params.Params,
		Mode:              params.Mode,
		SuccessURL:        params.SuccessURL,
		CancelURL:         params.CancelURL,
		ClientReferenceID: params.ClientReferenceID,
		CustomerEmail:     params.CustomerEmail,
		ExpiresAt:         params.ExpiresAt,
		Metadata:          params.Metadata,
		PaymentIntentData: piData,
		LineItems:         lineItems,
	}
	return out
}

// CheckoutSessionNew and CheckoutSessionGet allow unit tests to intercept Stripe
// Checkout Session calls without performing network I/O or mutating stripe.Key.
var CheckoutSessionNew func(params *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error)
var CheckoutSessionGet func(id string, params *stripe.CheckoutSessionParams) (*stripe.CheckoutSession, error)
var _ payment.Payment = (*Stripe)(nil)
