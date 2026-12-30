package main

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	feedsv1 "github.com/samouraiworld/zenao/backend/feeds/v1"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"go.uber.org/zap"
)

func (s *ZenaoServer) CreatePost(ctx context.Context, req *connect.Request[zenaov1.CreatePostRequest]) (*connect.Response[zenaov1.CreatePostResponse], error) {
	actor, err := s.GetActor(ctx, req.Header())
	if err != nil {
		return nil, err
	}

	s.Logger.Info("create-standard-post", zap.String("org-type", req.Msg.OrgType), zap.String("org-id", req.Msg.OrgId), zap.Int("content-len", len(req.Msg.Content)), zap.Int("tags-count", len(req.Msg.Tags)), zap.String("actor-id", actor.ID()), zap.Bool("acting-as-team", actor.IsTeam()))

	if req.Msg.OrgType != zeni.EntityTypeEvent && req.Msg.OrgType != zeni.EntityTypeCommunity {
		return nil, errors.New("invalid org type (must be event or community)")
	}

	if len(req.Msg.Content) == 0 {
		return nil, errors.New("content of standard post cannot be empty")
	}
	if len(req.Msg.Content) > 50000 {
		return nil, errors.New("content of standard post cannot exceed 50000 characters")
	}
	if len(req.Msg.Tags) > 20 {
		return nil, errors.New("at most 20 tags are allowed")
	}

	for _, tag := range req.Msg.Tags {
		if len(tag) == 0 {
			return nil, errors.New("a tag value cannot be empty")
		}
	}

	roles, err := s.DB.WithContext(ctx).EntityRoles(zeni.EntityTypeUser, actor.ID(), req.Msg.OrgType, req.Msg.OrgId)
	if err != nil {
		return nil, err
	}
	if len(roles) == 0 {
		return nil, errors.New("user is not a member of the event")
	}

	post := &feedsv1.Post{
		Loc:       nil,
		Tags:      req.Msg.Tags,
		ParentUri: req.Msg.ParentId,
		Post: &feedsv1.Post_Standard{
			Standard: &feedsv1.StandardPost{
				Content: req.Msg.Content,
			},
		},
	}

	zpost := (*zeni.Post)(nil)
	if err := s.DB.TxWithSpan(ctx, "db.CreatePost", func(db zeni.DB) error {
		feed, err := db.GetFeed(req.Msg.OrgType, req.Msg.OrgId, "main")
		if err != nil {
			return err
		}

		if req.Msg.ParentId != "" {
			parent, err := db.GetPostByID(req.Msg.ParentId)
			if err != nil {
				return err
			}
			if parent.FeedID != feed.ID {
				return connect.NewError(connect.CodeInvalidArgument, errors.New("parent post does not belong to this feed"))
			}
		}

		if zpost, err = db.CreatePost(feed.ID, actor.ID(), post); err != nil {
			return err
		}

		return nil
	}); err != nil {
		return nil, err
	}

	return connect.NewResponse(&zenaov1.CreatePostResponse{PostId: zpost.ID}), nil
}
