package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"connectrpc.com/connect"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
)

// applyEventPrivacy sets info.Privacy from passwordHash and redacts sensitive fields
// (description, location, and timezone) for password-guarded events unless unlocked is true.
func applyEventPrivacy(info *zenaov1.EventInfo, passwordHash string, unlocked bool) error {
	privacy, err := zeni.EventPrivacyFromPasswordHash(passwordHash)
	if err != nil {
		return err
	}
	info.Privacy = privacy
	if passwordHash != "" && !unlocked {
		info.Description = ""
		info.Location = nil
		info.Timezone = nil
	}
	return nil
}

func optionalEventTimezone(tz string) *string {
	if tz == "" {
		return nil
	}
	copyTZ := tz
	return &copyTZ
}

// authorizeGuardedEvent enforces that password-protected events can only be accessed
// by an authenticated event role holder or a caller presenting the valid password.
// Failure-rate-limited Argon2id verification runs outside any database transaction.
func (s *ZenaoServer) authorizeGuardedEvent(
	ctx context.Context,
	headers http.Header,
	peerAddr string,
	actor *Actor,
	eventID string,
	passwordHash string,
	password string,
) error {
	if password != "" {
		if err := validatePasswordLength(password); err != nil {
			return connect.NewError(connect.CodeInvalidArgument, err)
		}
	}
	if passwordHash == "" {
		return nil
	}
	if actor != nil {
		roles, err := s.DB.WithContext(ctx).EntityRoles(zeni.EntityTypeUser, actor.ID(), zeni.EntityTypeEvent, eventID)
		if err != nil {
			return err
		}
		if len(roles) > 0 {
			return nil
		}
	}
	if password != "" {
		valid, err := s.verifyEventPassword(ctx, headers, peerAddr, eventID, passwordHash, password)
		if err != nil {
			return err
		}
		if valid {
			return nil
		}
	}
	return connect.NewError(connect.CodePermissionDenied, errors.New("event is password-protected"))
}

func (s *ZenaoServer) authorizeOrgFeedRead(
	ctx context.Context,
	headers http.Header,
	peerAddr string,
	actor *Actor,
	orgType, orgID, password string,
) error {
	if orgType != zeni.EntityTypeEvent {
		return nil
	}
	parsedID, err := parsePositiveEventID(orgID)
	if err != nil {
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	canonicalID := strconv.FormatUint(parsedID, 10)
	evt, err := s.DB.WithContext(ctx).GetEvent(canonicalID)
	if err != nil {
		return err
	}
	return s.authorizeGuardedEvent(ctx, headers, peerAddr, actor, evt.ID, evt.PasswordHash, password)
}
