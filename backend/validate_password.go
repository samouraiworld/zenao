package main

import (
	"context"
	"errors"
	"net/http"
	"time"

	"connectrpc.com/connect"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
)

func (s *ZenaoServer) allowPasswordAttempt(headers http.Header, peerAddr string, eventID string) bool {
	s.passwordRateLimiterOnce.Do(func() {
		// Bounded token bucket per client IP+event: 5 attempts/min with burst 10.
		s.passwordRateLimiter = NewRateLimiter(5.0/60.0, 10, 10*time.Minute)
	})
	ipKey := clientIPFromParts(peerAddr, headers, s.TrustedProxies, s.ClientIPHeader)
	return s.passwordRateLimiter.getLimiter(ipKey + "|" + eventID).Allow()
}

func (s *ZenaoServer) ValidatePassword(ctx context.Context, req *connect.Request[zenaov1.ValidatePasswordRequest]) (*connect.Response[zenaov1.ValidatePasswordResponse], error) {
	if err := validatePasswordLength(req.Msg.Password); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if !s.allowPasswordAttempt(req.Header(), req.Peer().Addr, req.Msg.EventId) {
		return nil, connect.NewError(connect.CodeResourceExhausted, errors.New("too many password attempts"))
	}
	valid, err := s.DB.WithContext(ctx).ValidatePassword(req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&zenaov1.ValidatePasswordResponse{Valid: valid}), nil
}
