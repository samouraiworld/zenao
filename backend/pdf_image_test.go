package main

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCoverResize(t *testing.T) {
	// 400x400 square: left half red, right half blue, with a green 100 px
	// band at the top that the 16:9 crop must cut off.
	src := image.NewRGBA(image.Rect(0, 0, 400, 400))
	for y := range 400 {
		for x := range 400 {
			c := color.RGBA{R: 255, A: 255}
			if x >= 200 {
				c = color.RGBA{B: 255, A: 255}
			}
			if y < 80 {
				c = color.RGBA{G: 255, A: 255}
			}
			src.SetRGBA(x, y, c)
		}
	}

	dst := coverResize(src, 160, 90)
	require.Equal(t, image.Rect(0, 0, 160, 90), dst.Bounds())
	require.Equal(t, color.RGBA{R: 255, A: 255}, dst.RGBAAt(10, 0), "top row is cropped, not green")
	require.Equal(t, color.RGBA{R: 255, A: 255}, dst.RGBAAt(10, 45))
	require.Equal(t, color.RGBA{B: 255, A: 255}, dst.RGBAAt(150, 45))
}

func TestCoverResizeTransparentAndTiny(t *testing.T) {
	transparent := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	dst := coverResize(transparent, 16, 9)
	require.Equal(t, color.RGBA{R: 255, G: 255, B: 255, A: 255}, dst.RGBAAt(8, 4), "transparent becomes white")

	one := image.NewRGBA(image.Rect(0, 0, 1, 1))
	one.SetRGBA(0, 0, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	dst = coverResize(one, 16, 9)
	require.Equal(t, color.RGBA{R: 10, G: 20, B: 30, A: 255}, dst.RGBAAt(15, 8))
}

func newTestPermissiveImageFetcher(t *testing.T, gatewayURL string) *imageFetcher {
	t.Helper()
	policy, err := newImageFetchPolicy(gatewayURL)
	require.NoError(t, err)
	policy.allowAnyPort = true
	policy.allowAddr = func(netip.Addr) bool { return true }
	return newImageFetcher(policy)
}

func TestTicketImageCacheExpiry(t *testing.T) {
	var pngData bytes.Buffer
	require.NoError(t, png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 32, 18))))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(pngData.Bytes())
	}))
	defer srv.Close()
	extSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(pngData.Bytes())
	}))
	defer extSrv.Close()

	oldGateway := ipfsGatewayURL
	ipfsGatewayURL = srv.URL
	defer func() { ipfsGatewayURL = oldGateway }()

	gatewayURL := srv.URL + "/ipfs/" + testCIDA
	otherURL := extSrv.URL + "/images/event.png"
	// Default ticketImage rejects loopback non-gateway URLs via SSRF policy.
	_, err := ticketImage(otherURL)
	require.ErrorIs(t, err, errImageURLBlocked)

	img, err := ticketImage(gatewayURL)
	require.NoError(t, err)
	require.NotEmpty(t, img)

	extFetcher := newTestPermissiveImageFetcher(t, "https://gateway.invalid")
	img, err = ticketImageWithFetcher(extFetcher, otherURL)
	require.NoError(t, err)
	require.NotEmpty(t, img)

	ticketImageCacheMu.Lock()
	gatewayEntry, gatewayCached := ticketImageCache[gatewayURL]
	otherEntry, otherCached := ticketImageCache[otherURL]
	ticketImageCacheMu.Unlock()
	require.True(t, gatewayCached)
	require.True(t, gatewayEntry.expires.IsZero(), "IPFS gateway files never change")
	require.True(t, otherCached)
	require.False(t, otherEntry.expires.IsZero(), "other URLs can change: they expire")
}

func TestTicketImageFetchSlotsBoundDownloads(t *testing.T) {
	var pngData bytes.Buffer
	require.NoError(t, png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 32, 18))))
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write(pngData.Bytes())
	}))
	defer srv.Close()
	extSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write(pngData.Bytes())
	}))
	defer extSrv.Close()

	oldGateway, oldWait := ipfsGatewayURL, ticketImageSlotWait
	ipfsGatewayURL, ticketImageSlotWait = srv.URL, 10*time.Millisecond
	defer func() { ipfsGatewayURL, ticketImageSlotWait = oldGateway, oldWait }()

	extFetcher := newTestPermissiveImageFetcher(t, "https://gateway.invalid")
	fill := func(slots chan struct{}) func() {
		for range cap(slots) {
			slots <- struct{}{}
		}
		return func() {
			for range cap(slots) {
				<-slots
			}
		}
	}

	// Every external slot is taken: a new external image is not downloaded at
	// all, so its bytes are not held in memory while it waits.
	releaseExternal := fill(externalTicketImageFetchSlots)
	_, err := ticketImageWithFetcher(extFetcher, extSrv.URL+"/images/busy.png")
	require.ErrorIs(t, err, errTicketImageBusy)
	require.Zero(t, hits.Load())

	// Gateway images have their own slots: slow external URLs cannot block them.
	img, err := ticketImage(srv.URL + "/ipfs/" + testCIDA + "?img-width=64")
	require.NoError(t, err)
	require.NotEmpty(t, img)
	releaseExternal()

	releaseGateway := fill(ticketImageFetchSlots)
	defer releaseGateway()
	_, err = ticketImage(srv.URL + "/ipfs/" + testCIDA + "?img-width=128")
	require.ErrorIs(t, err, errTicketImageBusy)
	require.EqualValues(t, 1, hits.Load())
}

func TestCoverJPEG(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 3000, 500))
	var in bytes.Buffer
	require.NoError(t, png.Encode(&in, src))

	out, err := coverJPEG(in.Bytes(), ticketImageWidth, ticketImageHeight, ticketImageQuality)
	require.NoError(t, err)
	img, err := jpeg.Decode(bytes.NewReader(out))
	require.NoError(t, err)
	require.Equal(t, image.Rect(0, 0, 1280, 720), img.Bounds())

	_, err = coverJPEG([]byte("<svg></svg>"), 16, 9, 75)
	require.ErrorContains(t, err, "unsupported image")

	// A tiny PNG header that declares 100000x100000 pixels is refused before
	// decoding.
	bomb := image.NewGray(image.Rect(0, 0, 1, 1))
	var bombPNG bytes.Buffer
	require.NoError(t, png.Encode(&bombPNG, bomb))
	raw := bombPNG.Bytes()
	// IHDR width and height are bytes 16-23 of a PNG file; its CRC covers
	// bytes 12-28 and is stored in bytes 29-32.
	copy(raw[16:24], []byte{0, 1, 0x86, 0xa0, 0, 1, 0x86, 0xa0})
	binary.BigEndian.PutUint32(raw[29:33], crc32.ChecksumIEEE(raw[12:29]))
	_, err = coverJPEG(raw, 16, 9, 75)
	require.ErrorContains(t, err, "unsupported image size 100000x100000")

	// A wide 5000x10 PNG (50,000 pixels, under maxTicketImagePixels) is still
	// refused by maxTicketImageSide before image.Decode allocates row buffers.
	wideRaw := bombPNG.Bytes()
	copy(wideRaw[16:24], []byte{0, 0, 0x13, 0x88, 0, 0, 0, 0x0a})
	binary.BigEndian.PutUint32(wideRaw[29:33], crc32.ChecksumIEEE(wideRaw[12:29]))
	_, err = coverJPEG(wideRaw, 16, 9, 75)
	require.ErrorContains(t, err, "unsupported image size 5000x10")
}
