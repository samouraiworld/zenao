package main

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"
	ma "github.com/multiformats/go-multiaddr"
	pollsv1 "github.com/samouraiworld/zenao/backend/polls/v1"
	"github.com/samouraiworld/zenao/backend/webhook"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/samouraiworld/zenao/backend/ztesting"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestGuardedEventFeedPostPollAndHardening(t *testing.T) {
	if ma.ProtocolWithName("poll").Name == "" {
		require.NoError(t, RegisterMultiAddrProtocols())
	}
	db, sqlDB := ztesting.SetupTestDB(t)

	orgUser, err := db.CreateUser("org-auth-feed")
	require.NoError(t, err)
	attendeeUser, err := db.CreateUser("attendee-auth-feed")
	require.NoError(t, err)
	outsiderUser, err := db.CreateUser("outsider-auth-feed")
	require.NoError(t, err)

	guardedEvt, err := db.CreateEvent(orgUser.ID, []string{orgUser.ID}, []string{}, &zenaov1.CreateEventRequest{
		Title:        "Secret Feed Event",
		Description:  "Members only description",
		ImageUri:     "ipfs://guarded-feed",
		StartDate:    1_900_000_000,
		EndDate:      1_900_003_600,
		Capacity:     50,
		Discoverable: true,
		Password:     "hunter2",
		Location: &zenaov1.EventLocation{
			VenueName: "Secret Venue",
			Address: &zenaov1.EventLocation_Geo{
				Geo: &zenaov1.AddressGeo{
					Address: "42 Hidden St",
					Lat:     48.8566,
					Lng:     2.3522,
					Size:    1,
				},
			},
		},
	})
	require.NoError(t, err)

	unlistedEvt, err := db.CreateEvent(orgUser.ID, []string{orgUser.ID}, []string{}, &zenaov1.CreateEventRequest{
		Title:        "Unlisted Event",
		Description:  "Unlisted public details",
		ImageUri:     "ipfs://unlisted",
		StartDate:    1_900_005_000,
		EndDate:      1_900_008_600,
		Capacity:     25,
		Discoverable: false,
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Geo{
				Geo: &zenaov1.AddressGeo{
					Address: "10 Unlisted Rd",
					Lat:     48.8566,
					Lng:     2.3522,
					Size:    1,
				},
			},
		},
	})
	require.NoError(t, err)

	publicEvt, err := db.CreateEvent(orgUser.ID, []string{orgUser.ID}, []string{}, &zenaov1.CreateEventRequest{
		Title:        "Public Geo Event",
		Description:  "Open to all",
		ImageUri:     "ipfs://public-geo",
		StartDate:    1_900_010_000,
		EndDate:      1_900_013_600,
		Capacity:     100,
		Discoverable: true,
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Geo{
				Geo: &zenaov1.AddressGeo{
					Address: "1 Public Sq",
					Lat:     48.8566,
					Lng:     2.3522,
					Size:    1,
				},
			},
		},
	})
	require.NoError(t, err)

	ticket, err := zeni.NewTicket()
	require.NoError(t, err)
	require.NoError(t, db.Participate(guardedEvt.ID, attendeeUser.ID, attendeeUser.ID, ticket.Secret(), "hunter2", false))

	comm, err := db.CreateCommunity(orgUser.ID, []string{orgUser.ID}, nil, nil, &zenaov1.CreateCommunityRequest{
		DisplayName: "Open Community",
	})
	require.NoError(t, err)

	_, err = db.CreateFeed(zeni.EntityTypeEvent, guardedEvt.ID, "main")
	require.NoError(t, err)
	_, err = db.CreateFeed(zeni.EntityTypeCommunity, comm.ID, "main")
	require.NoError(t, err)

	anonServer := &ZenaoServer{Logger: zap.NewNop(), DB: db}
	outsiderServer := &ZenaoServer{Logger: zap.NewNop(), DB: db, Auth: &stubAuth{user: &zeni.AuthUser{ID: outsiderUser.AuthID}}}
	orgServer := &ZenaoServer{Logger: zap.NewNop(), DB: db, Auth: &stubAuth{user: &zeni.AuthUser{ID: orgUser.AuthID}}}
	attendeeServer := &ZenaoServer{Logger: zap.NewNop(), DB: db, Auth: &stubAuth{user: &zeni.AuthUser{ID: attendeeUser.AuthID}}}

	// Create a post, reply, and poll inside the guarded event feed.
	postResp, err := orgServer.CreatePost(context.Background(), connect.NewRequest(&zenaov1.CreatePostRequest{
		OrgType: zeni.EntityTypeEvent,
		OrgId:   guardedEvt.ID,
		Content: "Secret agenda item",
	}))
	require.NoError(t, err)
	guardedPostID := postResp.Msg.PostId

	_, err = attendeeServer.CreatePost(context.Background(), connect.NewRequest(&zenaov1.CreatePostRequest{
		OrgType:  zeni.EntityTypeEvent,
		OrgId:    guardedEvt.ID,
		Content:  "Secret reply",
		ParentId: guardedPostID,
	}))
	require.NoError(t, err)

	pollPostResp, err := orgServer.CreatePoll(context.Background(), connect.NewRequest(&zenaov1.CreatePollRequest{
		OrgType:  zeni.EntityTypeEvent,
		OrgId:    guardedEvt.ID,
		Question: "Secret pizza topping?",
		Options:  []string{"Mushrooms", "Olives"},
		Duration: 3600,
		Kind:     pollsv1.PollKind_POLL_KIND_SINGLE_CHOICE,
	}))
	require.NoError(t, err)
	guardedPoll, err := db.GetPollByPostID(pollPostResp.Msg.PostId, orgUser.ID)
	require.NoError(t, err)

	// Create a public community post so cross-feed parent injection can be tested.
	commPostResp, err := orgServer.CreatePost(context.Background(), connect.NewRequest(&zenaov1.CreatePostRequest{
		OrgType: zeni.EntityTypeCommunity,
		OrgId:   comm.ID,
		Content: "Community announcement",
	}))
	require.NoError(t, err)

	// 1. Anonymous & outsider access to guarded GetFeedPosts/GetPost/GetChildrenPosts/GetPoll must be denied.
	assertPermissionDenied := func(err error) {
		require.Error(t, err)
		var cErr *connect.Error
		require.ErrorAs(t, err, &cErr)
		require.Equal(t, connect.CodePermissionDenied, cErr.Code())
	}

	_, err = anonServer.GetFeedPosts(context.Background(), connect.NewRequest(&zenaov1.GetFeedPostsRequest{
		Org:   &zenaov1.Entity{EntityType: zeni.EntityTypeEvent, EntityId: guardedEvt.ID},
		Limit: 10,
	}))
	assertPermissionDenied(err)

	_, err = outsiderServer.GetFeedPosts(context.Background(), connect.NewRequest(&zenaov1.GetFeedPostsRequest{
		Org:      &zenaov1.Entity{EntityType: zeni.EntityTypeEvent, EntityId: guardedEvt.ID},
		Limit:    10,
		Password: "wrong",
	}))
	assertPermissionDenied(err)

	_, err = anonServer.GetPost(context.Background(), connect.NewRequest(&zenaov1.GetPostRequest{PostId: guardedPostID}))
	assertPermissionDenied(err)

	_, err = outsiderServer.GetChildrenPosts(context.Background(), connect.NewRequest(&zenaov1.GetChildrenPostsRequest{
		ParentId: guardedPostID,
		Limit:    10,
	}))
	assertPermissionDenied(err)

	_, err = anonServer.GetPoll(context.Background(), connect.NewRequest(&zenaov1.GetPollRequest{PollId: guardedPoll.ID}))
	assertPermissionDenied(err)

	// 2. Oversized password is rejected with InvalidArgument on GetEvent, ValidatePassword, and feed endpoints.
	tooLong := strings.Repeat("a", zeni.MaxPasswordLen+1)
	for _, call := range []func() error{
		func() error {
			_, e := anonServer.GetEvent(context.Background(), connect.NewRequest(&zenaov1.GetEventRequest{EventId: guardedEvt.ID, Password: tooLong}))
			return e
		},
		func() error {
			_, e := anonServer.ValidatePassword(context.Background(), connect.NewRequest(&zenaov1.ValidatePasswordRequest{EventId: guardedEvt.ID, Password: tooLong}))
			return e
		},
		func() error {
			_, e := anonServer.GetFeedPosts(context.Background(), connect.NewRequest(&zenaov1.GetFeedPostsRequest{
				Org:      &zenaov1.Entity{EntityType: zeni.EntityTypeEvent, EntityId: guardedEvt.ID},
				Password: tooLong,
			}))
			return e
		},
	} {
		err := call()
		require.Error(t, err)
		var cErr *connect.Error
		require.ErrorAs(t, err, &cErr)
		require.Equal(t, connect.CodeInvalidArgument, cErr.Code())
	}

	// 3. Valid password unlocks all 4 endpoints anonymously.
	feedResp, err := anonServer.GetFeedPosts(context.Background(), connect.NewRequest(&zenaov1.GetFeedPostsRequest{
		Org:      &zenaov1.Entity{EntityType: zeni.EntityTypeEvent, EntityId: guardedEvt.ID},
		Limit:    10,
		Password: "hunter2",
	}))
	require.NoError(t, err)
	require.Len(t, feedResp.Msg.Posts, 2)

	gotPost, err := anonServer.GetPost(context.Background(), connect.NewRequest(&zenaov1.GetPostRequest{
		PostId:   guardedPostID,
		Password: "hunter2",
	}))
	require.NoError(t, err)
	require.Equal(t, "Secret agenda item", gotPost.Msg.Post.Post.GetStandard().Content)

	childrenResp, err := anonServer.GetChildrenPosts(context.Background(), connect.NewRequest(&zenaov1.GetChildrenPostsRequest{
		ParentId: guardedPostID,
		Limit:    10,
		Password: "hunter2",
	}))
	require.NoError(t, err)
	require.Len(t, childrenResp.Msg.Posts, 1)

	pollResp, err := anonServer.GetPoll(context.Background(), connect.NewRequest(&zenaov1.GetPollRequest{
		PollId:   guardedPoll.ID,
		Password: "hunter2",
	}))
	require.NoError(t, err)
	require.Equal(t, "Secret pizza topping?", pollResp.Msg.Poll.Question)

	// 4. Organizer and participant unlock without supplying a password.
	attFeed, err := attendeeServer.GetFeedPosts(context.Background(), connect.NewRequest(&zenaov1.GetFeedPostsRequest{
		Org:   &zenaov1.Entity{EntityType: zeni.EntityTypeEvent, EntityId: guardedEvt.ID},
		Limit: 10,
	}))
	require.NoError(t, err)
	require.Len(t, attFeed.Msg.Posts, 2)

	orgPoll, err := orgServer.GetPoll(context.Background(), connect.NewRequest(&zenaov1.GetPollRequest{PollId: guardedPoll.ID}))
	require.NoError(t, err)
	require.Equal(t, "Secret pizza topping?", orgPoll.Msg.Poll.Question)

	// 5. Public community post remains readable anonymously.
	commGot, err := anonServer.GetPost(context.Background(), connect.NewRequest(&zenaov1.GetPostRequest{PostId: commPostResp.Msg.PostId}))
	require.NoError(t, err)
	require.Equal(t, "Community announcement", commGot.Msg.Post.Post.GetStandard().Content)

	// 6. Cross-feed reply insertion is rejected.
	_, err = orgServer.CreatePost(context.Background(), connect.NewRequest(&zenaov1.CreatePostRequest{
		OrgType:  zeni.EntityTypeCommunity,
		OrgId:    comm.ID,
		Content:  "Cross-feed injection attempt",
		ParentId: guardedPostID,
	}))
	require.Error(t, err)
	var crossErr *connect.Error
	require.ErrorAs(t, err, &crossErr)
	require.Equal(t, connect.CodeInvalidArgument, crossErr.Code())

	// 7. ListEvents excludes undiscoverable events regardless of caller filter.
	unlistedFilterResp, err := anonServer.ListEvents(context.Background(), connect.NewRequest(&zenaov1.ListEventsRequest{
		Limit:              10,
		DiscoverableFilter: zenaov1.DiscoverableFilter_DISCOVERABLE_FILTER_UNDISCOVERABLE,
	}))
	require.NoError(t, err)
	require.Len(t, unlistedFilterResp.Msg.Events, 2)
	for _, ev := range unlistedFilterResp.Msg.Events {
		require.NotEqual(t, unlistedEvt.ID, ev.Id, "ListEvents must not leak undiscoverable events")
	}
	_ = publicEvt

	// 8. Webhook helper skips guarded and undiscoverable events.
	require.False(t, webhook.ShouldSendDiscordAnnouncement("dummy-token", guardedEvt))
	require.False(t, webhook.ShouldSendDiscordAnnouncement("dummy-token", unlistedEvt))
	require.False(t, webhook.ShouldSendDiscordAnnouncement("dummy-token", nil))
	require.False(t, webhook.ShouldSendDiscordAnnouncement("", publicEvt))
	require.True(t, webhook.ShouldSendDiscordAnnouncement("dummy-token", publicEvt))
	webhook.TrySendDiscordMessage(zap.NewNop(), "dummy-token", guardedEvt)
	webhook.TrySendDiscordMessage(zap.NewNop(), "dummy-token", unlistedEvt)
	webhook.TrySendDiscordMessage(zap.NewNop(), "dummy-token", nil)

	// 9. Mixed cross-feed parent rows in DB do not consume GetChildrenPosts pagination slots or ChildrenCount.
	commChildResp, err := orgServer.CreatePost(context.Background(), connect.NewRequest(&zenaov1.CreatePostRequest{
		OrgType: zeni.EntityTypeCommunity,
		OrgId:   comm.ID,
		Content: "Legacy cross-feed child",
	}))
	require.NoError(t, err)
	_, err = sqlDB.Exec(`UPDATE posts SET parent_uri = ? WHERE id = ?`, guardedPostID, commChildResp.Msg.PostId)
	require.NoError(t, err)

	postAfterInject, err := attendeeServer.GetPost(context.Background(), connect.NewRequest(&zenaov1.GetPostRequest{PostId: guardedPostID}))
	require.NoError(t, err)
	require.Equal(t, uint64(1), postAfterInject.Msg.Post.ChildrenCount)

	pagedChildren, err := attendeeServer.GetChildrenPosts(context.Background(), connect.NewRequest(&zenaov1.GetChildrenPostsRequest{
		ParentId: guardedPostID,
		Limit:    1,
		Offset:   0,
	}))
	require.NoError(t, err)
	require.Len(t, pagedChildren.Msg.Posts, 1)
	require.Equal(t, "Secret reply", pagedChildren.Msg.Posts[0].Post.GetStandard().Content)

	// 10. Team-mode actor isolation + stale team header resilience on public feeds.
	team, err := db.CreateTeam(orgUser.ID, "Event crew team")
	require.NoError(t, err)
	teamEvt, err := db.CreateEvent(team.ID, []string{team.ID}, nil, &zenaov1.CreateEventRequest{
		Title:        "Team Guarded Event",
		Description:  "Team secret",
		ImageUri:     "ipfs://team-secret",
		StartDate:    1_900_020_000,
		EndDate:      1_900_023_600,
		Capacity:     20,
		Discoverable: true,
		Password:     "team-pass",
		Location:     &zenaov1.EventLocation{Address: &zenaov1.EventLocation_Virtual{Virtual: &zenaov1.AddressVirtual{Uri: "https://team.zenao.test"}}},
	})
	require.NoError(t, err)
	_, err = db.CreateFeed(zeni.EntityTypeEvent, teamEvt.ID, "main")
	require.NoError(t, err)
	teamFeedReq := connect.NewRequest(&zenaov1.GetFeedPostsRequest{
		Org:   &zenaov1.Entity{EntityType: zeni.EntityTypeEvent, EntityId: teamEvt.ID},
		Limit: 10,
	})
	teamFeedReq.Header().Set(TeamActorHeader, team.ID)
	teamFeedResp, err := orgServer.GetFeedPosts(context.Background(), teamFeedReq)
	require.NoError(t, err)
	require.Empty(t, teamFeedResp.Msg.Posts)

	// Unrelated team header sent for a personal member does not grant access (team role is empty),
	// while omitting the team header grants access and stale team header still lets public community reads succeed.
	attWithTeamReq := connect.NewRequest(&zenaov1.GetFeedPostsRequest{
		Org:   &zenaov1.Entity{EntityType: zeni.EntityTypeEvent, EntityId: guardedEvt.ID},
		Limit: 10,
	})
	attWithTeamReq.Header().Set(TeamActorHeader, team.ID)
	_, err = attendeeServer.GetFeedPosts(context.Background(), attWithTeamReq)
	assertPermissionDenied(err)

	staleTeamPubReq := connect.NewRequest(&zenaov1.GetFeedPostsRequest{
		Org:   &zenaov1.Entity{EntityType: zeni.EntityTypeCommunity, EntityId: comm.ID},
		Limit: 10,
	})
	staleTeamPubReq.Header().Set(TeamActorHeader, "999999")
	stalePubResp, err := outsiderServer.GetFeedPosts(context.Background(), staleTeamPubReq)
	require.NoError(t, err)
	require.Len(t, stalePubResp.Msg.Posts, 1)
}
