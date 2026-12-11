package main

import (
	"context"

	"connectrpc.com/connect"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
)

const (
	// defaultListEventsLimit is used when the client does not specify a limit.
	defaultListEventsLimit = 20
	// maxListEventsLimit caps the page size so a single request cannot load
	// the whole events table.
	maxListEventsLimit = 100
)

// clampListEventsLimit normalizes the client page size: zero falls back to the
// default and anything above the cap is clamped to it.
func clampListEventsLimit(limit uint32) int {
	switch {
	case limit == 0:
		return defaultListEventsLimit
	case limit > maxListEventsLimit:
		return maxListEventsLimit
	default:
		return int(limit)
	}
}

func (s *ZenaoServer) ListEvents(ctx context.Context, req *connect.Request[zenaov1.ListEventsRequest]) (*connect.Response[zenaov1.ListEventsResponse], error) {
	var infos []*zenaov1.EventInfo

	// Extract location filter parameters
	var locFilter *zeni.LocationFilter
	if req.Msg.LocationFilter != nil {
		locFilter = &zeni.LocationFilter{
			Lat:      req.Msg.LocationFilter.Lat,
			Lng:      req.Msg.LocationFilter.Lng,
			RadiusKm: req.Msg.LocationFilter.RadiusKm,
		}
	}

	limit := clampListEventsLimit(req.Msg.Limit)
	offset := int(req.Msg.Offset)

	if err := s.DB.TxWithSpan(ctx, "ListEvents", func(tx zeni.DB) error {
		// Public listings only ever expose discoverable events; ignore any broader
		// caller-supplied filter so unlisted events cannot be enumerated.
		evts, err := tx.ListEvents(limit, offset, req.Msg.From, req.Msg.To, zenaov1.DiscoverableFilter_DISCOVERABLE_FILTER_DISCOVERABLE, locFilter)
		if err != nil {
			return err
		}
		if len(evts) == 0 {
			return nil
		}

		ids := make([]string, 0, len(evts))
		for _, evt := range evts {
			ids = append(ids, evt.ID)
		}
		stats, err := tx.GetEventsListStats(ids)
		if err != nil {
			return err
		}

		infos = make([]*zenaov1.EventInfo, 0, len(evts))
		for _, evt := range evts {
			st := stats[evt.ID]
			if st == nil {
				st = &zeni.EventListStats{}
			}
			info := &zenaov1.EventInfo{
				Id:           evt.ID,
				Title:        evt.Title,
				Description:  evt.Description,
				ImageUri:     evt.ImageURI,
				Organizers:   st.OrganizerIDs,
				Gatekeepers:  st.GatekeeperIDs,
				StartDate:    evt.StartDate.Unix(),
				EndDate:      evt.EndDate.Unix(),
				Capacity:     evt.Capacity,
				Location:     evt.Location,
				Timezone:     optionalEventTimezone(evt.IANATimezone),
				Participants: st.Participants,
				CheckedIn:    st.CheckedIn,
				Discoverable: evt.Discoverable,
			}
			if err := applyEventPrivacy(info, evt.PasswordHash, false); err != nil {
				return err
			}
			infos = append(infos, info)
		}
		return nil
	}); err != nil {
		return nil, err
	}

	return connect.NewResponse(&zenaov1.ListEventsResponse{Events: infos}), nil
}
