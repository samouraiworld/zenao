package main

import (
	"context"
	"net/http"
	"testing"

	"connectrpc.com/connect"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/samouraiworld/zenao/backend/ztesting"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type spyProvisionAuth struct {
	user           *zeni.AuthUser
	ensureCalls    int
	lookupEmailErr error
}

func (a *spyProvisionAuth) GetUser(_ context.Context) *zeni.AuthUser { return a.user }
func (a *spyProvisionAuth) GetUsersFromIDs(_ context.Context, _ []string) ([]*zeni.AuthUser, error) {
	return nil, nil
}
func (a *spyProvisionAuth) GetUsersFromEmails(_ context.Context, _ []string) (map[string]*zeni.AuthUser, error) {
	return map[string]*zeni.AuthUser{}, a.lookupEmailErr
}
func (a *spyProvisionAuth) EnsureUserExists(_ context.Context, email string) (*zeni.AuthUser, error) {
	a.ensureCalls++
	return &zeni.AuthUser{ID: "auth-" + email, Email: email}, nil
}
func (a *spyProvisionAuth) EnsureUsersExists(_ context.Context, emails []string) ([]*zeni.AuthUser, error) {
	a.ensureCalls += len(emails)
	res := make([]*zeni.AuthUser, len(emails))
	for i, email := range emails {
		res[i] = &zeni.AuthUser{ID: "auth-" + email, Email: email}
	}
	return res, nil
}
func (a *spyProvisionAuth) WithAuth() func(http.Handler) http.Handler { return nil }

func TestSecurityAuditHardening(t *testing.T) {
	t.Run("EntitiesWithRoles and EntityRoles enforce guarded event and team access", func(t *testing.T) {
		db, _ := ztesting.SetupTestDB(t)

		orgUser, err := db.CreateUser("sec-org")
		require.NoError(t, err)
		participantUser, err := db.CreateUser("sec-participant")
		require.NoError(t, err)
		outsiderUser, err := db.CreateUser("sec-outsider")
		require.NoError(t, err)

		team, err := db.CreateTeam(orgUser.ID, "Sec Team")
		require.NoError(t, err)

		guardedEvt, err := db.CreateEvent(orgUser.ID, []string{orgUser.ID}, []string{}, &zenaov1.CreateEventRequest{
			Title:       "Guarded Sec Event",
			Description: "Secret description",
			StartDate:   1_900_000_000,
			EndDate:     1_900_003_600,
			Capacity:    20,
			Location: &zenaov1.EventLocation{
				Address: &zenaov1.EventLocation_Custom{
					Custom: &zenaov1.AddressCustom{Address: "Paris"},
				},
			},
			Password: "hunter2",
		})
		require.NoError(t, err)

		tkt, err := zeni.NewTicket()
		require.NoError(t, err)
		err = db.Participate(guardedEvt.ID, participantUser.ID, participantUser.ID, tkt.Secret(), "hunter2", true)
		require.NoError(t, err)

		anonServer := &ZenaoServer{Logger: zap.NewNop(), DB: db}
		outsiderServer := &ZenaoServer{
			Logger: zap.NewNop(),
			Auth:   &spyProvisionAuth{user: &zeni.AuthUser{ID: outsiderUser.AuthID}},
			DB:     db,
		}
		orgServer := &ZenaoServer{
			Logger: zap.NewNop(),
			Auth:   &spyProvisionAuth{user: &zeni.AuthUser{ID: orgUser.AuthID}},
			DB:     db,
		}

		// Anonymous guarded directory call is rejected without password.
		_, err = anonServer.EntitiesWithRoles(context.Background(), connect.NewRequest(&zenaov1.EntitiesWithRolesRequest{
			Org:   &zenaov1.Entity{EntityType: zeni.EntityTypeEvent, EntityId: guardedEvt.ID},
			Roles: []string{zeni.RoleParticipant},
		}))
		require.Error(t, err)

		// Password unlocks EntitiesWithRoles cleanly.
		resp, err := anonServer.EntitiesWithRoles(context.Background(), connect.NewRequest(&zenaov1.EntitiesWithRolesRequest{
			Org:      &zenaov1.Entity{EntityType: zeni.EntityTypeEvent, EntityId: guardedEvt.ID},
			Roles:    []string{zeni.RoleParticipant},
			Password: "hunter2",
		}))
		require.NoError(t, err)
		require.Len(t, resp.Msg.EntitiesWithRoles, 1)

		// Outsider cannot probe another user's role on a guarded event via EntityRoles.
		_, err = outsiderServer.EntityRoles(context.Background(), connect.NewRequest(&zenaov1.EntityRolesRequest{
			Org:    &zenaov1.Entity{EntityType: zeni.EntityTypeEvent, EntityId: guardedEvt.ID},
			Entity: &zenaov1.Entity{EntityType: zeni.EntityTypeUser, EntityId: participantUser.ID},
		}))
		require.Error(t, err)

		// Self-check by outsider returns empty roles without leaking third-party info.
		selfResp, err := outsiderServer.EntityRoles(context.Background(), connect.NewRequest(&zenaov1.EntityRolesRequest{
			Org:    &zenaov1.Entity{EntityType: zeni.EntityTypeEvent, EntityId: guardedEvt.ID},
			Entity: &zenaov1.Entity{EntityType: zeni.EntityTypeUser, EntityId: outsiderUser.ID},
		}))
		require.NoError(t, err)
		require.Empty(t, selfResp.Msg.Roles)

		// Non-member cannot enumerate team roles.
		_, err = outsiderServer.EntitiesWithRoles(context.Background(), connect.NewRequest(&zenaov1.EntitiesWithRolesRequest{
			Org:   &zenaov1.Entity{EntityType: zeni.EntityTypeTeam, EntityId: team.ID},
			Roles: []string{zeni.RoleTeamOwner},
		}))
		require.Error(t, err)

		// Team owner can read team directory.
		teamResp, err := orgServer.EntitiesWithRoles(context.Background(), connect.NewRequest(&zenaov1.EntitiesWithRolesRequest{
			Org:   &zenaov1.Entity{EntityType: zeni.EntityTypeTeam, EntityId: team.ID},
			Roles: []string{zeni.RoleTeamOwner},
		}))
		require.NoError(t, err)
		require.Len(t, teamResp.Msg.EntitiesWithRoles, 1)
	})

	t.Run("Unauthorized edit requests do not provision external users", func(t *testing.T) {
		db, _ := ztesting.SetupTestDB(t)
		orgUser, err := db.CreateUser("authz-owner")
		require.NoError(t, err)
		outsider, err := db.CreateUser("authz-outsider")
		require.NoError(t, err)

		team, err := db.CreateTeam(orgUser.ID, "Team A")
		require.NoError(t, err)

		evt, err := db.CreateEvent(orgUser.ID, []string{orgUser.ID}, []string{}, &zenaov1.CreateEventRequest{
			Title:       "Owner Event",
			Description: "Valid description",
			StartDate:   1_900_000_000,
			EndDate:     1_900_003_600,
			Capacity:    10,
			Location: &zenaov1.EventLocation{
				Address: &zenaov1.EventLocation_Virtual{
					Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
				},
			},
		})
		require.NoError(t, err)

		cmt, err := db.CreateCommunity(orgUser.ID, []string{orgUser.ID}, []string{}, []string{}, &zenaov1.CreateCommunityRequest{
			DisplayName: "Owner Community",
			Description: "Valid description",
			AvatarUri:   "https://zenao.io/avatar.png",
		})
		require.NoError(t, err)

		spyAuth := &spyProvisionAuth{user: &zeni.AuthUser{ID: outsider.AuthID}}
		outsiderSrv := &ZenaoServer{Logger: zap.NewNop(), Auth: spyAuth, DB: db}

		_, err = outsiderSrv.EditTeam(context.Background(), connect.NewRequest(&zenaov1.EditTeamRequest{
			TeamId:      team.ID,
			DisplayName: "Hijack",
			Members:     []string{"new1@example.com"},
		}))
		require.Error(t, err)

		_, err = outsiderSrv.EditEvent(context.Background(), connect.NewRequest(&zenaov1.EditEventRequest{
			EventId:     evt.ID,
			Title:       "Hijack Event",
			Description: "Valid description",
			StartDate:   1_900_000_000,
			EndDate:     1_900_003_600,
			Capacity:    10,
			Location: &zenaov1.EventLocation{
				Address: &zenaov1.EventLocation_Virtual{
					Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
				},
			},
			Organizers: []string{"new2@example.com"},
		}))
		require.Error(t, err)

		_, err = outsiderSrv.EditCommunity(context.Background(), connect.NewRequest(&zenaov1.EditCommunityRequest{
			CommunityId:    cmt.ID,
			DisplayName:    "Hijack Community",
			Description:    "Valid description",
			AvatarUri:      "https://zenao.io/avatar.png",
			Administrators: []string{"new3@example.com"},
		}))
		require.Error(t, err)

		require.Zero(t, spyAuth.ensureCalls)
	})

	t.Run("Unverified email does not promote guest user", func(t *testing.T) {
		db, _ := ztesting.SetupTestDB(t)
		srv := &ZenaoServer{Logger: zap.NewNop(), DB: db}

		guest, err := db.CreateGuestUser("target@example.com")
		require.NoError(t, err)

		u, err := srv.EnsureUserExists(context.Background(), &zeni.AuthUser{
			ID:              "auth-attacker",
			Email:           "target@example.com",
			EmailUnverified: true,
		})
		require.NoError(t, err)
		require.NotEqual(t, guest.ID, u.ID)
	})

	t.Run("ValidatePassword enforces per-peer-event rate limit", func(t *testing.T) {
		db, _ := ztesting.SetupTestDB(t)
		srv := &ZenaoServer{Logger: zap.NewNop(), DB: db}

		orgUser, err := db.CreateUser("rl-org")
		require.NoError(t, err)
		evt, err := db.CreateEvent(orgUser.ID, []string{orgUser.ID}, []string{}, &zenaov1.CreateEventRequest{
			Title:       "RL Event",
			Description: "Valid description",
			StartDate:   1_900_000_000,
			EndDate:     1_900_003_600,
			Capacity:    10,
			Location: &zenaov1.EventLocation{
				Address: &zenaov1.EventLocation_Virtual{
					Virtual: &zenaov1.AddressVirtual{Uri: "https://zenao.io"},
				},
			},
			Password: "secret",
		})
		require.NoError(t, err)

		for range 10 {
			_, err = srv.ValidatePassword(context.Background(), connect.NewRequest(&zenaov1.ValidatePasswordRequest{
				EventId:  evt.ID,
				Password: "wrong",
			}))
			require.NoError(t, err)
		}
		_, err = srv.ValidatePassword(context.Background(), connect.NewRequest(&zenaov1.ValidatePasswordRequest{
			EventId:  evt.ID,
			Password: "wrong",
		}))
		require.Error(t, err)
		require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))

		// Different ephemeral ports from the same client IP share one failure bucket.
		for range 10 {
			require.True(t, srv.recordPasswordFailure(nil, "203.0.113.9:11111", evt.ID))
		}
		require.False(t, srv.recordPasswordFailure(nil, "203.0.113.9:22222", evt.ID))
	})

	t.Run("URI and email validators reject unsafe schemes and display names", func(t *testing.T) {
		require.Error(t, validateSafeURI("javascript:alert(1)", "loc uri", "https", "http"))
		require.Error(t, validateSafeURI("data:text/html,<script>", "image uri", "https", "http", "ipfs"))
		require.NoError(t, validateSafeURI("https://zenao.io/room", "loc uri", "https", "http"))
		require.NoError(t, validateSafeURI("ipfs://image", "image uri", "https", "http", "ipfs"))

		require.Error(t, validateEmailAddress("Victim <victim@test.com>"))
		require.Error(t, validateEmailAddress("victim@TEST.COM"))
		require.NoError(t, validateEmailAddress("alice@example.com"))
	})
}
