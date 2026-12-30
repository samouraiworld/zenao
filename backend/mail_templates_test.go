package main

import (
	"strings"
	"testing"
	"time"

	zenaov1 "github.com/samouraiworld/zenao/backend/zenao/v1"
	"github.com/samouraiworld/zenao/backend/zeni"
	"github.com/stretchr/testify/require"
)

func TestRenderBroadcastMarkdownStripsInjection(t *testing.T) {
	cases := []struct {
		name      string
		input     string
		forbidden []string
	}{
		{
			name:      "script tag",
			input:     "hello <script>alert('xss')</script> world",
			forbidden: []string{"<script", "alert("},
		},
		{
			name:      "img onerror",
			input:     `<img src="x" onerror="alert(document.cookie)">`,
			forbidden: []string{"onerror", "alert("},
		},
		{
			name:      "svg onload",
			input:     `<svg onload="alert(1)"><circle r="1"/></svg>`,
			forbidden: []string{"<svg", "onload"},
		},
		{
			name:      "javascript link (markdown)",
			input:     "[click me](javascript:alert(1))",
			forbidden: []string{"javascript:"},
		},
		{
			name:      "javascript link (html)",
			input:     `<a href="javascript:alert(1)">click</a>`,
			forbidden: []string{"javascript:"},
		},
		{
			name:      "obfuscated javascript scheme",
			input:     `<a href="jav&#x09;ascript:alert(1)">click</a>`,
			forbidden: []string{"ascript:"},
		},
		{
			name:      "phishing form",
			input:     `<form action="https://evil.example/steal"><input name="password" type="password"><button>Login</button></form>`,
			forbidden: []string{"<form", "<input", "evil.example"},
		},
		{
			name:      "iframe",
			input:     `<iframe src="https://evil.example"></iframe>`,
			forbidden: []string{"<iframe", "evil.example"},
		},
		{
			name:      "style and inline style",
			input:     `<style>body{display:none}</style><p style="background:url(javascript:alert(1))">x</p>`,
			forbidden: []string{"<style", "style=", "javascript:"},
		},
		{
			name:      "meta refresh",
			input:     `<meta http-equiv="refresh" content="0;url=https://evil.example">`,
			forbidden: []string{"<meta", "evil.example"},
		},
		{
			name:      "data uri",
			input:     `<a href="data:text/html;base64,PHNjcmlwdD5hbGVydCgxKTwvc2NyaXB0Pg==">x</a>`,
			forbidden: []string{"data:text/html"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := strings.ToLower(string(renderBroadcastMarkdown(tc.input)))
			for _, f := range tc.forbidden {
				require.NotContains(t, out, strings.ToLower(f))
			}
		})
	}
}

func TestRenderBroadcastMarkdownKeepsSafeFormatting(t *testing.T) {
	out := string(renderBroadcastMarkdown("# Title\n\nSome **bold** and _italic_ text with a [link](https://zenao.io/event/1).\n\n- one\n- two\n"))

	require.Contains(t, out, "<h1>Title</h1>")
	require.Contains(t, out, "<strong>bold</strong>")
	require.Contains(t, out, "<em>italic</em>")
	require.Contains(t, out, "<li>one</li>")
	require.Contains(t, out, `href="https://zenao.io/event/1"`)
	require.Contains(t, out, `rel="nofollow noreferrer noopener"`)
	require.Contains(t, out, `target="_blank"`)
}

func TestEventBroadcastMailContentIsSanitized(t *testing.T) {
	evt := &zeni.Event{ID: "42", Title: "Party <b>night</b>", ImageURI: "https://example.com/img.png"}
	html, text, err := eventBroadcastMailContent(evt, "Join us! <script>alert(1)</script><img src=x onerror=alert(1)> [x](javascript:alert(1))")
	require.NoError(t, err)

	for _, out := range []string{strings.ToLower(html), strings.ToLower(text)} {
		require.NotContains(t, out, "<script")
		require.NotContains(t, out, "onerror")
		require.NotContains(t, out, "javascript:")
	}
	require.Contains(t, html, "Join us!")
	// The title goes through html/template auto-escaping.
	require.NotContains(t, html, "Party <b>night</b>")
}

func TestFormatAmountMinorAllSupportedCurrencies(t *testing.T) {
	cases := []struct {
		name     string
		minor    int64
		currency string
		want     string
	}{
		{name: "AUD", minor: 2550, currency: "AUD", want: "25.50 AUD"},
		{name: "EUR", minor: 5000, currency: "EUR", want: "50.00 EUR"},
		{name: "GBP", minor: 99, currency: "GBP", want: "0.99 GBP"},
		{name: "JPY zero decimal", minor: 1500, currency: "JPY", want: "1500 JPY"},
		{name: "JPY lowercase trimmed", minor: 300, currency: " jpy ", want: "300 JPY"},
		{name: "JPY zero", minor: 0, currency: "JPY", want: "0 JPY"},
		{name: "NZD", minor: 1205, currency: "NZD", want: "12.05 NZD"},
		{name: "USD", minor: 10000, currency: "USD", want: "100.00 USD"},
		{name: "negative EUR", minor: -50, currency: "EUR", want: "-0.50 EUR"},
		{name: "negative JPY", minor: -1500, currency: "JPY", want: "-1500 JPY"},
		{name: "empty currency", minor: 1234, currency: "", want: "12.34"},
		{name: "large exact integer without float drift", minor: 9007199254740993, currency: "USD", want: "90071992547409.93 USD"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, formatAmountMinor(tc.minor, tc.currency))
		})
	}
}

func TestCommunityNewEventMailContentUsesUTCForGuardedEvents(t *testing.T) {
	startUTC := time.Date(2026, 7, 15, 10, 0, 0, 0, time.UTC)
	endUTC := time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC)
	tokyoLoc := &zenaov1.EventLocation{
		Address: &zenaov1.EventLocation_Custom{
			Custom: &zenaov1.AddressCustom{
				Address:  "Shibuya",
				Timezone: "Asia/Tokyo", // UTC+9 -> 19:00 local
			},
		},
	}
	comm := &zeni.Community{DisplayName: "Zenao Guild", AvatarURI: "https://zenao.io/a.png"}

	guardedEvt := &zeni.Event{
		ID:           "99",
		Title:        "Secret Meetup",
		StartDate:    startUTC,
		EndDate:      endUTC,
		Location:     tokyoLoc,
		IANATimezone: "Asia/Tokyo",
		PasswordHash: "$argon2id$v=19$m=19456,t=2,p=1$c2FsdA$hash",
	}
	html, text, err := communityNewEventMailContent(guardedEvt, comm)
	require.NoError(t, err)
	wantUTC := startUTC.UTC().Format(time.ANSIC)
	tokyoTime := startUTC.In(time.FixedZone("JST", 9*3600)).Format(time.ANSIC)
	require.Contains(t, html, wantUTC)
	require.Contains(t, text, wantUTC)
	require.NotContains(t, html, tokyoTime)
	require.NotContains(t, text, tokyoTime)

	publicEvt := *guardedEvt
	publicEvt.PasswordHash = ""
	pubHTML, pubText, err := communityNewEventMailContent(&publicEvt, comm)
	require.NoError(t, err)
	require.Contains(t, pubHTML, tokyoTime)
	require.Contains(t, pubText, tokyoTime)
}
