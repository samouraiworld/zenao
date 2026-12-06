package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zenao/v1/zenaov1connect"
	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/samouraiworld/zenao/backend/ztesting"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type failingPingDB struct {
	zeni.DB
	pings int
}

func (d *failingPingDB) Ping(ctx context.Context) error {
	d.pings++
	return errors.New("db down")
}

func TestHealthChecksDatabase(t *testing.T) {
	db, _ := ztesting.SetupTestDB(t)

	ok := &ZenaoServer{Logger: zap.NewNop(), DB: db}
	resp, err := ok.Health(context.Background(), connect.NewRequest(&zenaov1.HealthRequest{}))
	require.NoError(t, err)
	require.False(t, resp.Msg.Maintenance)

	down := &failingPingDB{DB: db}
	broken := &ZenaoServer{Logger: zap.NewNop(), DB: down}
	_, err = broken.Health(context.Background(), connect.NewRequest(&zenaov1.HealthRequest{}))
	require.Error(t, err)
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
	require.Equal(t, 1, down.pings)

	// Maintenance mode reports maintenance without touching the database.
	maint := &ZenaoServer{Logger: zap.NewNop(), DB: down, Maintenance: true}
	resp, err = maint.Health(context.Background(), connect.NewRequest(&zenaov1.HealthRequest{}))
	require.NoError(t, err)
	require.True(t, resp.Msg.Maintenance)
	require.Equal(t, 1, down.pings)
}

func TestHealthcheckCommand(t *testing.T) {
	db, _ := ztesting.SetupTestDB(t)

	serve := func(s *ZenaoServer) string {
		path, handler := zenaov1connect.NewZenaoServiceHandler(s)
		mux := http.NewServeMux()
		mux.Handle(path, handler)
		srv := httptest.NewServer(mux)
		t.Cleanup(srv.Close)
		return strings.TrimPrefix(srv.URL, "http://")
	}

	healthy := serve(&ZenaoServer{Logger: zap.NewNop(), DB: db})
	require.NoError(t, execHealthcheck(context.Background(), &healthcheckConfig{addr: healthy, timeout: 5 * time.Second}))

	unhealthy := serve(&ZenaoServer{Logger: zap.NewNop(), DB: &failingPingDB{DB: db}})
	require.Error(t, execHealthcheck(context.Background(), &healthcheckConfig{addr: unhealthy, timeout: 5 * time.Second}))

	require.Error(t, execHealthcheck(context.Background(), &healthcheckConfig{addr: "127.0.0.1:1", timeout: time.Second}))
}

func TestNewHTTPServerTimeouts(t *testing.T) {
	srv := newHTTPServer("127.0.0.1:0", http.NewServeMux())
	require.Equal(t, 10*time.Second, srv.ReadHeaderTimeout)
	require.Equal(t, 30*time.Second, srv.ReadTimeout)
	require.Equal(t, 60*time.Second, srv.WriteTimeout)
	require.Equal(t, 120*time.Second, srv.IdleTimeout)
}
