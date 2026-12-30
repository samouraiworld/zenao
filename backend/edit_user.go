package main

import (
	"context"
	"errors"
	"unicode/utf8"

	"connectrpc.com/connect"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"go.uber.org/zap"
)

func (s *ZenaoServer) EditUser(
	ctx context.Context,
	req *connect.Request[zenaov1.EditUserRequest],
) (*connect.Response[zenaov1.EditUserResponse], error) {
	user := s.Auth.GetUser(ctx)
	if user == nil {
		return nil, errors.New("unauthorized")
	}

	// retrieve auto-incremented user ID from database, do not use auth provider's user ID directly for realms
	zUser, err := s.EnsureUserExists(ctx, user)
	if err != nil {
		return nil, err
	}

	s.Logger.Info("edit-user", zap.String("user-id", zUser.ID))

	if user.Banned {
		return nil, errors.New("user is banned")
	}

	if err := validateProfileDetails(req.Msg.DisplayName, req.Msg.Bio, req.Msg.AvatarUri); err != nil {
		return nil, err
	}

	if err := s.DB.TxWithSpan(ctx, "db.EditUser", func(db zeni.DB) error {
		if err := db.EditUser(zUser.ID, req.Msg); err != nil {
			return err
		}
		return nil
	}); err != nil {
		return nil, err
	}

	return connect.NewResponse(&zenaov1.EditUserResponse{
		Id: zUser.ID,
	}), nil
}

const (
	maxProfileBioLen       = 50000
	maxProfileAvatarURILen = 400
)

func validateProfile(displayName string) error {
	if len(displayName) < 3 || len(displayName) > 50 {
		return errors.New("display name must be between 3 and 50 characters")
	}
	return nil
}

func validateProfileDetails(displayName, bio, avatarURI string) error {
	if err := validateProfile(displayName); err != nil {
		return err
	}
	if utf8.RuneCountInString(bio) > maxProfileBioLen {
		return errors.New("bio must be at most 50000 characters")
	}
	if len(avatarURI) > maxProfileAvatarURILen {
		return errors.New("avatar URI must be at most 400 characters")
	}
	if avatarURI != "" {
		if err := validateSafeURI(avatarURI, "avatar URI", "https", "http", "ipfs"); err != nil {
			return err
		}
	}
	return nil
}
