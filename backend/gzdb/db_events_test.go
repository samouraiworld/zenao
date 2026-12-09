package gzdb

import (
	"testing"

	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestApplyLocationFilterExcludesGuardedEvents(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{DryRun: true})
	require.NoError(t, err)

	var evts []Event
	stmt := applyLocationFilter(db.Model(&Event{}).Where("discoverable = ?", true), &zeni.LocationFilter{
		Lat:      48.8566,
		Lng:      2.3522,
		RadiusKm: 10,
	}).Find(&evts).Statement

	sql := stmt.SQL.String()
	require.Contains(t, sql, "password_hash = ''")
	require.Contains(t, sql, "discoverable = ?")
	require.Contains(t, sql, "loc_kind = 'geo'")
}
