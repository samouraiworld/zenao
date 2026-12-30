package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"connectrpc.com/connect"
	"github.com/resend/resend-go/v2"
	"github.com/samouraiworld/zenao/backend/mapsl"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
)

func (s *ZenaoServer) Participate(ctx context.Context, req *connect.Request[zenaov1.ParticipateRequest]) (*connect.Response[zenaov1.ParticipateResponse], error) {
	var (
		buyer        *zeni.User
		buyerEmail   string
		actingAsTeam bool
		err          error
	)

	if err := validateEmailList(req.Msg.Guests); err != nil {
		return nil, err
	}
	if err := validatePasswordLength(req.Msg.Password); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	parsedEventID, err := parsePositiveEventID(req.Msg.EventId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	eventID := strconv.FormatUint(parsedEventID, 10)

	actor, err := s.GetOptionalActor(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	if actor != nil {
		actingAsTeam = actor.IsTeam()
		if !actingAsTeam && req.Msg.Email != "" {
			return nil, errors.New("authenticating and providing an email are mutually exclusive")
		}
		buyer = actor.User
		if actingAsTeam {
			buyer = actor.ActingAs
		}
		buyerEmail = actor.AuthUser.Email
		if !actingAsTeam {
			if err := validateEmailAddress(buyerEmail); err != nil {
				return nil, err
			}
		}
	} else {
		if req.Header().Get(TeamActorHeader) != "" {
			return nil, errors.New("unauthorized")
		}
		if req.Msg.Email == "" {
			return nil, errors.New("no user and no email")
		}
		if err := validateEmailAddress(req.Msg.Email); err != nil {
			return nil, err
		}
		buyerEmail = strings.ToLower(strings.TrimSpace(req.Msg.Email))
	}

	buyerKey := strings.ToLower(strings.TrimSpace(buyerEmail))
	seen := map[string]struct{}{buyerKey: {}}
	guestKeys := make([]string, 0, len(req.Msg.Guests))
	for _, email := range req.Msg.Guests {
		key := strings.ToLower(strings.TrimSpace(email))
		if key == buyerKey {
			return nil, errors.New("guest is buyer")
		}
		if _, dup := seen[key]; dup {
			return nil, errors.New("duplicate guest")
		}
		seen[key] = struct{}{}
		guestKeys = append(guestKeys, key)
	}

	// Verify event existence, free-event status, and guarded-event password ONCE
	// strictly outside any DB write transaction (and before creating guest users).
	readDB := s.DB.WithContext(ctx)
	initialEvt, err := readDB.GetEvent(eventID)
	if err != nil {
		return nil, err
	}
	if initialEvt == nil {
		return nil, errors.New("event not found")
	}

	initialGroups, err := readDB.GetPriceGroupsByEvent(eventID)
	if err != nil {
		return nil, err
	}
	for _, group := range initialGroups {
		for _, price := range group.Prices {
			if price.AmountMinor > 0 {
				return nil, errors.New("paid events require checkout")
			}
		}
	}

	needPasswordIfGuarded := true
	if actor != nil {
		roles, err := readDB.EntityRoles(zeni.EntityTypeUser, actor.ID(), zeni.EntityTypeEvent, eventID)
		if err != nil {
			return nil, err
		}
		needPasswordIfGuarded = !slices.Contains(roles, zeni.RoleOrganizer)
	}

	if needPasswordIfGuarded && initialEvt.PasswordHash != "" {
		if req.Msg.Password == "" {
			return nil, errors.New("invalid password")
		}
		valid, err := s.verifyEventPassword(ctx, req.Header(), req.Peer().Addr, initialEvt.ID, initialEvt.PasswordHash, req.Msg.Password)
		if err != nil {
			return nil, err
		}
		if !valid {
			return nil, errors.New("invalid password")
		}
	} else if needPasswordIfGuarded && initialEvt.PasswordHash == "" && req.Msg.Password != "" {
		return nil, errors.New("event is not guarded")
	}

	if actor == nil {
		// Unauthenticated buyer: resolve via the guest model (no auth account
		// unless the email is already registered).
		buyerUsers, err := s.EnsureUsersFromEmails(ctx, []string{buyerEmail})
		if err != nil {
			return nil, err
		}
		buyer = buyerUsers[buyerEmail]
		if buyer == nil {
			return nil, errors.New("failed to resolve buyer")
		}
	}

	s.Logger.Info("participate", zap.String("event-id", eventID), zap.String("buyer-id", buyer.ID), zap.Bool("acting-as-team", actingAsTeam))

	// Resolve guests via the guest model: registered emails reuse their auth
	// account, the rest become DB-only guest users (no auth provider seat).
	guestUsers, err := s.EnsureUsersFromEmails(ctx, req.Msg.Guests)
	if err != nil {
		return nil, err
	}

	participants := []*zeni.User{buyer}
	participantEmails := []string{buyerEmail}
	for _, key := range guestKeys {
		guest := guestUsers[key]
		if guest == nil {
			return nil, errors.New("failed to resolve guest")
		}
		participants = append(participants, guest)
		participantEmails = append(participantEmails, key)
	}

	tickets, err := mapsl.MapRangeErr(len(participants), zeni.NewTicket)
	if err != nil {
		return nil, err
	}

	evt := (*zeni.Event)(nil)
	communities := ([]*zeni.Community)(nil)
	rolesByParticipant := make([][]string, len(participants))

	if err := s.DB.TxWithSpan(ctx, "db.Participate", func(tx zeni.DB) error {
		evt, err = tx.GetEvent(eventID)
		if err != nil {
			return err
		}
		if evt == nil {
			return errors.New("nil event after participate")
		}
		if evt.PasswordHash != initialEvt.PasswordHash {
			return errors.New("event password changed, please retry")
		}

		groups, err := tx.GetPriceGroupsByEvent(eventID)
		if err != nil {
			return err
		}
		for _, group := range groups {
			for _, price := range group.Prices {
				if price.AmountMinor > 0 {
					return errors.New("paid events require checkout")
				}
			}
		}

		if !needPasswordIfGuarded && evt.PasswordHash != "" {
			roles, err := tx.EntityRoles(zeni.EntityTypeUser, actor.ID(), zeni.EntityTypeEvent, eventID)
			if err != nil {
				return err
			}
			if !slices.Contains(roles, zeni.RoleOrganizer) {
				return errors.New("invalid password")
			}
		}

		communities, err = tx.CommunitiesByEvent(eventID)
		if err != nil {
			return err
		}

		for i, ticket := range tickets {
			// Password was already verified once outside the write transaction.
			if err := tx.Participate(eventID, buyer.ID, participants[i].ID, ticket.Secret(), "", false); err != nil {
				return err
			}

			for _, cmt := range communities {
				roles, err := tx.EntityRoles(zeni.EntityTypeUser, participants[i].ID, zeni.EntityTypeCommunity, cmt.ID)
				if err != nil {
					return err
				}
				rolesByParticipant[i] = roles
				if slices.Contains(roles, zeni.RoleMember) {
					continue
				}
				if err := tx.AddMemberToCommunity(cmt.ID, participants[i].ID); err != nil {
					return err
				}
			}
		}

		return nil
	}); err != nil {
		return nil, err
	}

	wg := sync.WaitGroup{}
	defer wg.Wait()

	if s.MailClient != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tracer := otel.Tracer("mail")
			ctx, span := tracer.Start(
				ctx,
				"mail.Participate",
				trace.WithSpanKind(trace.SpanKindClient),
			)
			defer span.End()

			// Bundle every ticket (the buyer's own plus any guest's) into a
			// single email addressed to the buyer. The QR codes are entry
			// tokens, so they are never sent to guest-provided emails which
			// could contain a typo and leak access.
			items := make([]ticketEmailItem, 0, len(tickets))
			func() {
				_, span := tracer.Start(
					ctx,
					"generate tickets and ics",
					trace.WithSpanKind(trace.SpanKindClient),
				)
				defer span.End()
				for i := range tickets {
					items = append(items, ticketEmailItem{
						Secret:      tickets[i].Secret(),
						DisplayName: participants[i].DisplayName,
						Email:       participantEmails[i],
					})
				}
			}()

			qrs, attachments, err := buildTicketEmailAttachments(evt, items, s.MailSender, s.Logger)
			if err != nil {
				s.Logger.Error("generate-participate-attachments", zap.Error(err), zap.String("event-id", evt.ID), zap.String("buyer-id", buyer.ID))
				return
			}

			htmlStr, text, err := ticketsConfirmationMailContent(evt, "Welcome! Your tickets are attached and shown below.", qrs)
			if err != nil {
				s.Logger.Error("generate-participate-email-content", zap.Error(err))
				return
			}

			// XXX: Replace sender name with organizer name
			if _, err := s.MailClient.Emails.SendWithContext(ctx, &resend.SendEmailRequest{
				From:        fmt.Sprintf("Zenao <%s>", s.MailSender),
				To:          []string{buyerEmail},
				Subject:     fmt.Sprintf("%s - Confirmation", evt.Title),
				Html:        htmlStr,
				Text:        text,
				Attachments: attachments,
			}); err != nil {
				s.Logger.Error("send-participate-confirmation-email", zap.Error(err), zap.String("event-id", evt.ID), zap.String("buyer-id", buyer.ID))
			}
		}()
	}

	return connect.NewResponse(&zenaov1.ParticipateResponse{}), nil
}
