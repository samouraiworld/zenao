package gzdb

import (
	"testing"

	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestEntitiesRolesExecutesSingleQuery(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&EntityRole{}))

	seed := []EntityRole{
		{EntityType: zeni.EntityTypeUser, EntityID: 1, OrgType: zeni.EntityTypeCommunity, OrgID: 42, Role: zeni.RoleAdministrator},
		{EntityType: zeni.EntityTypeUser, EntityID: 1, OrgType: zeni.EntityTypeCommunity, OrgID: 42, Role: zeni.RoleMember},
		{EntityType: zeni.EntityTypeUser, EntityID: 2, OrgType: zeni.EntityTypeCommunity, OrgID: 42, Role: zeni.RoleMember},
		{EntityType: zeni.EntityTypeEvent, EntityID: 1, OrgType: zeni.EntityTypeCommunity, OrgID: 42, Role: zeni.RoleEvent},
		// Different org should never be returned.
		{EntityType: zeni.EntityTypeUser, EntityID: 1, OrgType: zeni.EntityTypeCommunity, OrgID: 99, Role: zeni.RoleAdministrator},
	}
	for i := range seed {
		require.NoError(t, db.Create(&seed[i]).Error)
	}
	// Soft-deleted role should be excluded.
	deleted := EntityRole{
		EntityType: zeni.EntityTypeUser,
		EntityID:   2,
		OrgType:    zeni.EntityTypeCommunity,
		OrgID:      42,
		Role:       zeni.RoleAdministrator,
	}
	require.NoError(t, db.Create(&deleted).Error)
	require.NoError(t, db.Delete(&deleted).Error)

	var queryCount int
	require.NoError(t, db.Callback().Query().After("gorm:query").Register("test:count_queries", func(_ *gorm.DB) {
		queryCount++
	}))

	g := &gormZenaoDB{db: db}

	// Single entity type -> 1 SQL query.
	queryCount = 0
	singleTypeRes, err := g.EntitiesRoles([]zeni.EntityKey{
		{EntityType: zeni.EntityTypeUser, EntityID: "1"},
		{EntityType: zeni.EntityTypeUser, EntityID: "2"},
	}, zeni.EntityTypeCommunity, "42")
	require.NoError(t, err)
	require.Equal(t, 1, queryCount)
	require.Equal(t, map[zeni.EntityKey][]string{
		{EntityType: zeni.EntityTypeUser, EntityID: "1"}: {zeni.RoleAdministrator, zeni.RoleMember},
		{EntityType: zeni.EntityTypeUser, EntityID: "2"}: {zeni.RoleMember},
	}, singleTypeRes)

	// Mixed entity types (user:1 and event:1 sharing numeric ID 1) -> still 1 SQL query and no ID collision.
	queryCount = 0
	mixedRes, err := g.EntitiesRoles([]zeni.EntityKey{
		{EntityType: zeni.EntityTypeUser, EntityID: "1"},
		{EntityType: zeni.EntityTypeEvent, EntityID: "1"},
	}, zeni.EntityTypeCommunity, "42")
	require.NoError(t, err)
	require.Equal(t, 1, queryCount)
	require.Equal(t, map[zeni.EntityKey][]string{
		{EntityType: zeni.EntityTypeUser, EntityID: "1"}:  {zeni.RoleAdministrator, zeni.RoleMember},
		{EntityType: zeni.EntityTypeEvent, EntityID: "1"}: {zeni.RoleEvent},
	}, mixedRes)
}
