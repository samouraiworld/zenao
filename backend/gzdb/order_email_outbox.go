package gzdb

import (
	"errors"
	"strings"
	"time"

	"github.com/samouraiworld/zenao/backend/zeni"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const maxOutboxErrorLen = 500

type OrderEmailOutbox struct {
	OrderID       string `gorm:"primaryKey;type:text;not null"`
	EmailKind     string `gorm:"primaryKey;type:text;not null"`
	Status        string `gorm:"not null;default:'pending';index:idx_order_email_outbox_status_next_attempt"`
	Attempts      int    `gorm:"not null;default:0"`
	NextAttemptAt int64  `gorm:"not null;index:idx_order_email_outbox_status_next_attempt"`
	LeaseUntil    int64  `gorm:"not null;default:0"`
	LastError     string `gorm:"not null;default:''"`
	CreatedAt     int64  `gorm:"not null"`
	SentAt        *int64
	Order         *Order `gorm:"foreignKey:OrderID"`
}

func (OrderEmailOutbox) TableName() string { return "order_email_outbox" }

func dbOrderEmailOutboxToZeni(row *OrderEmailOutbox) *zeni.OrderEmailOutboxItem {
	if row == nil {
		return nil
	}
	return &zeni.OrderEmailOutboxItem{
		OrderID:       row.OrderID,
		EmailKind:     zeni.OrderEmailKind(row.EmailKind),
		Status:        zeni.OrderEmailStatus(row.Status),
		Attempts:      row.Attempts,
		NextAttemptAt: row.NextAttemptAt,
		LeaseUntil:    row.LeaseUntil,
		LastError:     row.LastError,
		CreatedAt:     row.CreatedAt,
		SentAt:        row.SentAt,
	}
}

func (g *gormZenaoDB) EnqueueOrderEmail(orderID string, kind zeni.OrderEmailKind, nowUnix int64) error {
	if strings.TrimSpace(orderID) == "" || strings.TrimSpace(string(kind)) == "" {
		return errors.New("order id and email kind are required")
	}
	row := OrderEmailOutbox{
		OrderID:       orderID,
		EmailKind:     string(kind),
		Status:        string(zeni.OrderEmailStatusPending),
		Attempts:      0,
		NextAttemptAt: nowUnix,
		LeaseUntil:    0,
		CreatedAt:     nowUnix,
	}
	return g.db.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error
}

func (g *gormZenaoDB) ClaimDueOrderEmails(nowUnix int64, leaseDuration time.Duration, limit int) ([]*zeni.OrderEmailOutboxItem, error) {
	if limit <= 0 {
		limit = 20
	}
	leaseUntil := nowUnix + int64(leaseDuration.Seconds())
	var claimed []*zeni.OrderEmailOutboxItem
	err := g.db.Transaction(func(tx *gorm.DB) error {
		var rows []OrderEmailOutbox
		if err := tx.
			Where("status = ? AND next_attempt_at <= ? AND lease_until <= ?", zeni.OrderEmailStatusPending, nowUnix, nowUnix).
			Order("next_attempt_at ASC, created_at ASC").
			Limit(limit).
			Find(&rows).Error; err != nil {
			return err
		}
		for i := range rows {
			res := tx.Model(&OrderEmailOutbox{}).
				Where("order_id = ? AND email_kind = ? AND status = ? AND lease_until <= ?", rows[i].OrderID, rows[i].EmailKind, zeni.OrderEmailStatusPending, nowUnix).
				Update("lease_until", leaseUntil)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 1 {
				rows[i].LeaseUntil = leaseUntil
				claimed = append(claimed, dbOrderEmailOutboxToZeni(&rows[i]))
			}
		}
		return nil
	})
	return claimed, err
}

func (g *gormZenaoDB) ClaimOrderEmailByKey(orderID string, kind zeni.OrderEmailKind, nowUnix int64, leaseDuration time.Duration) (*zeni.OrderEmailOutboxItem, error) {
	if strings.TrimSpace(orderID) == "" || strings.TrimSpace(string(kind)) == "" {
		return nil, nil
	}
	leaseUntil := nowUnix + int64(leaseDuration.Seconds())
	var item *zeni.OrderEmailOutboxItem
	err := g.db.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&OrderEmailOutbox{}).
			Where("order_id = ? AND email_kind = ? AND status = ? AND lease_until <= ?", orderID, string(kind), zeni.OrderEmailStatusPending, nowUnix).
			Update("lease_until", leaseUntil)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return nil
		}
		var row OrderEmailOutbox
		if err := tx.First(&row, "order_id = ? AND email_kind = ?", orderID, string(kind)).Error; err != nil {
			return err
		}
		item = dbOrderEmailOutboxToZeni(&row)
		return nil
	})
	return item, err
}

func (g *gormZenaoDB) MarkOrderEmailSent(orderID string, kind zeni.OrderEmailKind, expectedLeaseUntil int64, sentAt int64) error {
	return g.db.Model(&OrderEmailOutbox{}).
		Where("order_id = ? AND email_kind = ? AND status = ? AND lease_until = ?", orderID, string(kind), string(zeni.OrderEmailStatusPending), expectedLeaseUntil).
		Updates(map[string]any{
			"status":      string(zeni.OrderEmailStatusSent),
			"sent_at":     sentAt,
			"lease_until": 0,
			"last_error":  "",
		}).Error
}

func (g *gormZenaoDB) MarkOrderEmailRetryOrFail(orderID string, kind zeni.OrderEmailKind, expectedLeaseUntil int64, attempts int, nextAttemptAt int64, maxAttempts int, errMsg string) error {
	trimmed := strings.TrimSpace(errMsg)
	if len(trimmed) > maxOutboxErrorLen {
		trimmed = trimmed[:maxOutboxErrorLen]
	}
	status := zeni.OrderEmailStatusPending
	if attempts >= maxAttempts {
		status = zeni.OrderEmailStatusFailed
	}
	return g.db.Model(&OrderEmailOutbox{}).
		Where("order_id = ? AND email_kind = ? AND status = ? AND lease_until = ?", orderID, string(kind), string(zeni.OrderEmailStatusPending), expectedLeaseUntil).
		Updates(map[string]any{
			"status":          string(status),
			"attempts":        attempts,
			"next_attempt_at": nextAttemptAt,
			"lease_until":     0,
			"last_error":      trimmed,
		}).Error
}
