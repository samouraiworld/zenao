package main

import (
	"fmt"
	"math"
	"testing"

	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/samouraiworld/zenao/backend/ztesting"
	"github.com/stretchr/testify/require"
)

func TestClampListCommunitiesLimit(t *testing.T) {
	cases := []struct {
		in   uint32
		want int
	}{
		{0, 20},
		{1, 1},
		{50, 50},
		{100, 100},
		{101, 100},
		{math.MaxUint32, 100},
	}

	for _, tc := range cases {
		if got := clampListCommunitiesLimit(tc.in); got != tc.want {
			t.Fatalf("clampListCommunitiesLimit(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestListCommunitiesByEventPagination(t *testing.T) {
	db, _ := ztesting.SetupTestDB(t)

	org, err := db.CreateUser("org-auth-pagination")
	require.NoError(t, err)
	evt, err := db.CreateEvent(org.ID, []string{org.ID}, []string{}, &zenaov1.CreateEventRequest{
		Title:     "Paginated Event",
		StartDate: 1,
		EndDate:   2,
		Capacity:  10,
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://example.com"},
			},
		},
	})
	require.NoError(t, err)

	for i := 0; i < 5; i++ {
		cmt, err := db.CreateCommunity(org.ID, []string{org.ID}, []string{}, []string{}, &zenaov1.CreateCommunityRequest{
			DisplayName: fmt.Sprintf("Community %d", i),
		})
		require.NoError(t, err)
		require.NoError(t, db.AddEventToCommunity(evt.ID, cmt.ID))
	}

	page1, err := db.ListCommunities(zeni.EntityTypeEvent, evt.ID, zeni.RoleEvent, 2, 0)
	require.NoError(t, err)
	require.Len(t, page1, 2)

	page2, err := db.ListCommunities(zeni.EntityTypeEvent, evt.ID, zeni.RoleEvent, 2, 2)
	require.NoError(t, err)
	require.Len(t, page2, 2)

	page3, err := db.ListCommunities(zeni.EntityTypeEvent, evt.ID, zeni.RoleEvent, 2, 4)
	require.NoError(t, err)
	require.Len(t, page3, 1)

	seen := map[string]bool{}
	for _, c := range append(append(page1, page2...), page3...) {
		require.False(t, seen[c.ID], "duplicate community ID across pages: %s", c.ID)
		seen[c.ID] = true
	}
	require.Len(t, seen, 5)
}
