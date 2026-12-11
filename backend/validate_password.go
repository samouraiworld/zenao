package main

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
)

func (s *ZenaoServer) allowPasswordAttempt(peerAddr string, eventID string) bool {
	s.passwordRateLimiterOnce.Do(func() {
		// Bounded token bucket per peer+event: 5 attempts/min with burst 10.
		s.passwordRateLimiter = NewRateLimiter(5.0/60.0, 10, 10*time.Minute)
	})
	key := peerAddr + "|" + eventID
	return s.passwordRateLimiter.getLimiter(key).Allow()
}

func (s *ZenaoServer) ValidatePassword(ctx context.Context, req *connect.Request[zenaov1.ValidatePasswordRequest]) (*connect.Response[zenaov1.ValidatePasswordResponse], error) {
	if err := validatePasswordLength(req.Msg.Password); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if !s.allowPasswordAttempt(req.Peer().Addr, req.Msg.EventId) {
		return nil, connect.NewError(connect.CodeResourceExhausted, errors.New("too many password attempts"))
	}
	valid, err := s.DB.WithContext(ctx).ValidatePassword(req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&zenaov1.ValidatePasswordResponse{Valid: valid}), nil
}
