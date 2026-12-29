package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/resend/resend-go/v2"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"go.uber.org/zap"
)

func (s *ZenaoServer) CancelEvent(
	ctx context.Context,
	req *connect.Request[zenaov1.CancelEventRequest],
) (*connect.Response[zenaov1.CancelEventResponse], error) {
	actor, err := s.GetActor(ctx, req.Header())
	if err != nil {
		return nil, err
	}

	s.Logger.Info("cancel-event", zap.String("event-id", req.Msg.EventId), zap.String("actor-id", actor.ID()), zap.Bool("acting-as-team", actor.IsTeam()))

	var users []*zeni.User
	var evt *zeni.Event
	if err := s.DB.TxWithSpan(ctx, "db.CancelEvent", func(db zeni.DB) error {
		evt, err = db.GetEvent(req.Msg.EventId)
		if err != nil {
			return err
		}
		users, err = db.GetOrgUsers(zeni.EntityTypeEvent, req.Msg.EventId)
		if err != nil {
			return err
		}
		if time.Now().Add(24 * time.Hour).After(evt.StartDate) {
			return errors.New("events already started or starting within 24h cannot be cancelled")
		}
		roles, err := db.EntityRoles(zeni.EntityTypeUser, actor.ID(), zeni.EntityTypeEvent, req.Msg.EventId)
		if err != nil {
			return err
		}
		if !slices.Contains(roles, zeni.RoleOrganizer) {
			return errors.New("only organizers can cancel an event")
		}
		hasPaid, err := db.EventHasPaidTicketsOrOrders(req.Msg.EventId)
		if err != nil {
			return err
		}
		if hasPaid {
			return connect.NewError(
				connect.CodeFailedPrecondition,
				errors.New("cannot cancel an event with sold paid tickets or active paid orders"),
			)
		}
		return db.CancelEvent(req.Msg.EventId)
	}); err != nil {
		return nil, err
	}

	if s.MailClient != nil {
		idsList := make([]string, 0, len(users))
		seenEmails := make(map[string]struct{}, len(users))
		var emails []string
		for _, u := range users {
			if u.IsTeam {
				continue
			}
			if u.AuthID == "" {
				if email := strings.ToLower(strings.TrimSpace(u.Email)); email != "" {
					if _, seen := seenEmails[email]; !seen {
						seenEmails[email] = struct{}{}
						emails = append(emails, email)
					}
				}
				continue
			}
			idsList = append(idsList, u.AuthID)
		}
		if len(idsList) > 0 {
			authUsers, err := s.Auth.GetUsersFromIDs(ctx, idsList)
			if err != nil {
				return nil, err
			}
			for _, authUser := range authUsers {
				if email := strings.ToLower(strings.TrimSpace(authUser.Email)); email != "" {
					if _, seen := seenEmails[email]; !seen {
						seenEmails[email] = struct{}{}
						emails = append(emails, email)
					}
				}
			}
		}
		if len(emails) == 0 {
			return connect.NewResponse(&zenaov1.CancelEventResponse{}), nil
		}
		htmlStr, textStr, err := eventCancelledMailContent(evt)
		if err != nil {
			return nil, err
		}
		var requests []*resend.SendEmailRequest
		for _, email := range emails {
			requests = append(requests, &resend.SendEmailRequest{
				From:    fmt.Sprintf("Zenao <%s>", s.MailSender),
				To:      []string{email},
				Subject: "Event cancelled: " + evt.Title,
				Html:    htmlStr,
				Text:    textStr,
			})
		}

		count := 0
		for i := 0; i < len(requests); i += 100 {
			batch := requests[i:min(i+100, len(requests))]
			if _, err := s.MailClient.Batch.SendWithContext(context.Background(), batch); err != nil {
				s.Logger.Error("send-event-broadcast-email", zap.Error(err))
				continue
			}
			count += len(batch)
			s.Logger.Info("send-event-cancellation-email", zap.Int("already-sent", count), zap.Int("total", len(requests)))
		}
	}

	return connect.NewResponse(&zenaov1.CancelEventResponse{}), nil
}
