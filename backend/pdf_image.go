package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif" // register the GIF decoder for image.Decode
	"image/jpeg"
	_ "image/png" // register the PNG decoder for image.Decode
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

const (
	// Ticket PDFs embed the event image cropped to 16:9 and scaled to
	// 1280x720 JPEG, quality 75: what the Pinata image resizer returned for
	// the former img-* query parameters. The kubo gateway serves originals.
	ticketImageWidth   = 1280
	ticketImageHeight  = 720
	ticketImageQuality = 75

	// maxTicketImagePixels bounds the decoded size: a small compressed file
	// can declare huge dimensions (decompression bomb).
	maxTicketImagePixels = 16_000_000

	// maxTicketImageCacheEntries bounds the processed image cache (about
	// 100 KiB per entry).
	maxTicketImageCacheEntries = 64

	// externalTicketImageTTL is how long an image from another URL than the
	// IPFS gateway stays cached: that content can change.
	externalTicketImageTTL = 10 * time.Minute

	// maxTicketImageFetches bounds the images downloaded or decoded at once
	// from the IPFS gateway, and maxExternalTicketImageFetches from other
	// URLs: each one holds up to maxTicketImageDownload bytes until its decode
	// ends. Separate slots keep slow URLs set by organizers from holding the
	// slots of gateway images.
	maxTicketImageFetches         = 4
	maxExternalTicketImageFetches = 2
)

type ticketImageCacheEntry struct {
	data    []byte
	expires time.Time // zero: never
}

var (
	// ticketImageCache keeps processed images by URL: one email can hold many
	// tickets for the same event, and ipfs:// images never change.
	ticketImageCacheMu sync.Mutex
	ticketImageCache   = map[string]ticketImageCacheEntry{}

	// ticketImageGroup makes concurrent requests for the same URL share one
	// download and decode.
	ticketImageGroup singleflight.Group

	// ticketImageFetchSlots and externalTicketImageFetchSlots bound the
	// downloaded images held in memory: a fetch keeps its slot from the
	// download to the end of the decode.
	ticketImageFetchSlots         = make(chan struct{}, maxTicketImageFetches)
	externalTicketImageFetchSlots = make(chan struct{}, maxExternalTicketImageFetches)

	// ticketImageDecodeSlot allows one decode at a time: a decode can use
	// hundreds of MB, and many ticket emails can be built at once.
	ticketImageDecodeSlot = make(chan struct{}, 1)

	// ticketImageSlotWait bounds the wait for a fetch slot or the decode slot.
	ticketImageSlotWait = 30 * time.Second
)

var errTicketImageBusy = errors.New("image processing is busy")

// acquireTicketImageSlot takes a slot of slots, waiting at most
// ticketImageSlotWait. The caller must release it with <-slots.
func acquireTicketImageSlot(slots chan struct{}) error {
	select {
	case slots <- struct{}{}:
		return nil
	case <-time.After(ticketImageSlotWait):
		return errTicketImageBusy
	}
}

// ticketImage downloads the image at imageURL through the SSRF-hardened fetcher
// and returns it as a 1280x720 JPEG, cropped to fill the frame.
func ticketImage(imageURL string) ([]byte, error) {
	return ticketImageWithFetcher(currentTicketImageFetcher(), imageURL)
}

func currentTicketImageFetcher() *imageFetcher {
	gateway := strings.TrimSuffix(ipfsGatewayURL, "/")
	if gateway == ticketImageFetcher.policy.gatewayURL {
		return ticketImageFetcher
	}
	if policy, err := newImageFetchPolicy(gateway); err == nil {
		return newImageFetcher(policy)
	}
	return ticketImageFetcher
}

func ticketImageWithFetcher(fetcher *imageFetcher, imageURL string) ([]byte, error) {
	ticketImageCacheMu.Lock()
	cached, ok := ticketImageCache[imageURL]
	ticketImageCacheMu.Unlock()
	if ok && (cached.expires.IsZero() || time.Now().Before(cached.expires)) {
		return cached.data, nil
	}

	img, err, _ := ticketImageGroup.Do(imageURL, func() (any, error) {
		return fetchTicketImageWithFetcher(fetcher, imageURL)
	})
	if err != nil {
		return nil, err
	}
	return img.([]byte), nil
}

func fetchTicketImageWithFetcher(fetcher *imageFetcher, imageURL string) ([]byte, error) {
	// Files served by the IPFS gateway never change; other URLs can point to
	// new content later, so they expire.
	fromGateway := strings.HasPrefix(imageURL, ipfsGatewayURL+"/ipfs/")
	slots := externalTicketImageFetchSlots
	if fromGateway {
		slots = ticketImageFetchSlots
	}
	if err := acquireTicketImageSlot(slots); err != nil {
		return nil, err
	}
	defer func() { <-slots }()

	data, err := fetcher.fetch(context.Background(), imageURL)
	if err != nil {
		return nil, err
	}

	img, err := decodeTicketImage(data)
	if err != nil {
		return nil, err
	}

	entry := ticketImageCacheEntry{data: img}
	if !fromGateway {
		entry.expires = time.Now().Add(externalTicketImageTTL)
	}
	ticketImageCacheMu.Lock()
	if len(ticketImageCache) >= maxTicketImageCacheEntries {
		clear(ticketImageCache)
	}
	ticketImageCache[imageURL] = entry
	ticketImageCacheMu.Unlock()
	return img, nil
}

// decodeTicketImage runs coverJPEG in the single decode slot.
func decodeTicketImage(data []byte) ([]byte, error) {
	if err := acquireTicketImageSlot(ticketImageDecodeSlot); err != nil {
		return nil, err
	}
	defer func() { <-ticketImageDecodeSlot }()

	return coverJPEG(data, ticketImageWidth, ticketImageHeight, ticketImageQuality)
}

// coverJPEG decodes a JPEG, PNG or GIF image, crops it around its center to
// the w:h aspect ratio, scales it to w x h and encodes it as JPEG.
func coverJPEG(data []byte, w, h, quality int) ([]byte, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("unsupported image: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > maxTicketImageSide || cfg.Height > maxTicketImageSide ||
		int64(cfg.Width)*int64(cfg.Height) > maxTicketImagePixels {
		return nil, fmt.Errorf("unsupported image size %dx%d", cfg.Width, cfg.Height)
	}

	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("unsupported image: %w", err)
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, coverResize(src, w, h), &jpeg.Options{Quality: quality}); err != nil {
		return nil, fmt.Errorf("failed to encode image: %w", err)
	}
	return buf.Bytes(), nil
}

// coverResize crops src around its center to the w:h aspect ratio and scales
// the result to w x h. Each destination pixel is the average of the source
// pixels it covers (box filter). Transparent pixels are drawn over white.
func coverResize(src image.Image, w, h int) *image.RGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()

	// Largest centered crop with the w:h aspect ratio.
	cw, ch := sw, sw*h/w
	if ch > sh {
		cw, ch = sh*w/h, sh
	}
	cw, ch = max(cw, 1), max(ch, 1)
	x0 := b.Min.X + (sw-cw)/2
	y0 := b.Min.Y + (sh-ch)/2

	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for dy := range h {
		sy0 := y0 + dy*ch/h
		sy1 := max(y0+(dy+1)*ch/h, sy0+1)
		for dx := range w {
			sx0 := x0 + dx*cw/w
			sx1 := max(x0+(dx+1)*cw/w, sx0+1)

			var r, g, bl, a, n uint64
			for sy := sy0; sy < sy1; sy++ {
				for sx := sx0; sx < sx1; sx++ {
					cr, cg, cb, ca := src.At(sx, sy).RGBA()
					r, g, bl, a = r+uint64(cr), g+uint64(cg), bl+uint64(cb), a+uint64(ca)
					n++
				}
			}
			// Premultiplied average, composited over white.
			white := 0xffff - a/n
			dst.SetRGBA(dx, dy, color.RGBA{
				R: uint8((r/n + white) >> 8),
				G: uint8((g/n + white) >> 8),
				B: uint8((bl/n + white) >> 8),
				A: 0xff,
			})
		}
	}
	return dst
}
