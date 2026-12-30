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

func TestGetEventRejectsZeroAndInvalidIDs(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&Event{}))

	live := &Event{
		Title:      "First Live Event",
		LocKind:    "virtual",
		LocAddress: "https://zenao.io",
	}
	require.NoError(t, db.Create(live).Error)
	require.NotZero(t, live.ID)

	g := &gormZenaoDB{db: db}
	for _, badID := range []string{"", "0", "-1", "abc", "00"} {
		evt, err := g.GetEvent(badID)
		require.Error(t, err, "expected GetEvent(%q) to fail", badID)
		require.Nil(t, evt)
	}

	got, err := g.GetEvent("1")
	require.NoError(t, err)
	require.Equal(t, "First Live Event", got.Title)
}
