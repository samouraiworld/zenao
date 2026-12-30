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

const (
	defaultMaxBroadcastRecipients = 5000
	broadcastCooldown             = 5 * time.Minute
)

func (s *ZenaoServer) currentBroadcastTime() time.Time {
	if s.broadcastNow != nil {
		return s.broadcastNow()
	}
	return time.Now()
}

func (s *ZenaoServer) reserveBroadcastCooldown(eventID string) error {
	parsedID, err := parsePositiveEventID(eventID)
	if err != nil {
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	now := s.currentBroadcastTime()

	s.broadcastMu.Lock()
	defer s.broadcastMu.Unlock()

	if s.broadcastCooldown == nil {
		s.broadcastCooldown = make(map[uint64]time.Time)
	}
	for id, lastSent := range s.broadcastCooldown {
		if now.Sub(lastSent) >= broadcastCooldown {
			delete(s.broadcastCooldown, id)
		}
	}
	if lastSent, ok := s.broadcastCooldown[parsedID]; ok && now.Sub(lastSent) < broadcastCooldown {
		return errors.New("broadcast cooldown active for this event")
	}
	s.broadcastCooldown[parsedID] = now
	return nil
}

func (s *ZenaoServer) BroadcastEvent(
	ctx context.Context,
	req *connect.Request[zenaov1.BroadcastEventRequest],
) (*connect.Response[zenaov1.BroadcastEventResponse], error) {
	actor, err := s.GetActor(ctx, req.Header())
	if err != nil {
		return nil, err
	}

	s.Logger.Info("broadcast-event", zap.String("event-id", req.Msg.EventId), zap.String("actor-id", actor.ID()), zap.Bool("acting-as-team", actor.IsTeam()))

	if actor.AuthUser.Banned {
		return nil, errors.New("user is banned")
	}

	if !s.FreeTeamsBroadcast && actor.User.Plan != zeni.ProPlan {
		return nil, errors.New("broadcast feature is only available for pro users")
	}

	if len(req.Msg.Message) < 30 || len(req.Msg.Message) > 5000 {
		return nil, errors.New("a broadcast message must contains between 30 and 5000 characters")
	}

	if s.MailClient == nil {
		return nil, errors.New("zenao mail client is not initialized")
	}

	evt := (*zeni.Event)(nil)
	var participants []*zeni.User
	buyerTickets := make(map[string][]*zeni.SoldTicket)
	if err := s.DB.TxWithSpan(ctx, "db.BroadcastEvent", func(db zeni.DB) error {
		evt, err = db.GetEvent(req.Msg.EventId)
		if err != nil {
			return err
		}
		participants, err = db.GetOrgUsersWithRoles(zeni.EntityTypeEvent, req.Msg.EventId, []string{zeni.RoleParticipant})
		if err != nil {
			return err
		}
		roles, err := db.EntityRoles(zeni.EntityTypeUser, actor.ID(), zeni.EntityTypeEvent, req.Msg.EventId)
		if err != nil {
			return err
		}
		if !slices.Contains(roles, zeni.RoleOrganizer) {
			return errors.New("user is not organizer of the event")
		}
		if req.Msg.AttachTicket {
			allTickets, err := db.GetEventTickets(req.Msg.EventId)
			if err != nil {
				return err
			}
			for _, ticket := range allTickets {
				if ticket == nil || ticket.BuyerID == "" {
					continue
				}
				buyerTickets[ticket.BuyerID] = append(buyerTickets[ticket.BuyerID], ticket)
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}

	if len(participants) == 0 {
		return nil, errors.New("a broadcast message cannot be sent to an event without any participants")
	}
	recipientCap := s.maxBroadcastRecipients
	if recipientCap <= 0 {
		recipientCap = defaultMaxBroadcastRecipients
	}
	if len(participants) > recipientCap {
		return nil, fmt.Errorf("broadcast recipients cap exceeded (%d > %d)", len(participants), recipientCap)
	}

	type broadcastRecipient struct {
		userID string
		email  string
	}
	var idsList []string
	authParticipantByAuthID := make(map[string]*zeni.User, len(participants))
	var recipients []broadcastRecipient
	seenEmails := make(map[string]struct{}, len(participants))
	for _, participant := range participants {
		if participant.IsTeam {
			continue
		}
		if participant.AuthID == "" {
			if email := strings.ToLower(strings.TrimSpace(participant.Email)); email != "" {
				if _, seen := seenEmails[email]; !seen {
					seenEmails[email] = struct{}{}
					recipients = append(recipients, broadcastRecipient{userID: participant.ID, email: email})
				}
			}
			continue
		}
		idsList = append(idsList, participant.AuthID)
		authParticipantByAuthID[participant.AuthID] = participant
	}
	if len(idsList) > 0 {
		authParticipants, err := s.Auth.GetUsersFromIDs(ctx, idsList)
		if err != nil {
			return nil, err
		}
		for _, authParticipant := range authParticipants {
			email := strings.ToLower(strings.TrimSpace(authParticipant.Email))
			if email == "" {
				s.Logger.Error("event-broadcast-email-content", zap.String("auth-id", authParticipant.ID), zap.Bool("missing-email", true))
				continue
			}
			if _, seen := seenEmails[email]; seen {
				continue
			}
			seenEmails[email] = struct{}{}
			if p, ok := authParticipantByAuthID[authParticipant.ID]; ok {
				recipients = append(recipients, broadcastRecipient{userID: p.ID, email: email})
			}
		}
	}
	if len(recipients) == 0 {
		return connect.NewResponse(&zenaov1.BroadcastEventResponse{}), nil
	}
	emailByUserID := make(map[string]string, len(recipients))
	for _, recipient := range recipients {
		emailByUserID[recipient.userID] = recipient.email
	}
	htmlStr, text, err := eventBroadcastMailContent(evt, req.Msg.Message)
	if err != nil {
		return nil, err
	}
	var requests []*resend.SendEmailRequest
	for _, recipient := range recipients {
		var attachments []*resend.Attachment
		if req.Msg.AttachTicket {
			// Ticket PDFs (carrying check-in QR secrets) go only to the buyer,
			// never to invited guest recipients (matching backend/ticket_email.go).
			ownedTickets := buyerTickets[recipient.userID]
			for i, ticket := range ownedTickets {
				if ticket == nil || ticket.Ticket == nil || ticket.BuyerID != recipient.userID {
					continue
				}
				displayName := ""
				attendeeEmail := recipient.email
				if ticket.User != nil {
					displayName = ticket.User.DisplayName
					if resolved := emailByUserID[ticket.UserID]; resolved != "" {
						attendeeEmail = resolved
					} else if guestEmail := strings.TrimSpace(ticket.User.Email); guestEmail != "" {
						attendeeEmail = guestEmail
					}
				}
				pdfData, err := GeneratePDFTicket(evt, ticket.Ticket.Secret(), displayName, attendeeEmail, ticket.CreatedAt, nil, s.Logger)
				if err != nil {
					// Never log the ticket secret: it is the Ed25519 seed that
					// grants check-in. The pubkey identifies the ticket safely.
					s.Logger.Error("generate-ticket-pdf", zap.Error(err),
						zap.String("ticket-pubkey", ticket.Ticket.Pubkey()),
						zap.String("buyer-id", ticket.BuyerID),
						zap.String("event-id", evt.ID))
					return nil, err
				}
				attachments = append(attachments, &resend.Attachment{
					Content:     pdfData,
					Filename:    fmt.Sprintf("ticket_%s_%s_%d.pdf", ticket.BuyerID, evt.ID, i),
					ContentType: "application/pdf",
				})
			}
		}

		requests = append(requests, &resend.SendEmailRequest{
			From:        fmt.Sprintf("Zenao <%s>", s.MailSender),
			To:          []string{recipient.email},
			Subject:     fmt.Sprintf("Message from %s's organizer", evt.Title),
			Html:        htmlStr,
			Text:        text,
			Attachments: attachments,
		})
	}

	if len(requests) == 0 {
		return connect.NewResponse(&zenaov1.BroadcastEventResponse{}), nil
	}
	if err := s.reserveBroadcastCooldown(req.Msg.EventId); err != nil {
		return nil, err
	}

	count := 0
	s.Logger.Info("broadcast-event-starting-send-mails", zap.Int("requests-count", len(requests)), zap.Bool("attach-ticket", req.Msg.AttachTicket))
	if req.Msg.AttachTicket {
		// cannot batch send w/ attachments: https://resend.com/docs/api-reference/emails/send-batch-emails
		for _, request := range requests {
			if _, err := s.MailClient.Emails.SendWithContext(context.Background(), request); err != nil {
				s.Logger.Error("send-event-broadcast-email", zap.Error(err))
				continue
			}
			count++
			if count%50 == 0 {
				s.Logger.Info("broadcast-event-sent-emails", zap.Int("already-sent-count", count), zap.Int("total", len(requests)))
			}
		}
	} else {
		// 100 emails at a time is the limit cf. https://resend.com/docs/api-reference/emails/send-batch-emails
		for i := 0; i < len(requests); i += 100 {
			batch := requests[i:min(i+100, len(requests))]
			if _, err := s.MailClient.Batch.SendWithContext(context.Background(), batch); err != nil {
				s.Logger.Error("send-event-broadcast-email", zap.Error(err))
				continue
			}
			count += len(batch)
			s.Logger.Info("broadcast-event-sent-emails", zap.Int("already-sent-count", count), zap.Int("total", len(requests)))
		}
	}

	s.Logger.Info("broadcast-event-emails-sent", zap.Int("total-sent", count), zap.Int("total-to-send", len(requests)))

	return connect.NewResponse(&zenaov1.BroadcastEventResponse{}), nil
}
