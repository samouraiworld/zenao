package main

import (
	"context"

	"connectrpc.com/connect"
	"github.com/samouraiworld/zenao/backend/mapsl"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
)

const (
	defaultListCommunitiesLimit = 20
	maxListCommunitiesLimit     = 100
)

func clampListCommunitiesLimit(limit uint32) int {
	switch {
	case limit == 0:
		return defaultListCommunitiesLimit
	case limit > maxListCommunitiesLimit:
		return maxListCommunitiesLimit
	default:
		return int(limit)
	}
}

func (s *ZenaoServer) ListCommunities(ctx context.Context, req *connect.Request[zenaov1.ListCommunitiesRequest]) (*connect.Response[zenaov1.ListCommunitiesResponse], error) {
	var cmts []*zeni.Community
	var infos []*zenaov1.CommunityInfo
	limit := clampListCommunitiesLimit(req.Msg.Limit)
	if err := s.DB.TxWithSpan(ctx, "ListCommunities", func(tx zeni.DB) error {
		var err error
		cmts, err = tx.ListCommunities("", "", "", limit, int(req.Msg.Offset))
		if err != nil {
			return err
		}
		// XXX: find a way to this efficiently ? (one TX)
		for _, cmt := range cmts {
			adm, err := tx.GetOrgUsersWithRoles(zeni.EntityTypeCommunity, cmt.ID, []string{zeni.RoleAdministrator})
			if err != nil {
				return err
			}
			count, err := tx.CountEntities(zeni.EntityTypeCommunity, cmt.ID, zeni.EntityTypeUser, zeni.RoleMember)
			if err != nil {
				return err
			}

			admIDs := mapsl.Map(adm, func(u *zeni.User) string {
				return u.ID
			})

			info := zenaov1.CommunityInfo{
				Id:             cmt.ID,
				DisplayName:    cmt.DisplayName,
				Description:    cmt.Description,
				AvatarUri:      cmt.AvatarURI,
				BannerUri:      cmt.BannerURI,
				Administrators: admIDs,
				CountMembers:   count,
			}
			infos = append(infos, &info)
		}
		return nil
	}); err != nil {
		return nil, err
	}

	return connect.NewResponse(&zenaov1.ListCommunitiesResponse{Communities: infos}), nil
}
