package gzdb

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/samouraiworld/zenao/backend/zeni"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// GetPaymentAccountByCommunityPlatform implements zeni.DB.
func (g *gormZenaoDB) GetPaymentAccountByCommunityPlatform(communityID string, platformType string) (*zeni.PaymentAccount, error) {
	communityIDInt, err := strconv.ParseUint(communityID, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("parse community id: %w", err)
	}

	var account PaymentAccount
	if err := g.db.Where("community_id = ? AND platform_type = ?", communityIDInt, platformType).First(&account).Error; err != nil {
		return nil, err
	}

	return dbPaymentAccountToZeniPaymentAccount(&account), nil
}

// GetPaymentAccountByPlatformAccountID implements zeni.DB.
// It fails closed with zeni.ErrOnboardingReconciliation if more than one row
// (including soft-deleted legacy rows) shares the same seller account ID.
func (g *gormZenaoDB) GetPaymentAccountByPlatformAccountID(platformType string, platformAccountID string) (*zeni.PaymentAccount, error) {
	platformType = strings.TrimSpace(platformType)
	platformAccountID = strings.TrimSpace(platformAccountID)
	if platformType == "" || platformAccountID == "" {
		return nil, gorm.ErrRecordNotFound
	}

	var dupCount int64
	if err := g.db.Unscoped().Model(&PaymentAccount{}).
		Where("platform_type = ? AND platform_account_id = ?", platformType, platformAccountID).
		Count(&dupCount).Error; err != nil {
		return nil, err
	}
	if dupCount > 1 {
		return nil, zeni.ErrOnboardingReconciliation
	}

	var account PaymentAccount
	if err := g.db.Where("platform_type = ? AND platform_account_id = ?", platformType, platformAccountID).First(&account).Error; err != nil {
		return nil, err
	}
	return dbPaymentAccountToZeniPaymentAccount(&account), nil
}

// UpsertPaymentAccount implements zeni.DB.
func (g *gormZenaoDB) UpsertPaymentAccount(account *zeni.PaymentAccount) (*zeni.PaymentAccount, error) {
	if account == nil {
		return nil, errors.New("payment account is nil")
	}

	communityIDInt, err := strconv.ParseUint(account.CommunityID, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("parse community id: %w", err)
	}

	newAccount := PaymentAccount{
		CommunityID:       uint(communityIDInt),
		PlatformType:      account.PlatformType,
		PlatformAccountID: account.PlatformAccountID,
		OnboardingState:   account.OnboardingState,
		StartedAt:         account.StartedAt,
		VerificationState: account.VerificationState,
		LastVerifiedAt:    account.LastVerifiedAt,
		BusinessName:      account.BusinessName,
		LegalName:         account.LegalName,
		SupportEmail:      account.SupportEmail,
		SupportPhone:      account.SupportPhone,
		SupportURL:        account.SupportURL,
		BusinessAddress:   account.BusinessAddress,
		Country:           account.Country,
	}

	now := time.Now().UTC()
	err = g.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "community_id"},
			{Name: "platform_type"},
		},
		DoUpdates: clause.Assignments(map[string]any{
			"platform_account_id": account.PlatformAccountID,
			"onboarding_state":    account.OnboardingState,
			"started_at":          account.StartedAt,
			"verification_state":  account.VerificationState,
			"last_verified_at":    account.LastVerifiedAt,
			"business_name":       account.BusinessName,
			"legal_name":          account.LegalName,
			"support_email":       account.SupportEmail,
			"support_phone":       account.SupportPhone,
			"support_url":         account.SupportURL,
			"business_address":    account.BusinessAddress,
			"country":             account.Country,
			"updated_at":          now,
		}),
		Where: clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "payment_accounts.platform_account_id = excluded.platform_account_id AND payment_accounts.deleted_at IS NULL"}}},
	}).Create(&newAccount).Error
	if err != nil {
		return nil, err
	}
	// A generic status/profile write is never authority to replace seller identity.
	current, err := g.GetPaymentAccountByCommunityPlatform(account.CommunityID, account.PlatformType)
	if err != nil {
		return nil, err
	}
	if current.PlatformAccountID != account.PlatformAccountID {
		return nil, zeni.ErrOnboardingReconciliation
	}
	return current, nil
}

// CreatePriceGroup implements zeni.DB.
func (g *gormZenaoDB) CreatePriceGroup(eventID string, capacity uint32) (*zeni.PriceGroup, error) {
	g, span := g.trace("gzdb.CreatePriceGroup")
	defer span.End()

	eventIDInt, err := strconv.ParseUint(eventID, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("parse event id: %w", err)
	}

	group := &PriceGroup{
		EventID:  uint(eventIDInt),
		Capacity: capacity,
	}
	if err := g.db.Create(group).Error; err != nil {
		return nil, fmt.Errorf("create price group: %w", err)
	}

	return dbPriceGroupToZeniPriceGroup(group), nil
}

func (g *gormZenaoDB) getPriceGroupsByEvent(eventIDInt uint64) ([]PriceGroup, error) {
	var groups []PriceGroup
	if err := g.db.
		Where("event_id = ?", eventIDInt).
		Preload("Prices", func(db *gorm.DB) *gorm.DB {
			return db.Order("id ASC")
		}).
		Preload("Prices.PaymentAccount").
		Order("id ASC").
		Find(&groups).Error; err != nil {
		return nil, fmt.Errorf("query price groups: %w", err)
	}

	return groups, nil
}

// GetPriceGroupsByEvent implements zeni.DB.
func (g *gormZenaoDB) GetPriceGroupsByEvent(eventID string) ([]*zeni.PriceGroup, error) {
	g, span := g.trace("gzdb.GetPriceGroupsByEvent")
	defer span.End()

	eventIDInt, err := strconv.ParseUint(eventID, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("parse event id: %w", err)
	}

	groups, err := g.getPriceGroupsByEvent(eventIDInt)
	if err != nil {
		return nil, err
	}

	result := make([]*zeni.PriceGroup, 0, len(groups))
	for _, group := range groups {
		result = append(result, dbPriceGroupToZeniPriceGroup(&group))
	}
	return result, nil
}

// GetPriceGroupsByEventUnscoped implements zeni.DB.
// Includes soft-deleted historical price groups and prices so paid-but-unissued
// orders can always recover and issue tickets even if a tier was removed later.
func (g *gormZenaoDB) GetPriceGroupsByEventUnscoped(eventID string) ([]*zeni.PriceGroup, error) {
	g, span := g.trace("gzdb.GetPriceGroupsByEventUnscoped")
	defer span.End()

	eventIDInt, err := strconv.ParseUint(eventID, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("parse event id: %w", err)
	}

	var groups []PriceGroup
	if err := g.db.Unscoped().
		Where("event_id = ?", eventIDInt).
		Preload("Prices", func(db *gorm.DB) *gorm.DB {
			return db.Unscoped().Order("id ASC")
		}).
		Preload("Prices.PaymentAccount", func(db *gorm.DB) *gorm.DB {
			return db.Unscoped()
		}).
		Order("id ASC").
		Find(&groups).Error; err != nil {
		return nil, fmt.Errorf("query unscoped price groups: %w", err)
	}

	result := make([]*zeni.PriceGroup, 0, len(groups))
	for _, group := range groups {
		result = append(result, dbPriceGroupToZeniPriceGroup(&group))
	}
	return result, nil
}

// PriceGroupHasUnissuedPaidOrders reports whether any paid order whose tickets
// have not yet finished issuing references the given price group.
func (g *gormZenaoDB) PriceGroupHasUnissuedPaidOrders(priceGroupID string) (bool, error) {
	priceGroupIDInt, err := strconv.ParseUint(priceGroupID, 10, 64)
	if err != nil {
		return false, fmt.Errorf("parse price group id: %w", err)
	}

	var count int64
	if err := g.db.Model(&OrderAttendee{}).
		Joins("JOIN orders ON orders.id = order_attendees.order_id").
		Where("order_attendees.price_group_id = ? AND orders.status = ? AND COALESCE(orders.ticket_issue_status, '') != ?",
			priceGroupIDInt, zeni.OrderStatusSuccess, zeni.TicketIssueStatusIssued).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// PriceHasUnissuedPaidOrders reports whether any paid order whose tickets
// have not yet finished issuing references the given price.
func (g *gormZenaoDB) PriceHasUnissuedPaidOrders(priceID string) (bool, error) {
	priceIDInt, err := strconv.ParseUint(priceID, 10, 64)
	if err != nil {
		return false, fmt.Errorf("parse price id: %w", err)
	}

	var count int64
	if err := g.db.Model(&OrderAttendee{}).
		Joins("JOIN orders ON orders.id = order_attendees.order_id").
		Where("order_attendees.price_id = ? AND orders.status = ? AND COALESCE(orders.ticket_issue_status, '') != ?",
			priceIDInt, zeni.OrderStatusSuccess, zeni.TicketIssueStatusIssued).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// UpdatePriceGroupCapacity implements zeni.DB.
// Enforces the transactional capacity floor: newCapacity >= sold + activeHolds.
func (g *gormZenaoDB) UpdatePriceGroupCapacity(priceGroupID string, capacity uint32) error {
	g, span := g.trace("gzdb.UpdatePriceGroupCapacity")
	defer span.End()

	priceGroupIDInt, err := strconv.ParseUint(priceGroupID, 10, 64)
	if err != nil {
		return fmt.Errorf("parse price group id: %w", err)
	}

	return g.db.Transaction(func(tx *gorm.DB) error {
		var group PriceGroup
		if err := tx.Where("id = ?", priceGroupIDInt).First(&group).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errors.New("price group not found")
			}
			return err
		}

		var sold int64
		if err := tx.Model(&SoldTicket{}).
			Where("price_group_id = ?", priceGroupIDInt).
			Count(&sold).Error; err != nil {
			return err
		}

		var activeHolds int64
		if err := tx.Model(&TicketHold{}).
			Where("price_group_id = ? AND expires_at > ?", priceGroupIDInt, time.Now().Unix()).
			Select("COALESCE(SUM(quantity), 0)").
			Row().Scan(&activeHolds); err != nil {
			return err
		}

		if int64(capacity) < sold+activeHolds {
			return fmt.Errorf("price group capacity (%d) cannot be less than sold tickets plus active holds (%d)", capacity, sold+activeHolds)
		}

		res := tx.Model(&PriceGroup{}).Where("id = ?", priceGroupIDInt).Updates(map[string]any{
			"capacity":   capacity,
			"updated_at": time.Now().UTC(),
		})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errors.New("price group not found")
		}
		return nil
	})
}

// DeletePriceGroup soft-deletes a price group and its prices so stale tiers cannot be purchased.
func (g *gormZenaoDB) DeletePriceGroup(priceGroupID string) error {
	g, span := g.trace("gzdb.DeletePriceGroup")
	defer span.End()

	priceGroupIDInt, err := strconv.ParseUint(priceGroupID, 10, 64)
	if err != nil {
		return fmt.Errorf("parse price group id: %w", err)
	}

	return g.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("price_group_id = ?", priceGroupIDInt).Delete(&Price{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", priceGroupIDInt).Delete(&PriceGroup{}).Error
	})
}

// DeletePrice soft-deletes a single price tier so stale tiers cannot be purchased.
func (g *gormZenaoDB) DeletePrice(priceID string) error {
	g, span := g.trace("gzdb.DeletePrice")
	defer span.End()

	priceIDInt, err := strconv.ParseUint(priceID, 10, 64)
	if err != nil {
		return fmt.Errorf("parse price id: %w", err)
	}

	return g.db.Where("id = ?", priceIDInt).Delete(&Price{}).Error
}

// CreatePrice implements zeni.DB.
func (g *gormZenaoDB) CreatePrice(paymentAccount *zeni.PaymentAccount, price *zeni.Price) (*zeni.Price, error) {
	g, span := g.trace("gzdb.CreatePrice")
	defer span.End()

	if price == nil {
		return nil, errors.New("price is nil")
	}

	priceGroupIDInt, err := strconv.ParseUint(price.PriceGroupID, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("parse price group id: %w", err)
	}

	paymentAccountID, err := g.validatePaymentAccountID(paymentAccount, price)
	if err != nil {
		return nil, err
	}

	if err := validateAmount(price, paymentAccountID); err != nil {
		return nil, err
	}

	dbPrice := &Price{
		PriceGroupID:     uint(priceGroupIDInt),
		AmountMinor:      price.AmountMinor,
		CurrencyCode:     price.CurrencyCode,
		PaymentAccountID: paymentAccountID,
	}

	if err := g.db.Create(dbPrice).Error; err != nil {
		return nil, fmt.Errorf("create price: %w", err)
	}

	return dbPriceToZeniPrice(dbPrice), nil
}

func (g *gormZenaoDB) validatePaymentAccountID(paymentAccount *zeni.PaymentAccount, price *zeni.Price) (*uint, error) {
	if paymentAccount == nil {
		if price.PaymentAccountID == "" {
			return nil, nil
		}

		return nil, errors.New(
			"payment account id is required when payment account is not provided",
		)
	}

	if paymentAccount.ID != price.PaymentAccountID {
		return nil, errors.New("payment account id does not match")
	}

	var paymentAccountID *uint
	if price.PaymentAccountID != "" {
		paymentAccountIDInt, err := strconv.ParseUint(price.PaymentAccountID, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("parse payment account id: %w", err)
		}
		pid := uint(paymentAccountIDInt)
		paymentAccountID = &pid
	}

	if paymentAccountID == nil {
		return nil, nil
	}

	currency := strings.ToUpper(strings.TrimSpace(price.CurrencyCode))
	if currency == "" {
		return nil, errors.New("currency is required for payment account")
	}
	switch paymentAccount.PlatformType {
	case zeni.PaymentPlatformStripeConnect:
		if paymentAccount.VerificationState != zeni.PaymentVerificationStateVerified ||
			paymentAccount.OnboardingState != zeni.PaymentOnboardingStateCompleted {
			return nil, errors.New("payment account is not verified")
		}

		if !zeni.IsSupportedStripeCurrency(currency) {
			return nil, errors.New("unsupported currency")
		}
	default:
		return nil, fmt.Errorf("unsupported payment platform: %s", paymentAccount.PlatformType)
	}

	return paymentAccountID, nil
}

func validateAmount(price *zeni.Price, paymentAccountID *uint) error {
	if price.AmountMinor < 0 {
		return errors.New("amount minor cannot be negative")
	}

	if price.AmountMinor == 0 && paymentAccountID != nil {
		return errors.New("amount minor is required when payment account id is provided")
	} else if price.AmountMinor != 0 && paymentAccountID == nil {
		return errors.New("payment account id is required when amount minor is provided")
	}

	return nil
}

// UpdatePrice implements zeni.DB.
func (g *gormZenaoDB) UpdatePrice(paymentAccount *zeni.PaymentAccount, price *zeni.Price) error {
	g, span := g.trace("gzdb.UpdatePrice")
	defer span.End()

	if price == nil {
		return errors.New("price is nil")
	}
	if price.ID == "" {
		return errors.New("price id is required")
	}

	priceIDInt, err := strconv.ParseUint(price.ID, 10, 64)
	if err != nil {
		return fmt.Errorf("parse price id: %w", err)
	}

	paymentAccountID, err := g.validatePaymentAccountID(paymentAccount, price)
	if err != nil {
		return err
	}

	if err := validateAmount(price, paymentAccountID); err != nil {
		return err
	}

	res := g.db.Model(&Price{}).Where("id = ?", priceIDInt).Updates(map[string]any{
		"amount_minor":       price.AmountMinor,
		"currency_code":      price.CurrencyCode,
		"payment_account_id": paymentAccountID,
		"updated_at":         time.Now().UTC(),
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errors.New("price not found")
	}
	return nil
}
