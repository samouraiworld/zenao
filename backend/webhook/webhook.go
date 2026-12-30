package webhook

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/samouraiworld/zenao/backend/zeni"
	"go.uber.org/zap"
)

const discordWebhookTimeout = 10 * time.Second

var (
	discordWebhookBaseURL = "https://discord.com/api/webhooks"
	discordHTTPClient     = &http.Client{Timeout: discordWebhookTimeout}
)

type discordWebhook struct {
	Content         string         `json:"content"`
	AllowedMentions map[string]any `json:"allowed_mentions"`
}

func redactWebhookSecret(msg, token, webhookURL string) string {
	if webhookURL != "" {
		msg = strings.ReplaceAll(msg, webhookURL, "[REDACTED_WEBHOOK_URL]")
	}
	if token != "" {
		msg = strings.ReplaceAll(msg, token, "[REDACTED]")
	}
	return msg
}

func sanitizeWebhookError(err error, token, webhookURL string) error {
	if err == nil {
		return nil
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Err != nil {
		return fmt.Errorf("discord webhook request failed: %s", redactWebhookSecret(urlErr.Err.Error(), token, webhookURL))
	}
	return errors.New(redactWebhookSecret(err.Error(), token, webhookURL))
}

func SendDiscordWebhook(logger *zap.Logger, token, eventName, eventStart, eventEnd, eventLocation, eventURL string) error {
	webhookURL := fmt.Sprintf("%s/%s", strings.TrimRight(discordWebhookBaseURL, "/"), token)

	message := fmt.Sprintf(
		"🎉 **News Event Zenao !** 🎉\n"+
			"**Nom :** %s\n"+
			"**Start Date :** %s\n"+
			"**End Date :** %s\n"+
			"**Location :** %s\n"+
			"🔗 **Détails :** [Voir l'événement](%s)",
		eventName, eventStart, eventEnd, eventLocation, eventURL,
	)

	payload := discordWebhook{
		Content: message,
		AllowedMentions: map[string]any{
			"parse": []string{},
		},
	}
	jsonData, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	req, err := http.NewRequest(http.MethodPost, webhookURL, bytes.NewReader(jsonData))
	if err != nil {
		return sanitizeWebhookError(err, token, webhookURL)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := discordHTTPClient.Do(req)
	if err != nil {
		return sanitizeWebhookError(err, token, webhookURL)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("error sending webhook: %s - %s", resp.Status, redactWebhookSecret(string(body), token, webhookURL))
	}

	logger.Info("Message successfully sent on Discord.!")
	return nil
}

// ShouldSendDiscordAnnouncement returns true only when a webhook token is configured
// and the event is public/unlisted-safe (discoverable and not password-guarded).
func ShouldSendDiscordAnnouncement(token string, evt *zeni.Event) bool {
	return token != "" && evt != nil && evt.PasswordHash == "" && evt.Discoverable
}

func TrySendDiscordMessage(logger *zap.Logger, token string, evt *zeni.Event) {
	if !ShouldSendDiscordAnnouncement(token, evt) {
		return
	}

	locationStr, err := zeni.LocationToString(evt.Location)
	if err != nil {
		logger.Error("Error getting location string", zap.Error(err))
		return
	}

	eventURL := fmt.Sprintf("https://zenao.io/event/%s", evt.ID)
	err = SendDiscordWebhook(
		logger,
		token,
		evt.Title,
		evt.StartDate.Format("2006-01-02 15:04:05"),
		evt.EndDate.Format("2006-01-02 15:04:05"),
		locationStr,
		eventURL,
	)
	if err != nil {
		logger.Error("Error sending Discord message", zap.Error(err))
	}
}
