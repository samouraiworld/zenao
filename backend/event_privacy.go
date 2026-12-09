package main

import (
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
)

// applyEventPrivacy sets info.Privacy from passwordHash and redacts sensitive fields
// (description and location) for password-guarded events unless unlocked is true.
func applyEventPrivacy(info *zenaov1.EventInfo, passwordHash string, unlocked bool) error {
	privacy, err := zeni.EventPrivacyFromPasswordHash(passwordHash)
	if err != nil {
		return err
	}
	info.Privacy = privacy
	if passwordHash != "" && !unlocked {
		info.Description = ""
		info.Location = nil
	}
	return nil
}
