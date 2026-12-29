package main

import (
	_ "embed"
	"fmt"
	"html/template"
	"strings"
	texttemplate "text/template"
	"time"

	"github.com/microcosm-cc/bluemonday"
	"github.com/russross/blackfriday/v2"
	"github.com/samouraiworld/zenao/backend/zeni"
)

//go:embed mails/html/tickets-confirmation.tmpl.html
var ticketsConfirmationTmplHTMLSrc string
var ticketsConfirmationTmplHTML *template.Template

//go:embed mails/text/tickets-confirmation.tmpl.txt
var ticketsConfirmationTmplTextSrc string
var ticketsConfirmationTmplText *texttemplate.Template

//go:embed mails/html/purchase-confirmation.tmpl.html
var purchaseConfirmationTmplHTMLSrc string
var purchaseConfirmationTmplHTML *template.Template

//go:embed mails/text/purchase-confirmation.tmpl.txt
var purchaseConfirmationTmplTextSrc string
var purchaseConfirmationTmplText *texttemplate.Template

//go:embed mails/html/event-broadcast-message.tmpl.html
var eventBroadcastMessageTmplHTMLSrc string
var eventBroadcastMessageTmplHTML *template.Template

//go:embed mails/text/event-broadcast-message.tmpl.txt
var eventBroadcastMessageTmplTextSrc string
var eventBroadcastMessageTmplText *texttemplate.Template

//go:embed mails/html/community-new-event.tmpl.html
var communityNewEventTmplHTMLSrc string
var communityNewEventTmplHTML *template.Template

//go:embed mails/text/community-new-event.tmpl.txt
var communityNewEventTmplTextSrc string
var communityNewEventTmplText *texttemplate.Template

//go:embed mails/html/event-cancelled.tmpl.html
var eventCancelledTmplHTMLSrc string
var eventCancelledTmplHTML *template.Template

//go:embed mails/text/event-cancelled.tmpl.txt
var eventCancelledTmplTextSrc string
var eventCancelledTmplText *texttemplate.Template

// mustParseHTML parses an HTML mail template, panicking on error (templates are
// embedded at build time, so a parse failure is a programming error).
func mustParseHTML(name, src string) *template.Template {
	return template.Must(template.New(name).Parse(src))
}

// mustParseText parses a plain-text mail template. Text variants use
// text/template (not html/template) so plain-text bodies are not HTML-escaped
// (e.g. a "+" in a title would otherwise be rendered as "&#43;").
func mustParseText(name, src string) *texttemplate.Template {
	return texttemplate.Must(texttemplate.New(name).Parse(src))
}

func init() {
	ticketsConfirmationTmplHTML = mustParseHTML("ticketsConfirmationHTML", ticketsConfirmationTmplHTMLSrc)
	ticketsConfirmationTmplText = mustParseText("ticketsConfirmationText", ticketsConfirmationTmplTextSrc)

	purchaseConfirmationTmplHTML = mustParseHTML("purchaseConfirmationHTML", purchaseConfirmationTmplHTMLSrc)
	purchaseConfirmationTmplText = mustParseText("purchaseConfirmationText", purchaseConfirmationTmplTextSrc)

	eventBroadcastMessageTmplHTML = mustParseHTML("eventBroadcastMessageHTML", eventBroadcastMessageTmplHTMLSrc)
	eventBroadcastMessageTmplText = mustParseText("eventBroadcastMessageText", eventBroadcastMessageTmplTextSrc)

	communityNewEventTmplHTML = mustParseHTML("communityNewEventHTML", communityNewEventTmplHTMLSrc)
	communityNewEventTmplText = mustParseText("communityNewEventText", communityNewEventTmplTextSrc)

	eventCancelledTmplHTML = mustParseHTML("eventCancelledHTML", eventCancelledTmplHTMLSrc)
	eventCancelledTmplText = mustParseText("eventCancelledText", eventCancelledTmplTextSrc)
}

// ticketQR is one inline QR code rendered in a ticket confirmation email. Src
// is a full image src ("cid:..." for real emails, or a data URI for previews)
// and is typed as template.URL so html/template does not strip the scheme.
type ticketQR struct {
	Src   template.URL
	Label string
}

type ticketsConfirmation struct {
	ImageURL        string
	EventName       string
	TimeText        string
	LocationText    string
	EventURL        string
	CalendarIconURL string
	PinIconURL      string
	WelcomeText     string
	Tickets         []ticketQR
	// Src is unused in the body but satisfies the top-level
	// <link rel="preload" href="{{.Src}}"> that react-email hoists out of the
	// per-ticket QR <img>. Left empty so that preload resolves to an empty href.
	Src string
}

func eventMailImageURL(imageURI string) string {
	if strings.TrimSpace(imageURI) == "" {
		return "https://zenao.io/zenao-logo.png"
	}
	return web2URL(imageURI) + "?img-width=960&img-height=540&img-fit=cover&dpr=2"
}

func ticketsConfirmationMailContent(event *zeni.Event, welcomeText string, tickets []ticketQR) (string, string, error) {
	locStr, err := zeni.LocationToString(event.Location)
	if err != nil {
		return "", "", err
	}
	tz, err := event.Timezone()
	if err != nil {
		return "", "", err
	}
	data := ticketsConfirmation{
		ImageURL:        eventMailImageURL(event.ImageURI),
		CalendarIconURL: "https://zenao.io/images/mail-calendar-icon.png",
		PinIconURL:      "https://zenao.io/images/mail-pin-icon.png",
		EventName:       event.Title,
		TimeText:        event.StartDate.In(tz).Format(time.ANSIC) + " - " + event.EndDate.In(tz).Format(time.ANSIC),
		LocationText:    locStr,
		EventURL:        eventPublicURL(event.ID),
		WelcomeText:     welcomeText,
		Tickets:         tickets,
	}

	buf := &strings.Builder{}
	if err := ticketsConfirmationTmplHTML.Execute(buf, data); err != nil {
		return "", "", err
	}
	htmlContent := buf.String()

	buf = &strings.Builder{}
	if err := ticketsConfirmationTmplText.Execute(buf, data); err != nil {
		return "", "", err
	}
	textContent := buf.String()

	return htmlContent, textContent, nil
}

type purchaseConfirmation struct {
	ImageURL        string
	EventName       string
	TimeText        string
	LocationText    string
	EventURL        string
	CalendarIconURL string
	PinIconURL      string
	WelcomeText     string
	OrderID         string
	AmountText      string
	SellerName      string
	SupportEmail    string
	SellerAddress   string
	// Localized labels (set from the buyer's locale)
	PreviewText       string
	HeadingDetails    string
	DateAndTimeLabel  string
	AddressLabel      string
	OrderSummaryLabel string
	OrderNumberLabel  string
	AmountPaidLabel   string
	SoldByLabel       string
	SupportLabel      string
	BuyerAddressLabel string
	SeeEventLabel     string
	// LegalNote explains that the formal payment receipt is issued by the seller
	// (the community / merchant of record on Stripe), not by Zenao.
	LegalNote string
}

// purchaseConfirmationLabels holds the user-facing strings of the purchase
// confirmation email for one locale. PreviewText and LegalNote are fmt
// templates taking the event title and the seller name respectively.
type purchaseConfirmationLabels struct {
	PreviewText           string
	HeadingDetails        string
	DateAndTimeLabel      string
	AddressLabel          string
	OrderSummaryLabel     string
	OrderNumberLabel      string
	AmountPaidLabel       string
	SoldByLabel           string
	SupportLabel          string
	BuyerAddressLabel     string
	SeeEventLabel         string
	LegalNote             string
	FallbackOrganizerName string
}

func purchaseConfirmationLabelsForLocale(locale string) purchaseConfirmationLabels {
	switch strings.ToLower(strings.TrimSpace(locale)) {
	case "fr":
		return purchaseConfirmationLabels{
			PreviewText:           "Achat confirmé pour %s",
			HeadingDetails:        "Détails de l'événement :",
			DateAndTimeLabel:      "DATE ET HEURE",
			AddressLabel:          "ADRESSE",
			OrderSummaryLabel:     "RÉCAPITULATIF DE LA COMMANDE",
			OrderNumberLabel:      "Numéro de commande :",
			AmountPaidLabel:       "Montant payé :",
			SoldByLabel:           "Vendu par :",
			SupportLabel:          "Assistance :",
			BuyerAddressLabel:     "Adresse :",
			SeeEventLabel:         "Voir l'événement",
			LegalNote:             "Cet achat a été effectué auprès de %[1]s. Le reçu de paiement officiel est envoyé séparément par %[1]s via Stripe. Zenao exploite la plateforme en leur nom.",
			FallbackOrganizerName: "l'organisateur de l'événement",
		}
	default: // "en" and unknown locales fall back to English
		return purchaseConfirmationLabels{
			PreviewText:           "Purchase confirmed for %s",
			HeadingDetails:        "Event details:",
			DateAndTimeLabel:      "DATE AND TIME",
			AddressLabel:          "ADDRESS",
			OrderSummaryLabel:     "ORDER SUMMARY",
			OrderNumberLabel:      "Order number:",
			AmountPaidLabel:       "Amount paid:",
			SoldByLabel:           "Sold by:",
			SupportLabel:          "Support:",
			BuyerAddressLabel:     "Address:",
			SeeEventLabel:         "See the event",
			LegalNote:             "This purchase was made from %[1]s. The official payment receipt is sent separately by %[1]s through Stripe. Zenao operates the platform on their behalf.",
			FallbackOrganizerName: "the event organizer",
		}
	}
}

// paymentSeller carries the merchant-of-record details shown to the buyer. In
// Stripe Connect direct charges the connected account (the community) is the
// seller, so these fields come from its Stripe business profile, falling back
// to the community display name.
type paymentSeller struct {
	Name         string
	SupportEmail string
	Address      string
}

// purchaseConfirmationMailContent renders the purchase confirmation email in
// English (kept for backward compatibility).
func purchaseConfirmationMailContent(event *zeni.Event, order *zeni.Order, seller paymentSeller, welcomeText string) (string, string, error) {
	return purchaseConfirmationMailContentWithLocale("en", event, order, seller, welcomeText)
}

// purchaseConfirmationMailContentWithLocale renders the purchase confirmation
// email in the given locale ("en", "fr", ...). Unknown locales fall back to
// English.
func purchaseConfirmationMailContentWithLocale(locale string, event *zeni.Event, order *zeni.Order, seller paymentSeller, welcomeText string) (string, string, error) {
	labels := purchaseConfirmationLabelsForLocale(locale)

	locStr, err := zeni.LocationToString(event.Location)
	if err != nil {
		return "", "", err
	}
	tz, err := event.Timezone()
	if err != nil {
		return "", "", err
	}

	sellerName := strings.TrimSpace(seller.Name)
	if sellerName == "" {
		sellerName = labels.FallbackOrganizerName
	}

	data := purchaseConfirmation{
		ImageURL:          eventMailImageURL(event.ImageURI),
		CalendarIconURL:   "https://zenao.io/images/mail-calendar-icon.png",
		PinIconURL:        "https://zenao.io/images/mail-pin-icon.png",
		EventName:         event.Title,
		TimeText:          event.StartDate.In(tz).Format(time.ANSIC) + " - " + event.EndDate.In(tz).Format(time.ANSIC),
		LocationText:      locStr,
		EventURL:          eventPublicURL(event.ID),
		WelcomeText:       welcomeText,
		OrderID:           order.ID,
		AmountText:        formatAmountMinor(order.AmountMinor, order.CurrencyCode),
		SellerName:        sellerName,
		SupportEmail:      strings.TrimSpace(seller.SupportEmail),
		SellerAddress:     strings.TrimSpace(seller.Address),
		PreviewText:       fmt.Sprintf(labels.PreviewText, event.Title),
		HeadingDetails:    labels.HeadingDetails,
		DateAndTimeLabel:  labels.DateAndTimeLabel,
		AddressLabel:      labels.AddressLabel,
		OrderSummaryLabel: labels.OrderSummaryLabel,
		OrderNumberLabel:  labels.OrderNumberLabel,
		AmountPaidLabel:   labels.AmountPaidLabel,
		SoldByLabel:       labels.SoldByLabel,
		SupportLabel:      labels.SupportLabel,
		BuyerAddressLabel: labels.BuyerAddressLabel,
		SeeEventLabel:     labels.SeeEventLabel,
		LegalNote:         fmt.Sprintf(labels.LegalNote, sellerName),
	}

	buf := &strings.Builder{}
	if err := purchaseConfirmationTmplHTML.Execute(buf, data); err != nil {
		return "", "", err
	}
	htmlContent := buf.String()

	buf = &strings.Builder{}
	if err := purchaseConfirmationTmplText.Execute(buf, data); err != nil {
		return "", "", err
	}
	textContent := buf.String()

	return htmlContent, textContent, nil
}

func currencyMinorDecimals(currencyCode string) int {
	switch strings.ToUpper(strings.TrimSpace(currencyCode)) {
	case "JPY":
		return 0
	default:
		return 2
	}
}

// formatAmountMinor renders a Stripe-style minor-unit amount as a
// human-readable string using pure integer currency-aware minor-unit math
// (e.g. "12.00 EUR", "1500 JPY").
func formatAmountMinor(amountMinor int64, currencyCode string) string {
	currencyCode = strings.ToUpper(strings.TrimSpace(currencyCode))
	sign := ""
	var abs uint64
	if amountMinor < 0 {
		sign = "-"
		abs = uint64(-(amountMinor + 1)) + 1
	} else {
		abs = uint64(amountMinor)
	}

	var amount string
	if currencyMinorDecimals(currencyCode) == 0 {
		amount = fmt.Sprintf("%s%d", sign, abs)
	} else {
		major := abs / 100
		minor := abs % 100
		amount = fmt.Sprintf("%s%d.%02d", sign, major, minor)
	}

	if currencyCode == "" {
		return amount
	}
	return amount + " " + currencyCode
}

type eventBroadcast struct {
	EventName string
	ImageURL  string
	Message   template.HTML
	EventURL  string
}

// broadcastHTMLPolicy sanitizes organizer-authored markdown once rendered to
// HTML. blackfriday passes raw HTML through untouched, so without this an
// organizer could inject scripts, forms, event handlers or javascript: links
// into emails sent to every participant. Policies are safe for concurrent use.
var broadcastHTMLPolicy = func() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	p.RequireNoReferrerOnLinks(true)
	p.AddTargetBlankToFullyQualifiedLinks(true)
	return p
}()

// renderBroadcastMarkdown converts organizer markdown to sanitized HTML that is
// safe to embed in an email template.
func renderBroadcastMarkdown(message string) template.HTML {
	return template.HTML(broadcastHTMLPolicy.SanitizeBytes(blackfriday.Run([]byte(message))))
}

func eventBroadcastMailContent(event *zeni.Event, message string) (string, string, error) {
	data := eventBroadcast{
		ImageURL:  eventMailImageURL(event.ImageURI),
		EventName: event.Title,
		Message:   renderBroadcastMarkdown(message),
		EventURL:  eventPublicURL(event.ID),
	}

	buf := &strings.Builder{}
	if err := eventBroadcastMessageTmplHTML.Execute(buf, data); err != nil {
		return "", "", err
	}
	htmlContent := buf.String()

	buf = &strings.Builder{}
	if err := eventBroadcastMessageTmplText.Execute(buf, data); err != nil {
		return "", "", err
	}
	textContent := buf.String()

	return htmlContent, textContent, nil
}

type communityNewEvent struct {
	EventName       string
	EventImage      string
	EventDate       string
	EventEndDate    string
	EventURL        string
	CommunityName   string
	CommunityImage  string
	CalendarIconURL string
}

func communityNewEventMailContent(event *zeni.Event, community *zeni.Community) (string, string, error) {
	var tz *time.Location
	if event.PasswordHash != "" {
		// Password-guarded events must not leak their hidden geo/custom timezone
		// to community members who do not hold the event password.
		tz = time.UTC
	} else {
		var err error
		tz, err = event.Timezone()
		if err != nil {
			return "", "", err
		}
	}
	data := communityNewEvent{
		EventName:       event.Title,
		EventImage:      eventMailImageURL(event.ImageURI),
		EventDate:       event.StartDate.In(tz).Format(time.ANSIC),
		EventEndDate:    event.EndDate.In(tz).Format(time.ANSIC),
		EventURL:        eventPublicURL(event.ID),
		CommunityName:   community.DisplayName,
		CommunityImage:  eventMailImageURL(community.AvatarURI),
		CalendarIconURL: "https://zenao.io/images/mail-calendar-icon.png",
	}

	buf := &strings.Builder{}
	if err := communityNewEventTmplHTML.Execute(buf, data); err != nil {
		return "", "", err
	}
	htmlContent := buf.String()

	buf = &strings.Builder{}
	if err := communityNewEventTmplText.Execute(buf, data); err != nil {
		return "", "", err
	}

	textContent := buf.String()

	return htmlContent, textContent, nil
}

type eventCancelled struct {
	ImageURL        string
	EventName       string
	EventStartDate  string
	EventEndDate    string
	LocationText    string
	CalendarIconURL string
	PinIconURL      string
}

func eventCancelledMailContent(event *zeni.Event) (string, string, error) {
	locStr, err := zeni.LocationToString(event.Location)
	if err != nil {
		return "", "", err
	}
	tz, err := event.Timezone()
	if err != nil {
		return "", "", err
	}

	data := eventCancelled{
		ImageURL:        eventMailImageURL(event.ImageURI),
		EventName:       event.Title,
		EventStartDate:  event.StartDate.In(tz).Format(time.ANSIC),
		EventEndDate:    event.EndDate.In(tz).Format(time.ANSIC),
		LocationText:    locStr,
		CalendarIconURL: "https://zenao.io/images/mail-calendar-icon.png",
		PinIconURL:      "https://zenao.io/images/mail-pin-icon.png",
	}

	buf := &strings.Builder{}
	if err := eventCancelledTmplHTML.Execute(buf, data); err != nil {
		return "", "", err
	}
	htmlContent := buf.String()

	buf = &strings.Builder{}
	if err := eventCancelledTmplText.Execute(buf, data); err != nil {
		return "", "", err
	}
	textContent := buf.String()

	return htmlContent, textContent, nil
}
