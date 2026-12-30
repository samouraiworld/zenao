package gzdb

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/samouraiworld/zenao/backend/zeni"
	"gorm.io/gorm"
)

type Order struct {
	ID                string `gorm:"primaryKey;type:text;not null"`
	CreatedAt         int64  `gorm:"not null"`
	EventID           uint   `gorm:"index;not null"`
	BuyerID           uint   `gorm:"index;not null"`
	CurrencyCode      string `gorm:"not null"`
	AmountMinor       int64  `gorm:"not null"`
	Status            string `gorm:"not null"`
	PaymentProvider   string
	PaymentAccountID  uint   `gorm:"not null"`
	PaymentSessionID  string `gorm:"index"`
	PaymentIntentID   string
	ConfirmedAt       *int64
	InvoiceID         string
	InvoiceURL        string
	TicketIssueStatus string
	TicketIssueError  string
	Event             *Event          `gorm:"foreignKey:EventID"`
	Buyer             *User           `gorm:"foreignKey:BuyerID"`
	PaymentAccount    *PaymentAccount `gorm:"foreignKey:PaymentAccountID"`
}

type OrderAttendee struct {
	ID           string      `gorm:"primaryKey;type:text;not null"`
	CreatedAt    int64       `gorm:"not null"`
	OrderID      string      `gorm:"index;not null"`
	PriceID      uint        `gorm:"index;not null"`
	PriceGroupID uint        `gorm:"index;not null"`
	UserID       uint        `gorm:"index;not null"`
	AmountMinor  int64       `gorm:"not null"`
	CurrencyCode string      `gorm:"not null"`
	Order        *Order      `gorm:"foreignKey:OrderID"`
	Price        *Price      `gorm:"foreignKey:PriceID"`
	PriceGroup   *PriceGroup `gorm:"foreignKey:PriceGroupID"`
	User         *User       `gorm:"foreignKey:UserID"`
}

type TicketHold struct {
	ID           uint        `gorm:"primaryKey"`
	CreatedAt    int64       `gorm:"not null"`
	EventID      uint        `gorm:"index;not null"`
	PriceGroupID uint        `gorm:"index;not null"`
	OrderID      string      `gorm:"index;not null"`
	Quantity     uint32      `gorm:"not null"`
	ExpiresAt    int64       `gorm:"index;not null"`
	Event        *Event      `gorm:"foreignKey:EventID"`
	PriceGroup   *PriceGroup `gorm:"foreignKey:PriceGroupID"`
	Order        *Order      `gorm:"foreignKey:OrderID"`
}

func dbOrderToZeniOrder(dbOrder *Order) *zeni.Order {
	if dbOrder == nil {
		return nil
	}

	return &zeni.Order{
		CreatedAt:         dbOrder.CreatedAt,
		ID:                dbOrder.ID,
		EventID:           fmt.Sprintf("%d", dbOrder.EventID),
		BuyerID:           fmt.Sprintf("%d", dbOrder.BuyerID),
		CurrencyCode:      dbOrder.CurrencyCode,
		AmountMinor:       dbOrder.AmountMinor,
		Status:            zeni.OrderStatus(dbOrder.Status),
		PaymentProvider:   dbOrder.PaymentProvider,
		PaymentAccountID:  fmt.Sprintf("%d", dbOrder.PaymentAccountID),
		PaymentSessionID:  dbOrder.PaymentSessionID,
		PaymentIntentID:   dbOrder.PaymentIntentID,
		ConfirmedAt:       dbOrder.ConfirmedAt,
		InvoiceID:         dbOrder.InvoiceID,
		InvoiceURL:        dbOrder.InvoiceURL,
		TicketIssueStatus: zeni.TicketIssueStatus(dbOrder.TicketIssueStatus),
		TicketIssueError:  dbOrder.TicketIssueError,
	}
}

// CreateOrder implements zeni.DB.
func (g *gormZenaoDB) CreateOrder(order *zeni.Order, attendees []*zeni.OrderAttendee) (*zeni.Order, error) {
	if order == nil {
		return nil, errors.New("order is nil")
	}
	eventIDInt, err := strconv.ParseUint(order.EventID, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("parse event id: %w", err)
	}
	createdAt := order.CreatedAt
	if createdAt == 0 {
		createdAt = time.Now().Unix()
	}
	status := order.Status
	if status == "" {
		status = zeni.OrderStatusPending
	}
	id := order.ID
	if id == "" {
		id = uuid.NewString()
	}

	buyerIDInt, err := strconv.ParseUint(order.BuyerID, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("parse buyer id: %w", err)
	}

	paymentAccountIDInt, err := strconv.ParseUint(order.PaymentAccountID, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("parse payment account id: %w", err)
	}

	dbOrder := &Order{
		ID:                id,
		CreatedAt:         createdAt,
		EventID:           uint(eventIDInt),
		BuyerID:           uint(buyerIDInt),
		CurrencyCode:      order.CurrencyCode,
		AmountMinor:       order.AmountMinor,
		Status:            string(status),
		PaymentProvider:   order.PaymentProvider,
		PaymentAccountID:  uint(paymentAccountIDInt),
		PaymentSessionID:  order.PaymentSessionID,
		PaymentIntentID:   order.PaymentIntentID,
		ConfirmedAt:       order.ConfirmedAt,
		InvoiceID:         order.InvoiceID,
		InvoiceURL:        order.InvoiceURL,
		TicketIssueStatus: string(order.TicketIssueStatus),
		TicketIssueError:  order.TicketIssueError,
	}
	if err := g.db.Create(dbOrder).Error; err != nil {
		return nil, err
	}

	if err := g.createOrderAttendees(dbOrder.ID, attendees); err != nil {
		return nil, err
	}

	return dbOrderToZeniOrder(dbOrder), nil
}

func (g *gormZenaoDB) createOrderAttendees(orderID string, attendees []*zeni.OrderAttendee) error {
	if len(attendees) == 0 {
		return nil
	}
	dbAttendees := make([]OrderAttendee, 0, len(attendees))
	for _, attendee := range attendees {
		if attendee == nil {
			return errors.New("order attendee is nil")
		}

		id := strings.TrimSpace(attendee.ID)
		if id == "" {
			id = uuid.NewString()
		}

		userIDInt, err := strconv.ParseUint(attendee.UserID, 10, 64)
		if err != nil {
			return fmt.Errorf("parse user id: %w", err)
		}

		priceIDInt, err := strconv.ParseUint(attendee.PriceID, 10, 64)
		if err != nil {
			return fmt.Errorf("parse price id: %w", err)
		}

		priceGroupIDInt, err := strconv.ParseUint(attendee.PriceGroupID, 10, 64)
		if err != nil {
			return fmt.Errorf("parse price group id: %w", err)
		}

		dbAttendees = append(dbAttendees, OrderAttendee{
			ID:           id,
			CreatedAt:    attendee.CreatedAt,
			OrderID:      orderID,
			PriceID:      uint(priceIDInt),
			PriceGroupID: uint(priceGroupIDInt),
			UserID:       uint(userIDInt),
			AmountMinor:  attendee.AmountMinor,
			CurrencyCode: attendee.CurrencyCode,
		})
	}
	return g.db.Create(&dbAttendees).Error
}

// GetOrder implements zeni.DB.
func (g *gormZenaoDB) GetOrder(orderID string) (*zeni.Order, error) {
	g, span := g.trace("gzdb.GetOrder")
	defer span.End()

	var order Order
	if err := g.db.First(&order, "id = ?", orderID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}

	return dbOrderToZeniOrder(&order), nil
}

// ListOrdersByBuyer implements zeni.DB.
func (g *gormZenaoDB) ListOrdersByBuyer(buyerID string) ([]*zeni.Order, error) {
	g, span := g.trace("gzdb.ListOrdersByBuyer")
	defer span.End()

	if strings.TrimSpace(buyerID) == "" {
		return nil, errors.New("buyer id is required")
	}

	buyerIDInt, err := strconv.ParseUint(buyerID, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("parse buyer id: %w", err)
	}

	var orders []Order
	if err := g.db.
		Where("buyer_id = ?", buyerIDInt).
		Order("created_at DESC, id DESC").
		Find(&orders).Error; err != nil {
		return nil, err
	}

	result := make([]*zeni.Order, len(orders))
	for i := range orders {
		result[i] = dbOrderToZeniOrder(&orders[i])
	}

	return result, nil
}

// GetOrderAttendees implements zeni.DB.
func (g *gormZenaoDB) GetOrderAttendees(orderID string) ([]*zeni.OrderAttendee, error) {
	g, span := g.trace("gzdb.GetOrderAttendees")
	defer span.End()

	var attendees []OrderAttendee
	if err := g.db.Where("order_id = ?", orderID).Order("created_at ASC, id ASC").Find(&attendees).Error; err != nil {
		return nil, err
	}

	result := make([]*zeni.OrderAttendee, 0, len(attendees))
	for _, attendee := range attendees {
		result = append(result, &zeni.OrderAttendee{
			ID:           attendee.ID,
			CreatedAt:    attendee.CreatedAt,
			OrderID:      attendee.OrderID,
			PriceID:      fmt.Sprintf("%d", attendee.PriceID),
			PriceGroupID: fmt.Sprintf("%d", attendee.PriceGroupID),
			UserID:       fmt.Sprintf("%d", attendee.UserID),
			AmountMinor:  attendee.AmountMinor,
			CurrencyCode: attendee.CurrencyCode,
		})
	}

	return result, nil
}

// GetOrderTickets implements zeni.DB.
func (g *gormZenaoDB) GetOrderTickets(orderID string) ([]*zeni.SoldTicket, error) {
	g, span := g.trace("gzdb.GetOrderTickets")
	defer span.End()

	if strings.TrimSpace(orderID) == "" {
		return nil, errors.New("order id is required")
	}

	var tickets []*SoldTicket
	if err := g.db.
		Model(&SoldTicket{}).
		Preload("Checkin").
		Preload("User").
		Where("order_id = ?", orderID).
		Order("id ASC").
		Find(&tickets).Error; err != nil {
		return nil, err
	}

	result := make([]*zeni.SoldTicket, len(tickets))
	for i, ticket := range tickets {
		var err error
		result[i], err = dbSoldTicketToZeniSoldTicket(ticket)
		if err != nil {
			return nil, err
		}
	}

	return result, nil
}

// GetOrderPaymentAccount implements zeni.DB.
func (g *gormZenaoDB) GetOrderPaymentAccount(orderID string) (*zeni.PaymentAccount, error) {
	g, span := g.trace("gzdb.GetOrderPaymentAccount")
	defer span.End()

	var account PaymentAccount
	err := g.db.Model(&PaymentAccount{}).
		Joins("JOIN orders ON orders.payment_account_id = payment_accounts.id").
		Where("orders.id = ?", orderID).
		First(&account).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}

	return dbPaymentAccountToZeniPaymentAccount(&account), nil
}

// UpdateOrderPaymentSession implements zeni.DB.
func (g *gormZenaoDB) UpdateOrderSetPaymentSession(orderID string, provider string, sessionID string) error {
	res := g.db.Model(&Order{}).Where("id = ? AND status = ? AND COALESCE(payment_session_id, '') = ''", orderID, zeni.OrderStatusPending).Updates(map[string]any{
		"payment_provider":   provider,
		"payment_session_id": sessionID,
	})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// UpdateOrderConfirmation implements zeni.DB.
func (g *gormZenaoDB) UpdateOrderConfirmation(orderID string, status zeni.OrderStatus, paymentIntentID string, confirmedAt int64) error {
	g, span := g.trace("gzdb.UpdateOrderConfirmation")
	defer span.End()

	updates := map[string]any{
		"status":       status,
		"confirmed_at": confirmedAt,
	}
	if strings.TrimSpace(paymentIntentID) != "" {
		updates["payment_intent_id"] = paymentIntentID
	}

	res := g.db.Model(&Order{}).Where("id = ?", orderID).Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// UpdateOrderConfirmationOnce implements zeni.DB.
func (g *gormZenaoDB) UpdateOrderConfirmationOnce(orderID string, status zeni.OrderStatus, paymentIntentID string, confirmedAt int64) (bool, error) {
	g, span := g.trace("gzdb.UpdateOrderConfirmationOnce")
	defer span.End()

	updates := map[string]any{
		"status":       status,
		"confirmed_at": confirmedAt,
	}
	if strings.TrimSpace(paymentIntentID) != "" {
		updates["payment_intent_id"] = paymentIntentID
	}

	res := g.db.Model(&Order{}).
		Where("id = ? AND (confirmed_at IS NULL OR confirmed_at = 0 OR status != ?)", orderID, zeni.OrderStatusSuccess).
		Updates(updates)
	if res.Error != nil {
		return false, res.Error
	}
	if res.RowsAffected == 0 {
		return false, nil
	}
	return true, nil
}

// ClaimOrderTicketIssue runs as the first write in the issuance transaction.
func (g *gormZenaoDB) ClaimOrderTicketIssue(orderID string) (bool, error) {
	result := g.db.Model(&Order{}).
		Where("id = ? AND COALESCE(ticket_issue_status, '') NOT IN ?", orderID, []zeni.TicketIssueStatus{zeni.TicketIssueStatusIssuing, zeni.TicketIssueStatusIssued}).
		Update("ticket_issue_status", zeni.TicketIssueStatusIssuing)
	return result.RowsAffected == 1, result.Error
}

// UpdateOrderTicketIssue implements zeni.DB.
func (g *gormZenaoDB) UpdateOrderTicketIssue(orderID string, status zeni.TicketIssueStatus, errMsg string) error {
	g, span := g.trace("gzdb.UpdateOrderTicketIssue")
	defer span.End()

	updates := map[string]any{
		"ticket_issue_status": status,
		"ticket_issue_error":  errMsg,
	}

	query := g.db.Model(&Order{}).Where("id = ?", orderID)
	if status == zeni.TicketIssueStatusFailed {
		query = query.Where("COALESCE(ticket_issue_status, '') != ?", zeni.TicketIssueStatusIssued)
	}
	res := query.Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		if status == zeni.TicketIssueStatusFailed {
			var issuedCount int64
			if err := g.db.Model(&Order{}).
				Where("id = ? AND ticket_issue_status = ?", orderID, zeni.TicketIssueStatusIssued).
				Count(&issuedCount).Error; err != nil {
				return err
			}
			if issuedCount > 0 {
				return nil
			}
		}
		return gorm.ErrRecordNotFound
	}
	return nil
}

// UpdateOrderStatus implements zeni.DB.
func (g *gormZenaoDB) UpdateOrderSetStatus(orderID string, status zeni.OrderStatus) error {
	res := g.db.Model(&Order{}).Where("id = ?", orderID).Update("status", status)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// ExpirePendingOrderAndReleaseHolds atomically transitions a still-pending order
// matching expectedSessionID to failed and removes its ticket holds.
func (g *gormZenaoDB) ExpirePendingOrderAndReleaseHolds(orderID string, expectedSessionID string) (bool, error) {
	g, span := g.trace("gzdb.ExpirePendingOrderAndReleaseHolds")
	defer span.End()

	if strings.TrimSpace(orderID) == "" || strings.TrimSpace(expectedSessionID) == "" {
		return false, nil
	}

	var expired bool
	err := g.db.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&Order{}).
			Where("id = ? AND status = ? AND payment_session_id = ?", orderID, zeni.OrderStatusPending, expectedSessionID).
			Update("status", zeni.OrderStatusFailed)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return nil
		}
		if err := tx.Where("order_id = ?", orderID).Delete(&TicketHold{}).Error; err != nil {
			return err
		}
		expired = true
		return nil
	})
	return expired, err
}

// CreateTicketHold implements zeni.DB.
func (g *gormZenaoDB) CreateTicketHold(hold *zeni.TicketHold) (*zeni.TicketHold, error) {
	if hold == nil {
		return nil, errors.New("ticket hold is nil")
	}
	eventIDInt, err := strconv.ParseUint(hold.EventID, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("parse event id: %w", err)
	}
	priceGroupIDInt, err := strconv.ParseUint(hold.PriceGroupID, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("parse price group id: %w", err)
	}
	createdAt := hold.CreatedAt
	if createdAt == 0 {
		createdAt = time.Now().Unix()
	}
	dbHold := &TicketHold{
		CreatedAt:    createdAt,
		EventID:      uint(eventIDInt),
		PriceGroupID: uint(priceGroupIDInt),
		OrderID:      hold.OrderID,
		Quantity:     hold.Quantity,
		ExpiresAt:    hold.ExpiresAt,
	}
	if err := g.db.Create(dbHold).Error; err != nil {
		return nil, err
	}
	return &zeni.TicketHold{
		CreatedAt:    dbHold.CreatedAt,
		ID:           fmt.Sprintf("%d", dbHold.ID),
		EventID:      fmt.Sprintf("%d", dbHold.EventID),
		PriceGroupID: fmt.Sprintf("%d", dbHold.PriceGroupID),
		OrderID:      dbHold.OrderID,
		Quantity:     dbHold.Quantity,
		ExpiresAt:    dbHold.ExpiresAt,
	}, nil
}

// DeleteTicketHoldsByOrderID implements zeni.DB.
func (g *gormZenaoDB) DeleteTicketHoldsByOrderID(orderID string) error {
	return g.db.Where("order_id = ?", orderID).Delete(&TicketHold{}).Error
}

// DeleteExpiredTicketHolds implements zeni.DB.
func (g *gormZenaoDB) DeleteExpiredTicketHolds(eventID string, nowUnix int64) error {
	eventIDInt, err := strconv.ParseUint(eventID, 10, 64)
	if err != nil {
		return fmt.Errorf("parse event id: %w", err)
	}
	return g.db.Where("event_id = ? AND expires_at <= ?", eventIDInt, nowUnix).Delete(&TicketHold{}).Error
}

func (g *gormZenaoDB) EventHasTicketsForUsers(eventID string, userIDs []string) (bool, error) {
	var exists bool
	query := g.db.Model(&SoldTicket{}).Select("1").Where("event_id = ? AND user_id IN ?", eventID, userIDs)
	err := g.db.Raw("SELECT EXISTS (?)", query).Scan(&exists).Error
	return exists, err
}

func parseUintIDs(ids []string) ([]uint, error) {
	parsed := make([]uint, 0, len(ids))
	for _, raw := range ids {
		idInt, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("parse id %q: %w", raw, err)
		}
		parsed = append(parsed, uint(idInt))
	}
	return parsed, nil
}

func eventHasActiveHoldsForUsersTx(tx *gorm.DB, eventID uint, userIDs []uint, nowUnix int64, excludeOrderID string) (bool, error) {
	if len(userIDs) == 0 {
		return false, nil
	}
	query := tx.Model(&OrderAttendee{}).
		Select("1").
		Joins("JOIN ticket_holds ON ticket_holds.order_id = order_attendees.order_id AND ticket_holds.price_group_id = order_attendees.price_group_id").
		Where("ticket_holds.event_id = ? AND ticket_holds.expires_at > ? AND order_attendees.user_id IN ?", eventID, nowUnix, userIDs)
	excludeOrderID = strings.TrimSpace(excludeOrderID)
	if excludeOrderID != "" {
		query = query.Where("ticket_holds.order_id != ?", excludeOrderID)
	}
	var exists bool
	err := tx.Raw("SELECT EXISTS (?)", query).Scan(&exists).Error
	return exists, err
}

func loadOrderPriorityTx(tx *gorm.DB, orderID string) (Order, bool, error) {
	orderID = strings.TrimSpace(orderID)
	if orderID == "" {
		return Order{}, false, nil
	}
	var ref Order
	err := tx.Select("id", "created_at").Where("id = ?", orderID).First(&ref).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Order{}, false, nil
	}
	if err != nil {
		return Order{}, false, err
	}
	return ref, true, nil
}

func eventHasActiveReservationsForUsersTx(tx *gorm.DB, eventID uint, userIDs []uint, nowUnix int64, excludeOrderID string) (bool, error) {
	if len(userIDs) == 0 {
		return false, nil
	}
	hasHold, err := eventHasActiveHoldsForUsersTx(tx, eventID, userIDs, nowUnix, excludeOrderID)
	if err != nil || hasHold {
		return hasHold, err
	}

	excludeOrderID = strings.TrimSpace(excludeOrderID)
	unissuedQuery := tx.Model(&OrderAttendee{}).
		Select("1").
		Joins("JOIN orders ON orders.id = order_attendees.order_id").
		Where("orders.event_id = ? AND orders.status = ? AND COALESCE(orders.ticket_issue_status, '') != ? AND order_attendees.user_id IN ?",
			eventID, zeni.OrderStatusSuccess, zeni.TicketIssueStatusIssued, userIDs).
		Where("NOT EXISTS (SELECT 1 FROM sold_tickets WHERE sold_tickets.order_attendee_id = order_attendees.id AND sold_tickets.deleted_at IS NULL)").
		Where("NOT EXISTS (SELECT 1 FROM ticket_holds WHERE ticket_holds.order_id = orders.id AND ticket_holds.event_id = ? AND ticket_holds.price_group_id = order_attendees.price_group_id AND ticket_holds.expires_at > ?)", eventID, nowUnix)
	if excludeOrderID != "" {
		unissuedQuery = unissuedQuery.Where("orders.id != ?", excludeOrderID)
		refOrder, found, err := loadOrderPriorityTx(tx, excludeOrderID)
		if err != nil {
			return false, err
		}
		if found {
			// Strict deterministic total order (created_at ASC, id ASC) among
			// competing paid-but-unissued orders whose holds have expired so
			// two recovering orders can never mutually deadlock each other.
			unissuedQuery = unissuedQuery.Where(
				"(orders.created_at < ? OR (orders.created_at = ? AND orders.id < ?))",
				refOrder.CreatedAt, refOrder.CreatedAt, refOrder.ID,
			)
		}
	}
	var exists bool
	err = tx.Raw("SELECT EXISTS (?)", unissuedQuery).Scan(&exists).Error
	return exists, err
}

// countReservedTicketsTx counts seats reserved by two disjoint sets:
//  1. Active unexpired ticket holds (regardless of order status), and
//  2. Attendees of paid-but-unissued orders (status='success' and
//     ticket_issue_status != 'issued') that do not have a live sold_tickets row
//     and do not currently hold an active unexpired ticket_hold for that price group.
//
// When excludeOrderID is provided (order recovery without an active own hold),
// competing paid-but-unissued orders without active holds are filtered by a
// strict deterministic total order (created_at ASC, id ASC) so two competing
// recovering paid orders can never mutually block each other indefinitely.
func countReservedTicketsTx(tx *gorm.DB, eventID uint, priceGroupID *uint, nowUnix int64, excludeOrderID string) (int64, error) {
	excludeOrderID = strings.TrimSpace(excludeOrderID)

	holdsQuery := tx.Model(&TicketHold{}).
		Where("ticket_holds.event_id = ? AND ticket_holds.expires_at > ?", eventID, nowUnix)
	if priceGroupID != nil {
		holdsQuery = holdsQuery.Where("ticket_holds.price_group_id = ?", *priceGroupID)
	}
	if excludeOrderID != "" {
		holdsQuery = holdsQuery.Where("ticket_holds.order_id != ?", excludeOrderID)
	}
	var activeHolds int64
	if err := holdsQuery.Select("COALESCE(SUM(ticket_holds.quantity), 0)").Row().Scan(&activeHolds); err != nil {
		return 0, err
	}

	unissuedQuery := tx.Model(&OrderAttendee{}).
		Joins("JOIN orders ON orders.id = order_attendees.order_id").
		Where("orders.event_id = ? AND orders.status = ? AND COALESCE(orders.ticket_issue_status, '') != ?",
			eventID, zeni.OrderStatusSuccess, zeni.TicketIssueStatusIssued).
		Where("NOT EXISTS (SELECT 1 FROM sold_tickets WHERE sold_tickets.order_attendee_id = order_attendees.id AND sold_tickets.deleted_at IS NULL)").
		Where("NOT EXISTS (SELECT 1 FROM ticket_holds WHERE ticket_holds.order_id = orders.id AND ticket_holds.event_id = ? AND ticket_holds.price_group_id = order_attendees.price_group_id AND ticket_holds.expires_at > ?)", eventID, nowUnix)
	if priceGroupID != nil {
		unissuedQuery = unissuedQuery.Where("order_attendees.price_group_id = ?", *priceGroupID)
	}
	if excludeOrderID != "" {
		unissuedQuery = unissuedQuery.Where("orders.id != ?", excludeOrderID)
		refOrder, found, err := loadOrderPriorityTx(tx, excludeOrderID)
		if err != nil {
			return 0, err
		}
		if found {
			unissuedQuery = unissuedQuery.Where(
				"(orders.created_at < ? OR (orders.created_at = ? AND orders.id < ?))",
				refOrder.CreatedAt, refOrder.CreatedAt, refOrder.ID,
			)
		}
	}
	var unissuedPaid int64
	if err := unissuedQuery.Count(&unissuedPaid).Error; err != nil {
		return 0, err
	}

	return activeHolds + unissuedPaid, nil
}

// EventHasActiveHoldsForUsers checks whether any user has an unexpired ticket hold on the event.
func (g *gormZenaoDB) EventHasActiveHoldsForUsers(eventID string, userIDs []string, nowUnix int64, excludeOrderID string) (bool, error) {
	if len(userIDs) == 0 {
		return false, nil
	}
	eventIDInt, err := strconv.ParseUint(eventID, 10, 64)
	if err != nil {
		return false, fmt.Errorf("parse event id: %w", err)
	}
	parsedUserIDs, err := parseUintIDs(userIDs)
	if err != nil {
		return false, err
	}
	return eventHasActiveHoldsForUsersTx(g.db, uint(eventIDInt), parsedUserIDs, nowUnix, excludeOrderID)
}

// EventHasActiveReservationsForUsers checks whether any user has an unexpired
// ticket hold OR a paid-but-unissued order attendee reservation on the event.
func (g *gormZenaoDB) EventHasActiveReservationsForUsers(eventID string, userIDs []string, nowUnix int64, excludeOrderID string) (bool, error) {
	if len(userIDs) == 0 {
		return false, nil
	}
	eventIDInt, err := strconv.ParseUint(eventID, 10, 64)
	if err != nil {
		return false, fmt.Errorf("parse event id: %w", err)
	}
	parsedUserIDs, err := parseUintIDs(userIDs)
	if err != nil {
		return false, err
	}
	return eventHasActiveReservationsForUsersTx(g.db, uint(eventIDInt), parsedUserIDs, nowUnix, excludeOrderID)
}

// EventHasPaidTicketsOrOrders reports whether an event has any live sold paid
// tickets or any non-terminal paid order. It fails closed on unresolved pending
// orders (even after their local checkout hold has expired) so a delayed
// Stripe webhook payment cannot be stranded on a soft-deleted event. Only
// terminal "failed", "expired", or "cancelled" orders allow cancellation.
func (g *gormZenaoDB) EventHasPaidTicketsOrOrders(eventID string) (bool, error) {
	eventIDInt, err := strconv.ParseUint(eventID, 10, 64)
	if err != nil {
		return false, fmt.Errorf("parse event id: %w", err)
	}

	var paidTicketCount int64
	if err := g.db.Model(&SoldTicket{}).
		Where("event_id = ? AND ((amount_minor IS NOT NULL AND amount_minor > 0) OR (order_id IS NOT NULL AND order_id != ''))", eventIDInt).
		Count(&paidTicketCount).Error; err != nil {
		return false, err
	}
	if paidTicketCount > 0 {
		return true, nil
	}

	var unresolvedOrderCount int64
	if err := g.db.Model(&Order{}).
		Where("event_id = ? AND amount_minor > 0 AND LOWER(COALESCE(status, '')) NOT IN ?",
			eventIDInt, []string{string(zeni.OrderStatusFailed), "expired", "cancelled"}).
		Count(&unresolvedOrderCount).Error; err != nil {
		return false, err
	}
	return unresolvedOrderCount > 0, nil
}

// CountEventSoldTickets implements zeni.DB.
func (g *gormZenaoDB) CountEventSoldTickets(eventID string, priceGroupID string) (uint32, error) {
	query := g.db.Model(&SoldTicket{}).Where("event_id = ?", eventID)
	if priceGroupID != "" {
		query = query.Where("price_group_id = ?", priceGroupID)
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return 0, err
	}
	return uint32(count), nil
}

// An empty priceGroupID counts holds across the entire event.
func (g *gormZenaoDB) CountActiveTicketHolds(eventID string, priceGroupID string, nowUnix int64) (uint32, error) {
	return g.CountActiveTicketHoldsExcludingOrder(eventID, priceGroupID, nowUnix, "")
}

// CountActiveTicketHoldsExcludingOrder counts active unexpired ticket holds,
// optionally scoped to priceGroupID and excluding excludeOrderID.
func (g *gormZenaoDB) CountActiveTicketHoldsExcludingOrder(eventID string, priceGroupID string, nowUnix int64, excludeOrderID string) (uint32, error) {
	query := g.db.Model(&TicketHold{}).Where("event_id = ? AND expires_at > ?", eventID, nowUnix)
	if priceGroupID != "" {
		query = query.Where("price_group_id = ?", priceGroupID)
	}
	if excludeOrderID = strings.TrimSpace(excludeOrderID); excludeOrderID != "" {
		query = query.Where("order_id != ?", excludeOrderID)
	}
	var total int64
	if err := query.Select("COALESCE(SUM(quantity), 0)").Row().Scan(&total); err != nil {
		return 0, err
	}
	return uint32(total), nil
}

// CountReservedTickets implements zeni.DB.
// An empty priceGroupID counts reserved seats across the entire event.
func (g *gormZenaoDB) CountReservedTickets(eventID string, priceGroupID string, nowUnix int64, excludeOrderID string) (uint32, error) {
	eventIDInt, err := strconv.ParseUint(eventID, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse event id: %w", err)
	}
	var groupIDPtr *uint
	if strings.TrimSpace(priceGroupID) != "" {
		groupIDInt, err := strconv.ParseUint(priceGroupID, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("parse price group id: %w", err)
		}
		val := uint(groupIDInt)
		groupIDPtr = &val
	}
	total, err := countReservedTicketsTx(g.db, uint(eventIDInt), groupIDPtr, nowUnix, excludeOrderID)
	if err != nil {
		return 0, err
	}
	return uint32(total), nil
}

// OrderHasActiveTicketHolds reports whether orderID currently holds active
// unexpired TicketHold rows covering every requested price group quantity.
func (g *gormZenaoDB) OrderHasActiveTicketHolds(orderID string, quantitiesByGroup map[string]int, nowUnix int64) (bool, error) {
	orderID = strings.TrimSpace(orderID)
	if orderID == "" || len(quantitiesByGroup) == 0 {
		return false, nil
	}
	type groupSum struct {
		PriceGroupID uint
		Total        int64
	}
	var rows []groupSum
	if err := g.db.Model(&TicketHold{}).
		Select("price_group_id, COALESCE(SUM(quantity), 0) AS total").
		Where("order_id = ? AND expires_at > ?", orderID, nowUnix).
		Group("price_group_id").
		Scan(&rows).Error; err != nil {
		return false, err
	}
	heldByGroup := make(map[string]int64, len(rows))
	for _, row := range rows {
		heldByGroup[fmt.Sprintf("%d", row.PriceGroupID)] = row.Total
	}
	for groupID, qty := range quantitiesByGroup {
		if heldByGroup[groupID] < int64(qty) {
			return false, nil
		}
	}
	return true, nil
}

// ListOrderAttendeeTicketIDs implements zeni.DB.
func (g *gormZenaoDB) ListOrderAttendeeTicketIDs(orderID string) ([]string, error) {
	g, span := g.trace("gzdb.ListOrderAttendeeTicketIDs")
	defer span.End()

	var orderAttendeeID []string
	if err := g.db.Model(&SoldTicket{}).
		Select("order_attendee_id").
		Where("order_id = ? AND order_attendee_id IS NOT NULL AND order_attendee_id != ''", orderID).
		Pluck("order_attendee_id", &orderAttendeeID).Error; err != nil {
		return nil, err
	}

	return orderAttendeeID, nil
}

// CreateSoldTickets implements zeni.DB.
func (g *gormZenaoDB) CreateSoldTickets(tickets []*zeni.SoldTicket) error {
	if len(tickets) == 0 {
		return nil
	}

	for _, ticket := range tickets {
		if ticket == nil {
			return errors.New("sold ticket is nil")
		}
		if ticket.Ticket == nil {
			return errors.New("ticket data is required")
		}
		if strings.TrimSpace(ticket.OrderAttendeeID) == "" {
			return errors.New("order attendee id is required")
		}

		var priceIDInt *uint
		if strings.TrimSpace(ticket.PriceID) != "" {
			parsed, err := strconv.ParseUint(ticket.PriceID, 10, 64)
			if err != nil {
				return fmt.Errorf("parse price id: %w", err)
			}
			val := uint(parsed)
			priceIDInt = &val
		}

		var priceGroupIDInt *uint
		if strings.TrimSpace(ticket.PriceGroupID) != "" {
			parsed, err := strconv.ParseUint(ticket.PriceGroupID, 10, 64)
			if err != nil {
				return fmt.Errorf("parse price group id: %w", err)
			}
			val := uint(parsed)
			priceGroupIDInt = &val
		}

		orderID := strings.TrimSpace(ticket.OrderID)
		if orderID == "" {
			return errors.New("order id is required")
		}

		orderAttendeeID := strings.TrimSpace(ticket.OrderAttendeeID)
		secret := ticket.Ticket.Secret()
		pubkey := ticket.Ticket.Pubkey()
		if secret == "" || pubkey == "" {
			return errors.New("ticket secret and pubkey are required")
		}

		currencyCode := strings.TrimSpace(ticket.CurrencyCode)
		amountMinor := ticket.AmountMinor
		var amountMinorPtr *int64
		if amountMinor != 0 || currencyCode != "" {
			amountMinorPtr = &amountMinor
		}

		if err := g.participate(
			ticket.EventID,
			ticket.BuyerID,
			ticket.UserID,
			secret,
			"",
			false,
			&orderID,
			priceIDInt,
			priceGroupIDInt,
			&orderAttendeeID,
			currencyCode,
			amountMinorPtr,
		); err != nil {
			return err
		}
	}

	return nil
}
