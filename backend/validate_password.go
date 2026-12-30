package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"connectrpc.com/connect"
	"github.com/samouraiworld/zenao/backend/gzdb"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
)

func (s *ZenaoServer) passwordRateLimitKey(headers http.Header, peerAddr string, eventID uint64) string {
	ipKey := clientIPFromParts(peerAddr, headers, s.TrustedProxies, s.ClientIPHeader)
	return ipKey + "|" + strconv.FormatUint(eventID, 10)
}

func (s *ZenaoServer) ensurePasswordRateLimiter() *RateLimiter {
	s.passwordRateLimiterOnce.Do(func() {
		// Bounded token bucket per client IP+event: 5 failed attempts/min with burst 10.
		s.passwordRateLimiter = NewRateLimiter(5.0/60.0, 10, 10*time.Minute)
	})
	return s.passwordRateLimiter
}

func (s *ZenaoServer) canAttemptPasswordByID(headers http.Header, peerAddr string, eventID uint64) bool {
	return s.ensurePasswordRateLimiter().HasTokens(s.passwordRateLimitKey(headers, peerAddr, eventID))
}

func (s *ZenaoServer) recordPasswordFailure(headers http.Header, peerAddr string, eventID string) bool {
	parsedID, err := parsePositiveEventID(eventID)
	if err != nil {
		return false
	}
	return s.recordPasswordFailureByID(headers, peerAddr, parsedID)
}

func (s *ZenaoServer) recordPasswordFailureByID(headers http.Header, peerAddr string, eventID uint64) bool {
	return s.ensurePasswordRateLimiter().Allow(s.passwordRateLimitKey(headers, peerAddr, eventID))
}

// verifyEventPassword is the centralized, failure-rate-limited Argon2id check
// shared by all guarded-event RPCs. Callers must invoke it strictly outside DB
// write transactions. Only wrong passwords consume a failure token so valid
// guests on shared networks or pages with many polls are never locked out.
func (s *ZenaoServer) verifyEventPassword(
	ctx context.Context,
	headers http.Header,
	peerAddr string,
	eventID string,
	passwordHash string,
	password string,
) (bool, error) {
	if err := validatePasswordLength(password); err != nil {
		return false, connect.NewError(connect.CodeInvalidArgument, err)
	}
	parsedID, err := parsePositiveEventID(eventID)
	if err != nil {
		return false, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if !s.canAttemptPasswordByID(headers, peerAddr, parsedID) {
		return false, connect.NewError(connect.CodeResourceExhausted, errors.New("too many password attempts"))
	}
	valid, err := gzdb.ValidatePasswordHashContext(ctx, password, passwordHash)
	if err != nil {
		return false, err
	}
	if !valid {
		if !s.recordPasswordFailureByID(headers, peerAddr, parsedID) {
			return false, connect.NewError(connect.CodeResourceExhausted, errors.New("too many password attempts"))
		}
	}
	return valid, nil
}

func (s *ZenaoServer) ValidatePassword(ctx context.Context, req *connect.Request[zenaov1.ValidatePasswordRequest]) (*connect.Response[zenaov1.ValidatePasswordResponse], error) {
	if err := validatePasswordLength(req.Msg.Password); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	parsedID, err := parsePositiveEventID(req.Msg.EventId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if !s.canAttemptPasswordByID(req.Header(), req.Peer().Addr, parsedID) {
		return nil, connect.NewError(connect.CodeResourceExhausted, errors.New("too many password attempts"))
	}
	evt, err := s.DB.WithContext(ctx).GetEvent(strconv.FormatUint(parsedID, 10))
	if err != nil {
		return nil, err
	}
	valid, err := s.verifyEventPassword(ctx, req.Header(), req.Peer().Addr, evt.ID, evt.PasswordHash, req.Msg.Password)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&zenaov1.ValidatePasswordResponse{Valid: valid}), nil
}
