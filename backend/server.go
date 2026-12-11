package main

import (
	"net/netip"
	"sync"
	"time"

	"github.com/resend/resend-go/v2"
	"github.com/samouraiworld/zenao/backend/payment"
	"github.com/samouraiworld/zenao/backend/zeni"
	"go.uber.org/zap"
)

type ZenaoServer struct {
	AppBaseURL              string
	Logger                  *zap.Logger
	Auth                    zeni.Auth
	DB                      zeni.DB
	MailClient              *resend.Client
	MailSender              string
	DiscordToken            string
	Maintenance             bool
	FreeTeamsBroadcast      bool
	StripeWebhookSecret     string
	StripeSecretKey         string
	StripeOnboardingGateway stripeOnboardingGateway
	StripeOnboardingClock   func() time.Time
	PaidEventsEnabled       bool
	PlatformFeeBps          uint32
	PaymentProviders        map[string]payment.Payment

	broadcastMu            sync.Mutex
	broadcastCooldown      map[string]time.Time
	broadcastNow           func() time.Time
	maxBroadcastRecipients int

	passwordRateLimiterOnce sync.Once
	passwordRateLimiter     *RateLimiter
	TrustedProxies          []netip.Prefix
	ClientIPHeader          string
}
