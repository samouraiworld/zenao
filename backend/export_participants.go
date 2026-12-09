package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"go.uber.org/zap"
)

// sanitizeCSVCell neutralizes spreadsheet formula-injection prefixes while leaving normal text intact.
func sanitizeCSVCell(val string) string {
	if val == "" {
		return val
	}
	if strings.HasPrefix(val, "\t") || strings.HasPrefix(val, "\r") {
		return "'" + val
	}
	trimmed := strings.TrimLeft(val, " \t\r\n")
	if trimmed != "" {
		switch trimmed[0] {
		case '=', '+', '-', '@':
			return "'" + val
		}
	}
	return val
}

func (s *ZenaoServer) ExportParticipants(ctx context.Context, req *connect.Request[zenaov1.ExportParticipantsRequest]) (*connect.Response[zenaov1.ExportParticipantsResponse], error) {
	actor, err := s.GetActor(ctx, req.Header())
	if err != nil {
		return nil, err
	}

	s.Logger.Info("export-participants", zap.String("event-id", req.Msg.EventId), zap.String("actor-id", actor.ID()), zap.Bool("acting-as-team", actor.IsTeam()))

	var tickets []*zeni.SoldTicket
	if err := s.DB.TxWithSpan(ctx, "db.ExportParticipants", func(db zeni.DB) error {
		roles, err := db.EntityRoles(zeni.EntityTypeUser, actor.ID(), zeni.EntityTypeEvent, req.Msg.EventId)
		if err != nil {
			return err
		}
		if !slices.Contains(roles, zeni.RoleOrganizer) {
			return errors.New("user is not organizer of the event")
		}
		tickets, err = db.GetEventTickets(req.Msg.EventId)
		if err != nil {
			return err
		}
		return nil
	}); err != nil {
		return nil, err
	}

	// Registered participants get their email from the auth provider; guests carry
	// it directly on the DB user.
	authIDs := make([]string, 0, len(tickets))
	for _, t := range tickets {
		if t.User != nil && t.User.AuthID != "" {
			authIDs = append(authIDs, t.User.AuthID)
		}
	}
	authParticipants, err := s.Auth.GetUsersFromIDs(ctx, authIDs)
	if err != nil {
		return nil, err
	}

	mailMap := make(map[string]string)
	for _, p := range authParticipants {
		mailMap[p.ID] = p.Email
	}

	type ticketData struct {
		email       string
		displayName string
		createdAt   time.Time
	}

	var ticketDataList []ticketData
	for _, t := range tickets {
		if t.User == nil {
			continue
		}
		email := t.User.Email
		if t.User.AuthID != "" {
			email = mailMap[t.User.AuthID]
		}
		if email == "" {
			s.Logger.Warn("export-participants-fail-to-retrieve-user-email",
				zap.String("event-id", req.Msg.EventId),
				zap.String("actor-id", actor.ID()),
				zap.String("user-id", t.User.ID))
			continue
		}

		displayName := t.User.DisplayName
		if displayName == "" {
			displayName = fmt.Sprintf("Zenao User #%s", t.User.ID)
		}

		ticketDataList = append(ticketDataList, ticketData{
			email:       email,
			displayName: displayName,
			createdAt:   t.CreatedAt,
		})
	}

	slices.SortFunc(ticketDataList, func(a, b ticketData) int {
		return strings.Compare(a.email, b.email)
	})

	var buffer bytes.Buffer
	writer := csv.NewWriter(&buffer)

	if err := writer.Write([]string{"Email", "Name", "Ticket CreatedAt"}); err != nil {
		return nil, err
	}
	for _, data := range ticketDataList {
		if err := writer.Write([]string{
			sanitizeCSVCell(data.email),
			sanitizeCSVCell(data.displayName),
			data.createdAt.Format(time.RFC3339),
		}); err != nil {
			return nil, err
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, err
	}

	filename := fmt.Sprintf("participants-event-%s.csv", req.Msg.EventId)

	return connect.NewResponse(&zenaov1.ExportParticipantsResponse{
		Content:  buffer.String(),
		Filename: filename,
		MimeType: "text/csv",
	}), nil
}
