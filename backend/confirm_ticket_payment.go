package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/resend/resend-go/v2"
	"github.com/samouraiworld/zenao/backend/payment"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
)

func (s *ZenaoServer) ConfirmTicketPayment(
	ctx context.Context,
	req *connect.Request[zenaov1.ConfirmTicketPaymentRequest],
) (*connect.Response[zenaov1.ConfirmTicketPaymentResponse], error) {
	if err := validateConfirmTicketPaymentRequest(req); err != nil {
		return nil, err
	}

	order, err := s.confirmAndIssueOrder(ctx, strings.TrimSpace(req.Msg.OrderId), strings.TrimSpace(req.Msg.CheckoutSessionId))
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(order), nil
}

func (s *ZenaoServer) confirmAndIssueOrder(ctx context.Context, orderID, requestedSession string) (*zenaov1.ConfirmTicketPaymentResponse, error) {
	db := s.DB.WithContext(ctx)
	order, err := db.GetOrder(orderID)
	if err != nil {
		return nil, err
	}
	if order == nil {
		return nil, errors.New("order not found")
	}
	if strings.TrimSpace(order.PaymentSessionID) == "" {
		return nil, errors.New("order has no checkout session")
	}
	if requestedSession != "" && requestedSession != order.PaymentSessionID {
		return nil, errors.New("checkout session mismatch")
	}
	if order.Status == zeni.OrderStatusSuccess && order.TicketIssueStatus == zeni.TicketIssueStatusIssued {
		return &zenaov1.ConfirmTicketPaymentResponse{OrderId: order.ID, Status: string(order.Status), ReceiptReference: order.PaymentIntentID}, nil
	}

	account, err := db.GetOrderPaymentAccount(orderID)
	if err != nil {
		return nil, err
	}
	if account == nil || account.PlatformAccountID == "" || account.PlatformType != order.PaymentProvider {
		return nil, errors.New("payment account mismatch")
	}
	provider, ok := s.PaymentProviders[order.PaymentProvider].(payment.CheckoutSessionFetcher)
	if !ok {
		return nil, errors.New("payment provider does not support checkout session lookup")
	}
	session, err := provider.GetCheckoutSession(ctx, order.PaymentSessionID, account.PlatformAccountID)
	if err != nil {
		return nil, err
	}
	if session == nil {
		return nil, errors.New("checkout session not found")
	}
	response := &zenaov1.ConfirmTicketPaymentResponse{OrderId: order.ID, Status: string(zeni.OrderStatusPending), ReceiptReference: session.PaymentIntentID}
	if session.PaymentStatus != payment.PaymentStatusPaid {
		return response, nil
	}

	var confirmed, issued bool
	var verifiedPaid bool
	var issueErr error
	err = db.TxWithSpan(ctx, "db.ConfirmAndIssueOrder", func(tx zeni.DB) error {
		claimed, err := tx.ClaimOrderTicketIssue(order.ID)
		if err != nil {
			return err
		}
		if !claimed {
			current, err := tx.GetOrder(order.ID)
			if err != nil {
				return err
			}
			if current == nil || current.Status != zeni.OrderStatusSuccess || current.TicketIssueStatus != zeni.TicketIssueStatusIssued {
				return errors.New("ticket issuance incomplete")
			}
			return nil
		}
		attendees, err := tx.GetOrderAttendees(order.ID)
		if err != nil {
			return err
		}
		if err := verifyCheckoutTotal(order, attendees, session); err != nil {
			return err
		}
		verifiedPaid = true

		if err := issueOrderTickets(tx, order, attendees); err != nil {
			issueErr = err
			return err
		}
		nowUnix := s.outboxNow().Unix()
		confirmed, err = tx.UpdateOrderConfirmationOnce(order.ID, zeni.OrderStatusSuccess, session.PaymentIntentID, nowUnix)
		if err != nil {
			return err
		}
		issued = true
		if err := tx.UpdateOrderTicketIssue(order.ID, zeni.TicketIssueStatusIssued, ""); err != nil {
			return err
		}
		// Enqueue both emails idempotently (order_email_outbox enforces PK uniqueness
		// on (order_id, email_kind)) so recovery after an earlier failed issuance still
		// delivers the purchase confirmation receipt alongside the tickets.
		if err := tx.EnqueueOrderEmail(order.ID, zeni.OrderEmailKindPurchaseConfirmation, nowUnix); err != nil {
			return err
		}
		return tx.EnqueueOrderEmail(order.ID, zeni.OrderEmailKindOrderTickets, nowUnix)
	})
	if err != nil {
		if verifiedPaid {
			errToRecord := err
			if issueErr != nil {
				errToRecord = issueErr
			}
			// Use a bounded, cancellation-independent context so a client disconnect
			// or request timeout after Stripe payment verification never drops the
			// durable paid status record and leaves the order stuck in pending.
			recordCtx, cancelRecord := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancelRecord()
			recordDB := s.DB.WithContext(recordCtx)
			recordErr := recordDB.TxWithSpan(recordCtx, "db.RecordPaidOrderIssueFailure", func(tx zeni.DB) error {
				if _, err := tx.UpdateOrderConfirmationOnce(order.ID, zeni.OrderStatusSuccess, session.PaymentIntentID, s.outboxNow().Unix()); err != nil {
					return err
				}
				return tx.UpdateOrderTicketIssue(order.ID, zeni.TicketIssueStatusFailed, trimTicketIssueError(errToRecord))
			})
			if recordErr != nil {
				return nil, errors.Join(errToRecord, recordErr)
			}
			return nil, errToRecord
		}
		return nil, err
	}
	if (confirmed || issued) && s.MailClient != nil {
		go s.dispatchOrderEmailsNow(order)
	}
	response.Status = string(zeni.OrderStatusSuccess)
	return response, nil
}

func verifyCheckoutTotal(order *zeni.Order, attendees []*zeni.OrderAttendee, session *payment.CheckoutSessionStatus) error {
	if session.OrderID != order.ID || (session.ClientReferenceID != "" && session.ClientReferenceID != order.ID) {
		return errors.New("checkout order mismatch")
	}
	if order.CurrencyCode == "" || !strings.EqualFold(session.Currency, order.CurrencyCode) {
		return errors.New("checkout currency mismatch")
	}
	var total int64
	for _, attendee := range attendees {
		if attendee == nil || attendee.AmountMinor <= 0 || !strings.EqualFold(attendee.CurrencyCode, order.CurrencyCode) || attendee.AmountMinor > math.MaxInt64-total {
			return errors.New("invalid order attendee price")
		}
		total += attendee.AmountMinor
	}
	if total <= 0 || total != order.AmountMinor || total != session.AmountTotal {
		return errors.New("checkout amount mismatch")
	}
	return nil
}

// sendOrderTicketsEmail delivers a single email to the buyer with every ticket
// of the order: each one as an inline QR code in the body and as an attached
// PDF, plus an ICS calendar invite. The QR codes (entry tokens) go only to the
// buyer, never to attendee-provided emails, following standard ticketing
// practice (the buyer paid and controls distribution).
func (s *ZenaoServer) sendOrderTicketsEmail(ctx context.Context, order *zeni.Order) error {
	if s.MailClient == nil || s.Auth == nil || order == nil {
		return nil
	}

	buyerEmail, err := s.userEmail(ctx, order.BuyerID)
	if err != nil {
		return err
	}

	tickets, err := s.DB.WithContext(ctx).GetOrderTickets(order.ID)
	if err != nil {
		return err
	}
	if len(tickets) == 0 {
		return errors.New("order has no tickets")
	}

	evt, err := s.DB.WithContext(ctx).GetEvent(order.EventID)
	if err != nil {
		return err
	}
	if evt == nil {
		return errors.New("event not found")
	}

	// Resolve attendee emails to label each ticket inside the buyer's own email.
	authIDs := make([]string, 0, len(tickets))
	for _, ticket := range tickets {
		if ticket == nil || ticket.User == nil || strings.TrimSpace(ticket.User.AuthID) == "" {
			continue
		}
		authIDs = append(authIDs, ticket.User.AuthID)
	}
	authUsers, err := s.Auth.GetUsersFromIDs(ctx, authIDs)
	if err != nil {
		return err
	}
	emailByAuthID := make(map[string]string, len(authUsers))
	for _, user := range authUsers {
		if user != nil {
			emailByAuthID[user.ID] = user.Email
		}
	}

	items := make([]ticketEmailItem, 0, len(tickets))
	for _, ticket := range tickets {
		if ticket == nil || ticket.Ticket == nil {
			continue
		}
		email := ""
		displayName := ""
		if ticket.User != nil {
			if ticket.User.AuthID != "" {
				email = emailByAuthID[ticket.User.AuthID]
			} else {
				email = ticket.User.Email
			}
			displayName = ticket.User.DisplayName
		}
		items = append(items, ticketEmailItem{
			Secret:      ticket.Ticket.Secret(),
			DisplayName: displayName,
			Email:       email,
		})
	}

	qrs, attachments, err := buildTicketEmailAttachments(evt, items, s.MailSender, s.Logger)
	if err != nil {
		return err
	}

	htmlStr, text, err := ticketsConfirmationMailContent(evt, "Your tickets are attached and shown below.", qrs)
	if err != nil {
		return err
	}

	tracer := otel.Tracer("mail")
	mailCtx, span := tracer.Start(ctx, "mail.OrderTickets", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()

	// XXX: Replace sender name with organizer name
	_, err = s.MailClient.Emails.SendWithContext(mailCtx, &resend.SendEmailRequest{
		From:        fmt.Sprintf("Zenao <%s>", s.MailSender),
		To:          []string{buyerEmail},
		Subject:     fmt.Sprintf("%s - Your tickets", evt.Title),
		Html:        htmlStr,
		Text:        text,
		Attachments: attachments,
	})
	return err
}

// resolvePaymentSeller builds the merchant-of-record details shown to the buyer.
// It prefers the Stripe business profile mirrored on the payment account and
// falls back to the community display name.
func (s *ZenaoServer) resolvePaymentSeller(ctx context.Context, order *zeni.Order) paymentSeller {
	seller := paymentSeller{}

	if communities, err := s.DB.WithContext(ctx).CommunitiesByEvent(order.EventID); err != nil {
		s.Logger.Error("resolve-payment-seller", zap.Error(err), zap.String("order-id", order.ID))
	} else if len(communities) > 0 && communities[0] != nil {
		seller.Name = communities[0].DisplayName
	}

	account, err := s.DB.WithContext(ctx).GetOrderPaymentAccount(order.ID)
	if err != nil {
		s.Logger.Error("resolve-payment-seller", zap.Error(err), zap.String("order-id", order.ID))
		return seller
	}
	if account != nil {
		if name := strings.TrimSpace(account.BusinessName); name != "" {
			seller.Name = name
		} else if name := strings.TrimSpace(account.LegalName); name != "" {
			seller.Name = name
		}
		seller.SupportEmail = strings.TrimSpace(account.SupportEmail)
		seller.Address = strings.TrimSpace(account.BusinessAddress)
	}

	return seller
}

// userEmail resolves a Zenao user ID to its email address, supporting both
// registered users (email lives in the auth provider) and guests (email stored
// on the DB user).
func (s *ZenaoServer) userEmail(ctx context.Context, userID string) (string, error) {
	users, err := s.DB.WithContext(ctx).GetUsersByIDs([]string{userID})
	if err != nil {
		return "", err
	}
	if len(users) == 0 || users[0] == nil {
		return "", errors.New("user not found")
	}

	// Guest user: no auth account, email is stored directly on the DB user.
	if strings.TrimSpace(users[0].AuthID) == "" {
		if email := strings.TrimSpace(users[0].Email); email != "" {
			return email, nil
		}
		return "", errors.New("user email not found")
	}

	authUsers, err := s.Auth.GetUsersFromIDs(ctx, []string{users[0].AuthID})
	if err != nil {
		return "", err
	}
	if len(authUsers) == 0 || authUsers[0] == nil || strings.TrimSpace(authUsers[0].Email) == "" {
		return "", errors.New("user email not found")
	}
	return authUsers[0].Email, nil
}

func issueOrderTickets(tx zeni.DB, order *zeni.Order, attendees []*zeni.OrderAttendee) error {
	existingIDs, err := tx.ListOrderAttendeeTicketIDs(order.ID)
	if err != nil {
		return err
	}
	existing := map[string]struct{}{}
	for _, id := range existingIDs {
		existing[id] = struct{}{}
	}

	newTickets := make([]*zeni.SoldTicket, 0)
	quantities := map[string]int{}
	for _, attendee := range attendees {
		if attendee == nil {
			return errors.New("order attendee is nil")
		}
		attendeeID := attendee.ID
		if attendeeID == "" {
			return errors.New("order attendee id is required")
		}
		if _, ok := existing[attendeeID]; ok {
			continue
		}

		ticket, err := zeni.NewTicket()
		if err != nil {
			return err
		}

		quantities[attendee.PriceGroupID]++
		newTickets = append(newTickets, &zeni.SoldTicket{
			Ticket:          ticket,
			EventID:         order.EventID,
			BuyerID:         order.BuyerID,
			UserID:          attendee.UserID,
			OrderID:         order.ID,
			PriceID:         attendee.PriceID,
			PriceGroupID:    attendee.PriceGroupID,
			OrderAttendeeID: attendeeID,
			AmountMinor:     attendee.AmountMinor,
			CurrencyCode:    attendee.CurrencyCode,
		})
	}

	if len(newTickets) == 0 {
		return tx.DeleteTicketHoldsByOrderID(order.ID)
	}
	nowUnix := time.Now().Unix()
	if err := tx.DeleteExpiredTicketHolds(order.EventID, nowUnix); err != nil {
		return err
	}
	hasActiveOwnHold, err := tx.OrderHasActiveTicketHolds(order.ID, quantities, nowUnix)
	if err != nil {
		return err
	}
	userIDs := make([]string, len(newTickets))
	for i, ticket := range newTickets {
		userIDs[i] = ticket.UserID
	}
	var hasOtherReservations bool
	if hasActiveOwnHold {
		hasOtherReservations, err = tx.EventHasActiveHoldsForUsers(order.EventID, userIDs, nowUnix, order.ID)
	} else {
		hasOtherReservations, err = tx.EventHasActiveReservationsForUsers(order.EventID, userIDs, nowUnix, order.ID)
	}
	if err != nil {
		return err
	}
	if hasOtherReservations {
		return errors.New("attendee already has an active checkout reservation for this event")
	}
	event, err := tx.GetEvent(order.EventID)
	if err != nil {
		return err
	}
	if event == nil {
		return errors.New("order event not found")
	}
	groups, err := tx.GetPriceGroupsByEventUnscoped(event.ID)
	if err != nil {
		return err
	}
	if err := ensureTicketCapacity(tx, event, mapPriceGroups(groups), quantities, nowUnix, order.ID, !hasActiveOwnHold); err != nil {
		return err
	}
	if err := tx.CreateSoldTickets(newTickets); err != nil {
		return err
	}
	return tx.DeleteTicketHoldsByOrderID(order.ID)
}

func trimTicketIssueError(err error) string {
	if err == nil {
		return ""
	}
	msg := strings.TrimSpace(err.Error())
	if msg == "" {
		return ""
	}
	const maxLen = 1000
	if len(msg) <= maxLen {
		return msg
	}
	return msg[:maxLen]
}

func validateConfirmTicketPaymentRequest(req *connect.Request[zenaov1.ConfirmTicketPaymentRequest]) error {
	if req == nil || req.Msg == nil {
		return errors.New("request is required")
	}
	if strings.TrimSpace(req.Msg.OrderId) == "" {
		return errors.New("order id is required")
	}
	return nil
}

func (s *ZenaoServer) sendPurchaseConfirmationEmail(ctx context.Context, order *zeni.Order) error {
	if s.MailClient == nil || s.Auth == nil || order == nil {
		return nil
	}

	buyerEmail, err := s.userEmail(ctx, order.BuyerID)
	if err != nil {
		return err
	}

	evt, err := s.DB.WithContext(ctx).GetEvent(order.EventID)
	if err != nil {
		return err
	}
	if evt == nil {
		return errors.New("event not found")
	}

	seller := s.resolvePaymentSeller(ctx, order)

	htmlStr, text, err := purchaseConfirmationMailContent(evt, order, seller, "Purchase confirmed! Your tickets will arrive in a separate email.")
	if err != nil {
		return err
	}

	tracer := otel.Tracer("mail")
	mailCtx, span := tracer.Start(ctx, "mail.ConfirmTicketPayment", trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()

	_, err = s.MailClient.Emails.SendWithContext(mailCtx, &resend.SendEmailRequest{
		// XXX: Replace sender name with organizer name
		From:    "Zenao <" + s.MailSender + ">",
		To:      []string{buyerEmail},
		Subject: evt.Title + " - Purchase confirmed",
		Html:    htmlStr,
		Text:    text,
	})
	return err
}
