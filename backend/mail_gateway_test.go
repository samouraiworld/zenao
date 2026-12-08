package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIsPublicHTTPSURL(t *testing.T) {
	for rawURL, want := range map[string]bool{
		"https://ipfs.zenao.io":          true,
		"https://ipfs.staging.zenao.io/": true,
		"https://62.210.92.144":          true,
		defaultIPFSGatewayURL:            false,
		"http://ipfs.zenao.io":           false,
		"https://localhost:8080":         false,
		"https://app.localhost":          false,
		"https://[::1]:8080":             false,
		"https://ipfs:8080":              false,
		"https://192.168.1.10:8080":      false,
		"https://0.0.0.0":                false,
		"127.0.0.1:8080":                 false,
		"::not a url":                    false,
	} {
		require.Equal(t, want, isPublicHTTPSURL(rawURL), rawURL)
	}
}

func TestSetIPFSGatewayURLValidation(t *testing.T) {
	old := ipfsGatewayURL
	defer func() { _ = setIPFSGatewayURL(old) }()

	require.NoError(t, setIPFSGatewayURL("https://ipfs.zenao.io/"))
	require.Equal(t, "https://ipfs.zenao.io", ipfsGatewayURL)
	require.Equal(t, "https://ipfs.zenao.io", ticketImageFetcher.policy.gatewayURL)

	require.Error(t, setIPFSGatewayURL("ipfs.zenao.io"))
	require.Error(t, setIPFSGatewayURL("ftp://ipfs.zenao.io"))
	for _, badURL := range []string{
		"https://user:secretpass@ipfs.zenao.io",
		"https://user:secretpass@[::1/malformed",
		"https://ipfs.zenao.io/secretpath",
		"https://ipfs.zenao.io?token=secretquery",
		"https://ipfs.zenao.io#secretfrag",
		"https://ipfs.zenao.io#",
	} {
		err := setIPFSGatewayURL(badURL)
		require.Error(t, err, badURL)
		require.NotContains(t, err.Error(), "secret", badURL)
	}
	require.Equal(t, "https://ipfs.zenao.io", ipfsGatewayURL)
}

func TestKuraGatewayURLs(t *testing.T) {
	old := ipfsGatewayURL
	defer func() { _ = setIPFSGatewayURL(old) }()

	const gateway = "https://ipfs.samourai.live"
	require.True(t, isPublicHTTPSURL(gateway))
	require.NoError(t, setIPFSGatewayURL(gateway+"/"))
	require.Equal(t, gateway+"/ipfs/"+testCIDA, web2URL("ipfs://"+testCIDA))
	require.Equal(t, gateway, currentTicketImageFetcher().policy.gatewayURL)
}
