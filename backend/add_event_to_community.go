package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"connectrpc.com/connect"
	"go.uber.org/zap"

	"github.com/resend/resend-go/v2"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
)

func (s *ZenaoServer) AddEventToCommunity(
	ctx context.Context,
	req *connect.Request[zenaov1.AddEventToCommunityRequest],
) (*connect.Response[zenaov1.AddEventToCommunityResponse], error) {
	actor, err := s.GetActor(ctx, req.Header())
	if err != nil {
		return nil, err
	}

	s.Logger.Info("add-event-to-community", zap.String("event-id", req.Msg.EventId), zap.String("community-id", req.Msg.CommunityId), zap.String("actor-id", actor.ID()), zap.Bool("acting-as-team", actor.IsTeam()))

	var (
		targets      []*zeni.User
		participants []*zeni.User
		targetIDs    = make(map[string]bool)
		cmt          *zeni.Community
		evt          *zeni.Event
	)

	if err := s.DB.TxWithSpan(ctx, "db.AddEventToCommunity", func(tx zeni.DB) error {
		cmt, err = tx.GetCommunity(req.Msg.CommunityId)
		if err != nil {
			return err
		}
		evt, err = tx.GetEvent(req.Msg.EventId)
		if err != nil {
			return err
		}
		roles, err := tx.EntityRoles(zeni.EntityTypeUser, actor.ID(), zeni.EntityTypeCommunity, req.Msg.CommunityId)
		if err != nil {
			return err
		}
		if !slices.Contains(roles, zeni.RoleAdministrator) {
			return connect.NewError(connect.CodePermissionDenied, errors.New("you must be an administrator of the community to add an event"))
		}

		roles, err = tx.EntityRoles(zeni.EntityTypeUser, actor.ID(), zeni.EntityTypeEvent, req.Msg.EventId)
		if err != nil {
			return err
		}
		if !slices.Contains(roles, zeni.RoleOrganizer) {
			return connect.NewError(connect.CodePermissionDenied, errors.New("you must be an organizer of the event to add it to a community"))
		}

		roles, err = tx.EntityRoles(zeni.EntityTypeEvent, req.Msg.EventId, zeni.EntityTypeCommunity, req.Msg.CommunityId)
		if err != nil {
			return err
		}
		if slices.Contains(roles, zeni.RoleEvent) {
			return errors.New("event is already added to the community")
		}

		priceGroups, err := tx.GetPriceGroupsByEvent(req.Msg.EventId)
		if err != nil {
			return err
		}
		if existingPriceGroupsHavePaidPrices(priceGroups) {
			existingCommunities, err := tx.CommunitiesByEvent(req.Msg.EventId)
			if err != nil {
				return err
			}
			for _, existingCmt := range existingCommunities {
				if existingCmt != nil && existingCmt.ID != req.Msg.CommunityId {
					return connect.NewError(
						connect.CodeFailedPrecondition,
						errors.New("cannot attach paid event that already belongs to another community"),
					)
				}
			}
			for _, group := range priceGroups {
				for _, price := range group.Prices {
					if price.AmountMinor > 0 && (price.PaymentAccount == nil || price.PaymentAccount.CommunityID != req.Msg.CommunityId) {
						return connect.NewError(
							connect.CodeFailedPrecondition,
							errors.New("cannot attach event with paid prices bound to a different community payment account"),
						)
					}
				}
			}
		}

		if err := tx.AddEventToCommunity(req.Msg.EventId, req.Msg.CommunityId); err != nil {
			return err
		}

		targets, err = tx.GetOrgUsersWithRoles(zeni.EntityTypeCommunity, req.Msg.CommunityId, []string{zeni.RoleMember})
		if err != nil {
			return err
		}
		participants, err = tx.GetOrgUsersWithRoles(zeni.EntityTypeEvent, req.Msg.EventId, []string{zeni.RoleParticipant})
		if err != nil {
			return err
		}

		for _, target := range targets {
			targetIDs[target.ID] = true
		}

		for _, participant := range participants {
			if !targetIDs[participant.ID] {
				if err := tx.AddMemberToCommunity(req.Msg.CommunityId, participant.ID); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}

	// If the event start in more than 24h, we send an email to all community members that does not participate to the event.
	if time.Now().Add(24*time.Hour).Before(evt.StartDate) && s.MailClient != nil {
		participantsIDS := make(map[string]bool)
		for _, participant := range participants {
			participantsIDS[participant.ID] = true
		}

		var authIDs []string
		for _, target := range targets {
			// Skip teams which don't have AuthID
			if target.AuthID == "" {
				continue
			}
			if !participantsIDS[target.ID] {
				authIDs = append(authIDs, target.AuthID)
			}
		}
		if len(authIDs) == 0 {
			return connect.NewResponse(&zenaov1.AddEventToCommunityResponse{}), nil
		}
		authTargets, err := s.Auth.GetUsersFromIDs(ctx, authIDs)
		if err != nil {
			return nil, err
		}

		htmlStr, text, err := communityNewEventMailContent(evt, cmt)
		if err != nil {
			return nil, err
		}

		var requests []*resend.SendEmailRequest
		for _, authTarget := range authTargets {
			if authTarget.Email == "" {
				s.Logger.Error("add-event-to-community", zap.String("target-id", authTarget.ID), zap.String("target-email", authTarget.Email), zap.Error(errors.New("target has no email")))
				continue
			}
			requests = append(requests, &resend.SendEmailRequest{
				From:    fmt.Sprintf("Zenao <%s>", s.MailSender),
				To:      []string{authTarget.Email},
				Subject: "New event by " + cmt.DisplayName + "!",
				Html:    htmlStr,
				Text:    text,
			})
		}
		count := 0
		s.Logger.Info("send-community-new-event-emails", zap.Int("count", len(requests)))
		for i := 0; i < len(requests); i += 100 {
			batch := requests[i:min(i+100, len(requests))]
			if _, err := s.MailClient.Batch.SendWithContext(context.Background(), batch); err != nil {
				s.Logger.Error("send-community-new-event-emails", zap.Error(err), zap.Int("batch-size", len(batch)))
				continue
			}
			count += len(batch)
			s.Logger.Info("send-community-new-event-emails", zap.Int("already-sent-count", count), zap.Int("total", len(requests)))
		}
	}

	return connect.NewResponse(&zenaov1.AddEventToCommunityResponse{}), nil
}
