package main

import (
	"context"
	"encoding/csv"
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/samouraiworld/zenao/backend/ztesting"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type exportStubAuth struct {
	user  *zeni.AuthUser
	users map[string]*zeni.AuthUser
}

func (a *exportStubAuth) GetUser(context.Context) *zeni.AuthUser { return a.user }

func (a *exportStubAuth) GetUsersFromIDs(_ context.Context, ids []string) ([]*zeni.AuthUser, error) {
	out := make([]*zeni.AuthUser, 0, len(ids))
	for _, id := range ids {
		if u, ok := a.users[id]; ok {
			out = append(out, u)
		}
	}
	return out, nil
}

func (a *exportStubAuth) EnsureUserExists(context.Context, string) (*zeni.AuthUser, error) {
	return nil, nil
}

func (a *exportStubAuth) EnsureUsersExists(context.Context, []string) ([]*zeni.AuthUser, error) {
	return nil, nil
}

func (a *exportStubAuth) GetUsersFromEmails(context.Context, []string) (map[string]*zeni.AuthUser, error) {
	return nil, nil
}

func (a *exportStubAuth) WithAuth() func(http.Handler) http.Handler {
	return func(h http.Handler) http.Handler { return h }
}

func TestSanitizeCSVCell(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"Alice", "Alice"},
		{"alice@example.com", "alice@example.com"},
		{"=CMD|'/C calc'!A0", "'=CMD|'/C calc'!A0"},
		{"+1234", "'+1234"},
		{"-1+1", "'-1+1"},
		{"@SUM(1,1)", "'@SUM(1,1)"},
		{"  =1+1", "'  =1+1"},
		{"\t=1+1", "'\t=1+1"},
		{"\r+1", "'\r+1"},
		{"\talice", "'\talice"},
		{"\ralice", "'\ralice"},
	}

	for _, tc := range cases {
		require.Equal(t, tc.want, sanitizeCSVCell(tc.in), "input %q", tc.in)
	}
}

func TestExportParticipantsNeutralizesFormulaInjection(t *testing.T) {
	db, _ := ztesting.SetupTestDB(t)

	orgUser, err := db.CreateUser("org-csv-auth")
	require.NoError(t, err)

	evt, err := db.CreateEvent(orgUser.ID, []string{orgUser.ID}, []string{}, &zenaov1.CreateEventRequest{
		Title:       "CSV Test Event",
		Description: "test",
		ImageUri:    "ipfs://img",
		StartDate:   1_900_000_000,
		EndDate:     1_900_003_600,
		Capacity:    20,
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://example.com"},
			},
		},
	})
	require.NoError(t, err)

	att1, err := db.CreateUser("att1-auth")
	require.NoError(t, err)
	require.NoError(t, db.EditUser(att1.ID, &zenaov1.EditUserRequest{DisplayName: "=HYPERLINK(\"http://evil\",\"click\")"}))
	att2, err := db.CreateUser("att2-auth")
	require.NoError(t, err)
	require.NoError(t, db.EditUser(att2.ID, &zenaov1.EditUserRequest{DisplayName: "Bob Safe"}))

	t1, err := zeni.NewTicket()
	require.NoError(t, err)
	require.NoError(t, db.Participate(evt.ID, att1.ID, att1.ID, t1.Secret(), "", false))
	t2, err := zeni.NewTicket()
	require.NoError(t, err)
	require.NoError(t, db.Participate(evt.ID, att2.ID, att2.ID, t2.Secret(), "", false))

	auth := &exportStubAuth{
		user: &zeni.AuthUser{ID: orgUser.AuthID},
		users: map[string]*zeni.AuthUser{
			att1.AuthID: {ID: att1.AuthID, Email: "+attacker@example.com"},
			att2.AuthID: {ID: att2.AuthID, Email: "bob@example.com"},
		},
	}

	server := &ZenaoServer{Logger: zap.NewNop(), DB: db, Auth: auth}
	resp, err := server.ExportParticipants(context.Background(), connect.NewRequest(&zenaov1.ExportParticipantsRequest{EventId: evt.ID}))
	require.NoError(t, err)

	rows, err := csv.NewReader(strings.NewReader(resp.Msg.Content)).ReadAll()
	require.NoError(t, err)
	require.Len(t, rows, 3)

	// Sorted alphabetically by email: '+' < 'b'
	require.Equal(t, "'+attacker@example.com", rows[1][0])
	require.Equal(t, "'=HYPERLINK(\"http://evil\",\"click\")", rows[1][1])
	require.Equal(t, "bob@example.com", rows[2][0])
	require.Equal(t, "Bob Safe", rows[2][1])
}
