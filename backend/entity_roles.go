package main

import (
	"context"
	"errors"
	"slices"
	"strconv"

	"connectrpc.com/connect"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
)

func (s *ZenaoServer) isActorSelfOrOwnedTeam(ctx context.Context, actor *Actor, entityType, entityID string) bool {
	if actor == nil || entityType != zeni.EntityTypeUser {
		return false
	}
	if actor.ID() == entityID || actor.UserID() == entityID {
		return true
	}
	teamRoles, err := s.DB.WithContext(ctx).EntityRoles(zeni.EntityTypeUser, actor.UserID(), zeni.EntityTypeTeam, entityID)
	if err != nil {
		return false
	}
	return slices.Contains(teamRoles, zeni.RoleTeamOwner) || slices.Contains(teamRoles, zeni.RoleTeamMember)
}

func (s *ZenaoServer) EntityRoles(ctx context.Context, req *connect.Request[zenaov1.EntityRolesRequest]) (*connect.Response[zenaov1.EntityRolesResponse], error) {
	if req.Msg.Entity == nil || req.Msg.Entity.EntityType == "" || req.Msg.Entity.EntityId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("entity type and id are required"))
	}
	if req.Msg.Entity.EntityType != zeni.EntityTypeUser && req.Msg.Entity.EntityType != zeni.EntityTypeEvent {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("unsupported entity type"))
	}

	if req.Msg.Org == nil || req.Msg.Org.EntityId == "" || req.Msg.Org.EntityType == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("org entity type and id are required"))
	}

	actor, _ := s.GetOptionalActor(ctx, req.Header())

	switch req.Msg.Org.EntityType {
	case zeni.EntityTypeEvent:
		parsedID, err := parsePositiveEventID(req.Msg.Org.EntityId)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		canonicalID := strconv.FormatUint(parsedID, 10)
		evt, err := s.DB.WithContext(ctx).GetEvent(canonicalID)
		if err != nil {
			return nil, err
		}
		if evt.PasswordHash != "" && !s.isActorSelfOrOwnedTeam(ctx, actor, req.Msg.Entity.EntityType, req.Msg.Entity.EntityId) {
			if err := s.authorizeGuardedEvent(ctx, req.Header(), req.Peer().Addr, actor, evt.ID, evt.PasswordHash, req.Msg.Password); err != nil {
				return nil, err
			}
		}
	case zeni.EntityTypeCommunity:
		// Community membership roles are public directory data.
	case zeni.EntityTypeTeam:
		if actor == nil {
			return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("authentication required for team roles"))
		}
		callerRoles, err := s.DB.WithContext(ctx).EntityRoles(zeni.EntityTypeUser, actor.ID(), zeni.EntityTypeTeam, req.Msg.Org.EntityId)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(callerRoles, zeni.RoleTeamOwner) && !slices.Contains(callerRoles, zeni.RoleTeamMember) {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("team membership required"))
		}
	default:
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("unsupported org entity type"))
	}

	var roles []string
	if err := s.DB.TxWithSpan(ctx, "EntityRoles", func(tx zeni.DB) error {
		var err error
		roles, err = tx.EntityRoles(req.Msg.Entity.EntityType, req.Msg.Entity.EntityId, req.Msg.Org.EntityType, req.Msg.Org.EntityId)
		return err
	}); err != nil {
		return nil, err
	}

	return connect.NewResponse(&zenaov1.EntityRolesResponse{Roles: roles}), nil
}
