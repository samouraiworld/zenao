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

func (s *ZenaoServer) allowPasswordAttempt(headers http.Header, peerAddr string, eventID string) bool {
	parsedID, err := parsePositiveEventID(eventID)
	if err != nil {
		return false
	}
	return s.allowPasswordAttemptByID(headers, peerAddr, parsedID)
}

func (s *ZenaoServer) allowPasswordAttemptByID(headers http.Header, peerAddr string, eventID uint64) bool {
	s.passwordRateLimiterOnce.Do(func() {
		// Bounded token bucket per client IP+event: 5 attempts/min with burst 10.
		s.passwordRateLimiter = NewRateLimiter(5.0/60.0, 10, 10*time.Minute)
	})
	ipKey := clientIPFromParts(peerAddr, headers, s.TrustedProxies, s.ClientIPHeader)
	return s.passwordRateLimiter.getLimiter(ipKey + "|" + strconv.FormatUint(eventID, 10)).Allow()
}

// verifyEventPassword is the centralized, rate-limited Argon2id check shared by
// all guarded-event RPCs. Callers must invoke it strictly outside DB write transactions.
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
	if !s.allowPasswordAttemptByID(headers, peerAddr, parsedID) {
		return false, connect.NewError(connect.CodeResourceExhausted, errors.New("too many password attempts"))
	}
	return gzdb.ValidatePasswordHashContext(ctx, password, passwordHash)
}

func (s *ZenaoServer) ValidatePassword(ctx context.Context, req *connect.Request[zenaov1.ValidatePasswordRequest]) (*connect.Response[zenaov1.ValidatePasswordResponse], error) {
	if err := validatePasswordLength(req.Msg.Password); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	parsedID, err := parsePositiveEventID(req.Msg.EventId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if !s.allowPasswordAttemptByID(req.Header(), req.Peer().Addr, parsedID) {
		return nil, connect.NewError(connect.CodeResourceExhausted, errors.New("too many password attempts"))
	}
	evt, err := s.DB.WithContext(ctx).GetEvent(strconv.FormatUint(parsedID, 10))
	if err != nil {
		return nil, err
	}
	valid, err := gzdb.ValidatePasswordHashContext(ctx, req.Msg.Password, evt.PasswordHash)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&zenaov1.ValidatePasswordResponse{Valid: valid}), nil
}
