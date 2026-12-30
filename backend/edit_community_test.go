package main

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/samouraiworld/zenao/backend/ztesting"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestEditCommunityPreservesTeamAdministrators(t *testing.T) {
	db, _ := ztesting.SetupTestDB(t)
	auth := &ticketPaymentStubAuth{}
	aliceAuth := auth.ensureAuthUser("alice@example.com")
	bobAuth := auth.ensureAuthUser("bob@example.com")
	auth.user = aliceAuth

	alice, err := db.CreateUser(aliceAuth.ID)
	require.NoError(t, err)
	bob, err := db.CreateUser(bobAuth.ID)
	require.NoError(t, err)
	team, err := db.CreateTeam(alice.ID, "Core Crew Team")
	require.NoError(t, err)

	community, err := db.CreateCommunity(
		team.ID,
		[]string{team.ID, alice.ID, bob.ID},
		[]string{team.ID, alice.ID, bob.ID},
		[]string{},
		&zenaov1.CreateCommunityRequest{
			DisplayName: "Team-Backed Community",
			Description: "A community administered by a team and human admins.",
			AvatarUri:   "https://zenao.io/zenao-logo.png",
		},
	)
	require.NoError(t, err)

	server := &ZenaoServer{
		Logger: zap.NewNop(),
		Auth:   auth,
		DB:     db,
	}

	// GetCommunityAdministrators intentionally omits teams (teams have no email).
	getAdminsResp, err := server.GetCommunityAdministrators(
		context.Background(),
		connect.NewRequest(&zenaov1.GetCommunityAdministratorsRequest{
			CommunityId: community.ID,
		}),
	)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{aliceAuth.Email, bobAuth.Email}, getAdminsResp.Msg.Administrators)

	// Human admin Alice saves community with only Alice in Administrators (removing Bob,
	// and naturally not listing the team because teams cannot be represented as emails).
	_, err = server.EditCommunity(
		context.Background(),
		connect.NewRequest(&zenaov1.EditCommunityRequest{
			CommunityId:    community.ID,
			DisplayName:    "Team-Backed Community Updated",
			Description:    "Updated description while preserving team administrator role.",
			AvatarUri:      "https://zenao.io/zenao-logo.png",
			Administrators: []string{aliceAuth.Email},
		}),
	)
	require.NoError(t, err)

	teamRoles, err := db.EntityRoles(zeni.EntityTypeUser, team.ID, zeni.EntityTypeCommunity, community.ID)
	require.NoError(t, err)
	require.Contains(t, teamRoles, zeni.RoleAdministrator, "existing team administrator must be preserved")

	aliceRoles, err := db.EntityRoles(zeni.EntityTypeUser, alice.ID, zeni.EntityTypeCommunity, community.ID)
	require.NoError(t, err)
	require.Contains(t, aliceRoles, zeni.RoleAdministrator)

	bobRoles, err := db.EntityRoles(zeni.EntityTypeUser, bob.ID, zeni.EntityTypeCommunity, community.ID)
	require.NoError(t, err)
	require.NotContains(t, bobRoles, zeni.RoleAdministrator, "removed human administrator should no longer be admin")
}
