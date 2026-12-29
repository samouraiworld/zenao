package main

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	feedsv1 "github.com/samouraiworld/zenao/backend/feeds/v1"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
)

func (s *ZenaoServer) GetChildrenPosts(ctx context.Context, req *connect.Request[zenaov1.GetChildrenPostsRequest]) (*connect.Response[zenaov1.GetChildrenPostsResponse], error) {
	if req.Msg.ParentId == "" {
		return nil, errors.New("parent ID is required")
	}

	actor, _ := s.GetOptionalActor(ctx, req.Header())
	var err error

	var (
		parentPost *zeni.Post
		parentFeed *zeni.Feed
		zPosts     []*zeni.Post
		PostsViews []*feedsv1.PostView
	)

	if err := s.DB.TxWithSpan(ctx, "GetChildrenPostsParent", func(tx zeni.DB) error {
		var err error
		parentPost, err = tx.GetPostByID(req.Msg.ParentId)
		if err != nil {
			return err
		}
		parentFeed, err = tx.GetFeedByID(parentPost.FeedID)
		return err
	}); err != nil {
		return nil, err
	}
	if err := s.authorizeOrgFeedRead(ctx, req.Header(), req.Peer().Addr, actor, parentFeed.OrgType, parentFeed.OrgID, req.Msg.Password); err != nil {
		return nil, err
	}

	// TODO: see to improve this
	if err := s.DB.TxWithSpan(ctx, "GetChildrensPosts", func(tx zeni.DB) error {
		limit := clampLimit(req.Msg.Limit, 20, 100)
		zPosts, err = tx.GetPostsByParentID(req.Msg.ParentId, limit, int(req.Msg.Offset), req.Msg.Tags)
		if err != nil {
			return err
		}
		for _, zPost := range zPosts {
			if zPost.FeedID != parentPost.FeedID {
				continue
			}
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

	return connect.NewResponse(&zenaov1.GetChildrenPostsResponse{Posts: PostsViews}), nil
}
