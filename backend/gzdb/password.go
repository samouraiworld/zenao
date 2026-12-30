package gzdb

import (
	"context"
	srand "crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

type argon2Params struct {
	TimeCost   uint32
	MemoryCost uint32
	Threads    uint8
	KeyLength  uint32
}

func newPasswordHash(password string) (string, error) {
	return newPasswordHashContext(context.Background(), password)
}

// NewPasswordHashContext hashes a plaintext event password with Argon2id outside
// any database transaction while respecting context cancellation on the hashing
// semaphore. An empty password returns an empty string without hashing.
func NewPasswordHashContext(ctx context.Context, password string) (string, error) {
	return newPasswordHashContext(ctx, password)
}

func newPasswordHashContext(ctx context.Context, password string) (string, error) {
	if password == "" {
		return "", nil
	}

	// params partly from https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html#argon2id
	hashParams := &argon2Params{
		TimeCost:   2,
		MemoryCost: 19456,
		Threads:    1,
		KeyLength:  32,
	}

	saltBz := make([]byte, 32)
	_, err := srand.Read(saltBz)
	if err != nil {
		return "", errors.New("failed to generate salt")
	}

	hashBz, err := hashPassContext(ctx, password, saltBz, hashParams)
	if err != nil {
		return "", err
	}

	return encodeHash(hashBz, saltBz, hashParams), nil
}

// ValidatePasswordHash verifies a plaintext event password against a stored
// argon2id hash without requiring an active database transaction.
func ValidatePasswordHash(password string, hash string) (bool, error) {
	return validatePasswordContext(context.Background(), password, hash)
}

// ValidatePasswordHashContext verifies a plaintext event password against a
// stored argon2id hash while respecting context cancellation on the hashing
// semaphore.
func ValidatePasswordHashContext(ctx context.Context, password string, hash string) (bool, error) {
	return validatePasswordContext(ctx, password, hash)
}

func validatePassword(password string, hash string) (bool, error) {
	return validatePasswordContext(context.Background(), password, hash)
}

func validatePasswordContext(ctx context.Context, password string, hash string) (bool, error) {
	if hash == "" && password == "" {
		return true, nil
	}
	if hash == "" && password != "" {
		return false, errors.New("event is not guarded")
	}

	hashBz, saltBz, params, err := decodeHash(hash)
	if err != nil {
		return false, err
	}

	computed, err := hashPassContext(ctx, password, saltBz, params)
	if err != nil {
		return false, err
	}

	valid := subtle.ConstantTimeCompare(computed, hashBz) == 1
	return valid, nil
}

var passwordHashSem = make(chan struct{}, 4)

func hashPass(password string, salt []byte, params *argon2Params) []byte {
	hash, _ := hashPassContext(context.Background(), password, salt, params)
	return hash
}

func hashPassContext(ctx context.Context, password string, salt []byte, params *argon2Params) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case passwordHashSem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-passwordHashSem }()
	return argon2.IDKey([]byte(password), salt, params.TimeCost, params.MemoryCost, params.Threads, params.KeyLength), nil
}

func encodeHash(hash []byte, salt []byte, params *argon2Params) string {
	return fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		params.MemoryCost,
		params.TimeCost,
		params.Threads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(hash),
	)
}

func decodeHash(hash string) ([]byte, []byte, *argon2Params, error) {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 {
		return nil, nil, nil, errors.New("malformed hash")
	}

	if parts[0] != "" {
		return nil, nil, nil, errors.New("invalid prefix")
	}

	if parts[1] != "argon2id" {
		return nil, nil, nil, errors.New("unknown algo")
	}

	if parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return nil, nil, nil, errors.New("invalid algo version")
	}

	paramsParts := strings.Split(parts[3], ",")
	if len(paramsParts) != 3 {
		return nil, nil, nil, errors.New("unexpected params count")
	}

	params := argon2Params{}
	for _, param := range paramsParts {
		kv := strings.Split(param, "=")
		if len(kv) != 2 {
			return nil, nil, nil, errors.New("invalid param kv")
		}
		switch kv[0] {
		case "m":
			m, err := strconv.ParseUint(kv[1], 10, 32)
			if err != nil {
				return nil, nil, nil, errors.New("invalid m")
			}
			params.MemoryCost = uint32(m)
		case "t":
			t, err := strconv.ParseUint(kv[1], 10, 32)
			if err != nil {
				return nil, nil, nil, errors.New("invalid t")
			}
			params.TimeCost = uint32(t)
		case "p":
			p, err := strconv.ParseUint(kv[1], 10, 8)
			if err != nil {
				return nil, nil, nil, errors.New("invalid p")
			}
			params.Threads = uint8(p)
		default:
			return nil, nil, nil, errors.New("unknown param")
		}
	}

	if params.MemoryCost == 0 || params.TimeCost == 0 || params.Threads == 0 {
		return nil, nil, nil, errors.New("missing param")
	}

	saltBz, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return nil, nil, nil, errors.New("invalid salt")
	}

	hashBz, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return nil, nil, nil, errors.New("invalid hash")
	}
	params.KeyLength = uint32(len(hashBz))

	return hashBz, saltBz, &params, nil
}
