package main

import (
	"context"
	"errors"
	"slices"

	"connectrpc.com/connect"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
)

func isValidOrgTypeAndRole(orgType, role string) bool {
	switch orgType {
	case zeni.EntityTypeEvent:
		return zeni.IsValidEventRole(role)
	case zeni.EntityTypeCommunity:
		return zeni.IsValidUserCommunityRole(role) || role == zeni.RoleEvent
	case zeni.EntityTypeTeam:
		return zeni.IsValidTeamRole(role)
	default:
		return false
	}
}

func (s *ZenaoServer) EntitiesWithRoles(ctx context.Context, req *connect.Request[zenaov1.EntitiesWithRolesRequest]) (*connect.Response[zenaov1.EntitiesWithRolesResponse], error) {
	if req.Msg.Org == nil || req.Msg.Org.EntityId == "" || req.Msg.Org.EntityType == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("org entity type and id are required"))
	}

	if len(req.Msg.Roles) == 0 || len(req.Msg.Roles) > 10 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("roles array must contain 1 to 10 elements"))
	}
	for _, r := range req.Msg.Roles {
		if !isValidOrgTypeAndRole(req.Msg.Org.EntityType, r) {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid org type or role"))
		}
	}

	actor, _ := s.GetOptionalActor(ctx, req.Header())

	switch req.Msg.Org.EntityType {
	case zeni.EntityTypeEvent:
		if err := s.authorizeOrgFeedRead(ctx, req.Header(), req.Peer().Addr, actor, req.Msg.Org.EntityType, req.Msg.Org.EntityId, req.Msg.Password); err != nil {
			return nil, err
		}
	case zeni.EntityTypeTeam:
		if actor == nil {
			return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("authentication required for team directory"))
		}
		callerRoles, err := s.DB.WithContext(ctx).EntityRoles(zeni.EntityTypeUser, actor.ID(), zeni.EntityTypeTeam, req.Msg.Org.EntityId)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(callerRoles, zeni.RoleTeamOwner) && !slices.Contains(callerRoles, zeni.RoleTeamMember) {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("team membership required"))
		}
	}

	var res []*zenaov1.EntityWithRoles
	if err := s.DB.TxWithSpan(ctx, "UsersWithRole", func(tx zeni.DB) error {
		entities, err := tx.EntitiesWithRoles(req.Msg.Org.EntityType, req.Msg.Org.EntityId, req.Msg.Roles)
		if err != nil {
			return err
		}
		if len(entities) == 0 {
			return nil
		}

		keys := make([]zeni.EntityKey, len(entities))
		for i, e := range entities {
			keys[i] = zeni.EntityKey{
				EntityType: e.EntityType,
				EntityID:   e.EntityID,
			}
		}

		rolesByEntity, err := tx.EntitiesRoles(keys, req.Msg.Org.EntityType, req.Msg.Org.EntityId)
		if err != nil {
			return err
		}

		res = make([]*zenaov1.EntityWithRoles, 0, len(entities))
		for _, e := range entities {
			roles := rolesByEntity[zeni.EntityKey{
				EntityType: e.EntityType,
				EntityID:   e.EntityID,
			}]
			if roles == nil {
				roles = []string{}
			}
			res = append(res, &zenaov1.EntityWithRoles{
				EntityType: e.EntityType,
				EntityId:   e.EntityID,
				Roles:      roles,
			})
		}
		return nil
	}); err != nil {
		return nil, err
	}

	return connect.NewResponse(&zenaov1.EntitiesWithRolesResponse{EntitiesWithRoles: res}), nil
}
