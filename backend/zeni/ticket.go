package zeni

import (
	"crypto"
	"crypto/ed25519"
	srand "crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
)

type Ticket struct {
	sk ed25519.PrivateKey
}

func (t *Ticket) Secret() string {
	return base64.RawURLEncoding.EncodeToString(t.sk.Seed())
}

func (t *Ticket) Pubkey() string {
	pk := t.sk.Public().(ed25519.PublicKey)
	return base64.RawURLEncoding.EncodeToString(pk)
}

func (t *Ticket) Signature(gatekeeper string) (string, error) {
	signature, err := t.sk.Sign(srand.Reader, []byte(gatekeeper), crypto.Hash(0))
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(signature), nil
}

func NewTicket() (*Ticket, error) {
	secret := make([]byte, ed25519.SeedSize)
	if _, err := srand.Read(secret); err != nil {
		return nil, err
	}
	return &Ticket{sk: ed25519.NewKeyFromSeed(secret)}, nil
}

func NewTicketFromSecret(secret string) (*Ticket, error) {
	secretBz, err := base64.RawURLEncoding.DecodeString(secret)
	if err != nil {
		return nil, fmt.Errorf("decode ticket secret: %w", err)
	}
	// ed25519.NewKeyFromSeed panics on a wrong-sized seed.
	if len(secretBz) != ed25519.SeedSize {
		return nil, fmt.Errorf("invalid ticket secret length: got %d bytes, want %d", len(secretBz), ed25519.SeedSize)
	}
	return &Ticket{sk: ed25519.NewKeyFromSeed(secretBz)}, nil
}

// VerifyTicketSignature checks that signature is a valid Ed25519 signature of
// signerID by the ticket key identified by pubkey. Both pubkey and signature
// are unpadded base64url, as produced by Ticket.Pubkey / Ticket.Signature and
// by the frontend scanner.
func VerifyTicketSignature(pubkey string, signerID string, signature string) error {
	expectedPubkeyLen := base64.RawURLEncoding.EncodedLen(ed25519.PublicKeySize)
	if len(pubkey) != expectedPubkeyLen {
		return fmt.Errorf("invalid ticket pubkey encoded length: got %d, want %d", len(pubkey), expectedPubkeyLen)
	}
	expectedSigLen := base64.RawURLEncoding.EncodedLen(ed25519.SignatureSize)
	if len(signature) != expectedSigLen {
		return fmt.Errorf("invalid checkin signature encoded length: got %d, want %d", len(signature), expectedSigLen)
	}
	pkBz, err := base64.RawURLEncoding.DecodeString(pubkey)
	if err != nil {
		return fmt.Errorf("decode ticket pubkey: %w", err)
	}
	if len(pkBz) != ed25519.PublicKeySize || base64.RawURLEncoding.EncodeToString(pkBz) != pubkey {
		return errors.New("invalid ticket pubkey encoding")
	}
	sigBz, err := base64.RawURLEncoding.DecodeString(signature)
	if err != nil {
		return fmt.Errorf("decode checkin signature: %w", err)
	}
	if len(sigBz) != ed25519.SignatureSize || base64.RawURLEncoding.EncodeToString(sigBz) != signature {
		return errors.New("invalid checkin signature encoding")
	}
	if signerID == "" {
		return errors.New("empty checkin signer")
	}
	if !ed25519.Verify(ed25519.PublicKey(pkBz), []byte(signerID), sigBz) {
		return ErrInvalidCheckinSignature
	}
	return nil
}

// ErrInvalidCheckinSignature is returned when a check-in signature does not
// match the ticket key and gatekeeper.
var ErrInvalidCheckinSignature = errors.New("invalid checkin signature")
