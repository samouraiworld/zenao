package webhook

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/samouraiworld/zenao/backend/zeni"
	"go.uber.org/zap"
)

type discordWebhook struct {
	Content string `json:"content"`
}

func SendDiscordWebhook(logger *zap.Logger, token, eventName, eventStart, eventEnd, eventLocation, eventURL string) error {

	webhookURL := fmt.Sprintf("https://discord.com/api/webhooks/%s", token)

	message := fmt.Sprintf(
		"🎉 **News Event Zenao !** 🎉\n"+
			"**Nom :** %s\n"+
			"**Start Date :** %s\n"+
			"**End Date :** %s\n"+
			"**Location :** %s\n"+
			"🔗 **Détails :** [Voir l'événement](%s)",
		eventName, eventStart, eventEnd, eventLocation, eventURL,
	)

	payload := discordWebhook{Content: message}
	jsonData, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	resp, err := http.Post(webhookURL, "application/json", bytes.NewBuffer(jsonData))
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("error sending webhook: %s - %s", resp.Status, string(body))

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
