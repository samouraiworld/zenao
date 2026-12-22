package main

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/samouraiworld/zenao/backend/payment/zpstripe"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/stretchr/testify/require"
)

func TestGetPricingPolicy(t *testing.T) {
	t.Run("default fee and paid events flag", func(t *testing.T) {
		srv := &ZenaoServer{
			PaidEventsEnabled: true,
			PlatformFeeBps:    350,
		}
		resp, err := srv.GetPricingPolicy(context.Background(), connect.NewRequest(&zenaov1.GetPricingPolicyRequest{}))
		require.NoError(t, err)
		require.Equal(t, uint32(350), resp.Msg.PlatformFeeBps)
		require.True(t, resp.Msg.PaidEventsEnabled)
		require.Equal(t, uint32(0), resp.Msg.FreeEventsFeeBps)
		require.ElementsMatch(t, zeni.ListSupportedStripeCurrencies(), resp.Msg.SupportedCurrencies)
	})

	t.Run("clamps excessive platform fee to max", func(t *testing.T) {
		srv := &ZenaoServer{
			PaidEventsEnabled: false,
			PlatformFeeBps:    zpstripe.MaxPlatformFeeBps + 500,
		}
		resp, err := srv.GetPricingPolicy(context.Background(), connect.NewRequest(&zenaov1.GetPricingPolicyRequest{}))
		require.NoError(t, err)
		require.Equal(t, uint32(zpstripe.MaxPlatformFeeBps), resp.Msg.PlatformFeeBps)
		require.False(t, resp.Msg.PaidEventsEnabled)
		require.Equal(t, uint32(0), resp.Msg.FreeEventsFeeBps)
	})
}
