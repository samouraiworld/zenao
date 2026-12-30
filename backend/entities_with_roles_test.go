package main

import (
	"context"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/samouraiworld/zenao/backend/ztesting"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type rolesQueryCountingDB struct {
	zeni.DB
	perEntity *atomic.Int32
	batched   *atomic.Int32
}

func (d rolesQueryCountingDB) TxWithSpan(ctx context.Context, label string, cb func(db zeni.DB) error) error {
	return d.DB.TxWithSpan(ctx, label, func(tx zeni.DB) error {
		return cb(rolesQueryCountingDB{DB: tx, perEntity: d.perEntity, batched: d.batched})
	})
}

func (d rolesQueryCountingDB) WithContext(ctx context.Context) zeni.DB {
	return rolesQueryCountingDB{DB: d.DB.WithContext(ctx), perEntity: d.perEntity, batched: d.batched}
}

func (d rolesQueryCountingDB) EntityRoles(entityType string, entityID string, orgType string, orgID string) ([]string, error) {
	d.perEntity.Add(1)
	return d.DB.EntityRoles(entityType, entityID, orgType, orgID)
}

func (d rolesQueryCountingDB) EntitiesRoles(entities []zeni.EntityKey, orgType string, orgID string) (map[zeni.EntityKey][]string, error) {
	d.batched.Add(1)
	return d.DB.EntitiesRoles(entities, orgType, orgID)
}

func TestEntitiesWithRolesBatchesQueriesAndMatchesPerEntity(t *testing.T) {
	db, _ := ztesting.SetupTestDB(t)

	orgOnly, err := db.CreateUser("roles-org-only")
	require.NoError(t, err)
	orgAndParticipant, err := db.CreateUser("roles-org-participant")
	require.NoError(t, err)
	allThreeRoles, err := db.CreateUser("roles-all-three")
	require.NoError(t, err)
	participantOnly, err := db.CreateUser("roles-participant-only")
	require.NoError(t, err)
	cancelledParticipant, err := db.CreateUser("roles-cancelled-participant")
	require.NoError(t, err)

	evt, err := db.CreateEvent(
		orgOnly.ID,
		[]string{orgOnly.ID, orgAndParticipant.ID, allThreeRoles.ID},
		[]string{allThreeRoles.ID},
		&zenaov1.CreateEventRequest{
			Title:       "Batched Roles Event",
			Description: "Event for batched roles parity check",
			StartDate:   1_900_000_000,
			EndDate:     1_900_003_600,
			Capacity:    50,
			Location: &zenaov1.EventLocation{
				Address: &zenaov1.EventLocation_Virtual{
					Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io/live"},
				},
			},
			Discoverable: true,
		},
	)
	require.NoError(t, err)

	for _, u := range []*zeni.User{orgAndParticipant, allThreeRoles, participantOnly, cancelledParticipant} {
		tkt, tErr := zeni.NewTicket()
		require.NoError(t, tErr)
		require.NoError(t, db.Participate(evt.ID, u.ID, u.ID, tkt.Secret(), "", false))
	}
	require.NoError(t, db.CancelParticipation(evt.ID, cancelledParticipant.ID))

	t.Run("event multi-role entities match per-entity lookup in single batch", func(t *testing.T) {
		var perEntity, batched atomic.Int32
		srv := &ZenaoServer{
			Logger: zap.NewNop(),
			DB:     rolesQueryCountingDB{DB: db, perEntity: &perEntity, batched: &batched},
		}

		reqRoles := []string{zeni.RoleOrganizer, zeni.RoleParticipant}
		resp, err := srv.EntitiesWithRoles(context.Background(), connect.NewRequest(&zenaov1.EntitiesWithRolesRequest{
			Org:   &zenaov1.Entity{EntityType: zeni.EntityTypeEvent, EntityId: evt.ID},
			Roles: reqRoles,
		}))
		require.NoError(t, err)
		require.Zero(t, perEntity.Load(), "EntitiesWithRoles must not run N+1 EntityRoles queries")
		require.Equal(t, int32(1), batched.Load(), "EntitiesWithRoles must load all roles in a single batched query")

		// Compute baseline using EntitiesWithRoles + per-entity EntityRoles.
		rawEntities, err := db.EntitiesWithRoles(zeni.EntityTypeEvent, evt.ID, reqRoles)
		require.NoError(t, err)
		require.Len(t, resp.Msg.EntitiesWithRoles, len(rawEntities))
		require.Len(t, rawEntities, 4)

		for i, raw := range rawEntities {
			expectedRoles, err := db.EntityRoles(raw.EntityType, raw.EntityID, zeni.EntityTypeEvent, evt.ID)
			require.NoError(t, err)
			got := resp.Msg.EntitiesWithRoles[i]
			require.Equal(t, raw.EntityType, got.EntityType)
			require.Equal(t, raw.EntityID, got.EntityId)
			require.Equal(t, expectedRoles, got.Roles)
		}

		// Verify overlapping roles (including roles not in reqRoles like gatekeeper) are all returned.
		byID := map[string][]string{}
		for _, item := range resp.Msg.EntitiesWithRoles {
			byID[item.EntityId] = item.Roles
		}
		require.Equal(t, []string{zeni.RoleOrganizer}, byID[orgOnly.ID])
		require.Equal(t, []string{zeni.RoleOrganizer, zeni.RoleParticipant}, byID[orgAndParticipant.ID])
		require.Equal(t, []string{zeni.RoleGatekeeper, zeni.RoleOrganizer, zeni.RoleParticipant}, byID[allThreeRoles.ID])
		require.Equal(t, []string{zeni.RoleParticipant}, byID[participantOnly.ID])
		require.NotContains(t, byID, cancelledParticipant.ID)
	})

	t.Run("community mixed entity types (user and event) match in single batch", func(t *testing.T) {
		cmt, err := db.CreateCommunity(
			orgOnly.ID,
			[]string{orgOnly.ID, orgAndParticipant.ID},
			[]string{participantOnly.ID},
			[]string{evt.ID},
			&zenaov1.CreateCommunityRequest{
				DisplayName: "Mixed Entity Community",
				Description: "Community with users and events",
				AvatarUri:   "https://zenao.io/avatar.png",
			},
		)
		require.NoError(t, err)

		var perEntity, batched atomic.Int32
		srv := &ZenaoServer{
			Logger: zap.NewNop(),
			DB:     rolesQueryCountingDB{DB: db, perEntity: &perEntity, batched: &batched},
		}

		reqRoles := []string{zeni.RoleAdministrator, zeni.RoleEvent}
		resp, err := srv.EntitiesWithRoles(context.Background(), connect.NewRequest(&zenaov1.EntitiesWithRolesRequest{
			Org:   &zenaov1.Entity{EntityType: zeni.EntityTypeCommunity, EntityId: cmt.ID},
			Roles: reqRoles,
		}))
		require.NoError(t, err)
		require.Zero(t, perEntity.Load())
		require.Equal(t, int32(1), batched.Load())

		rawEntities, err := db.EntitiesWithRoles(zeni.EntityTypeCommunity, cmt.ID, reqRoles)
		require.NoError(t, err)
		require.Len(t, resp.Msg.EntitiesWithRoles, len(rawEntities))
		require.Len(t, rawEntities, 3)

		for i, raw := range rawEntities {
			expectedRoles, err := db.EntityRoles(raw.EntityType, raw.EntityID, zeni.EntityTypeCommunity, cmt.ID)
			require.NoError(t, err)
			got := resp.Msg.EntitiesWithRoles[i]
			require.Equal(t, raw.EntityType, got.EntityType)
			require.Equal(t, raw.EntityID, got.EntityId)
			require.Equal(t, expectedRoles, got.Roles)
		}
	})

	t.Run("empty entity match skips batched roles query", func(t *testing.T) {
		evtNoGK, err := db.CreateEvent(
			orgOnly.ID,
			[]string{orgOnly.ID},
			nil,
			&zenaov1.CreateEventRequest{
				Title:       "No Gatekeepers Event",
				Description: "Event without gatekeepers",
				StartDate:   1_900_000_000,
				EndDate:     1_900_003_600,
				Capacity:    10,
				Location: &zenaov1.EventLocation{
					Address: &zenaov1.EventLocation_Virtual{
						Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io/live"},
					},
				},
				Discoverable: true,
			},
		)
		require.NoError(t, err)

		var perEntity, batched atomic.Int32
		srv := &ZenaoServer{
			Logger: zap.NewNop(),
			DB:     rolesQueryCountingDB{DB: db, perEntity: &perEntity, batched: &batched},
		}

		resp, err := srv.EntitiesWithRoles(context.Background(), connect.NewRequest(&zenaov1.EntitiesWithRolesRequest{
			Org:   &zenaov1.Entity{EntityType: zeni.EntityTypeEvent, EntityId: evtNoGK.ID},
			Roles: []string{zeni.RoleGatekeeper},
		}))
		require.NoError(t, err)
		require.Empty(t, resp.Msg.EntitiesWithRoles)
		require.Zero(t, perEntity.Load())
		require.Zero(t, batched.Load())
	})
}
