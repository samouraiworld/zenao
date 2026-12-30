package main

import (
	"context"
	"errors"
	"slices"

	"connectrpc.com/connect"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"go.uber.org/zap"
)

func (s *ZenaoServer) RemoveEventFromCommunity(
	ctx context.Context,
	req *connect.Request[zenaov1.RemoveEventFromCommunityRequest],
) (*connect.Response[zenaov1.RemoveEventFromCommunityResponse], error) {
	actor, err := s.GetActor(ctx, req.Header())
	if err != nil {
		return nil, err
	}

	s.Logger.Info("remove-event-from-community", zap.String("event-id", req.Msg.EventId), zap.String("community-id", req.Msg.CommunityId), zap.String("actor-id", actor.ID()), zap.Bool("acting-as-team", actor.IsTeam()))

	if err := s.DB.TxWithSpan(ctx, "db.RemoveEventFromCommunity", func(tx zeni.DB) error {
		cmt, err := tx.GetCommunity(req.Msg.CommunityId)
		if err != nil {
			return err
		}
		cmtRoles, err := tx.EntityRoles(zeni.EntityTypeUser, actor.ID(), zeni.EntityTypeCommunity, cmt.ID)
		if err != nil {
			return err
		}
		evtRoles, err := tx.EntityRoles(zeni.EntityTypeUser, actor.ID(), zeni.EntityTypeEvent, req.Msg.EventId)
		if err != nil {
			return err
		}
		isCmtAdmin := slices.Contains(cmtRoles, zeni.RoleAdministrator)
		isEvtOrg := slices.Contains(evtRoles, zeni.RoleOrganizer)
		if !isCmtAdmin && !isEvtOrg {
			return connect.NewError(
				connect.CodePermissionDenied,
				errors.New("user is not an administrator of this community and is not an organizer of the event"),
			)
		}
		priceGroups, err := tx.GetPriceGroupsByEvent(req.Msg.EventId)
		if err != nil {
			return err
		}
		if existingPriceGroupsHavePaidPrices(priceGroups) {
			if !isCmtAdmin {
				return connect.NewError(
					connect.CodePermissionDenied,
					errors.New("user is not an administrator of this community"),
				)
			}
			return connect.NewError(
				connect.CodeFailedPrecondition,
				errors.New("cannot remove a paid event from its community while active paid prices exist"),
			)
		}
		if err := tx.RemoveEventFromCommunity(req.Msg.EventId, cmt.ID); err != nil {
			return err
		}
		return nil
	}); err != nil {
		return nil, err
	}

	return connect.NewResponse(&zenaov1.RemoveEventFromCommunityResponse{}), nil
}
