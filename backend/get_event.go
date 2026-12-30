package main

import (
	"context"
	"sort"
	"strconv"

	"connectrpc.com/connect"
	"github.com/samouraiworld/zenao/backend/mapsl"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
)

func (s *ZenaoServer) GetEvent(ctx context.Context, req *connect.Request[zenaov1.GetEventRequest]) (*connect.Response[zenaov1.GetEventResponse], error) {
	parsedID, err := parsePositiveEventID(req.Msg.EventId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	eventID := strconv.FormatUint(parsedID, 10)
	if req.Msg.Password != "" {
		if err := validatePasswordLength(req.Msg.Password); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
	}

	var (
		evt          *zeni.Event
		organizers   []*zeni.User
		gatekeepers  []*zeni.User
		participants uint32
		checkedIn    uint32
		priceGroups  []*zeni.PriceGroup
		unlocked     bool
	)

	if err := s.DB.TxWithSpan(ctx, "GetEvent", func(tx zeni.DB) error {
		var err error
		evt, err = tx.GetEvent(eventID)
		if err != nil {
			return err
		}
		organizers, err = tx.GetOrgUsersWithRoles(zeni.EntityTypeEvent, eventID, []string{zeni.RoleOrganizer})
		if err != nil {
			return err
		}
		gatekeepers, err = tx.GetOrgUsersWithRoles(zeni.EntityTypeEvent, eventID, []string{zeni.RoleGatekeeper})
		if err != nil {
			return err
		}
		participants, err = tx.CountEntities(zeni.EntityTypeEvent, eventID, zeni.EntityTypeUser, zeni.RoleParticipant)
		if err != nil {
			return err
		}
		checkedIn, err = tx.CountCheckedIn(eventID)
		if err != nil {
			return err
		}

		groups, err := tx.GetPriceGroupsByEvent(eventID)
		if err != nil {
			return err
		}
		priceGroups = groups

		return nil
	}); err != nil {
		return nil, err
	}

	if evt.PasswordHash != "" {
		if s.Auth != nil {
			if actor, actorErr := s.GetActor(ctx, req.Header()); actorErr == nil && actor != nil {
				if err := s.DB.TxWithSpan(ctx, "GetEventMemberCheck", func(tx zeni.DB) error {
					roles, err := tx.EntityRoles(zeni.EntityTypeUser, actor.ID(), zeni.EntityTypeEvent, eventID)
					if err != nil {
						return err
					}
					if len(roles) > 0 {
						unlocked = true
					}
					return nil
				}); err != nil {
					return nil, err
				}
			}
		}
		if !unlocked && req.Msg.Password != "" {
			valid, err := s.verifyEventPassword(ctx, req.Header(), req.Peer().Addr, evt.ID, evt.PasswordHash, req.Msg.Password)
			if err != nil {
				return nil, err
			}
			unlocked = valid
		}
	}

	orgIDs := mapsl.Map(organizers, func(u *zeni.User) string {
		return u.ID
	})

	gkpIDs := mapsl.Map(gatekeepers, func(u *zeni.User) string {
		return u.ID
	})

	info := zenaov1.EventInfo{
		Id:           evt.ID,
		Title:        evt.Title,
		Description:  evt.Description,
		ImageUri:     evt.ImageURI,
		Organizers:   orgIDs,
		Gatekeepers:  gkpIDs,
		StartDate:    evt.StartDate.Unix(),
		EndDate:      evt.EndDate.Unix(),
		Capacity:     evt.Capacity,
		Location:     evt.Location,
		Timezone:     optionalEventTimezone(evt.IANATimezone),
		Participants: participants,
		CheckedIn:    checkedIn,
		Discoverable: evt.Discoverable,
	}
	if err := applyEventPrivacy(&info, evt.PasswordHash, unlocked); err != nil {
		return nil, err
	}
	if len(priceGroups) > 0 {
		info.PricesGroups = make([]*zenaov1.EventPriceGroup, 0, len(priceGroups))
		for _, group := range priceGroups {
			groupPrices := group.Prices
			sort.Slice(groupPrices, func(i, j int) bool {
				if groupPrices[i].AmountMinor == groupPrices[j].AmountMinor {
					return groupPrices[i].CurrencyCode < groupPrices[j].CurrencyCode
				}
				return groupPrices[i].AmountMinor < groupPrices[j].AmountMinor
			})

			eventGroup := &zenaov1.EventPriceGroup{
				Id:   group.ID,
				Name: "",
			}
			if len(groupPrices) > 0 {
				eventGroup.Prices = make([]*zenaov1.EventPrice, 0, len(groupPrices))
				for _, price := range groupPrices {
					eventPrice := &zenaov1.EventPrice{
						AmountMinor:      price.AmountMinor,
						CurrencyCode:     price.CurrencyCode,
						PaymentAccountId: price.PaymentAccountID,
						Id:               price.ID,
					}
					if price.PaymentAccount != nil {
						eventPrice.PaymentAccountType = price.PaymentAccount.PlatformType
					}
					eventGroup.Prices = append(eventGroup.Prices, eventPrice)
				}
			}
			info.PricesGroups = append(info.PricesGroups, eventGroup)
		}
	}

	return connect.NewResponse(&zenaov1.GetEventResponse{Event: &info}), nil
}
