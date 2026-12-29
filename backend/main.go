package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"connectrpc.com/connect"
	connectcors "connectrpc.com/cors"
	"github.com/gnolang/gno/tm2/pkg/commands"
	"github.com/resend/resend-go/v2"
	"github.com/rs/cors"
	"github.com/samouraiworld/zenao/backend/payment"
	"github.com/samouraiworld/zenao/backend/payment/zpstripe"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.uber.org/zap"
	"golang.org/x/time/rate"

	"github.com/samouraiworld/zenao/backend/czauth"
	"github.com/samouraiworld/zenao/backend/gzdb"
	"github.com/samouraiworld/zenao/backend/zenao/v1/zenaov1connect"
)

func main() {
	cmd := commands.NewCommand(
		commands.Metadata{
			ShortUsage: "<subcommand> [flags] [<arg>...]",
			LongHelp:   "zenao backend server and tools",
		},
		commands.NewEmptyConfig(),
		commands.HelpExec,
	)

	cmd.AddSubCommands(
		newStartCmd(),
		newFakegenCmd(),
		newMailCmd(),
		newPromoteUserCmd(),
		newE2EInfraCmd(),
		newGenticketCmd(),
		newGenPdfTicketCmd(),
		newConvertEvtToComCmd(),
		newCopyIPFSFilesCmd(),
		newHealthcheckCmd(),
	)

	cmd.Execute(context.Background(), os.Args[1:])
}

type config struct {
	appBaseURL          string
	allowedOrigins      string
	trustedProxies      string
	clientIPHeader      string
	rateLimitRPS        int
	rateLimitBurst      int
	clerkSecretKey      string
	clerkAuthParties    string
	bindAddr            string
	dbPath              string
	mailSender          string
	resendSecretKey     string
	discordtoken        string
	maintenance         bool
	freeTeamsBroadcast  bool
	stripeWebhookSecret string
	stripeSecretKey     string
	platformFeeBps      int
	paidEventsEnabled   bool
	fileStore           string
	ipfsAPIURL          string
	ipfsGatewayURL      string
	pinataJWT           string
	pinataGroup         string
	kuraAPIURL          string
	kuraAPIKey          string
}

func (conf *config) RegisterFlags(flset *flag.FlagSet) {
	flset.StringVar(&conf.appBaseURL, "app-base-url", "https://zenao.io/", "App base URL")
	flset.StringVar(&conf.allowedOrigins, "allowed-origins", "*", "CORS allowed origin")
	flset.StringVar(&conf.trustedProxies, "trusted-proxies", "", "Comma-separated trusted reverse-proxy IPs or CIDRs; empty ignores forwarded headers")
	flset.StringVar(&conf.clientIPHeader, "client-ip-header", clientIPHeaderXFF, "Authoritative proxy header when trusted-proxies is set (x-forwarded-for or x-real-ip)")
	flset.IntVar(&conf.rateLimitRPS, "rate-limit-rps", 10, "Per-IP ConnectRPC rate limit in requests per second (1-10000)")
	flset.IntVar(&conf.rateLimitBurst, "rate-limit-burst", 20, "Per-IP ConnectRPC rate limit burst capacity (1-10000)")
	flset.StringVar(&conf.clerkSecretKey, "clerk-secret-key", "", "Clerk secret key")
	flset.StringVar(&conf.clerkAuthParties, "clerk-authorized-parties", "", "Comma-separated allowed 'azp' claims (frontend origins); empty disables the check")
	flset.StringVar(&conf.bindAddr, "bind-addr", "localhost:4242", "Address to bind to")
	flset.StringVar(&conf.dbPath, "db", "dev.db", "DB, can be a file or a libsql dsn")
	flset.StringVar(&conf.mailSender, "mail-sender", "contact@mail.zenao.io", "Mail sender address")
	flset.StringVar(&conf.resendSecretKey, "resend-secret-key", "", "Resend secret key")
	flset.StringVar(&conf.discordtoken, "discord-token", "", "Discord Token")
	flset.BoolVar(&conf.maintenance, "maintenance", false, "Maintenance mode, disable all API calls except healthcheck")
	flset.BoolVar(&conf.freeTeamsBroadcast, "free-teams-broadcast", true, "Allow non-Pro organizers to create teams and send event broadcasts")
	flset.StringVar(&conf.stripeSecretKey, "stripe-secret-key", "", "Stripe secret key")
	flset.StringVar(&conf.stripeWebhookSecret, "stripe-webhook-secret", "", "Stripe webhook signing secret")
	flset.IntVar(&conf.platformFeeBps, "platform-fee-bps", 0, "Platform commission in basis points (0-1000)")
	flset.BoolVar(&conf.paidEventsEnabled, "paid-events", false, "Enable paid events feature")
	flset.StringVar(&conf.fileStore, "file-store", fileStoreKubo, "Where uploaded files are stored: kubo, kura or pinata")
	flset.StringVar(&conf.ipfsAPIURL, "ipfs-api-url", defaultIPFSAPIURL, "kubo RPC API URL, never exposed publicly (file-store kubo)")
	flset.StringVar(&conf.ipfsGatewayURL, "ipfs-gateway-url", defaultIPFSGatewayURL, "Public IPFS gateway URL used to render ipfs:// URIs")
	flset.StringVar(&conf.pinataJWT, "pinata-jwt", "", "Pinata API JWT (file-store pinata)")
	flset.StringVar(&conf.pinataGroup, "pinata-group", "", "Optional Pinata group ID (file-store pinata)")
	flset.StringVar(&conf.kuraAPIURL, "kura-api-url", defaultKuraAPIURL, "Kura API URL (file-store kura)")
}

var conf config

func newStartCmd() *commands.Command {
	return commands.NewCommand(
		commands.Metadata{
			Name:       "start",
			ShortUsage: "start",
			ShortHelp:  "start the server",
		},
		&conf,
		func(ctx context.Context, args []string) error {
			return execStart(ctx)
		},
	)
}

func injectStartEnv() error {
	mappings := map[string]*string{
		"ZENAO_APP_BASE_URL":             &conf.appBaseURL,
		"ZENAO_RESEND_SECRET_KEY":        &conf.resendSecretKey,
		"ZENAO_CLERK_SECRET_KEY":         &conf.clerkSecretKey,
		"ZENAO_CLERK_AUTHORIZED_PARTIES": &conf.clerkAuthParties,
		"ZENAO_DB":                       &conf.dbPath,
		"ZENAO_ALLOWED_ORIGINS":          &conf.allowedOrigins,
		"ZENAO_TRUSTED_PROXIES":          &conf.trustedProxies,
		"ZENAO_CLIENT_IP_HEADER":         &conf.clientIPHeader,
		"ZENAO_MAIL_SENDER":              &conf.mailSender,
		"DISCORD_TOKEN":                  &conf.discordtoken,
		"ZENAO_STRIPE_WEBHOOK_SECRET":    &conf.stripeWebhookSecret,
		"ZENAO_STRIPE_SECRET_KEY":        &conf.stripeSecretKey,
		"ZENAO_FILE_STORE":               &conf.fileStore,
		"ZENAO_IPFS_API_URL":             &conf.ipfsAPIURL,
		"ZENAO_IPFS_GATEWAY_URL":         &conf.ipfsGatewayURL,
		"ZENAO_PINATA_JWT":               &conf.pinataJWT,
		"ZENAO_PINATA_GROUP":             &conf.pinataGroup,
		"ZENAO_KURA_API_URL":             &conf.kuraAPIURL,
		"ZENAO_KURA_API_KEY":             &conf.kuraAPIKey, // env only: no flag, so the key stays out of argv
	}

	for key, ps := range mappings {
		val := os.Getenv(key)
		if val != "" {
			*ps = val
		}
	}

	// Bool env vars
	if val := os.Getenv("ZENAO_PAID_EVENTS_ENABLED"); val == "true" || val == "1" {
		conf.paidEventsEnabled = true
	}

	if val := strings.TrimSpace(os.Getenv("ZENAO_FREE_TEAMS_BROADCAST")); val != "" {
		switch strings.ToLower(val) {
		case "true", "1":
			conf.freeTeamsBroadcast = true
		case "false", "0":
			conf.freeTeamsBroadcast = false
		default:
			return fmt.Errorf("invalid ZENAO_FREE_TEAMS_BROADCAST %q", val)
		}
	}

	if val := strings.TrimSpace(os.Getenv("ZENAO_PLATFORM_FEE_BPS")); val != "" {
		parsed, err := strconv.Atoi(val)
		if err != nil {
			return fmt.Errorf("invalid ZENAO_PLATFORM_FEE_BPS %q: %w", val, err)
		}
		conf.platformFeeBps = parsed
	}
	if conf.platformFeeBps < 0 || conf.platformFeeBps > zpstripe.MaxPlatformFeeBps {
		return fmt.Errorf("platform fee bps must be between 0 and %d, got %d", zpstripe.MaxPlatformFeeBps, conf.platformFeeBps)
	}

	const maxRateLimitSetting = 10000
	for _, limitConf := range []struct {
		envKey string
		label  string
		target *int
	}{
		{envKey: "ZENAO_RATE_LIMIT_RPS", label: "rate limit rps", target: &conf.rateLimitRPS},
		{envKey: "ZENAO_RATE_LIMIT_BURST", label: "rate limit burst", target: &conf.rateLimitBurst},
	} {
		if val := strings.TrimSpace(os.Getenv(limitConf.envKey)); val != "" {
			parsed, err := strconv.Atoi(val)
			if err != nil {
				return fmt.Errorf("invalid %s %q: %w", limitConf.envKey, val, err)
			}
			*limitConf.target = parsed
		}
		if *limitConf.target < 1 || *limitConf.target > maxRateLimitSetting {
			return fmt.Errorf("%s must be between 1 and %d, got %d", limitConf.label, maxRateLimitSetting, *limitConf.target)
		}
	}
	return nil
}

func execStart(ctx context.Context) (retErr error) {
	logger, err := zap.NewDevelopment()
	if err != nil {
		return err
	}

	if err := injectStartEnv(); err != nil {
		return err
	}

	otelShutdown, err := setupOTelSDK(ctx)
	if err != nil {
		return fmt.Errorf("setup otel: %w", err)
	}
	defer func() {
		otelCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		retErr = errors.Join(retErr, otelShutdown(otelCtx))
	}()

	auth, err := czauth.SetupAuth(conf.clerkSecretKey, logger,
		czauth.WithAuthorizedParties(strings.Split(conf.clerkAuthParties, ",")...))
	if err != nil {
		return err
	}

	db, err := gzdb.SetupDB(conf.dbPath)
	if err != nil {
		return err
	}

	err = RegisterMultiAddrProtocols()
	if err != nil {
		return err
	}

	mux := http.NewServeMux()

	mailClient := (*resend.Client)(nil)
	if conf.resendSecretKey != "" {
		logger.Info("resend mail client initialized")
		mailHTTPClient := &http.Client{
			Timeout:   time.Minute,
			Transport: otelhttp.NewTransport(http.DefaultTransport),
		}
		mailClient = resend.NewCustomClient(mailHTTPClient, conf.resendSecretKey)
	}

	zenao := &ZenaoServer{
		Logger:              logger,
		Auth:                auth,
		DB:                  db,
		AppBaseURL:          conf.appBaseURL,
		MailClient:          mailClient,
		MailSender:          conf.mailSender,
		DiscordToken:        conf.discordtoken,
		Maintenance:         conf.maintenance,
		FreeTeamsBroadcast:  conf.freeTeamsBroadcast,
		StripeSecretKey:     conf.stripeSecretKey,
		StripeWebhookSecret: conf.stripeWebhookSecret,
		PaidEventsEnabled:   conf.paidEventsEnabled,
		PlatformFeeBps:      uint32(conf.platformFeeBps),
		PaymentProviders:    map[string]payment.Payment{},
	}

	if conf.stripeSecretKey != "" {
		stripePaymentProvider := zpstripe.NewStripeWithFee(conf.stripeSecretKey, conf.platformFeeBps)
		zenao.PaymentProviders[stripePaymentProvider.PlatformType()] = stripePaymentProvider
	}

	allowedOrigins := strings.Split(conf.allowedOrigins, ",")

	trustedProxies, err := parseTrustedProxies(conf.trustedProxies)
	if err != nil {
		return fmt.Errorf("invalid trusted proxies: %w", err)
	}
	clientIPHeader, err := validateClientIPHeader(conf.clientIPHeader)
	if err != nil {
		return fmt.Errorf("invalid client IP header: %w", err)
	}
	zenao.TrustedProxies = trustedProxies
	zenao.ClientIPHeader = clientIPHeader

	// Per-IP rate limiter (default 10 req/s, burst 20, entries expire after 5 minutes; enforced before auth lookup)
	rateLimiter := NewRateLimiter(rate.Limit(conf.rateLimitRPS), conf.rateLimitBurst, 5*time.Minute)
	defer rateLimiter.Close()

	path, handler := zenaov1connect.NewZenaoServiceHandler(zenao,
		connect.WithReadMaxBytes(maxRequestBodyBytes),
		connect.WithInterceptors(
			NewLoggingInterceptor(logger),
			NewMaintenanceInterceptor(conf.maintenance),
		),
	)
	mux.Handle("POST /webhooks/stripe", http.MaxBytesHandler(http.HandlerFunc(zenao.handleStripeWebhook), maxRequestBodyBytes))
	mux.Handle(path, http.MaxBytesHandler(middlewares(handler,
		withTracing(),
		withConnectCORS(allowedOrigins...),
		withConnectRateLimit(rateLimiter, trustedProxies, clientIPHeader),
		auth.WithAuth(),
	), maxRequestBodyBytes))

	if err := setIPFSGatewayURL(conf.ipfsGatewayURL); err != nil {
		return err
	}
	if mailClient != nil && !isPublicHTTPSURL(ipfsGatewayURL) {
		logger.Warn("mails are enabled but the IPFS gateway URL is not a public https URL: mail and ticket images will not load; set ZENAO_IPFS_GATEWAY_URL",
			zap.String("ipfs-gateway-url", ipfsGatewayURL))
	}

	fileStore, err := newFileStore(conf.fileStore, conf.ipfsAPIURL, conf.pinataJWT, conf.pinataGroup, conf.kuraAPIURL, conf.kuraAPIKey)
	if err != nil {
		return err
	}
	logger.Info("file store initialized", zap.String("kind", conf.fileStore))
	uploadIPRateLimiter := NewRateLimiter(2, 10, 5*time.Minute)
	defer uploadIPRateLimiter.Close()
	mux.Handle(uploadFilePath, middlewares(newUploadFileHandler(logger, auth, fileStore, conf.maintenance),
		withTracing(),
		withConnectCORS(allowedOrigins...),
		withHTTPRateLimit(uploadIPRateLimiter, trustedProxies, clientIPHeader),
		auth.WithAuth(),
	))

	sigCtx, stopSignals := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	var bgWG sync.WaitGroup
	outboxCtx, cancelOutbox := context.WithCancel(sigCtx)
	defer cancelOutbox()
	if !conf.maintenance && mailClient != nil {
		bgWG.Add(1)
		go func() {
			defer bgWG.Done()
			zenao.StartOrderEmailOutboxWorker(outboxCtx)
		}()
	}

	ln, err := net.Listen("tcp", conf.bindAddr)
	if err != nil {
		cancelOutbox()
		bgWG.Wait()
		return err
	}

	logger.Info("Starting server", zap.String("addr", ln.Addr().String()))

	srv := newHTTPServer(conf.bindAddr, mux)
	return serveWithGracefulShutdown(
		sigCtx,
		srv,
		ln,
		logger,
		gracefulShutdownTimeout,
		cancelOutbox,
		bgWG.Wait,
	)
}

const (
	maxRequestBodyBytes     = 4 << 20
	gracefulShutdownTimeout = 15 * time.Second
)

func serveWithGracefulShutdown(
	ctx context.Context,
	srv *http.Server,
	ln net.Listener,
	logger *zap.Logger,
	shutdownTimeout time.Duration,
	cancelWorkers func(),
	waitWorkers func(),
) error {
	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(ln)
	}()

	select {
	case err := <-errCh:
		if cancelWorkers != nil {
			cancelWorkers()
		}
		if waitWorkers != nil {
			waitWorkers()
		}
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		if logger != nil {
			logger.Info("Shutting down server gracefully", zap.Duration("timeout", shutdownTimeout))
		}
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()

		shutdownErr := srv.Shutdown(shutdownCtx)
		if cancelWorkers != nil {
			cancelWorkers()
		}

		serveErr := <-errCh
		if errors.Is(serveErr, http.ErrServerClosed) {
			serveErr = nil
		}

		if waitWorkers != nil {
			workersDone := make(chan struct{})
			go func() {
				waitWorkers()
				close(workersDone)
			}()
			select {
			case <-workersDone:
			case <-shutdownCtx.Done():
				if logger != nil {
					logger.Warn("Timed out waiting for background workers to drain")
				}
				shutdownErr = errors.Join(shutdownErr, shutdownCtx.Err())
			}
		}

		return errors.Join(shutdownErr, serveErr)
	}
}

// newHTTPServer builds the API server with timeouts so slow or idle clients
// cannot hold connections (and goroutines) open indefinitely.
func newHTTPServer(addr string, handler http.Handler) *http.Server {
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	// Serve unencrypted HTTP/2 alongside HTTP/1.1 behind the TLS-terminating reverse proxy.
	protocols.SetUnencryptedHTTP2(true)

	return &http.Server{
		Addr: addr,
		// Cap request body sizes before HTTP parsing/buffering; /files enforces
		// its own multipart cap within maxUploadRequestSize, while RPC/webhook
		// handlers remain capped at maxRequestBodyBytes.
		Handler:           http.MaxBytesHandler(handler, maxUploadRequestSize),
		Protocols:         protocols,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      5 * time.Minute,
		IdleTimeout:       120 * time.Second,
	}
}

func middlewares(base http.Handler, ms ...func(http.Handler) http.Handler) http.Handler {
	res := base
	rms := ms[:]
	slices.Reverse(rms)
	for _, m := range rms {
		res = m(res)
	}
	return res
}

func withConnectCORS(allowedOrigins ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		middleware := cors.New(cors.Options{
			AllowedOrigins: allowedOrigins,
			AllowedMethods: connectcors.AllowedMethods(),
			AllowedHeaders: append(connectcors.AllowedHeaders(), "Authorization", "X-Team-Id"),
			ExposedHeaders: connectcors.ExposedHeaders(),
		})
		return middleware.Handler(next)
	}
}

func NewMaintenanceInterceptor(maintenance bool) connect.UnaryInterceptorFunc {
	interceptor := func(next connect.UnaryFunc) connect.UnaryFunc {
		return connect.UnaryFunc(func(
			ctx context.Context,
			req connect.AnyRequest,
		) (connect.AnyResponse, error) {
			if maintenance && req.Spec().Procedure != "/zenao.v1.ZenaoService/Health" {
				return nil, connect.NewError(connect.CodeUnavailable, errors.New("service is under maintenance, try again in few minutes..."))
			}
			return next(ctx, req)
		})
	}
	return connect.UnaryInterceptorFunc(interceptor)
}

func NewLoggingInterceptor(logger *zap.Logger) connect.UnaryInterceptorFunc {
	interceptor := func(next connect.UnaryFunc) connect.UnaryFunc {
		return connect.UnaryFunc(func(
			ctx context.Context,
			req connect.AnyRequest,
		) (connect.AnyResponse, error) {
			// Log procedure and peer only — never log request payloads
			// which may contain passwords, emails, or payment data
			logger.Info(req.Spec().Procedure, zap.Any("peer", req.Peer()))
			res, err := next(ctx, req)
			if err != nil {
				logger.Error(req.Spec().Procedure, zap.Any("peer", req.Peer()), zap.Error(err))
			}
			return res, err
		})
	}
	return connect.UnaryInterceptorFunc(interceptor)
}
