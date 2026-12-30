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
	"github.com/samouraiworld/zenao/backend/gzdb"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"go.uber.org/zap"
)

func priceGroupHasPaidPrices(group *zeni.PriceGroup) bool {
	if group == nil {
		return false
	}
	for _, price := range group.Prices {
		if price.AmountMinor > 0 {
			return true
		}
	}
	return false
}

func eventPriceGroupHasPaidPrices(group *zenaov1.EventPriceGroup) bool {
	if group == nil {
		return false
	}
	for _, price := range group.Prices {
		if price.AmountMinor > 0 {
			return true
		}
	}
	return false
}

func existingPriceGroupsHavePaidPrices(groups []*zeni.PriceGroup) bool {
	for _, group := range groups {
		if priceGroupHasPaidPrices(group) {
			return true
		}
	}
	return false
}

// paidPricesChanged reports whether requested price groups modify paid pricing
// (adding/removing/changing paid tiers or converting between free and paid).
func paidPricesChanged(existing []*zeni.PriceGroup, requested []*zenaov1.EventPriceGroup) bool {
	if len(requested) == 0 {
		return false
	}
	if !existingPriceGroupsHavePaidPrices(existing) && !hasPaidPrices(requested) {
		return false
	}
	if len(existing) != len(requested) {
		return true
	}

	existingByID := make(map[string]*zeni.PriceGroup, len(existing))
	for _, g := range existing {
		existingByID[g.ID] = g
	}
	seenGroups := make(map[string]struct{}, len(requested))

	for idx, reqGroup := range requested {
		var target *zeni.PriceGroup
		groupID := strings.TrimSpace(reqGroup.Id)
		if groupID != "" {
			var ok bool
			target, ok = existingByID[groupID]
			if !ok {
				return true
			}
		} else {
			target = existing[idx]
		}
		if _, dup := seenGroups[target.ID]; dup {
			return true
		}
		seenGroups[target.ID] = struct{}{}

		if len(reqGroup.Prices) != len(target.Prices) {
			return true
		}

		pricesByID := make(map[string]*zeni.Price, len(target.Prices))
		for _, p := range target.Prices {
			pricesByID[p.ID] = p
		}
		seenPrices := make(map[string]struct{}, len(reqGroup.Prices))

		for pIdx, reqPrice := range reqGroup.Prices {
			var existingPrice *zeni.Price
			priceID := strings.TrimSpace(reqPrice.Id)
			if priceID != "" {
				var ok bool
				existingPrice, ok = pricesByID[priceID]
				if !ok {
					return true
				}
			} else {
				existingPrice = target.Prices[pIdx]
			}
			if _, dup := seenPrices[existingPrice.ID]; dup {
				return true
			}
			seenPrices[existingPrice.ID] = struct{}{}

			reqCurrency := strings.ToUpper(strings.TrimSpace(reqPrice.CurrencyCode))
			if reqPrice.AmountMinor == 0 {
				reqCurrency = ""
			}
			existingCurrency := strings.ToUpper(strings.TrimSpace(existingPrice.CurrencyCode))
			if existingPrice.AmountMinor == 0 {
				existingCurrency = ""
			}
			if reqPrice.AmountMinor != existingPrice.AmountMinor || reqCurrency != existingCurrency {
				return true
			}
		}
	}

	return false
}

// authorizeEditEventCommunityAndPricing checks that the caller is authorized on
// the current community before changing community_id or modifying paid prices
// (preventing co-organizer revenue redirection), and is admin on any new target community.
func authorizeEditEventCommunityAndPricing(
	db zeni.DB,
	actorID string,
	req *zenaov1.EditEventRequest,
) (*zeni.Community, []*zeni.PriceGroup, bool, bool, error) {
	currentCmt, err := db.GetEventCommunity(req.EventId)
	if err != nil {
		return nil, nil, false, false, err
	}
	existingGroups, err := db.GetPriceGroupsByEvent(req.EventId)
	if err != nil {
		return nil, nil, false, false, err
	}

	communityChanging := (currentCmt != nil && req.CommunityId != currentCmt.ID) || (currentCmt == nil && req.CommunityId != "")
	pricesModifyingPaid := paidPricesChanged(existingGroups, req.PricesGroups)

	isCurrentCmtAdmin := false
	if currentCmt != nil {
		currentRoles, err := db.EntityRoles(zeni.EntityTypeUser, actorID, zeni.EntityTypeCommunity, currentCmt.ID)
		if err != nil {
			return nil, nil, false, false, err
		}
		isCurrentCmtAdmin = slices.Contains(currentRoles, zeni.RoleAdministrator)
		if (communityChanging || pricesModifyingPaid) && !isCurrentCmtAdmin {
			return nil, nil, false, false, connect.NewError(
				connect.CodePermissionDenied,
				errors.New("user is not administrator of the current community"),
			)
		}
	}

	if req.CommunityId != "" && (currentCmt == nil || req.CommunityId != currentCmt.ID) {
		if _, err := db.GetCommunity(req.CommunityId); err != nil {
			return nil, nil, false, false, err
		}
		cmtRoles, err := db.EntityRoles(zeni.EntityTypeUser, actorID, zeni.EntityTypeCommunity, req.CommunityId)
		if err != nil {
			return nil, nil, false, false, err
		}
		if !slices.Contains(cmtRoles, zeni.RoleAdministrator) {
			return nil, nil, false, false, connect.NewError(
				connect.CodePermissionDenied,
				errors.New("user is not administrator of the community"),
			)
		}
	}

	// Detaching a paid event from its community without clearing prices would leave
	// paid tiers pointing to an orphaned payment account.
	if req.CommunityId == "" && len(req.PricesGroups) == 0 && existingPriceGroupsHavePaidPrices(existingGroups) {
		return nil, nil, false, false, connect.NewError(
			connect.CodeFailedPrecondition,
			errors.New("community is required for paid events"),
		)
	}

	// Transferring a paid event to another community while omitting PricesGroups
	// would leave existing paid prices bound to the old community's Stripe account.
	if communityChanging && len(req.PricesGroups) == 0 && existingPriceGroupsHavePaidPrices(existingGroups) {
		return nil, nil, false, false, connect.NewError(
			connect.CodeFailedPrecondition,
			errors.New("cannot change community of a paid event without explicitly rebinding prices"),
		)
	}

	return currentCmt, existingGroups, isCurrentCmtAdmin, pricesModifyingPaid, nil
}

func (s *ZenaoServer) EditEvent(
	ctx context.Context,
	req *connect.Request[zenaov1.EditEventRequest],
) (*connect.Response[zenaov1.EditEventResponse], error) {
	actor, err := s.GetActor(ctx, req.Header())
	if err != nil {
		return nil, err
	}

	s.Logger.Info("edit-event", zap.String("event-id", req.Msg.EventId), zap.String("actor-id", actor.ID()), zap.Bool("acting-as-team", actor.IsTeam()))

	if err := validateEvent(req.Msg.StartDate, req.Msg.EndDate, req.Msg.Title, req.Msg.Description, req.Msg.Location, req.Msg.ImageUri, req.Msg.Capacity, req.Msg.TicketPrice, req.Msg.Password); err != nil {
		return nil, fmt.Errorf("invalid input: %w", err)
	}
	if err := normalizeAndValidateOptionalTimezone(req.Msg.Timezone); err != nil {
		return nil, fmt.Errorf("invalid input: %w", err)
	}
	if err := validatePriceGroups(req.Msg.PricesGroups); err != nil {
		return nil, fmt.Errorf("invalid price groups: %w", err)
	}
	paid := hasPaidPrices(req.Msg.PricesGroups)
	if paid && !s.PaidEventsEnabled {
		return nil, errors.New("paid events are disabled")
	}
	if paid && req.Msg.CommunityId == "" {
		return nil, errors.New("community is required for paid events")
	}
	if err := validateEmailSlice(req.Msg.Organizers, "organizers", 20); err != nil {
		return nil, fmt.Errorf("invalid input: %w", err)
	}
	if err := validateEmailSlice(req.Msg.Gatekeepers, "gatekeepers", 20); err != nil {
		return nil, fmt.Errorf("invalid input: %w", err)
	}

	// Authorize target event (and current/target communities) before provisioning external Clerk/DB users.
	if err := s.DB.TxWithSpan(ctx, "db.CheckEditEventAuth", func(db zeni.DB) error {
		roles, err := db.EntityRoles(zeni.EntityTypeUser, actor.ID(), zeni.EntityTypeEvent, req.Msg.EventId)
		if err != nil {
			return err
		}
		if !slices.Contains(roles, zeni.RoleOrganizer) {
			return errors.New("user is not organizer of the event")
		}
		_, _, _, _, err = authorizeEditEventCommunityAndPricing(db, actor.ID(), req.Msg)
		return err
	}); err != nil {
		return nil, err
	}

	authOrgas, err := s.Auth.EnsureUsersExists(ctx, req.Msg.Organizers)
	if err != nil {
		return nil, err
	}

	//XXX: refactor the logic to avoid duplicate w/ gkps ?
	var organizersIDs []string
	organizersIDs = append(organizersIDs, actor.ID())
	for _, authOrg := range authOrgas {
		if authOrg.Banned {
			return nil, fmt.Errorf("user %s is banned", authOrg.Email)
		}
		zOrg, err := s.EnsureUserExists(ctx, authOrg)
		if err != nil {
			return nil, err
		}
		if slices.Contains(organizersIDs, zOrg.ID) {
			return nil, fmt.Errorf("duplicate organizer: %s", authOrg.Email)
		}
		organizersIDs = append(organizersIDs, zOrg.ID)
	}

	authGkps, err := s.Auth.EnsureUsersExists(ctx, req.Msg.Gatekeepers)
	if err != nil {
		return nil, err
	}

	var gatekeepersIDs []string
	for _, authGkp := range authGkps {
		if authGkp.Banned {
			return nil, fmt.Errorf("user %s is banned", authGkp.Email)
		}
		zGkp, err := s.EnsureUserExists(ctx, authGkp)
		if err != nil {
			return nil, err
		}
		if slices.Contains(gatekeepersIDs, zGkp.ID) {
			return nil, fmt.Errorf("duplicate gatekeeper: %s", authGkp.Email)
		}
		gatekeepersIDs = append(gatekeepersIDs, zGkp.ID)
	}

	// Pre-compute Argon2id password hash outside the SQLite write transaction.
	var passwordHash string
	if req.Msg.UpdatePassword {
		passwordHash, err = gzdb.NewPasswordHashContext(ctx, req.Msg.Password)
		if err != nil {
			return nil, errors.New("failed to hash password")
		}
	}

	var (
		targets      []*zeni.User
		participants []*zeni.User
		targetIDs    = make(map[string]bool)
		cmt          *zeni.Community
		newCmt       *zeni.Community
		evt          *zeni.Event
	)
	if err := s.DB.TxWithSpan(ctx, "db.EditEvent", func(db zeni.DB) error {
		roles, err := db.EntityRoles(zeni.EntityTypeUser, actor.ID(), zeni.EntityTypeEvent, req.Msg.EventId)
		if err != nil {
			return err
		}
		if !slices.Contains(roles, zeni.RoleOrganizer) {
			return errors.New("user is not organizer of the event")
		}

		var (
			priceGroups         []*zeni.PriceGroup
			isCurrentCmtAdmin   bool
			pricesModifyingPaid bool
		)
		cmt, priceGroups, isCurrentCmtAdmin, pricesModifyingPaid, err = authorizeEditEventCommunityAndPricing(db, actor.ID(), req.Msg)
		if err != nil {
			return err
		}

		// Transactional event-level capacity floor: cannot drop below sold + active holds + unissued paid orders.
		nowUnix := time.Now().Unix()
		eventSold, err := db.CountEventSoldTickets(req.Msg.EventId, "")
		if err != nil {
			return err
		}
		eventReserved, err := db.CountReservedTickets(req.Msg.EventId, "", nowUnix, "")
		if err != nil {
			return err
		}
		if uint64(req.Msg.Capacity) < uint64(eventSold)+uint64(eventReserved) {
			return connect.NewError(
				connect.CodeFailedPrecondition,
				fmt.Errorf("capacity (%d) cannot be less than sold tickets plus active holds or unissued paid orders (%d)", req.Msg.Capacity, uint64(eventSold)+uint64(eventReserved)),
			)
		}

		if cmt != nil && cmt.ID != req.Msg.CommunityId {
			if err = db.RemoveEventFromCommunity(req.Msg.EventId, cmt.ID); err != nil {
				return err
			}
		}

		if req.Msg.CommunityId != "" && (cmt == nil || req.Msg.CommunityId != cmt.ID) {
			newCmt, err = db.GetCommunity(req.Msg.CommunityId)
			if err != nil {
				return err
			}
			if err = db.AddEventToCommunity(req.Msg.EventId, req.Msg.CommunityId); err != nil {
				return err
			}
			targets, err = db.GetOrgUsersWithRoles(zeni.EntityTypeCommunity, req.Msg.CommunityId, []string{zeni.RoleMember})
			if err != nil {
				return err
			}
			participants, err = db.GetOrgUsersWithRoles(zeni.EntityTypeEvent, req.Msg.EventId, []string{zeni.RoleParticipant})
			if err != nil {
				return err
			}

			for _, target := range targets {
				targetIDs[target.ID] = true
			}

			for _, participant := range participants {
				if !targetIDs[participant.ID] {
					if err := db.AddMemberToCommunity(req.Msg.CommunityId, participant.ID); err != nil {
						return err
					}
				}
			}
		}

		// Preserve existing co-organizers when EditEvent omits the organizers field.
		if len(req.Msg.Organizers) == 0 {
			existingOrgs, err := db.GetOrgUsersWithRoles(zeni.EntityTypeEvent, req.Msg.EventId, []string{zeni.RoleOrganizer})
			if err != nil {
				return err
			}
			for _, existingOrg := range existingOrgs {
				if !slices.Contains(organizersIDs, existingOrg.ID) {
					organizersIDs = append(organizersIDs, existingOrg.ID)
				}
			}
		}

		if evt, err = db.EditEventWithPasswordHash(req.Msg.EventId, organizersIDs, gatekeepersIDs, req.Msg, passwordHash); err != nil {
			return err
		}

		priceGroupsByID := make(map[string]*zeni.PriceGroup, len(priceGroups))
		for _, group := range priceGroups {
			priceGroupsByID[group.ID] = group
		}

		unchangedCoOrgPaidEdit := paid && cmt != nil && req.Msg.CommunityId == cmt.ID && !isCurrentCmtAdmin && !pricesModifyingPaid
		shouldUpdatePrices := len(req.Msg.PricesGroups) > 0 && !unchangedCoOrgPaidEdit

		if shouldUpdatePrices {
			// Refuse converting a paid event to free while active checkout holds or
			// paid-but-unissued orders exist so free registration cannot steal reserved seats.
			if existingPriceGroupsHavePaidPrices(priceGroups) && !paid && eventReserved > 0 {
				return connect.NewError(
					connect.CodeFailedPrecondition,
					errors.New("cannot convert paid event to free while active checkout holds or unissued paid orders exist"),
				)
			}

			var (
				paymentAccount   *zeni.PaymentAccount
				paymentAccountID string
			)

			if paid {
				paymentAccount, err = db.GetPaymentAccountByCommunityPlatform(req.Msg.CommunityId, zeni.PaymentPlatformStripeConnect)
				if err != nil {
					return errors.New("payment account is required for paid events")
				}
				if paymentAccount == nil || paymentAccount.VerificationState != zeni.PaymentVerificationStateVerified {
					return errors.New("payment account is not verified")
				}
				paymentAccountID = paymentAccount.ID
			}

			// Pass 1: resolve explicit price-group IDs first (enforcing one-to-one mapping)
			// so ID-less positional fallbacks can never overwrite an explicitly retained group.
			matchedGroups := make([]*zeni.PriceGroup, len(req.Msg.PricesGroups))
			claimedGroupIDs := make(map[string]struct{}, len(req.Msg.PricesGroups))
			for idx, group := range req.Msg.PricesGroups {
				groupID := strings.TrimSpace(group.Id)
				if groupID == "" {
					continue
				}
				if _, dup := claimedGroupIDs[groupID]; dup {
					return connect.NewError(connect.CodeInvalidArgument, errors.New("duplicate price group id"))
				}
				existingGroup, ok := priceGroupsByID[groupID]
				if !ok {
					return errors.New("price group not found")
				}
				matchedGroups[idx] = existingGroup
				claimedGroupIDs[existingGroup.ID] = struct{}{}
			}
			unclaimedGroups := make([]*zeni.PriceGroup, 0, len(priceGroups))
			for _, existingGroup := range priceGroups {
				if _, claimed := claimedGroupIDs[existingGroup.ID]; !claimed {
					unclaimedGroups = append(unclaimedGroups, existingGroup)
				}
			}
			nextUnclaimedGroup := 0

			keptGroupIDs := make(map[string]struct{}, len(req.Msg.PricesGroups))
			for idx, group := range req.Msg.PricesGroups {
				targetGroup := matchedGroups[idx]
				if targetGroup == nil {
					if nextUnclaimedGroup < len(unclaimedGroups) {
						targetGroup = unclaimedGroups[nextUnclaimedGroup]
						nextUnclaimedGroup++
					} else {
						targetGroup, err = db.CreatePriceGroup(req.Msg.EventId, req.Msg.Capacity)
						if err != nil {
							return err
						}
						priceGroups = append(priceGroups, targetGroup)
						priceGroupsByID[targetGroup.ID] = targetGroup
					}
				}
				keptGroupIDs[targetGroup.ID] = struct{}{}

				// Refuse converting a paid price group to free while active holds or
				// paid-but-unissued orders exist for that group.
				if priceGroupHasPaidPrices(targetGroup) && !eventPriceGroupHasPaidPrices(group) {
					groupReserved, err := db.CountReservedTickets(req.Msg.EventId, targetGroup.ID, nowUnix, "")
					if err != nil {
						return err
					}
					if groupReserved > 0 {
						return connect.NewError(
							connect.CodeFailedPrecondition,
							errors.New("cannot convert paid price group to free while active checkout holds or unissued paid orders exist"),
						)
					}
				}

				// Enforce transactional per-group capacity floor on kept groups.
				if err := db.UpdatePriceGroupCapacity(targetGroup.ID, req.Msg.Capacity); err != nil {
					return connect.NewError(connect.CodeFailedPrecondition, err)
				}

				existingPrices := targetGroup.Prices
				existingPricesByID := make(map[string]*zeni.Price, len(existingPrices))
				for _, existingPrice := range existingPrices {
					existingPricesByID[existingPrice.ID] = existingPrice
				}

				// Pass 1 for prices: resolve explicit price IDs first (one-to-one) so an
				// ID-less price at another index can never overwrite an explicitly retained tier.
				matchedPrices := make([]*zeni.Price, len(group.Prices))
				claimedPriceIDs := make(map[string]struct{}, len(group.Prices))
				for priceIdx, price := range group.Prices {
					priceID := strings.TrimSpace(price.Id)
					if priceID == "" {
						continue
					}
					if _, dup := claimedPriceIDs[priceID]; dup {
						return connect.NewError(connect.CodeInvalidArgument, errors.New("duplicate price id"))
					}
					existingPrice, ok := existingPricesByID[priceID]
					if !ok {
						return errors.New("price not found")
					}
					matchedPrices[priceIdx] = existingPrice
					claimedPriceIDs[existingPrice.ID] = struct{}{}
				}
				unclaimedPrices := make([]*zeni.Price, 0, len(existingPrices))
				for _, existingPrice := range existingPrices {
					if _, claimed := claimedPriceIDs[existingPrice.ID]; !claimed {
						unclaimedPrices = append(unclaimedPrices, existingPrice)
					}
				}
				nextUnclaimedPrice := 0

				keptPriceIDs := make(map[string]struct{}, len(group.Prices))
				for priceIdx, price := range group.Prices {
					amountMinor := price.AmountMinor
					currency := strings.ToUpper(strings.TrimSpace(price.CurrencyCode))
					if amountMinor == 0 {
						currency = ""
					}

					var (
						pricePaymentAccount *zeni.PaymentAccount
						priceAccountID      string
					)
					if amountMinor > 0 {
						priceAccountID = paymentAccountID
						pricePaymentAccount = paymentAccount
					}

					targetPrice := matchedPrices[priceIdx]
					if targetPrice == nil && nextUnclaimedPrice < len(unclaimedPrices) {
						targetPrice = unclaimedPrices[nextUnclaimedPrice]
						nextUnclaimedPrice++
					}
					if targetPrice != nil {
						if err := db.UpdatePrice(pricePaymentAccount, &zeni.Price{
							ID:               targetPrice.ID,
							PriceGroupID:     targetGroup.ID,
							AmountMinor:      amountMinor,
							CurrencyCode:     currency,
							PaymentAccountID: priceAccountID,
						}); err != nil {
							return err
						}
						keptPriceIDs[targetPrice.ID] = struct{}{}
					} else {
						createdPrice, err := db.CreatePrice(pricePaymentAccount, &zeni.Price{
							PriceGroupID:     targetGroup.ID,
							AmountMinor:      amountMinor,
							CurrencyCode:     currency,
							PaymentAccountID: priceAccountID,
						})
						if err != nil {
							return err
						}
						keptPriceIDs[createdPrice.ID] = struct{}{}
					}
				}

				// Soft-delete omitted prices in this group so stale lower-price tiers cannot be purchased.
				for _, existingPrice := range existingPrices {
					if _, kept := keptPriceIDs[existingPrice.ID]; !kept {
						hasUnissued, err := db.PriceHasUnissuedPaidOrders(existingPrice.ID)
						if err != nil {
							return err
						}
						if hasUnissued {
							return connect.NewError(
								connect.CodeFailedPrecondition,
								errors.New("cannot remove price with paid orders pending ticket issuance"),
							)
						}
						if err := db.DeletePrice(existingPrice.ID); err != nil {
							return err
						}
					}
				}
			}

			// Soft-delete omitted price groups (refusing while active holds or paid-but-unissued orders exist).
			for _, existingGroup := range priceGroups {
				if _, kept := keptGroupIDs[existingGroup.ID]; kept {
					continue
				}
				held, err := db.CountActiveTicketHolds(req.Msg.EventId, existingGroup.ID, nowUnix)
				if err != nil {
					return err
				}
				if held > 0 {
					return connect.NewError(
						connect.CodeFailedPrecondition,
						errors.New("cannot remove price group with active checkout holds"),
					)
				}
				hasUnissued, err := db.PriceGroupHasUnissuedPaidOrders(existingGroup.ID)
				if err != nil {
					return err
				}
				if hasUnissued {
					return connect.NewError(
						connect.CodeFailedPrecondition,
						errors.New("cannot remove price group with paid orders pending ticket issuance"),
					)
				}
				if err := db.DeletePriceGroup(existingGroup.ID); err != nil {
					return err
				}
			}
		} else {
			for _, group := range priceGroups {
				// FIXME: capacity should not be tied to the event capacity
				if err := db.UpdatePriceGroupCapacity(group.ID, req.Msg.Capacity); err != nil {
					return connect.NewError(connect.CodeFailedPrecondition, err)
				}
			}
		}

		return nil
	}); err != nil {
		return nil, err
	}

	if newCmt != nil && time.Now().Add(24*time.Hour).Before(evt.StartDate) && req.Msg.CommunityEmail && s.MailClient != nil {
		participantsIDS := make(map[string]bool)
		for _, participant := range participants {
			participantsIDS[participant.ID] = true
		}

		var authIDs []string
		for _, target := range targets {
			if target.IsTeam || target.AuthID == "" {
				continue
			}
			if !participantsIDS[target.ID] {
				authIDs = append(authIDs, target.AuthID)
			}
		}
		if len(authIDs) == 0 {
			return connect.NewResponse(&zenaov1.EditEventResponse{
				Id: req.Msg.EventId,
			}), nil
		}
		authTargets, err := s.Auth.GetUsersFromIDs(ctx, authIDs)
		if err != nil {
			return nil, err
		}

		htmlStr, text, err := communityNewEventMailContent(evt, newCmt)
		if err != nil {
			return nil, err
		}

		var requests []*resend.SendEmailRequest
		for _, authTarget := range authTargets {
			if authTarget.Email == "" {
				s.Logger.Error("edit-event", zap.String("target-id", authTarget.ID), zap.String("target-email", authTarget.Email), zap.Error(errors.New("target has no email")))
				continue
			}
			requests = append(requests, &resend.SendEmailRequest{
				From:    fmt.Sprintf("Zenao <%s>", s.MailSender),
				To:      []string{authTarget.Email},
				Subject: "New event by " + newCmt.DisplayName + "!",
				Html:    htmlStr,
				Text:    text,
			})
		}
		count := 0
		s.Logger.Info("send-community-new-event-emails", zap.Int("count", len(requests)))
		for i := 0; i < len(requests); i += 100 {
			batch := requests[i:min(i+100, len(requests))]
			if _, err := s.MailClient.Batch.SendWithContext(context.Background(), batch); err != nil {
				s.Logger.Error("send-community-new-event-emails", zap.Error(err), zap.Int("batch-size", len(batch)))
				continue
			}
			count += len(batch)
			s.Logger.Info("send-community-new-event-emails", zap.Int("already-sent-count", count), zap.Int("total", len(requests)))
		}

	}

	return connect.NewResponse(&zenaov1.EditEventResponse{
		Id: req.Msg.EventId,
	}), nil
}
