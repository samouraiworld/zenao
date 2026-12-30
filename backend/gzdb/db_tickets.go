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

// Participate implements zeni.DB.
// Uses a GORM transaction to atomically check capacity, prevent duplicates,
// and insert the ticket + role. This prevents race conditions where concurrent
// requests could both pass the capacity check and cause overbooking.
func (g *gormZenaoDB) Participate(eventID string, buyerID string, userID string, ticketSecret string, password string, needPassword bool) error {
	return g.participate(eventID, buyerID, userID, ticketSecret, password, needPassword, nil, nil, nil, nil, "", nil)
}

func (g *gormZenaoDB) participate(
	eventID string,
	buyerID string,
	userID string,
	ticketSecret string,
	password string,
	needPassword bool,
	orderID *string,
	priceID *uint,
	priceGroupID *uint,
	orderAttendeeID *string,
	currencyCode string,
	amountMinor *int64,
) error {
	g, span := g.trace("gzdb.participate")
	defer span.End()

	buyerIDint, err := strconv.ParseUint(buyerID, 10, 32)
	if err != nil {
		return err
	}

	userIDint, err := strconv.ParseUint(userID, 10, 32)
	if err != nil {
		return err
	}

	ticket, err := zeni.NewTicketFromSecret(ticketSecret)
	if err != nil {
		return err
	}

	evt, err := g.getDBEvent(eventID)
	if err != nil {
		return err
	}

	if needPassword {
		validPass, err := validatePasswordContext(g.db.Statement.Context, password, evt.PasswordHash)
		if err != nil {
			return err
		}
		if !validPass {
			return errors.New("invalid password")
		}
	}

	// Wrap capacity check + ticket insert + role assignment in a single
	// GORM transaction. SQLite acquires an EXCLUSIVE lock on the first write
	// within a transaction, which serializes concurrent Participate calls
	// and prevents the TOCTOU race on the capacity check.
	return g.db.Transaction(func(tx *gorm.DB) error {
		nowUnix := time.Now().Unix()

		var participantsCount int64
		if err := tx.Model(&SoldTicket{}).Where("event_id = ?", evt.ID).Count(&participantsCount).Error; err != nil {
			return err
		}

		excludeOrderID := ""
		hasActiveOwnHold := false
		if orderID != nil && strings.TrimSpace(*orderID) != "" {
			excludeOrderID = strings.TrimSpace(*orderID)
			if err := tx.Raw(
				"SELECT EXISTS (SELECT 1 FROM ticket_holds WHERE order_id = ? AND event_id = ? AND expires_at > ?)",
				excludeOrderID, evt.ID, nowUnix,
			).Scan(&hasActiveOwnHold).Error; err != nil {
				return err
			}
		}

		var reservedCount int64
		if hasActiveOwnHold {
			if err := tx.Model(&TicketHold{}).
				Where("event_id = ? AND expires_at > ? AND order_id != ?", evt.ID, nowUnix, excludeOrderID).
				Select("COALESCE(SUM(quantity), 0)").
				Row().Scan(&reservedCount); err != nil {
				return err
			}
		} else {
			reservedCount, err = countReservedTicketsTx(tx, evt.ID, nil, nowUnix, excludeOrderID)
			if err != nil {
				return err
			}
		}

		remaining := int64(evt.Capacity) - participantsCount - reservedCount
		if remaining <= 0 {
			return errors.New("sold out")
		}

		var count int64
		if err := tx.Model(&SoldTicket{}).Where("event_id = ? AND user_id = ?", evt.ID, userIDint).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return errors.New("user is already participant for this event")
		}

		var hasUserReservation bool
		if hasActiveOwnHold {
			hasUserReservation, err = eventHasActiveHoldsForUsersTx(tx, evt.ID, []uint{uint(userIDint)}, nowUnix, excludeOrderID)
		} else {
			hasUserReservation, err = eventHasActiveReservationsForUsersTx(tx, evt.ID, []uint{uint(userIDint)}, nowUnix, excludeOrderID)
		}
		if err != nil {
			return err
		}
		if hasUserReservation {
			return errors.New("attendee already has an active checkout reservation for this event")
		}

		if strings.TrimSpace(currencyCode) != "" {
			currencyCode = strings.ToUpper(strings.TrimSpace(currencyCode))
		}

		var resolvedPriceGroupID *uint
		if priceGroupID != nil {
			resolvedPriceGroupID = priceGroupID
		} else {
			var group PriceGroup
			err := tx.
				Select("id").
				Where("event_id = ?", evt.ID).
				Order("id ASC").
				First(&group).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if group.ID != 0 {
				resolvedPriceGroupID = &group.ID
			}
		}

		createDB := tx
		if orderAttendeeID != nil && strings.TrimSpace(*orderAttendeeID) != "" {
			createDB = createDB.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "order_attendee_id"}},
				DoNothing: true,
			})
		}

		if err := createDB.Create(&SoldTicket{
			EventID:         evt.ID,
			BuyerID:         uint(buyerIDint),
			UserID:          uint(userIDint),
			OrderID:         orderID,
			PriceID:         priceID,
			PriceGroupID:    resolvedPriceGroupID,
			OrderAttendeeID: orderAttendeeID,
			AmountMinor:     amountMinor,
			CurrencyCode:    currencyCode,
			Secret:          ticket.Secret(),
			Pubkey:          ticket.Pubkey(),
		}).Error; err != nil {
			return err
		}

		participant := &EntityRole{
			EntityType: zeni.EntityTypeUser,
			EntityID:   uint(userIDint),
			OrgType:    zeni.EntityTypeEvent,
			OrgID:      evt.ID,
			Role:       zeni.RoleParticipant,
		}

		if err := tx.Save(participant).Error; err != nil {
			return err
		}

		return nil
	})
}

// CancelParticipation implements zeni.DB.
func (g *gormZenaoDB) CancelParticipation(eventID string, userID string) error {
	g, span := g.trace("gzdb.CancelParticipation")
	defer span.End()

	evtIDInt, err := strconv.ParseUint(eventID, 10, 64)
	if err != nil {
		return err
	}
	userIDInt, err := strconv.ParseUint(userID, 10, 64)
	if err != nil {
		return err
	}

	if err := g.db.
		Model(&EntityRole{}).Where("org_type = ? AND org_id = ? AND entity_type = ? AND entity_id = ? AND role = ?",
		zeni.EntityTypeEvent, evtIDInt, zeni.EntityTypeUser, userIDInt, zeni.RoleParticipant).
		Delete(&EntityRole{}).Error; err != nil {
		return err
	}

	if err := g.db.Model(&SoldTicket{}).Where("event_id = ? AND user_id = ?", evtIDInt, userIDInt).Delete(&SoldTicket{}).Error; err != nil {
		return err
	}
	return nil
}

// GetDeletedTickets implements zeni.DB.
func (g *gormZenaoDB) GetDeletedTickets(eventID string) ([]*zeni.SoldTicket, error) {
	evtIDInt, err := strconv.ParseUint(eventID, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("parse event id: %w", err)
	}
	var tickets []SoldTicket
	if err := g.db.Unscoped().Where("event_id = ? AND deleted_at IS NOT NULL", evtIDInt).Find(&tickets).Error; err != nil {
		return nil, err
	}
	res := make([]*zeni.SoldTicket, len(tickets))
	for i, ticket := range tickets {
		res[i], err = dbSoldTicketToZeniSoldTicket(&ticket)
		if err != nil {
			return nil, err
		}
	}
	return res, nil
}

// GetEventUserTicket implements zeni.DB.
func (g *gormZenaoDB) GetEventUserTicket(eventID string, userID string) (*zeni.SoldTicket, error) {
	userIDint, err := strconv.ParseUint(userID, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("parse user id: %w", err)
	}

	var ticket *SoldTicket
	err = g.db.Model(&SoldTicket{}).Preload("Checkin").Preload("User").Where("event_id = ? AND user_id = ?", eventID, userIDint).First(&ticket).Error
	if err != nil {
		return nil, err
	}
	res, err := dbSoldTicketToZeniSoldTicket(ticket)
	if err != nil {
		return nil, err
	}
	return res, nil
}

// GetEventUserOrBuyerTickets implements zeni.DB.
func (g *gormZenaoDB) GetEventUserOrBuyerTickets(eventID string, userID string) ([]*zeni.SoldTicket, error) {
	userIDint, err := strconv.ParseUint(userID, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("parse buyer or user id: %w", err)
	}

	tickets := []*SoldTicket{}
	err = g.db.Model(&SoldTicket{}).Preload("Checkin").Preload("User").Find(&tickets, "event_id = ? AND (buyer_id = ? OR user_id = ?)", eventID, userIDint, userIDint).Error
	if err != nil {
		return nil, err
	}

	res := make([]*zeni.SoldTicket, len(tickets))
	for i, ticket := range tickets {
		res[i], err = dbSoldTicketToZeniSoldTicket(ticket)
		if err != nil {
			return nil, err
		}
	}

	return res, nil
}

var (
	errTicketPubkeyNotFound = errors.New("ticket pubkey not found")
	errTicketAlreadyChecked = errors.New("ticket already checked-in")
	errNotEventGatekeeper   = errors.New("user is not gatekeeper or organizer for this event")
)

// Checkin implements zeni.DB.
func (g *gormZenaoDB) Checkin(pubkey string, gatekeeperID string, signature string) (*zeni.Event, error) {
	return g.CheckinWithSigner(pubkey, gatekeeperID, gatekeeperID, signature)
}

// CheckinWithSigner implements zeni.DB.
//
// The signature must be the ticket key's Ed25519 signature over signerID
// (unpadded base64url, see zeni.Ticket.Signature and the frontend scanner).
// Holding the ticket secret is what proves the attendee presented the ticket,
// so a signature that does not verify is rejected before anything is written.
func (g *gormZenaoDB) CheckinWithSigner(pubkey string, gatekeeperID string, signerID string, signature string) (*zeni.Event, error) {
	g, span := g.trace("gzdb.Checkin")
	defer span.End()

	gatekeeperIDint, err := strconv.ParseUint(gatekeeperID, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("parse gatekeeper id: %w", err)
	}

	if err := zeni.VerifyTicketSignature(pubkey, signerID, signature); err != nil {
		return nil, err
	}

	var eventID uint
	err = g.db.Transaction(func(tx *gorm.DB) error {
		var ticket SoldTicket
		res := tx.Model(&SoldTicket{}).Select("id", "event_id").Where("pubkey = ?", pubkey).Limit(1).Find(&ticket)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errTicketPubkeyNotFound
		}
		eventID = ticket.EventID

		// Authorize before revealing whether the ticket was already used.
		var roleCount int64
		if err := tx.Model(&EntityRole{}).
			Where("entity_type = ? AND entity_id = ? AND org_type = ? AND org_id = ? AND role IN ?",
				zeni.EntityTypeUser, gatekeeperIDint, zeni.EntityTypeEvent, ticket.EventID,
				[]string{zeni.RoleGatekeeper, zeni.RoleOrganizer}).
			Count(&roleCount).Error; err != nil {
			return err
		}
		if roleCount == 0 {
			return errNotEventGatekeeper
		}

		// sold_ticket_id is the primary key of checkins: the insert is the
		// single source of truth, so concurrent scans of the same ticket
		// cannot both succeed.
		res = tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&Checkin{
			SoldTicketID: ticket.ID,
			GatekeeperID: uint(gatekeeperIDint),
			Signature:    signature,
		})
		if res.Error != nil {
			if isUniqueConstraintError(res.Error) {
				return errTicketAlreadyChecked
			}
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errTicketAlreadyChecked
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	return g.GetEvent(fmt.Sprint(eventID))
}

func isUniqueConstraintError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") || strings.Contains(msg, "PRIMARY KEY constraint failed")
}
