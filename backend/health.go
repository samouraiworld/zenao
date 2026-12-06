package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"time"

	"connectrpc.com/connect"
	"github.com/gnolang/gno/tm2/pkg/commands"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zenao/v1/zenaov1connect"
	"go.uber.org/zap"
)

// healthDBTimeout bounds the database readiness probe so a stuck database
// makes the health check fail fast instead of hanging.
const healthDBTimeout = 2 * time.Second

func (s *ZenaoServer) Health(
	ctx context.Context,
	req *connect.Request[zenaov1.HealthRequest],
) (*connect.Response[zenaov1.HealthResponse], error) {
	// In maintenance mode the database may be intentionally unavailable
	// (e.g. during migrations); report maintenance instead of failing.
	if !s.Maintenance && s.DB != nil {
		pingCtx, cancel := context.WithTimeout(ctx, healthDBTimeout)
		defer cancel()
		if err := s.DB.Ping(pingCtx); err != nil {
			if s.Logger != nil {
				s.Logger.Error("health-db-ping-failed", zap.Error(err))
			}
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("database unavailable"))
		}
	}

	return connect.NewResponse(&zenaov1.HealthResponse{
		Maintenance: s.Maintenance,
	}), nil
}

type healthcheckConfig struct {
	addr    string
	timeout time.Duration
}

func (conf *healthcheckConfig) RegisterFlags(flset *flag.FlagSet) {
	flset.StringVar(&conf.addr, "addr", "127.0.0.1:4242", "Address of the running backend")
	flset.DurationVar(&conf.timeout, "timeout", 5*time.Second, "Request timeout")
}

// newHealthcheckCmd provides a dependency-free probe for container health
// checks (the runtime image ships no curl/wget).
func newHealthcheckCmd() *commands.Command {
	var conf healthcheckConfig
	return commands.NewCommand(
		commands.Metadata{
			Name:       "healthcheck",
			ShortUsage: "healthcheck [flags]",
			ShortHelp:  "call the Health RPC of a running backend and exit non-zero if unhealthy",
		},
		&conf,
		func(ctx context.Context, args []string) error {
			return execHealthcheck(ctx, &conf)
		},
	)
}

func execHealthcheck(ctx context.Context, conf *healthcheckConfig) error {
	ctx, cancel := context.WithTimeout(ctx, conf.timeout)
	defer cancel()

	url := "http://" + conf.addr + zenaov1connect.ZenaoServiceHealthProcedure
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader([]byte("{}")))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("health request: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unhealthy: status %d: %s", resp.StatusCode, bytes.TrimSpace(body))
	}
	return nil
}
