package main

import (
	"context"
	"errors"
	"fmt"

	"connectrpc.com/connect"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
)

const maxGetUsersProfileIDs = 100

func (s *ZenaoServer) GetUsersProfile(ctx context.Context, req *connect.Request[zenaov1.GetUsersProfileRequest]) (*connect.Response[zenaov1.GetUsersProfileResponse], error) {
	if len(req.Msg.Ids) == 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("ids array required"))
	}
	if len(req.Msg.Ids) > maxGetUsersProfileIDs {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("at most %d ids are allowed", maxGetUsersProfileIDs))
	}

	for _, id := range req.Msg.Ids {
		if id == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("ids cannot contain empty string"))
		}
	}

	var zUsers []*zeni.User
	if err := s.DB.TxWithSpan(ctx, "GetUsersProfile", func(tx zeni.DB) error {
		var err error
		zUsers, err = tx.GetUsersByIDs(req.Msg.Ids)
		if err != nil {
			return err
		}
		return nil
	}); err != nil {
		return nil, err
	}

	profiles := []*zenaov1.Profile{}
	for _, zUser := range zUsers {
		profile := &zenaov1.Profile{
			UserId:      zUser.ID,
			DisplayName: zUser.DisplayName,
			Bio:         zUser.Bio,
			AvatarUri:   zUser.AvatarURI,
			IsTeam:      zUser.IsTeam,
		}
		profiles = append(profiles, profile)
	}

	return connect.NewResponse(&zenaov1.GetUsersProfileResponse{Profiles: profiles}), nil
}
