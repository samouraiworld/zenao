package main

import (
	"strings"
	"testing"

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
