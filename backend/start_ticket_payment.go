package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/samouraiworld/zenao/backend/payment"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"go.uber.org/zap"
)

const (
	ticketHoldExpiryBuffer = time.Minute
)

type checkoutCartRow struct {
	price      *zeni.Price
	priceGroup *zeni.PriceGroup
	quantity   uint32
	emails     []string
}

type checkoutCart struct {
	rows           map[string]*checkoutCartRow
	currencyCode   string
	paymentAccount *zeni.PaymentAccount
	totalAmount    int64
}

func (s *ZenaoServer) StartTicketPayment(
	ctx context.Context,
	req *connect.Request[zenaov1.StartTicketPaymentRequest],
) (*connect.Response[zenaov1.StartTicketPaymentResponse], error) {
	if !s.PaidEventsEnabled {
		return nil, errors.New("paid events are disabled")
	}
	actor, err := s.GetOptionalActor(ctx, req.Header())
	if err != nil {
		return nil, err
	}

	if err := validateStartTicketPaymentRequest(s, req); err != nil {
		return nil, err
	}
	parsedEventID, err := parsePositiveEventID(req.Msg.EventId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	eventID := strconv.FormatUint(parsedEventID, 10)

	emails := make([]string, len(req.Msg.LineItems))
	for i, item := range req.Msg.LineItems {
		if item == nil {
			return nil, errors.New("checkout line item is nil")
		}
		email := strings.ToLower(strings.TrimSpace(item.AttendeeEmail))
		if err := validateEmailAddress(email); err != nil {
			return nil, err
		}
		emails[i] = email
	}

	// Verify event existence and guarded-event password ONCE strictly outside
	// any DB write transaction (and before inserting DB guest users).
	initialEvt, err := s.DB.WithContext(ctx).GetEvent(eventID)
	if err != nil {
		return nil, err
	}
	if initialEvt == nil {
		return nil, errors.New("event not found")
	}
	if initialEvt.PasswordHash != "" {
		if req.Msg.Password == "" {
			return nil, errors.New("invalid password")
		}
		valid, err := s.verifyEventPassword(ctx, req.Header(), req.Peer().Addr, initialEvt.ID, initialEvt.PasswordHash, req.Msg.Password)
		if err != nil {
			return nil, err
		}
		if !valid {
			return nil, errors.New("invalid password")
		}
	}

	attendeesUsers, err := s.EnsureUsersFromEmails(ctx, emails)
	if err != nil {
		return nil, err
	}
	buyerEmail := emails[0]
	buyerID, err := resolveBuyerID(actor, attendeesUsers, buyerEmail)
	if err != nil {
		return nil, err
	}
	nowUnix := time.Now().Unix()
	var (
		evt             *zeni.Event
		createdOrder    *zeni.Order
		paymentProvider payment.Payment
		cart            *checkoutCart
		ok              bool
	)

	if err := s.DB.TxWithSpan(ctx, "db.StartTicketPayment", func(tx zeni.DB) error {
		// Acquire the SQLite write lock before reading inventory.
		if err := tx.DeleteExpiredTicketHolds(eventID, nowUnix); err != nil {
			return err
		}

		priceGroups, err := tx.GetPriceGroupsByEvent(eventID)
		if err != nil {
			return err
		}

		priceMap := mapPricesFromGroups(priceGroups)
		priceGroupsMap := mapPriceGroups(priceGroups)

		cart, err = buildCheckoutCart(req.Msg.LineItems, priceMap, priceGroupsMap)
		if err != nil {
			return err
		}

		evt, err = tx.GetEvent(eventID)
		if err != nil {
			return err
		}
		if evt == nil {
			return errors.New("event not found")
		}
		if evt.PasswordHash != initialEvt.PasswordHash {
			return errors.New("event password changed, please retry")
		}

		evtCommunity, err := tx.GetEventCommunity(evt.ID)
		if err != nil {
			return err
		}
		if evtCommunity == nil || cart.paymentAccount == nil || cart.paymentAccount.CommunityID != evtCommunity.ID {
			return errors.New("payment account does not belong to the event community")
		}

		paymentProvider, ok = s.PaymentProviders[cart.paymentAccount.PlatformType]
		if !ok {
			return errors.New("payment provider not found")
		}

		quantityByGroup := map[string]int{}
		for _, row := range cart.rows {
			quantityByGroup[row.priceGroup.ID] += int(row.quantity)
		}
		if err := ensureTicketCapacity(tx, evt, priceGroupsMap, quantityByGroup, nowUnix, "", true); err != nil {
			return err
		}

		orderAttendees, err := createOrderAttendeesFromCart(cart, attendeesUsers, nowUnix)
		if err != nil {
			return err
		}

		userIDs := make([]string, len(orderAttendees))
		seenUsers := make(map[string]struct{}, len(orderAttendees))
		for i, attendee := range orderAttendees {
			if _, dup := seenUsers[attendee.UserID]; dup {
				return errors.New("duplicate attendee in checkout")
			}
			seenUsers[attendee.UserID] = struct{}{}
			userIDs[i] = attendee.UserID
		}
		hasTickets, err := tx.EventHasTicketsForUsers(evt.ID, userIDs)
		if err != nil {
			return err
		}
		if hasTickets {
			return errors.New("attendee already has a ticket for this event")
		}
		hasActiveReservations, err := tx.EventHasActiveReservationsForUsers(evt.ID, userIDs, nowUnix, "")
		if err != nil {
			return err
		}
		if hasActiveReservations {
			return errors.New("attendee already has an active checkout reservation for this event")
		}

		createdOrder, err = tx.CreateOrder(&zeni.Order{
			CreatedAt:        nowUnix,
			EventID:          evt.ID,
			BuyerID:          buyerID,
			CurrencyCode:     strings.ToUpper(strings.TrimSpace(cart.currencyCode)),
			AmountMinor:      cart.totalAmount,
			Status:           zeni.OrderStatusPending,
			PaymentProvider:  paymentProvider.PlatformType(),
			PaymentAccountID: cart.paymentAccount.ID,
		}, orderAttendees)
		if err != nil {
			return err
		}

		if err := createTicketHoldsFromCart(tx, createdOrder.ID, cart, nowUnix, paymentProvider.DefaultHoldTTL()); err != nil {
			return err
		}

		return nil
	}); err != nil {
		return nil, err
	}

	successURL, err := buildCheckoutRedirectURL(s.AppBaseURL, req.Msg.SuccessPath, map[string]string{
		"checkout":   "success",
		"order_id":   createdOrder.ID,
		"session_id": "CHECKOUT_SESSION_ID",
	})
	if err != nil {
		return nil, err
	}
	successURL = strings.ReplaceAll(successURL, "CHECKOUT_SESSION_ID", "{CHECKOUT_SESSION_ID}")

	cancelURL, err := buildCheckoutRedirectURL(s.AppBaseURL, req.Msg.CancelPath, map[string]string{
		"checkout": "cancel",
		"order_id": createdOrder.ID,
	})
	if err != nil {
		return nil, err
	}

	lineItems := []payment.LineItem{}
	for _, item := range cart.rows {
		lineItems = append(lineItems, payment.LineItem{
			Quantity:    item.quantity,
			AmountMinor: item.price.AmountMinor,
		})
	}

	session, err := paymentProvider.CreateCheckoutSession(ctx, payment.CheckoutSessionInput{
		EventTitle:        evt.Title,
		OrderID:           createdOrder.ID,
		CustomerEmail:     buyerEmail,
		Currency:          cart.currencyCode,
		Now:               nowUnix,
		LineItems:         lineItems,
		SuccessURL:        successURL,
		CancelURL:         cancelURL,
		ProviderAccountID: cart.paymentAccount.PlatformAccountID,
	})
	if err != nil {
		if cleanupErr := failOrderAndReleaseHolds(ctx, s.DB, createdOrder.ID); cleanupErr != nil {
			return nil, errors.Join(err, cleanupErr)
		}
		return nil, fmt.Errorf("create payment %s checkout session: %w", paymentProvider.PlatformType(), err)
	}

	if err := s.DB.WithContext(ctx).UpdateOrderSetPaymentSession(
		createdOrder.ID,
		paymentProvider.PlatformType(),
		session.ID,
	); err != nil {
		if cleanupErr := failOrderAndReleaseHolds(ctx, s.DB, createdOrder.ID); cleanupErr != nil {
			return nil, errors.Join(err, cleanupErr)
		}
		return nil, err
	}

	s.Logger.Info("start-ticket-payment",
		zap.String("event-id", req.Msg.EventId),
		zap.String("order-id", createdOrder.ID),
		zap.String("payment-provider", createdOrder.PaymentProvider),
		zap.String("payment-session-id", session.ID),
	)

	return connect.NewResponse(&zenaov1.StartTicketPaymentResponse{
		CheckoutUrl: session.URL,
		OrderId:     createdOrder.ID,
	}), nil
}

func resolveBuyerID(
	actor *Actor,
	attendeeUsers map[string]*zeni.User,
	customerEmail string,
) (string, error) {
	if actor != nil {
		return actor.UserID(), nil
	}

	user, ok := attendeeUsers[customerEmail]
	if !ok || user == nil {
		return "", errors.New("failed to resolve buyer account")
	}
	return user.ID, nil
}

func failOrderAndReleaseHolds(ctx context.Context, db zeni.DB, orderID string) error {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return db.TxWithSpan(cleanupCtx, "db.ReleaseFailedCheckout", func(tx zeni.DB) error {
		if err := tx.UpdateOrderSetStatus(orderID, zeni.OrderStatusFailed); err != nil {
			return err
		}
		return tx.DeleteTicketHoldsByOrderID(orderID)
	})
}

const maxCheckoutLineItems = 20

func validateStartTicketPaymentRequest(
	s *ZenaoServer,
	req *connect.Request[zenaov1.StartTicketPaymentRequest],
) error {
	if s.AppBaseURL == "" {
		return errors.New("app base url is not configured")
	}
	if req.Msg.EventId == "" {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("event id is required"))
	}
	if _, err := parsePositiveEventID(req.Msg.EventId); err != nil {
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	if len(req.Msg.LineItems) == 0 {
		return errors.New("line items are required")
	}
	if len(req.Msg.LineItems) > maxCheckoutLineItems {
		return fmt.Errorf("cannot exceed %d line items", maxCheckoutLineItems)
	}
	if err := validatePasswordLength(req.Msg.Password); err != nil {
		return err
	}
	if strings.TrimSpace(req.Msg.SuccessPath) == "" {
		return errors.New("success path is required")
	}
	if _, err := buildCallbackURL(s.AppBaseURL, req.Msg.SuccessPath); err != nil {
		return err
	}
	if strings.TrimSpace(req.Msg.CancelPath) == "" {
		return errors.New("cancel path is required")
	}
	_, err := buildCallbackURL(s.AppBaseURL, req.Msg.CancelPath)
	return err
}

func buildCheckoutCart(items []*zenaov1.StartTicketPaymentLineItem, prices map[string]*zeni.Price, priceGroups map[string]*zeni.PriceGroup) (*checkoutCart, error) {
	result := &checkoutCart{rows: make(map[string]*checkoutCartRow, len(items))}
	for _, item := range items {
		price := prices[item.PriceId]
		if price == nil {
			return nil, fmt.Errorf("price %s not found", item.PriceId)
		}
		if price.AmountMinor <= 0 {
			return nil, errors.New("event is free")
		}
		currency := strings.ToUpper(strings.TrimSpace(price.CurrencyCode))
		if currency == "" {
			return nil, errors.New("missing currency code for price")
		}
		if result.currencyCode != "" && result.currencyCode != currency {
			return nil, errors.New("multiple currencies are not supported")
		}
		if price.PaymentAccount == nil {
			return nil, errors.New("no payment account found")
		}
		if price.PaymentAccount.VerificationState != zeni.PaymentVerificationStateVerified {
			return nil, errors.New("payment account is not verified")
		}
		if result.paymentAccount != nil && result.paymentAccount.ID != price.PaymentAccount.ID {
			return nil, errors.New("multiple payment accounts are not supported")
		}
		if price.AmountMinor > math.MaxInt64-result.totalAmount {
			return nil, errors.New("cart amount exceeds maximum")
		}
		row := result.rows[price.ID]
		if row == nil {
			group := priceGroups[price.PriceGroupID]
			if group == nil {
				return nil, fmt.Errorf("price group %s not found", price.PriceGroupID)
			}
			row = &checkoutCartRow{price: price, priceGroup: group}
			result.rows[price.ID] = row
		}
		row.quantity++
		row.emails = append(row.emails, strings.ToLower(strings.TrimSpace(item.AttendeeEmail)))
		result.currencyCode = currency
		result.paymentAccount = price.PaymentAccount
		result.totalAmount += price.AmountMinor
	}

	return result, nil
}

func ensureTicketCapacity(
	tx zeni.DB,
	event *zeni.Event,
	groups map[string]*zeni.PriceGroup,
	quantities map[string]int,
	now int64,
	excludeOrderID string,
	includeUnissuedPaid bool,
) error {
	check := func(groupID string, capacity uint32, quantity int) error {
		sold, err := tx.CountEventSoldTickets(event.ID, groupID)
		if err != nil {
			return err
		}
		var reserved uint32
		if includeUnissuedPaid {
			reserved, err = tx.CountReservedTickets(event.ID, groupID, now, excludeOrderID)
		} else {
			reserved, err = tx.CountActiveTicketHoldsExcludingOrder(event.ID, groupID, now, excludeOrderID)
		}
		if err != nil {
			return err
		}
		if int64(sold)+int64(reserved)+int64(quantity) > int64(capacity) {
			return errors.New("sold out")
		}
		return nil
	}
	total := 0
	for groupID, quantity := range quantities {
		group := groups[groupID]
		if group == nil {
			return errors.New("price group not found")
		}
		if err := check(groupID, group.Capacity, quantity); err != nil {
			return err
		}
		total += quantity
	}
	return check("", event.Capacity, total)
}

func createOrderAttendeesFromCart(
	cart *checkoutCart,
	attendeeUsers map[string]*zeni.User,
	nowUnix int64,
) ([]*zeni.OrderAttendee, error) {
	attendees := make([]*zeni.OrderAttendee, 0)

	for _, row := range cart.rows {
		for _, email := range row.emails {
			if _, ok := attendeeUsers[email]; !ok {
				return nil, errors.New("attendee user not found")
			}

			user := attendeeUsers[email]

			attendees = append(attendees, &zeni.OrderAttendee{
				CreatedAt:    nowUnix,
				PriceID:      row.price.ID,
				PriceGroupID: row.priceGroup.ID,
				UserID:       user.ID,
				AmountMinor:  row.price.AmountMinor,
				CurrencyCode: row.price.CurrencyCode,
			})
		}
	}

	if len(attendees) == 0 {
		return nil, errors.New("attendee user not found")
	}

	return attendees, nil
}

func createTicketHoldsFromCart(tx zeni.DB, orderID string, cart *checkoutCart, nowUnix int64, ttl time.Duration) error {
	holdExpiresAt := nowUnix + int64((ttl + ticketHoldExpiryBuffer).Seconds())
	for _, row := range cart.rows {
		if row.quantity == 0 {
			continue
		}
		_, err := tx.CreateTicketHold(&zeni.TicketHold{
			CreatedAt:    nowUnix,
			EventID:      row.priceGroup.EventID,
			PriceGroupID: row.priceGroup.ID,
			OrderID:      orderID,
			Quantity:     row.quantity,
			ExpiresAt:    holdExpiresAt,
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func buildCheckoutRedirectURL(baseURL string, rawPath string, params map[string]string) (string, error) {
	callbackURL, err := buildCallbackURL(baseURL, rawPath)
	if err != nil {
		return "", err
	}
	parsed, err := url.Parse(callbackURL)
	if err != nil {
		return "", fmt.Errorf("parse callback url: %w", err)
	}
	query := parsed.Query()
	for key, value := range params {
		if strings.TrimSpace(value) == "" {
			continue
		}
		query.Set(key, value)
	}
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}

func mapPricesFromGroups(groups []*zeni.PriceGroup) map[string]*zeni.Price {
	mapped := map[string]*zeni.Price{}
	for _, group := range groups {
		for _, price := range group.Prices {
			mapped[price.ID] = price
		}
	}

	return mapped
}

func mapPriceGroups(groups []*zeni.PriceGroup) map[string]*zeni.PriceGroup {
	mapped := map[string]*zeni.PriceGroup{}
	for _, group := range groups {
		mapped[group.ID] = group
	}

	return mapped
}
