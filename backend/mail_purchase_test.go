package main

import (
	"strings"
	"testing"
	"time"

	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
)

func purchaseTestEvent() *zeni.Event {
	return &zeni.Event{
		ID:        "42",
		Title:     "Zenao Launch Party",
		StartDate: time.Date(2026, 12, 20, 20, 0, 0, 0, time.UTC),
		EndDate:   time.Date(2026, 12, 21, 2, 0, 0, 0, time.UTC),
		ImageURI:  "https://zenao.io/zenao-profile.png",
		Location: &zenaov1.EventLocation{
			VenueName: "Ground Control",
			Address: &zenaov1.EventLocation_Custom{
				Custom: &zenaov1.AddressCustom{
					Address:  "12 Rue du Charolais, 75012 Paris",
					Timezone: "Europe/Paris",
				},
			},
		},
	}
}

func purchaseTestOrder() *zeni.Order {
	return &zeni.Order{
		ID:           "ord_9f3a1c7e",
		EventID:      "42",
		AmountMinor:  5000,
		CurrencyCode: "EUR",
	}
}

func purchaseTestSeller() paymentSeller {
	return paymentSeller{
		Name:         "Ground Control Collective",
		SupportEmail: "support@groundcontrol.example",
		Address:      "12 Rue du Charolais, 75012, Paris, FR",
	}
}

func TestPurchaseConfirmationMailContentEnglish(t *testing.T) {
	evt := purchaseTestEvent()
	order := purchaseTestOrder()

	html, text, err := purchaseConfirmationMailContentWithLocale("en", evt, order, purchaseTestSeller(), "Purchase confirmed!")
	if err != nil {
		t.Fatalf("en render failed: %v", err)
	}

	for _, want := range []string{
		"Purchase confirmed for Zenao Launch Party",
		"Event details:",
		"DATE AND TIME",
		"ADDRESS",
		"ORDER SUMMARY",
		"Order number: ord_9f3a1c7e",
		"Amount paid: 50.00 EUR",
		"Sold by: Ground Control Collective",
		"Support: support@groundcontrol.example",
		"Address: 12 Rue du Charolais, 75012, Paris, FR",
		"See the event",
		"This purchase was made from Ground Control Collective.",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("en HTML missing %q", want)
		}
	}

	for _, want := range []string{
		"Event details:",
		"ORDER SUMMARY",
		"Order number: ord_9f3a1c7e",
		"Amount paid: 50.00 EUR",
		"Sold by: Ground Control Collective",
		"See the event https://zenao.io/event/42",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("en text missing %q", want)
		}
	}
}

func TestPurchaseConfirmationMailContentFrench(t *testing.T) {
	evt := purchaseTestEvent()
	order := purchaseTestOrder()

	html, text, err := purchaseConfirmationMailContentWithLocale("fr", evt, order, purchaseTestSeller(), "Achat confirmé !")
	if err != nil {
		t.Fatalf("fr render failed: %v", err)
	}

	for _, want := range []string{
		"Achat confirmé pour Zenao Launch Party",
		"Détails de l&#39;événement :",
		"DATE ET HEURE",
		"ADRESSE",
		"RÉCAPITULATIF DE LA COMMANDE",
		"Numéro de commande : ord_9f3a1c7e",
		"Montant payé : 50.00 EUR",
		"Vendu par : Ground Control Collective",
		"Assistance : support@groundcontrol.example",
		"Adresse : 12 Rue du Charolais, 75012, Paris, FR",
		"Voir l&#39;événement",
		"Cet achat a été effectué auprès de Ground Control Collective.",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("fr HTML missing %q", want)
		}
	}

	for _, want := range []string{
		"Détails de l'événement :",
		"RÉCAPITULATIF DE LA COMMANDE",
		"Numéro de commande : ord_9f3a1c7e",
		"Montant payé : 50.00 EUR",
		"Vendu par : Ground Control Collective",
		"Voir l'événement https://zenao.io/event/42",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("fr text missing %q", want)
		}
	}

	// English labels must not leak into the French rendering
	for _, unwanted := range []string{"ORDER SUMMARY", "Order number:", "See the event", "Sold by:"} {
		if strings.Contains(html, unwanted) || strings.Contains(text, unwanted) {
			t.Errorf("fr rendering contains English label %q", unwanted)
		}
	}
}

func TestPurchaseConfirmationMailContentBackwardCompatible(t *testing.T) {
	evt := purchaseTestEvent()
	order := purchaseTestOrder()
	seller := purchaseTestSeller()

	defHTML, defText, err := purchaseConfirmationMailContent(evt, order, seller, "Purchase confirmed!")
	if err != nil {
		t.Fatalf("default render failed: %v", err)
	}
	enHTML, enText, err := purchaseConfirmationMailContentWithLocale("en", evt, order, seller, "Purchase confirmed!")
	if err != nil {
		t.Fatalf("en render failed: %v", err)
	}

	if defHTML != enHTML || defText != enText {
		t.Error("purchaseConfirmationMailContent should be equivalent to the \"en\" locale")
	}
}

func TestPurchaseConfirmationMailContentFallbackOrganizerName(t *testing.T) {
	evt := purchaseTestEvent()
	order := purchaseTestOrder()

	enHTML, _, err := purchaseConfirmationMailContentWithLocale("en", evt, order, paymentSeller{}, "Welcome")
	if err != nil {
		t.Fatalf("en render failed: %v", err)
	}
	if !strings.Contains(enHTML, "the event organizer") {
		t.Error("en HTML should fall back to \"the event organizer\" when seller name is empty")
	}

	frHTML, _, err := purchaseConfirmationMailContentWithLocale("fr", evt, order, paymentSeller{}, "Bienvenue")
	if err != nil {
		t.Fatalf("fr render failed: %v", err)
	}
	if !strings.Contains(frHTML, "l&#39;organisateur de l&#39;événement") {
		t.Error("fr HTML should fall back to \"l'organisateur de l'événement\" when seller name is empty")
	}
}

func TestPurchaseConfirmationMailContentUnknownLocaleFallsBackToEnglish(t *testing.T) {
	evt := purchaseTestEvent()
	order := purchaseTestOrder()

	html, _, err := purchaseConfirmationMailContentWithLocale("de", evt, order, purchaseTestSeller(), "Welcome")
	if err != nil {
		t.Fatalf("de render failed: %v", err)
	}
	if !strings.Contains(html, "ORDER SUMMARY") {
		t.Error("unknown locale should fall back to English labels")
	}
}
