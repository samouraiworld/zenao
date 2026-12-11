package main

import (
	"context"
	"fmt"
	"testing"

	"connectrpc.com/connect"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/samouraiworld/zenao/backend/ztesting"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestCreateTeamFreeTeamsBroadcastPolicy(t *testing.T) {
	t.Run("free user allowed when FreeTeamsBroadcast=true", func(t *testing.T) {
		db, _ := ztesting.SetupTestDB(t)
		auth := &priceStubAuth{user: &zeni.AuthUser{ID: "auth-free-user"}}
		server := &ZenaoServer{
			FreeTeamsBroadcast: true,
			Logger:             zap.NewNop(),
			Auth:               auth,
			DB:                 db,
		}

		res, err := server.CreateTeam(context.Background(), connect.NewRequest(&zenaov1.CreateTeamRequest{
			DisplayName: "Open Studio",
		}))
		require.NoError(t, err)
		require.NotEmpty(t, res.Msg.TeamId)
	})

	t.Run("free user blocked when FreeTeamsBroadcast=false", func(t *testing.T) {
		db, _ := ztesting.SetupTestDB(t)
		auth := &priceStubAuth{user: &zeni.AuthUser{ID: "auth-free-user"}}
		server := &ZenaoServer{
			FreeTeamsBroadcast: false,
			Logger:             zap.NewNop(),
			Auth:               auth,
			DB:                 db,
		}

		_, err := server.CreateTeam(context.Background(), connect.NewRequest(&zenaov1.CreateTeamRequest{
			DisplayName: "Blocked Studio",
		}))
		require.ErrorContains(t, err, "pro plan required")
	})

	t.Run("banned user rejected", func(t *testing.T) {
		db, _ := ztesting.SetupTestDB(t)
		auth := &priceStubAuth{user: &zeni.AuthUser{ID: "auth-banned", Banned: true}}
		server := &ZenaoServer{
			FreeTeamsBroadcast: true,
			Logger:             zap.NewNop(),
			Auth:               auth,
			DB:                 db,
		}

		_, err := server.CreateTeam(context.Background(), connect.NewRequest(&zenaov1.CreateTeamRequest{
			DisplayName: "Banned Studio",
		}))
		require.ErrorContains(t, err, "banned")
	})

	t.Run("team actor rejected", func(t *testing.T) {
		db, _ := ztesting.SetupTestDB(t)
		owner, err := db.CreateUser("auth-owner")
		require.NoError(t, err)
		team, err := db.CreateTeam(owner.ID, "Existing Team")
		require.NoError(t, err)

		auth := &priceStubAuth{user: &zeni.AuthUser{ID: "auth-owner"}}
		server := &ZenaoServer{
			FreeTeamsBroadcast: true,
			Logger:             zap.NewNop(),
			Auth:               auth,
			DB:                 db,
		}

		req := connect.NewRequest(&zenaov1.CreateTeamRequest{DisplayName: "Nested Team"})
		req.Header().Set("X-Team-Id", team.ID)
		_, err = server.CreateTeam(context.Background(), req)
		require.ErrorContains(t, err, "teams cannot create other teams")
	})

	t.Run("enforces max teams per user cap", func(t *testing.T) {
		db, _ := ztesting.SetupTestDB(t)
		auth := &priceStubAuth{user: &zeni.AuthUser{ID: "auth-cap-user"}}
		server := &ZenaoServer{
			FreeTeamsBroadcast: true,
			Logger:             zap.NewNop(),
			Auth:               auth,
			DB:                 db,
		}

		for i := range maxTeamsPerUser {
			_, err := server.CreateTeam(context.Background(), connect.NewRequest(&zenaov1.CreateTeamRequest{
				DisplayName: fmt.Sprintf("Team %d", i+1),
			}))
			require.NoError(t, err)
		}

		_, err := server.CreateTeam(context.Background(), connect.NewRequest(&zenaov1.CreateTeamRequest{
			DisplayName: "Team Over Cap",
		}))
		require.ErrorContains(t, err, "limit reached")
	})
}
