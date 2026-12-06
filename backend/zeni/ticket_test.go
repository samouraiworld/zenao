package zeni

import (
	"crypto/ed25519"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNewTicketFromSecretRoundTrip(t *testing.T) {
	ticket, err := NewTicket()
	require.NoError(t, err)

	restored, err := NewTicketFromSecret(ticket.Secret())
	require.NoError(t, err)
	require.Equal(t, ticket.Pubkey(), restored.Pubkey())
	require.Equal(t, ticket.Secret(), restored.Secret())
}

func TestNewTicketFromSecretRejectsInvalidSecrets(t *testing.T) {
	enc := base64.RawURLEncoding.EncodeToString
	cases := map[string]string{
		"empty":         "",
		"short":         enc(make([]byte, 16)),
		"one byte":      enc([]byte{1}),
		"seed minus 1":  enc(make([]byte, ed25519.SeedSize-1)),
		"seed plus 1":   enc(make([]byte, ed25519.SeedSize+1)),
		"full priv key": enc(make([]byte, ed25519.PrivateKeySize)),
		"not base64url": "!!!not-base64!!!",
		"padded std":    base64.StdEncoding.EncodeToString(make([]byte, ed25519.SeedSize)),
	}
	for name, secret := range cases {
		t.Run(name, func(t *testing.T) {
			require.NotPanics(t, func() {
				ticket, err := NewTicketFromSecret(secret)
				require.Error(t, err)
				require.Nil(t, ticket)
			})
		})
	}
}

func TestVerifyTicketSignature(t *testing.T) {
	ticket, err := NewTicket()
	require.NoError(t, err)
	other, err := NewTicket()
	require.NoError(t, err)

	sig, err := ticket.Signature("42")
	require.NoError(t, err)

	require.NoError(t, VerifyTicketSignature(ticket.Pubkey(), "42", sig))

	// Wrong gatekeeper.
	require.ErrorIs(t, VerifyTicketSignature(ticket.Pubkey(), "43", sig), ErrInvalidCheckinSignature)
	// Signature made with another ticket's key.
	otherSig, err := other.Signature("42")
	require.NoError(t, err)
	require.ErrorIs(t, VerifyTicketSignature(ticket.Pubkey(), "42", otherSig), ErrInvalidCheckinSignature)
	// Bit-flipped signature.
	raw, err := base64.RawURLEncoding.DecodeString(sig)
	require.NoError(t, err)
	raw[0] ^= 0x01
	require.ErrorIs(t, VerifyTicketSignature(ticket.Pubkey(), "42", base64.RawURLEncoding.EncodeToString(raw)), ErrInvalidCheckinSignature)

	// Malformed / non-canonical inputs never verify.
	require.Error(t, VerifyTicketSignature(ticket.Pubkey(), "42", ""))
	require.Error(t, VerifyTicketSignature(ticket.Pubkey(), "42", "dummy-signature"))
	require.Error(t, VerifyTicketSignature(ticket.Pubkey(), "42", sig[:len(sig)-4]))
	require.Error(t, VerifyTicketSignature(ticket.Pubkey(), "42", sig[:40]+"\n"+sig[40:]))
	require.Error(t, VerifyTicketSignature(ticket.Pubkey()[:20]+"\r"+ticket.Pubkey()[20:], "42", sig))
	require.Error(t, VerifyTicketSignature("", "42", sig))
	require.Error(t, VerifyTicketSignature(ticket.Pubkey()[:10], "42", sig))
	require.Error(t, VerifyTicketSignature(ticket.Pubkey(), "", sig))
	require.Error(t, VerifyTicketSignature(strings.Repeat("A", 43), "42", sig))
}
