package main

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"github.com/samouraiworld/zenao/backend/gzdb"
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
// Argon2id verification runs outside any database transaction.
func (s *ZenaoServer) authorizeGuardedEvent(ctx context.Context, actor *Actor, eventID string, passwordHash string, password string) error {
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
		valid, err := gzdb.ValidatePasswordHash(password, passwordHash)
		if err != nil {
			return err
		}
		if valid {
			return nil
		}
	}
	return connect.NewError(connect.CodePermissionDenied, errors.New("event is password-protected"))
}

func (s *ZenaoServer) authorizeOrgFeedRead(ctx context.Context, actor *Actor, orgType, orgID, password string) error {
	if orgType != zeni.EntityTypeEvent {
		return nil
	}
	evt, err := s.DB.WithContext(ctx).GetEvent(orgID)
	if err != nil {
		return err
	}
	return s.authorizeGuardedEvent(ctx, actor, orgID, evt.PasswordHash, password)
}
