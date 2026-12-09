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

func TestGuardedEventPrivacyRedactionAndUnlock(t *testing.T) {
	db, _ := ztesting.SetupTestDB(t)

	orgUser, err := db.CreateUser("org-auth-privacy")
	require.NoError(t, err)
	attendeeUser, err := db.CreateUser("attendee-auth-privacy")
	require.NoError(t, err)
	outsiderUser, err := db.CreateUser("outsider-auth-privacy")
	require.NoError(t, err)

	secretDescription := "Secret VIP meetup details"
	secretLocation := &zenaov1.EventLocation{
		VenueName:    "Hidden Vault",
		Instructions: "Ring bell 42",
		Address: &zenaov1.EventLocation_Virtual{
			Virtual: &zenaov1.AddressVirtual{Uri: "https://secret.zenao.test/room"},
		},
	}

	guardedEvt, err := db.CreateEvent(orgUser.ID, []string{orgUser.ID}, []string{}, &zenaov1.CreateEventRequest{
		Title:        "Secret Party",
		Description:  secretDescription,
		ImageUri:     "ipfs://secret",
		StartDate:    1_900_000_000,
		EndDate:      1_900_003_600,
		Capacity:     50,
		Location:     secretLocation,
		Password:     "hunter2",
		Discoverable: true,
	})
	require.NoError(t, err)

	publicEvt, err := db.CreateEvent(orgUser.ID, []string{orgUser.ID}, []string{}, &zenaov1.CreateEventRequest{
		Title:        "Public Party",
		Description:  "Everyone welcome",
		ImageUri:     "ipfs://public",
		StartDate:    1_900_010_000,
		EndDate:      1_900_013_600,
		Capacity:     100,
		Discoverable: true,
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://public.zenao.test"},
			},
		},
	})
	require.NoError(t, err)

	ticket, err := zeni.NewTicket()
	require.NoError(t, err)
	require.NoError(t, db.Participate(guardedEvt.ID, attendeeUser.ID, attendeeUser.ID, ticket.Secret(), "hunter2", false))

	anonServer := &ZenaoServer{Logger: zap.NewNop(), DB: db}
	outsiderServer := &ZenaoServer{Logger: zap.NewNop(), DB: db, Auth: &stubAuth{user: &zeni.AuthUser{ID: outsiderUser.AuthID}}}
	orgServer := &ZenaoServer{Logger: zap.NewNop(), DB: db, Auth: &stubAuth{user: &zeni.AuthUser{ID: orgUser.AuthID}}}
	attendeeServer := &ZenaoServer{Logger: zap.NewNop(), DB: db, Auth: &stubAuth{user: &zeni.AuthUser{ID: attendeeUser.AuthID}}}

	// 1. Anonymous GetEvent must redact description & location of guarded event while preserving guarded privacy.
	anonResp, err := anonServer.GetEvent(context.Background(), connect.NewRequest(&zenaov1.GetEventRequest{EventId: guardedEvt.ID}))
	require.NoError(t, err)
	require.Empty(t, anonResp.Msg.Event.Description)
	require.Nil(t, anonResp.Msg.Event.Location)
	require.NotNil(t, anonResp.Msg.Event.Privacy)
	_, isGuarded := anonResp.Msg.Event.Privacy.EventPrivacy.(*zenaov1.EventPrivacy_Guarded)
	require.True(t, isGuarded)

	// 2. Wrong password keeps guarded event redacted.
	wrongResp, err := outsiderServer.GetEvent(context.Background(), connect.NewRequest(&zenaov1.GetEventRequest{
		EventId:  guardedEvt.ID,
		Password: "wrong-password",
	}))
	require.NoError(t, err)
	require.Empty(t, wrongResp.Msg.Event.Description)
	require.Nil(t, wrongResp.Msg.Event.Location)

	// 3. Valid password unlocks full description & location even anonymously.
	pwResp, err := anonServer.GetEvent(context.Background(), connect.NewRequest(&zenaov1.GetEventRequest{
		EventId:  guardedEvt.ID,
		Password: "hunter2",
	}))
	require.NoError(t, err)
	require.Equal(t, secretDescription, pwResp.Msg.Event.Description)
	require.Equal(t, secretLocation.GetVirtual().GetUri(), pwResp.Msg.Event.Location.GetVirtual().GetUri())

	// 4. Authenticated organizer & registered participant unlock without sending password.
	orgResp, err := orgServer.GetEvent(context.Background(), connect.NewRequest(&zenaov1.GetEventRequest{EventId: guardedEvt.ID}))
	require.NoError(t, err)
	require.Equal(t, secretDescription, orgResp.Msg.Event.Description)
	require.NotNil(t, orgResp.Msg.Event.Location)

	attResp, err := attendeeServer.GetEvent(context.Background(), connect.NewRequest(&zenaov1.GetEventRequest{EventId: guardedEvt.ID}))
	require.NoError(t, err)
	require.Equal(t, secretDescription, attResp.Msg.Event.Description)
	require.NotNil(t, attResp.Msg.Event.Location)

	// 5. Public event remains unredacted anonymously.
	pubResp, err := anonServer.GetEvent(context.Background(), connect.NewRequest(&zenaov1.GetEventRequest{EventId: publicEvt.ID}))
	require.NoError(t, err)
	require.Equal(t, "Everyone welcome", pubResp.Msg.Event.Description)
	require.NotNil(t, pubResp.Msg.Event.Location)

	// 6. ListEvents always redacts guarded events and exposes guarded privacy, even if caller is authenticated.
	listResp, err := orgServer.ListEvents(context.Background(), connect.NewRequest(&zenaov1.ListEventsRequest{Limit: 10}))
	require.NoError(t, err)
	require.Len(t, listResp.Msg.Events, 2)
	for _, ev := range listResp.Msg.Events {
		if ev.Id == guardedEvt.ID {
			require.Empty(t, ev.Description)
			require.Nil(t, ev.Location)
			_, guarded := ev.Privacy.EventPrivacy.(*zenaov1.EventPrivacy_Guarded)
			require.True(t, guarded)
		} else {
			require.Equal(t, "Everyone welcome", ev.Description)
			require.NotNil(t, ev.Location)
		}
	}

	// 7. ListEventsByUserRoles redacts guarded events for third-party viewers and keeps them intact for self.
	otherProfileResp, err := outsiderServer.ListEventsByUserRoles(context.Background(), connect.NewRequest(&zenaov1.ListEventsByUserRolesRequest{
		UserId:             orgUser.ID,
		Roles:              []string{zeni.RoleOrganizer},
		DiscoverableFilter: zenaov1.DiscoverableFilter_DISCOVERABLE_FILTER_DISCOVERABLE,
		Limit:              10,
	}))
	require.NoError(t, err)
	for _, eu := range otherProfileResp.Msg.Events {
		if eu.Event.Id == guardedEvt.ID {
			require.Empty(t, eu.Event.Description)
			require.Nil(t, eu.Event.Location)
		}
	}

	selfProfileResp, err := orgServer.ListEventsByUserRoles(context.Background(), connect.NewRequest(&zenaov1.ListEventsByUserRolesRequest{
		UserId:             orgUser.ID,
		Roles:              []string{zeni.RoleOrganizer},
		DiscoverableFilter: zenaov1.DiscoverableFilter_DISCOVERABLE_FILTER_DISCOVERABLE,
		Limit:              10,
	}))
	require.NoError(t, err)
	for _, eu := range selfProfileResp.Msg.Events {
		if eu.Event.Id == guardedEvt.ID {
			require.Equal(t, secretDescription, eu.Event.Description)
			require.NotNil(t, eu.Event.Location)
		}
	}
}
