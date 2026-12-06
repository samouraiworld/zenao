package gzdb_test

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"sync"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/samouraiworld/zenao/backend/ztesting"
	"github.com/stretchr/testify/require"
)

type checkinFixture struct {
	db          zeni.DB
	event       *zeni.Event
	organizer   *zeni.User
	gatekeeper  *zeni.User
	participant *zeni.User
	outsider    *zeni.User
	ticket      *zeni.Ticket
}

func newTestEvent(t *testing.T, db zeni.DB, creatorID string, organizers, gatekeepers []string, title string, endDate int64) *zeni.Event {
	t.Helper()
	evt, err := db.CreateEvent(creatorID, organizers, gatekeepers, &zenaov1.CreateEventRequest{
		Title:       title,
		Description: "test",
		ImageUri:    "ipfs://image",
		StartDate:   uint64(endDate - 1),
		EndDate:     uint64(endDate),
		Capacity:    100,
		Location: &zenaov1.EventLocation{
			Address: &zenaov1.EventLocation_Virtual{
				Virtual: &zenaov1.AddressVirtual{Uri: "https://example.com"},
			},
		},
	})
	require.NoError(t, err)
	return evt
}

func setupCheckinFixture(t *testing.T) *checkinFixture {
	t.Helper()
	db, _ := ztesting.SetupTestDB(t)

	mk := func(authID string) *zeni.User {
		u, err := db.CreateUser(authID)
		require.NoError(t, err)
		return u
	}
	f := &checkinFixture{
		db:          db,
		organizer:   mk("organizer"),
		gatekeeper:  mk("gatekeeper"),
		participant: mk("participant"),
		outsider:    mk("outsider"),
	}
	f.event = newTestEvent(t, db, f.organizer.ID, []string{f.organizer.ID}, []string{f.gatekeeper.ID}, "Checkin event", 2_000_000_000)

	ticket, err := zeni.NewTicket()
	require.NoError(t, err)
	require.NoError(t, db.Participate(f.event.ID, f.participant.ID, f.participant.ID, ticket.Secret(), "", false))
	f.ticket = ticket
	return f
}

func sign(t *testing.T, ticket *zeni.Ticket, signer string) string {
	t.Helper()
	sig, err := ticket.Signature(signer)
	require.NoError(t, err)
	return sig
}

func checkedIn(t *testing.T, f *checkinFixture) uint32 {
	t.Helper()
	n, err := f.db.CountCheckedIn(f.event.ID)
	require.NoError(t, err)
	return n
}

func TestCheckinValidSignature(t *testing.T) {
	f := setupCheckinFixture(t)

	evt, err := f.db.Checkin(f.ticket.Pubkey(), f.gatekeeper.ID, sign(t, f.ticket, f.gatekeeper.ID))
	require.NoError(t, err)
	require.Equal(t, f.event.ID, evt.ID)
	require.Equal(t, uint32(1), checkedIn(t, f))

	ticket, err := f.db.GetEventUserTicket(f.event.ID, f.participant.ID)
	require.NoError(t, err)
	require.NotNil(t, ticket.Checkin)
	require.Equal(t, f.gatekeeper.ID, ticket.Checkin.GatekeeperID)
}

func TestCheckinOrganizerCanCheckIn(t *testing.T) {
	f := setupCheckinFixture(t)

	_, err := f.db.Checkin(f.ticket.Pubkey(), f.organizer.ID, sign(t, f.ticket, f.organizer.ID))
	require.NoError(t, err)
	require.Equal(t, uint32(1), checkedIn(t, f))
}

func TestCheckinRejectsDuplicate(t *testing.T) {
	f := setupCheckinFixture(t)

	_, err := f.db.Checkin(f.ticket.Pubkey(), f.gatekeeper.ID, sign(t, f.ticket, f.gatekeeper.ID))
	require.NoError(t, err)

	_, err = f.db.Checkin(f.ticket.Pubkey(), f.gatekeeper.ID, sign(t, f.ticket, f.gatekeeper.ID))
	require.ErrorContains(t, err, "already checked-in")
	_, err = f.db.Checkin(f.ticket.Pubkey(), f.organizer.ID, sign(t, f.ticket, f.organizer.ID))
	require.ErrorContains(t, err, "already checked-in")
	require.Equal(t, uint32(1), checkedIn(t, f))
}

func TestCheckinRejectsInvalidSignatures(t *testing.T) {
	f := setupCheckinFixture(t)

	otherTicket, err := zeni.NewTicket()
	require.NoError(t, err)

	validSig := sign(t, f.ticket, f.gatekeeper.ID)
	rawSig, err := base64.RawURLEncoding.DecodeString(validSig)
	require.NoError(t, err)
	flipped := append([]byte(nil), rawSig...)
	flipped[len(flipped)-1] ^= 0x80

	cases := map[string]struct {
		gatekeeper string
		signature  string
	}{
		"empty signature":               {f.gatekeeper.ID, ""},
		"dummy signature":               {f.gatekeeper.ID, "dummy-signature"},
		"zero signature":                {f.gatekeeper.ID, base64.RawURLEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))},
		"truncated signature":           {f.gatekeeper.ID, validSig[:20]},
		"padded std base64":             {f.gatekeeper.ID, base64.StdEncoding.EncodeToString(rawSig)},
		"bit-flipped signature":         {f.gatekeeper.ID, base64.RawURLEncoding.EncodeToString(flipped)},
		"forged with another key":       {f.gatekeeper.ID, sign(t, otherTicket, f.gatekeeper.ID)},
		"signed for another gatekeeper": {f.organizer.ID, validSig},
		"replayed outsider signature":   {f.gatekeeper.ID, sign(t, f.ticket, f.outsider.ID)},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := f.db.Checkin(f.ticket.Pubkey(), tc.gatekeeper, tc.signature)
			require.Error(t, err)
			require.Equal(t, uint32(0), checkedIn(t, f), "a rejected check-in must not be recorded")
		})
	}

	// The legitimate signature still works afterwards.
	_, err = f.db.Checkin(f.ticket.Pubkey(), f.gatekeeper.ID, validSig)
	require.NoError(t, err)
}

func TestCheckinRejectsUnauthorizedOrUnknown(t *testing.T) {
	f := setupCheckinFixture(t)

	// Valid signature over the outsider's own ID, but no gatekeeper role.
	_, err := f.db.Checkin(f.ticket.Pubkey(), f.outsider.ID, sign(t, f.ticket, f.outsider.ID))
	require.ErrorContains(t, err, "not gatekeeper or organizer")

	// The participant cannot check themselves in either.
	_, err = f.db.Checkin(f.ticket.Pubkey(), f.participant.ID, sign(t, f.ticket, f.participant.ID))
	require.ErrorContains(t, err, "not gatekeeper or organizer")

	// Well-formed but unknown ticket.
	unknown, err := zeni.NewTicket()
	require.NoError(t, err)
	_, err = f.db.Checkin(unknown.Pubkey(), f.gatekeeper.ID, sign(t, unknown, f.gatekeeper.ID))
	require.ErrorContains(t, err, "ticket pubkey not found")

	// Malformed pubkeys / gatekeeper IDs.
	_, err = f.db.Checkin("", f.gatekeeper.ID, sign(t, f.ticket, f.gatekeeper.ID))
	require.Error(t, err)
	_, err = f.db.Checkin(f.ticket.Pubkey(), "not-a-number", sign(t, f.ticket, "not-a-number"))
	require.Error(t, err)

	require.Equal(t, uint32(0), checkedIn(t, f))
}

func TestCheckinWithSignerTeamGatekeeper(t *testing.T) {
	db, _ := ztesting.SetupTestDB(t)
	owner, err := db.CreateUser("team-owner")
	require.NoError(t, err)
	team, err := db.CreateTeam(owner.ID, "Door team")
	require.NoError(t, err)
	participant, err := db.CreateUser("participant")
	require.NoError(t, err)

	evt := newTestEvent(t, db, owner.ID, []string{owner.ID}, []string{team.ID}, "Team event", 2_000_000_000)
	ticket, err := zeni.NewTicket()
	require.NoError(t, err)
	require.NoError(t, db.Participate(evt.ID, participant.ID, participant.ID, ticket.Secret(), "", false))

	// Scanner signs the human user's ID; the team holds the role.
	userSig := sign(t, ticket, owner.ID)
	_, err = db.CheckinWithSigner(ticket.Pubkey(), team.ID, team.ID, userSig)
	require.ErrorIs(t, err, zeni.ErrInvalidCheckinSignature, "signature must match the declared signer")

	_, err = db.CheckinWithSigner(ticket.Pubkey(), team.ID, owner.ID, userSig)
	require.NoError(t, err)

	n, err := db.CountCheckedIn(evt.ID)
	require.NoError(t, err)
	require.Equal(t, uint32(1), n)
}

func TestCheckinConcurrentScansRecordOnce(t *testing.T) {
	f := setupCheckinFixture(t)
	sig := sign(t, f.ticket, f.gatekeeper.ID)

	const scanners = 8
	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		successes int
		errs      []error
	)
	for i := 0; i < scanners; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := f.db.Checkin(f.ticket.Pubkey(), f.gatekeeper.ID, sig)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				successes++
			} else {
				errs = append(errs, err)
			}
		}()
	}
	wg.Wait()

	require.Equal(t, 1, successes, fmt.Sprintf("errors: %v", errs))
	require.Equal(t, uint32(1), checkedIn(t, f))
}
