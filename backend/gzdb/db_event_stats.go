package gzdb

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/samouraiworld/zenao/backend/zeni"
)

// GetEventsListStats implements zeni.DB.
//
// It replaces the per-event GetOrgUsersWithRoles / CountEntities /
// CountCheckedIn calls of event listings with three grouped queries,
// preserving their semantics (soft-deleted roles, users and checkins are
// ignored; user IDs are ordered by ascending ID).
func (g *gormZenaoDB) GetEventsListStats(eventIDs []string) (map[string]*zeni.EventListStats, error) {
	g, span := g.trace("gzdb.GetEventsListStats")
	defer span.End()

	res := make(map[string]*zeni.EventListStats, len(eventIDs))
	if len(eventIDs) == 0 {
		return res, nil
	}

	byID := make(map[uint]*zeni.EventListStats, len(eventIDs))
	ids := make([]uint, 0, len(eventIDs))
	for _, id := range eventIDs {
		v, err := strconv.ParseUint(id, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("parse event id %q: %w", id, err)
		}
		if _, dup := byID[uint(v)]; dup {
			res[id] = byID[uint(v)]
			continue
		}
		stats := &zeni.EventListStats{OrganizerIDs: []string{}, GatekeeperIDs: []string{}}
		byID[uint(v)] = stats
		res[id] = stats
		ids = append(ids, uint(v))
	}

	var roleRows []struct {
		OrgID    uint
		EntityID uint
		Role     string
	}
	if err := g.db.Table("entity_roles").
		Select("entity_roles.org_id, entity_roles.entity_id, entity_roles.role").
		Joins("JOIN users ON users.id = entity_roles.entity_id AND users.deleted_at IS NULL").
		Where("entity_roles.deleted_at IS NULL AND entity_roles.org_type = ? AND entity_roles.entity_type = ? AND entity_roles.org_id IN ? AND entity_roles.role IN ?",
			zeni.EntityTypeEvent, zeni.EntityTypeUser, ids, []string{zeni.RoleOrganizer, zeni.RoleGatekeeper}).
		Order("entity_roles.org_id ASC, entity_roles.entity_id ASC").
		Scan(&roleRows).Error; err != nil {
		return nil, fmt.Errorf("query event roles: %w", err)
	}
	for _, r := range roleRows {
		stats, ok := byID[r.OrgID]
		if !ok {
			continue
		}
		userID := strconv.FormatUint(uint64(r.EntityID), 10)
		switch r.Role {
		case zeni.RoleOrganizer:
			stats.OrganizerIDs = append(stats.OrganizerIDs, userID)
		case zeni.RoleGatekeeper:
			stats.GatekeeperIDs = append(stats.GatekeeperIDs, userID)
		}
	}

	var participantRows []struct {
		ID uint
		N  int64
	}
	if err := g.db.Table("entity_roles").
		Select("org_id AS id, COUNT(*) AS n").
		Where("deleted_at IS NULL AND org_type = ? AND entity_type = ? AND role = ? AND org_id IN ?",
			zeni.EntityTypeEvent, zeni.EntityTypeUser, zeni.RoleParticipant, ids).
		Group("org_id").
		Scan(&participantRows).Error; err != nil {
		return nil, fmt.Errorf("count event participants: %w", err)
	}
	for _, r := range participantRows {
		if stats, ok := byID[r.ID]; ok {
			stats.Participants = uint32(r.N)
		}
	}

	var checkinRows []struct {
		ID uint
		N  int64
	}
	if err := g.db.Table("checkins").
		Select("sold_tickets.event_id AS id, COUNT(*) AS n").
		Joins("JOIN sold_tickets ON sold_tickets.id = checkins.sold_ticket_id").
		Where("checkins.deleted_at IS NULL AND sold_tickets.event_id IN ?", ids).
		Group("sold_tickets.event_id").
		Scan(&checkinRows).Error; err != nil {
		return nil, fmt.Errorf("count event checkins: %w", err)
	}
	for _, r := range checkinRows {
		if stats, ok := byID[r.ID]; ok {
			stats.CheckedIn = uint32(r.N)
		}
	}

	return res, nil
}

// Ping implements zeni.DB.
func (g *gormZenaoDB) Ping(ctx context.Context) error {
	var one int
	if err := g.db.WithContext(ctx).Raw("SELECT 1").Scan(&one).Error; err != nil {
		return err
	}
	if one != 1 {
		return errors.New("unexpected database ping result")
	}
	return nil
}
