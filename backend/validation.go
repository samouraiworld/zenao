package main

import (
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/samouraiworld/zenao/backend/zeni"
)

func parsePositiveEventID(raw string) (uint64, error) {
	if raw == "" || len(raw) > 20 {
		return 0, errors.New("invalid event id")
	}
	id, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || id == 0 {
		return 0, errors.New("invalid event id")
	}
	return id, nil
}

func validatePasswordLength(password string) error {
	if len(password) > zeni.MaxPasswordLen {
		return errors.New("password too long")
	}
	return nil
}

func validateSafeURI(raw string, label string, allowedSchemes ...string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fmt.Errorf("%s cannot be empty", label)
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("invalid %s: %w", label, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if !slices.Contains(allowedSchemes, scheme) || u.Host == "" {
		return fmt.Errorf("%s must use an allowed scheme (%s) with a valid host", label, strings.Join(allowedSchemes, ", "))
	}
	return nil
}

func clampLimit(limit uint32, defaultLimit, maxLimit int) int {
	switch {
	case limit == 0:
		return defaultLimit
	case int(limit) > maxLimit:
		return maxLimit
	default:
		return int(limit)
	}
}

func validateEmailSlice(emails []string, roleLabel string, maxCount int) error {
	if len(emails) > maxCount {
		return fmt.Errorf("at most %d %s are allowed", maxCount, roleLabel)
	}
	for _, email := range emails {
		if err := validateEmailAddress(email); err != nil {
			return err
		}
	}
	return nil
}

func validateEmailList(emails []string) error {
	return validateEmailSlice(emails, "guests", 20)
}

func validateEmailAddress(email string) error {
	trimmed := strings.TrimSpace(email)
	addr, err := mail.ParseAddress(trimmed)
	if err != nil {
		return fmt.Errorf("invalid guest email address: %w", err)
	}
	if !strings.EqualFold(trimmed, addr.Address) {
		return errors.New("invalid guest email address: display names are not allowed")
	}

	parts := strings.Split(addr.Address, "@")
	if len(parts) != 2 {
		return errors.New("invalid guest email address")
	}
	guestDomain := strings.ToLower(parts[1])
	if blacklistedDomains != nil && slices.Contains(blacklistedDomains, guestDomain) {
		return fmt.Errorf("guest email domain %s is not allowed", guestDomain)
	}

	return nil
}
