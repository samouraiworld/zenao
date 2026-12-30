package main

import (
	"context"

	"connectrpc.com/connect"
	"github.com/samouraiworld/zenao/backend/payment/zpstripe"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
)

// GetPricingPolicy returns the active platform fee policy for paid and free events.
func (s *ZenaoServer) GetPricingPolicy(
	ctx context.Context,
	req *connect.Request[zenaov1.GetPricingPolicyRequest],
) (*connect.Response[zenaov1.GetPricingPolicyResponse], error) {
	feeBps := s.PlatformFeeBps
	if feeBps > zpstripe.MaxPlatformFeeBps {
		feeBps = zpstripe.MaxPlatformFeeBps
	}

	return connect.NewResponse(&zenaov1.GetPricingPolicyResponse{
		PlatformFeeBps:      feeBps,
		PaidEventsEnabled:   s.PaidEventsEnabled,
		FreeEventsFeeBps:    0,
		SupportedCurrencies: zeni.ListSupportedStripeCurrencies(),
	}), nil
}
