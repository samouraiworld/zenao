package main

import (
	"context"
	"fmt"
	"time"

	"github.com/samouraiworld/zenao/backend/zeni"
	"go.uber.org/zap"
)

const (
	orderEmailMaxAttempts = 8
	// Lease exceeds dispatch timeout (20s image fetch + 30s slot + 20s mail HTTP)
	// so in-flight workers cannot lose their lease before Resend completes.
	orderEmailLeaseDuration      = 120 * time.Second
	orderEmailDispatchTimeout    = 90 * time.Second
	orderEmailWorkerPollInterval = 15 * time.Second
	orderEmailWorkerBatchSize    = 20
)

var orderEmailBackoffs = []time.Duration{
	30 * time.Second,
	2 * time.Minute,
	8 * time.Minute,
	30 * time.Minute,
	2 * time.Hour,
	6 * time.Hour,
	12 * time.Hour,
}

func orderEmailRetryDelay(attempts int) time.Duration {
	if attempts <= 1 {
		return orderEmailBackoffs[0]
	}
	idx := attempts - 1
	if idx >= len(orderEmailBackoffs) {
		return orderEmailBackoffs[len(orderEmailBackoffs)-1]
	}
	return orderEmailBackoffs[idx]
}

func (s *ZenaoServer) outboxNow() time.Time {
	if s.StripeOnboardingClock != nil {
		return s.StripeOnboardingClock().UTC()
	}
	return time.Now().UTC()
}

func (s *ZenaoServer) dispatchOrderEmailsNow(order *zeni.Order) {
	if s.MailClient == nil || s.DB == nil || order == nil {
		return
	}
	for _, kind := range []zeni.OrderEmailKind{
		zeni.OrderEmailKindPurchaseConfirmation,
		zeni.OrderEmailKindOrderTickets,
	} {
		dispatchCtx, cancel := context.WithTimeout(context.Background(), orderEmailDispatchTimeout)
		item, err := s.DB.WithContext(dispatchCtx).ClaimOrderEmailByKey(order.ID, kind, s.outboxNow().Unix(), orderEmailLeaseDuration)
		if err != nil {
			if s.Logger != nil {
				s.Logger.Error("claim-order-email-outbox",
					zap.Error(err),
					zap.String("order-id", order.ID),
					zap.String("email-kind", string(kind)),
				)
			}
			cancel()
			continue
		}
		if item == nil {
			cancel()
			continue
		}
		s.deliverClaimedOrderEmail(dispatchCtx, item, order)
		cancel()
	}
}

func (s *ZenaoServer) deliverClaimedOrderEmail(ctx context.Context, item *zeni.OrderEmailOutboxItem, order *zeni.Order) {
	if item == nil || order == nil {
		return
	}
	nowUnix := s.outboxNow().Unix()
	var sendErr error
	switch item.EmailKind {
	case zeni.OrderEmailKindPurchaseConfirmation:
		sendErr = s.sendPurchaseConfirmationEmail(ctx, order)
	case zeni.OrderEmailKindOrderTickets:
		sendErr = s.sendOrderTicketsEmail(ctx, order)
	default:
		sendErr = fmt.Errorf("unknown order email kind %q", item.EmailKind)
	}
	if sendErr == nil {
		if err := s.DB.WithContext(context.WithoutCancel(ctx)).MarkOrderEmailSent(item.OrderID, item.EmailKind, item.LeaseUntil, nowUnix); err != nil {
			if s.Logger != nil {
				s.Logger.Error("mark-order-email-sent",
					zap.Error(err),
					zap.String("order-id", item.OrderID),
					zap.String("email-kind", string(item.EmailKind)),
				)
			}
		}
		return
	}

	attempts := item.Attempts + 1
	nextAttemptAt := nowUnix + int64(orderEmailRetryDelay(attempts).Seconds())
	if s.Logger != nil {
		s.Logger.Error("deliver-order-email",
			zap.Error(sendErr),
			zap.String("order-id", item.OrderID),
			zap.String("email-kind", string(item.EmailKind)),
			zap.Int("attempts", attempts),
		)
	}
	if err := s.DB.WithContext(context.WithoutCancel(ctx)).MarkOrderEmailRetryOrFail(
		item.OrderID,
		item.EmailKind,
		item.LeaseUntil,
		attempts,
		nextAttemptAt,
		orderEmailMaxAttempts,
		sendErr.Error(),
	); err != nil {
		if s.Logger != nil {
			s.Logger.Error("mark-order-email-retry",
				zap.Error(err),
				zap.String("order-id", item.OrderID),
				zap.String("email-kind", string(item.EmailKind)),
			)
		}
	}
}

func (s *ZenaoServer) processOrderEmailOutboxOnce(ctx context.Context) error {
	if s.Maintenance || s.MailClient == nil || s.DB == nil {
		return nil
	}
	// Claim one due job at a time so each item receives a fresh lease right before execution.
	for i := 0; i < orderEmailWorkerBatchSize; i++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		items, err := s.DB.WithContext(ctx).ClaimDueOrderEmails(s.outboxNow().Unix(), orderEmailLeaseDuration, 1)
		if err != nil {
			return err
		}
		if len(items) == 0 {
			return nil
		}
		item := items[0]
		itemCtx, cancel := context.WithTimeout(ctx, orderEmailDispatchTimeout)
		order, err := s.DB.WithContext(itemCtx).GetOrder(item.OrderID)
		if err != nil {
			attempts := item.Attempts + 1
			nextAttempt := s.outboxNow().Unix() + int64(orderEmailRetryDelay(attempts).Seconds())
			_ = s.DB.WithContext(context.WithoutCancel(itemCtx)).MarkOrderEmailRetryOrFail(
				item.OrderID,
				item.EmailKind,
				item.LeaseUntil,
				attempts,
				nextAttempt,
				orderEmailMaxAttempts,
				err.Error(),
			)
			cancel()
			continue
		}
		if order == nil {
			_ = s.DB.WithContext(context.WithoutCancel(itemCtx)).MarkOrderEmailRetryOrFail(
				item.OrderID,
				item.EmailKind,
				item.LeaseUntil,
				orderEmailMaxAttempts,
				s.outboxNow().Unix(),
				orderEmailMaxAttempts,
				"order not found",
			)
			cancel()
			continue
		}
		s.deliverClaimedOrderEmail(itemCtx, item, order)
		cancel()
	}
	return nil
}

// StartOrderEmailOutboxWorker periodically retries pending order confirmation and ticket emails.
func (s *ZenaoServer) StartOrderEmailOutboxWorker(ctx context.Context) {
	if s.Logger != nil {
		s.Logger.Info("order-email-outbox-worker-started")
	}
	if err := s.processOrderEmailOutboxOnce(ctx); err != nil && ctx.Err() == nil && s.Logger != nil {
		s.Logger.Error("process-order-email-outbox", zap.Error(err))
	}

	ticker := time.NewTicker(orderEmailWorkerPollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.processOrderEmailOutboxOnce(ctx); err != nil && ctx.Err() == nil && s.Logger != nil {
				s.Logger.Error("process-order-email-outbox", zap.Error(err))
			}
		}
	}
}
