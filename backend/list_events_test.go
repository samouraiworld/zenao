package main

import (
	"context"
	"fmt"
	"math"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/samouraiworld/zenao/backend/ztesting"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// queryCountingDB wraps zeni.DB to detect per-event (N+1) lookups.
type queryCountingDB struct {
	zeni.DB
	perEvent *atomic.Int32
	bulk     *atomic.Int32
}

func (d queryCountingDB) TxWithSpan(ctx context.Context, label string, cb func(db zeni.DB) error) error {
	return d.DB.TxWithSpan(ctx, label, func(tx zeni.DB) error {
		return cb(queryCountingDB{DB: tx, perEvent: d.perEvent, bulk: d.bulk})
	})
}

func (d queryCountingDB) GetOrgUsersWithRoles(orgType string, orgID string, roles []string) ([]*zeni.User, error) {
	d.perEvent.Add(1)
	return d.DB.GetOrgUsersWithRoles(orgType, orgID, roles)
}

func (d queryCountingDB) CountEntities(orgType string, orgID string, entityType string, role string) (uint32, error) {
	d.perEvent.Add(1)
	return d.DB.CountEntities(orgType, orgID, entityType, role)
}

func (d queryCountingDB) CountCheckedIn(eventID string) (uint32, error) {
	d.perEvent.Add(1)
	return d.DB.CountCheckedIn(eventID)
}

func (d queryCountingDB) GetEventsListStats(eventIDs []string) (map[string]*zeni.EventListStats, error) {
	d.bulk.Add(1)
	return d.DB.GetEventsListStats(eventIDs)
}

func createListTestEvent(t *testing.T, db zeni.DB, creatorID string, organizers, gatekeepers []string, i int) *zeni.Event {
	t.Helper()
	end := uint64(1_900_000_000 + i*3600)
	evt, err := db.CreateEvent(creatorID, organizers, gatekeepers, &zenaov1.CreateEventRequest{
		Title:        fmt.Sprintf("Event %d", i),
		Description:  "test",
		ImageUri:     "ipfs://image",
		StartDate:    end - 60,
		EndDate:      end,
		Capacity:     100,
		Discoverable: true,
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://example.com"},
			},
		},
	})
	require.NoError(t, err)
	return evt
}

func TestClampListEventsLimit(t *testing.T) {
	cases := map[uint32]int{
		0:              defaultListEventsLimit,
		1:              1,
		20:             20,
		99:             99,
		100:            100,
		101:            maxListEventsLimit,
		25000:          maxListEventsLimit,
		math.MaxUint32: maxListEventsLimit,
	}
	for in, want := range cases {
		require.Equal(t, want, clampListEventsLimit(in), "limit %d", in)
	}
}

func TestListEventsLimitIsClamped(t *testing.T) {
	db, _ := ztesting.SetupTestDB(t)
	creator, err := db.CreateUser("creator")
	require.NoError(t, err)
	for i := 0; i < maxListEventsLimit+5; i++ {
		createListTestEvent(t, db, creator.ID, []string{creator.ID}, nil, i)
	}

	server := &ZenaoServer{Logger: zap.NewNop(), DB: db}
	list := func(limit, offset uint32) []*zenaov1.EventInfo {
		resp, err := server.ListEvents(context.Background(), connect.NewRequest(&zenaov1.ListEventsRequest{Limit: limit, Offset: offset}))
		require.NoError(t, err)
		return resp.Msg.Events
	}

	require.Len(t, list(0, 0), defaultListEventsLimit)
	require.Len(t, list(5, 0), 5)
	require.Len(t, list(maxListEventsLimit, 0), maxListEventsLimit)
	require.Len(t, list(maxListEventsLimit+1, 0), maxListEventsLimit)
	require.Len(t, list(25000, 0), maxListEventsLimit)
	require.Len(t, list(math.MaxUint32, 0), maxListEventsLimit)
	// Pagination still reaches the tail.
	require.Len(t, list(maxListEventsLimit, maxListEventsLimit), 5)
	require.Empty(t, list(10, 10_000))
}

func TestListEventsBulkStatsMatchPerEventQueries(t *testing.T) {
	db, _ := ztesting.SetupTestDB(t)

	mk := func(name string) *zeni.User {
		u, err := db.CreateUser(name)
		require.NoError(t, err)
		return u
	}
	orgA, orgB, gk1, gk2 := mk("org-a"), mk("org-b"), mk("gk-1"), mk("gk-2")
	attendees := make([]*zeni.User, 6)
	for i := range attendees {
		attendees[i] = mk(fmt.Sprintf("attendee-%d", i))
	}

	evtNone := createListTestEvent(t, db, orgA.ID, []string{orgA.ID}, nil, 1)
	evtMany := createListTestEvent(t, db, orgA.ID, []string{orgA.ID, orgB.ID}, []string{gk1.ID, gk2.ID}, 2)
	evtSome := createListTestEvent(t, db, orgB.ID, []string{orgB.ID}, []string{gk2.ID}, 3)

	tickets := map[string]*zeni.Ticket{}
	participate := func(evt *zeni.Event, u *zeni.User) {
		ticket, err := zeni.NewTicket()
		require.NoError(t, err)
		require.NoError(t, db.Participate(evt.ID, u.ID, u.ID, ticket.Secret(), "", false))
		tickets[evt.ID+"/"+u.ID] = ticket
	}
	for _, u := range attendees {
		participate(evtMany, u)
	}
	participate(evtSome, attendees[0])
	participate(evtSome, attendees[1])

	checkin := func(evt *zeni.Event, u *zeni.User, gk *zeni.User) {
		ticket := tickets[evt.ID+"/"+u.ID]
		sig, err := ticket.Signature(gk.ID)
		require.NoError(t, err)
		_, err = db.Checkin(ticket.Pubkey(), gk.ID, sig)
		require.NoError(t, err)
	}
	checkin(evtMany, attendees[0], gk1)
	checkin(evtMany, attendees[1], gk2)
	checkin(evtMany, attendees[2], orgA)
	checkin(evtSome, attendees[0], gk2)

	// A cancelled participation must not be counted.
	require.NoError(t, db.CancelParticipation(evtMany.ID, attendees[5].ID))

	var perEvent, bulk atomic.Int32
	server := &ZenaoServer{Logger: zap.NewNop(), DB: queryCountingDB{DB: db, perEvent: &perEvent, bulk: &bulk}}
	resp, err := server.ListEvents(context.Background(), connect.NewRequest(&zenaov1.ListEventsRequest{Limit: 10}))
	require.NoError(t, err)
	require.Len(t, resp.Msg.Events, 3)
	require.Zero(t, perEvent.Load(), "ListEvents must not issue per-event queries")
	require.Equal(t, int32(1), bulk.Load())

	got := map[string]*zenaov1.EventInfo{}
	for _, info := range resp.Msg.Events {
		got[info.Id] = info
	}

	ids := func(users []*zeni.User) []string {
		out := make([]string, 0, len(users))
		for _, u := range users {
			out = append(out, u.ID)
		}
		return out
	}
	for _, evt := range []*zeni.Event{evtNone, evtMany, evtSome} {
		info := got[evt.ID]
		require.NotNil(t, info, "event %s missing", evt.ID)

		organizers, err := db.GetOrgUsersWithRoles(zeni.EntityTypeEvent, evt.ID, []string{zeni.RoleOrganizer})
		require.NoError(t, err)
		gatekeepers, err := db.GetOrgUsersWithRoles(zeni.EntityTypeEvent, evt.ID, []string{zeni.RoleGatekeeper})
		require.NoError(t, err)
		participants, err := db.CountEntities(zeni.EntityTypeEvent, evt.ID, zeni.EntityTypeUser, zeni.RoleParticipant)
		require.NoError(t, err)
		checked, err := db.CountCheckedIn(evt.ID)
		require.NoError(t, err)

		require.Equal(t, ids(organizers), info.Organizers, "organizers of %s", evt.ID)
		require.Equal(t, ids(gatekeepers), info.Gatekeepers, "gatekeepers of %s", evt.ID)
		require.Equal(t, participants, info.Participants, "participants of %s", evt.ID)
		require.Equal(t, checked, info.CheckedIn, "checked-in of %s", evt.ID)
	}

	// Spot-check absolute values too.
	require.ElementsMatch(t, []string{orgA.ID, orgB.ID}, got[evtMany.ID].Organizers)
	require.ElementsMatch(t, []string{gk1.ID, gk2.ID}, got[evtMany.ID].Gatekeepers)
	require.Equal(t, uint32(5), got[evtMany.ID].Participants)
	require.Equal(t, uint32(3), got[evtMany.ID].CheckedIn)
	require.Equal(t, uint32(2), got[evtSome.ID].Participants)
	require.Equal(t, uint32(1), got[evtSome.ID].CheckedIn)
	require.Empty(t, got[evtNone.ID].Gatekeepers)
	require.Zero(t, got[evtNone.ID].Participants)
	require.Zero(t, got[evtNone.ID].CheckedIn)
}

func TestGetEventsListStatsEdgeCases(t *testing.T) {
	db, _ := ztesting.SetupTestDB(t)

	stats, err := db.GetEventsListStats(nil)
	require.NoError(t, err)
	require.Empty(t, stats)

	stats, err = db.GetEventsListStats([]string{"999"})
	require.NoError(t, err)
	require.Equal(t, &zeni.EventListStats{OrganizerIDs: []string{}, GatekeeperIDs: []string{}}, stats["999"])

	_, err = db.GetEventsListStats([]string{"not-a-number"})
	require.Error(t, err)
}

func TestListEventsEmpty(t *testing.T) {
	db, _ := ztesting.SetupTestDB(t)
	server := &ZenaoServer{Logger: zap.NewNop(), DB: db}
	resp, err := server.ListEvents(context.Background(), connect.NewRequest(&zenaov1.ListEventsRequest{}))
	require.NoError(t, err)
	require.Empty(t, resp.Msg.Events)
}
