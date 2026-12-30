package webhook

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestDiscordWebhookPayloadTimeoutAndSecretRedaction(t *testing.T) {
	require.Equal(t, 10*time.Second, discordHTTPClient.Timeout)

	const secretToken = "123456789/super-secret-discord-token"

	t.Run("sets allowed_mentions parse empty array", func(t *testing.T) {
		var captured map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(raw, &captured))
			w.WriteHeader(http.StatusNoContent)
		}))
		defer srv.Close()

		prevBase := discordWebhookBaseURL
		prevClient := discordHTTPClient
		discordWebhookBaseURL = srv.URL
		discordHTTPClient = srv.Client()
		t.Cleanup(func() {
			discordWebhookBaseURL = prevBase
			discordHTTPClient = prevClient
		})

		err := SendDiscordWebhook(zap.NewNop(), secretToken, "@everyone Party", "2026-01-01", "2026-01-02", "Paris", "https://zenao.io/event/1")
		require.NoError(t, err)
		require.Contains(t, captured, "allowed_mentions")
		am, ok := captured["allowed_mentions"].(map[string]any)
		require.True(t, ok)
		parseList, ok := am["parse"].([]any)
		require.True(t, ok)
		require.Empty(t, parseList)
	})

	t.Run("redacts webhook URL and token from transport and HTTP errors", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("upstream echoed token " + secretToken))
		}))
		prevBase := discordWebhookBaseURL
		prevClient := discordHTTPClient
		discordWebhookBaseURL = srv.URL
		discordHTTPClient = srv.Client()
		t.Cleanup(func() {
			discordWebhookBaseURL = prevBase
			discordHTTPClient = prevClient
		})

		err := SendDiscordWebhook(zap.NewNop(), secretToken, "Event", "2026-01-01", "2026-01-02", "Paris", "https://zenao.io/event/1")
		require.Error(t, err)
		require.NotContains(t, err.Error(), secretToken)
		require.NotContains(t, err.Error(), srv.URL)

		// Now close the server so Do returns a *url.Error containing the full webhook URL.
		srv.Close()
		err = SendDiscordWebhook(zap.NewNop(), secretToken, "Event", "2026-01-01", "2026-01-02", "Paris", "https://zenao.io/event/1")
		require.Error(t, err)
		require.NotContains(t, err.Error(), secretToken)
		require.NotContains(t, err.Error(), srv.URL)
	})
}
