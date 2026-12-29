package main

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"connectrpc.com/connect"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"go.uber.org/zap"
)

func (s *ZenaoServer) EditCommunity(ctx context.Context, req *connect.Request[zenaov1.EditCommunityRequest]) (*connect.Response[zenaov1.EditCommunityResponse], error) {
	actor, err := s.GetActor(ctx, req.Header())
	if err != nil {
		return nil, err
	}

	s.Logger.Info("edit-community", zap.String("community-id", req.Msg.CommunityId), zap.String("actor-id", actor.ID()), zap.Bool("acting-as-team", actor.IsTeam()))

	if err := validateCommunity(req.Msg.DisplayName, req.Msg.Description, req.Msg.AvatarUri, req.Msg.BannerUri); err != nil {
		return nil, fmt.Errorf("invalid input: %w", err)
	}
	if err := validateEmailSlice(req.Msg.Administrators, "administrators", 20); err != nil {
		return nil, fmt.Errorf("invalid input: %w", err)
	}

	if err := s.DB.TxWithSpan(ctx, "db.CheckEditCommunityAuth", func(tx zeni.DB) error {
		roles, err := tx.EntityRoles(zeni.EntityTypeUser, actor.ID(), zeni.EntityTypeCommunity, req.Msg.CommunityId)
		if err != nil {
			return err
		}
		if !slices.Contains(roles, zeni.RoleAdministrator) {
			return errors.New("you must be an administrator of the community to edit it")
		}
		return nil
	}); err != nil {
		return nil, err
	}

	authAdmins, err := s.Auth.EnsureUsersExists(ctx, req.Msg.Administrators)
	if err != nil {
		return nil, err
	}

	var adminIDs []string
	adminIDs = append(adminIDs, actor.ID())
	for _, authAdmin := range authAdmins {
		if authAdmin.Banned {
			return nil, fmt.Errorf("user %s is banned", authAdmin.Email)
		}
		zAdmin, err := s.EnsureUserExists(ctx, authAdmin)
		if err != nil {
			return nil, err
		}
		if slices.Contains(adminIDs, zAdmin.ID) {
			continue
		}
		adminIDs = append(adminIDs, zAdmin.ID)
	}

	if err := s.DB.TxWithSpan(ctx, "db.EditCommunity", func(tx zeni.DB) error {
		roles, err := tx.EntityRoles(zeni.EntityTypeUser, actor.ID(), zeni.EntityTypeCommunity, req.Msg.CommunityId)
		if err != nil {
			return err
		}
		if !slices.Contains(roles, zeni.RoleAdministrator) {
			return errors.New("you must be an administrator of the community to edit it")
		}
		existingAdmins, err := tx.GetOrgUsersWithRoles(zeni.EntityTypeCommunity, req.Msg.CommunityId, []string{zeni.RoleAdministrator})
		if err != nil {
			return err
		}
		// Preserve existing team administrators because GetCommunityAdministrators
		// only exposes human admin emails and cannot round-trip team accounts.
		finalAdminIDs := slices.Clone(adminIDs)
		for _, existingAdmin := range existingAdmins {
			if existingAdmin.IsTeam && !slices.Contains(finalAdminIDs, existingAdmin.ID) {
				finalAdminIDs = append(finalAdminIDs, existingAdmin.ID)
			}
		}
		_, err = tx.EditCommunity(req.Msg.CommunityId, finalAdminIDs, req.Msg)
		if err != nil {
			return err
		}
		return nil
	}); err != nil {
		return nil, err
	}

	return connect.NewResponse(&zenaov1.EditCommunityResponse{}), nil
}

func validateCommunity(name, description, avatarURI, bannerURI string) error {
	if len(name) < 2 || len(name) > 140 {
		return errors.New("community name must be length 2 to 140")
	}
	if len(description) < 10 || len(description) > 10000 {
		return errors.New("community description must be length 10 to 10000")
	}

	if len(avatarURI) == 0 || len(avatarURI) > 400 {
		return errors.New("avatar URI must be length 1 to 400")
	}
	if err := validateSafeURI(avatarURI, "avatar URI", "https", "http", "ipfs"); err != nil {
		return err
	}
	if len(bannerURI) > 400 {
		return errors.New("banner URI must be length lte 400")
	}
	if len(bannerURI) > 0 {
		if err := validateSafeURI(bannerURI, "banner URI", "https", "http", "ipfs"); err != nil {
			return err
		}
	}
	return nil
}
