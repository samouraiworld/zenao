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

func (s *ZenaoServer) GetFeedPosts(ctx context.Context, req *connect.Request[zenaov1.GetFeedPostsRequest]) (*connect.Response[zenaov1.GetFeedPostsResponse], error) {
	if req.Msg.Org == nil || req.Msg.Org.EntityId == "" || req.Msg.Org.EntityType == "" {
		return nil, errors.New("organization entity is required")
	}

	// Public feeds remain readable if optional actor resolution fails (e.g. stale
	// team cookie); guarded events require a valid authorized actor or password.
	actor, _ := s.GetOptionalActor(ctx, req.Header())
	if err := s.authorizeOrgFeedRead(ctx, req.Header(), req.Peer().Addr, actor, req.Msg.Org.EntityType, req.Msg.Org.EntityId, req.Msg.Password); err != nil {
		return nil, err
	}

	var (
		zPosts     []*zeni.Post
		PostsViews []*feedsv1.PostView
	)

	// TODO: see to optimize this
	if err := s.DB.TxWithSpan(ctx, "GetFeedPosts", func(tx zeni.DB) error {
		feed, err := tx.GetFeed(req.Msg.Org.EntityType, req.Msg.Org.EntityId, "main")
		if err != nil {
			return err
		}
		limit := clampLimit(req.Msg.Limit, 20, 100)
		s.Logger.Info("get-feed-posts", zap.String("org-type", req.Msg.Org.EntityType), zap.String("org-id", req.Msg.Org.EntityId), zap.String("feed-id", feed.ID), zap.Int("limit", limit), zap.Uint32("offset", req.Msg.Offset), zap.Strings("tags", req.Msg.Tags))
		zPosts, err = tx.GetPostsByFeedID(feed.ID, limit, int(req.Msg.Offset), req.Msg.Tags)
		if err != nil {
			return err
		}
		s.Logger.Info("fetched-posts-count", zap.Int("count", len(zPosts)))
		for _, zPost := range zPosts {
			type rview struct {
				count        uint32
				userHasVoted bool
			}
			reactions := make(map[string]*rview)
			for _, reaction := range zPost.Reactions {
				rv, exists := reactions[reaction.Icon]
				if !exists {
					rv = &rview{}
				}
				rv.count++
				if actor != nil && reaction.UserID == actor.ID() {
					rv.userHasVoted = true
				}
				reactions[reaction.Icon] = rv
			}
			rviews := []*feedsv1.ReactionView{}
			for icon, rview := range reactions {
				rviews = append(rviews, &feedsv1.ReactionView{
					Icon:         icon,
					Count:        rview.count,
					UserHasVoted: rview.userHasVoted,
				})
			}
			childrens, err := tx.CountChildrenPosts(zPost.ID)
			if err != nil {
				return err
			}
			pv := &feedsv1.PostView{
				Post:          zPost.Post,
				ChildrenCount: childrens,
				Reactions:     rviews,
			}
			PostsViews = append(PostsViews, pv)
		}
		return nil
	}); err != nil {
		return nil, err
	}

	return connect.NewResponse(&zenaov1.GetFeedPostsResponse{Posts: PostsViews}), nil
}
