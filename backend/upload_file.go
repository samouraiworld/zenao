package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/samouraiworld/zenao/backend/zeni"
	"go.uber.org/zap"
)

const (
	// uploadFilePath is the HTTP path of the file upload endpoint.
	uploadFilePath = "/files"

	// maxUploadFileSize is the largest file accepted by the upload endpoint.
	// The frontend limits images and audio files to 4 MiB.
	maxUploadFileSize = 5 << 20

	// maxUploadRequestSize leaves room for the multipart envelope.
	maxUploadRequestSize = maxUploadFileSize + 64<<10

	// dailyUploadQuota is the number of bytes one user can upload per day.
	// Uploaded files are kept forever: this bounds what one account can store.
	dailyUploadQuota = 20 << 20

	// dailyTotalUploadQuota is the number of bytes all users together can
	// upload per day. It bounds how fast many accounts can fill the IPFS
	// node's StorageMax (ipfs/zenao-config.sh).
	dailyTotalUploadQuota = 1 << 30

	// totalQuotaKey is the single key of the all-users quota.
	totalQuotaKey = "all-users"

	// maxConcurrentUploads bounds simultaneous multipart buffers in memory before
	// files are queued on kubo.
	maxConcurrentUploads = 8
)

// uploadFileHandler stores a file on IPFS for an authenticated, non-banned
// user. It replaces the former Next.js route /api/files and keeps its
// contract: multipart field "file" in, {"uri": "ipfs://<cid>"} out.
type uploadFileHandler struct {
	logger      *zap.Logger
	auth        zeni.Auth
	store       FileStore
	maintenance bool
	limiter     *RateLimiter
	quota       *uploadQuota // per user
	totalQuota  *uploadQuota // all users together
	uploadSlots chan struct{}
}

var _ http.Handler = (*uploadFileHandler)(nil)

func newUploadFileHandler(logger *zap.Logger, auth zeni.Auth, store FileStore, maintenance bool) *uploadFileHandler {
	return &uploadFileHandler{
		logger:      logger,
		auth:        auth,
		store:       store,
		maintenance: maintenance,
		// Per-user limit: one upload every 2 seconds on average, bursts of 10.
		limiter:     NewRateLimiter(0.5, 10, 10*time.Minute),
		quota:       newUploadQuota(dailyUploadQuota, 24*time.Hour),
		totalQuota:  newUploadQuota(dailyTotalUploadQuota, 24*time.Hour),
		uploadSlots: make(chan struct{}, maxConcurrentUploads),
	}
}

func (h *uploadFileHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeUploadError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	if h.maintenance {
		writeUploadError(w, http.StatusServiceUnavailable, "Maintenance")
		return
	}

	user := h.auth.GetUser(r.Context())
	if user == nil {
		writeUploadError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	if user.Banned {
		writeUploadError(w, http.StatusForbidden, "Banned")
		return
	}
	if !h.limiter.getLimiter(user.ID).Allow() {
		writeUploadError(w, http.StatusTooManyRequests, "Too Many Requests")
		return
	}

	select {
	case h.uploadSlots <- struct{}{}:
		defer func() { <-h.uploadSlots }()
	default:
		writeUploadError(w, http.StatusServiceUnavailable, "Server Busy")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxUploadRequestSize)
	file, header, err := r.FormFile("file")
	if err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			writeUploadError(w, http.StatusRequestEntityTooLarge, "File Too Large")
			return
		}
		writeUploadError(w, http.StatusBadRequest, "Missing File")
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, maxUploadFileSize+1))
	if err != nil {
		writeUploadError(w, http.StatusBadRequest, "Invalid File")
		return
	}
	if len(data) > maxUploadFileSize {
		writeUploadError(w, http.StatusRequestEntityTooLarge, "File Too Large")
		return
	}
	if len(data) == 0 {
		writeUploadError(w, http.StatusBadRequest, "Empty File")
		return
	}

	// Allow only safe raster image and audio formats on the gateway: refuse
	// SVG, HTML, XHTML, XML, PDF, and arbitrary scripts/documents at ingestion
	// so security never relies solely on nginx header configuration.
	if !isAllowedUploadContent(data) {
		writeUploadError(w, http.StatusUnsupportedMediaType, "Unsupported File Type")
		return
	}

	size := int64(len(data))
	userWindow, ok := h.quota.reserve(user.ID, size)
	if !ok {
		writeUploadError(w, http.StatusTooManyRequests, "Daily Upload Quota Exceeded")
		return
	}
	totalWindow, ok := h.totalQuota.reserve(totalQuotaKey, size)
	if !ok {
		// Nothing reached the store yet: give the user's bytes back.
		h.quota.release(user.ID, size, userWindow)
		h.logger.Error("upload-file: daily upload capacity reached", zap.String("user-id", user.ID))
		writeUploadError(w, http.StatusServiceUnavailable, "Daily Upload Capacity Reached")
		return
	}

	// A failed add keeps its bytes in the quotas once the file was sent: kubo
	// can keep the blocks, and sometimes the pin, of an add whose client went
	// away. Only a failure before sending gives them back.
	cid, err := h.store.Add(r.Context(), header.Filename, data)
	if err != nil {
		if errors.Is(err, errNothingStored) {
			h.quota.release(user.ID, size, userWindow)
			h.totalQuota.release(totalQuotaKey, size, totalWindow)
		}
		if errors.Is(err, ErrStorageFull) {
			h.logger.Error("upload-file: storage full", zap.String("user-id", user.ID))
			writeUploadError(w, http.StatusInsufficientStorage, "Storage Full")
			return
		}
		h.logger.Error("upload-file", zap.String("user-id", user.ID), zap.Error(err))
		writeUploadError(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}

	h.logger.Info("upload-file", zap.String("user-id", user.ID), zap.String("cid", cid), zap.Int("size", len(data)))
	writeUploadJSON(w, http.StatusOK, map[string]string{"uri": "ipfs://" + cid})
}

func writeUploadError(w http.ResponseWriter, status int, msg string) {
	writeUploadJSON(w, status, map[string]string{"error": msg})
}

func writeUploadJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

const polyglotSniffLimit = 4096

var markupPolyglotMarkers = [][]byte{
	[]byte("<script"),
	[]byte("<!doctype"),
	[]byte("<html"),
	[]byte("<head"),
	[]byte("<body"),
	[]byte("<svg"),
	[]byte("<iframe"),
	[]byte("<object"),
	[]byte("<embed"),
	[]byte("<math"),
	[]byte("<?xml"),
	[]byte("<meta"),
	[]byte("<style"),
	[]byte("<form"),
	[]byte("javascript:"),
}

// containsMarkupPolyglot inspects leading bytes (stripping NUL bytes so UTF-16
// or NUL-padded HTML/SVG/script polyglots cannot evade sniffing).
func containsMarkupPolyglot(data []byte) bool {
	window := data
	if len(window) > polyglotSniffLimit {
		window = window[:polyglotSniffLimit]
	}
	cleaned := make([]byte, 0, len(window))
	for _, b := range window {
		if b == 0 {
			continue
		}
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		cleaned = append(cleaned, b)
	}
	for _, marker := range markupPolyglotMarkers {
		if bytes.Contains(cleaned, marker) {
			return true
		}
	}
	return false
}

func isValidWebPHeader(data []byte) bool {
	if len(data) < 20 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return false
	}
	riffSize := binary.LittleEndian.Uint32(data[4:8])
	if riffSize < 12 || uint64(riffSize)+8 > uint64(len(data)) {
		return false
	}
	switch string(data[12:16]) {
	case "VP8 ", "VP8L", "VP8X":
	default:
		return false
	}
	chunkSize := binary.LittleEndian.Uint32(data[16:20])
	return uint64(chunkSize) <= uint64(len(data)-20)
}

func isValidMPEGFrameOrADTS(data []byte) bool {
	if len(data) >= 4 && data[0] == 0xff && (data[1]&0xe0) == 0xe0 {
		// MPEG Audio (MP3/MP2/MP1): reject reserved version (01), layer (00),
		// invalid bitrate (1111), and invalid sample rate (11).
		version := (data[1] >> 3) & 0x03
		layer := (data[1] >> 1) & 0x03
		bitrateIdx := (data[2] >> 4) & 0x0f
		sampleRateIdx := (data[2] >> 2) & 0x03
		if version != 0x01 && layer != 0x00 && bitrateIdx != 0x0f && sampleRateIdx != 0x03 {
			return true
		}
		// AAC ADTS: 12-bit syncword (0xFFF), layer == 00, valid sampling_frequency_index (< 13).
		if len(data) >= 7 && (data[1]&0xf6) == 0xf0 && ((data[2]>>2)&0x0f) < 13 {
			return true
		}
	}
	return false
}

func isValidGIFStructure(data []byte) bool {
	if len(data) < 14 {
		return false
	}
	if string(data[:6]) != "GIF87a" && string(data[:6]) != "GIF89a" {
		return false
	}
	pos := 13
	if data[10]&0x80 != 0 {
		gctSize := 3 * (1 << ((data[10] & 0x07) + 1))
		pos += gctSize
	}
	if len(data) <= pos {
		return false
	}
	// Must begin a valid GIF image descriptor (0x2C) or extension block (0x21)
	// and end with the GIF trailer byte (0x3B).
	if data[pos] != 0x2c && data[pos] != 0x21 {
		return false
	}
	return data[len(data)-1] == 0x3b
}

func isAllowedUploadContent(data []byte) bool {
	if len(data) == 0 || containsMarkupPolyglot(data) {
		return false
	}

	contentType := http.DetectContentType(data)
	if strings.HasPrefix(contentType, "text/") || contentType == "application/pdf" {
		return false
	}

	switch contentType {
	case "image/jpeg", "image/png", "image/gif":
		cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
			return false
		}
		if "image/"+format != contentType {
			return false
		}
		if contentType == "image/gif" && !isValidGIFStructure(data) {
			return false
		}
		return true
	case "image/webp":
		return isValidWebPHeader(data)
	case "audio/mpeg":
		if len(data) >= 10 && string(data[:3]) == "ID3" &&
			data[3] <= 4 && data[4] == 0 &&
			(data[6]|data[7]|data[8]|data[9])&0x80 == 0 {
			return true
		}
		return isValidMPEGFrameOrADTS(data)
	case "audio/wave":
		if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
			return false
		}
		riffSize := binary.LittleEndian.Uint32(data[4:8])
		return riffSize >= 4 && uint64(riffSize)+8 <= uint64(len(data))
	case "audio/aiff":
		return len(data) >= 12 && string(data[:4]) == "FORM" && (string(data[8:12]) == "AIFF" || string(data[8:12]) == "AIFC")
	case "audio/midi":
		return len(data) >= 14 && string(data[:4]) == "MThd" && binary.BigEndian.Uint32(data[4:8]) == 6
	case "application/ogg":
		return len(data) >= 27 && string(data[:4]) == "OggS" && data[4] == 0
	}

	// FLAC audio: signature + mandatory STREAMINFO metadata block header (type 0, length 34).
	if len(data) >= 8 && string(data[:4]) == "fLaC" &&
		(data[4]&0x7f) == 0 &&
		data[5] == 0 && data[6] == 0 && data[7] == 0x22 {
		return true
	}

	// Raw MP3 (MPEG audio frame sync) / AAC ADTS without an ID3 tag
	if isValidMPEGFrameOrADTS(data) {
		return true
	}

	// Strict ISO Base Media File Format (image/audio brands only, valid ftyp box header)
	if len(data) >= 16 && string(data[4:8]) == "ftyp" {
		boxSize := binary.BigEndian.Uint32(data[:4])
		if boxSize < 16 || int(boxSize) > len(data) || (boxSize-8)%4 != 0 {
			return false
		}
		switch string(data[8:12]) {
		case "avif", "avis", "heic", "heix", "mif1", "M4A ", "M4B ":
			return true
		}
	}

	return false
}

// uploadQuota limits the bytes each user can upload in a fixed window that
// starts at the user's first upload. It is kept in memory.
type uploadQuota struct {
	mu     sync.Mutex
	limit  int64
	window time.Duration
	usage  map[string]*quotaUsage
	now    func() time.Time
}

type quotaUsage struct {
	start time.Time
	bytes int64
}

func newUploadQuota(limit int64, window time.Duration) *uploadQuota {
	return &uploadQuota{limit: limit, window: window, usage: map[string]*quotaUsage{}, now: time.Now}
}

// reserve records n bytes for userID and reports whether they fit in the
// quota. It returns the start of the window that holds them, for release.
func (q *uploadQuota) reserve(userID string, n int64) (time.Time, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()

	now := q.now()
	if len(q.usage) > 10000 {
		for id, u := range q.usage {
			if now.Sub(u.start) >= q.window {
				delete(q.usage, id)
			}
		}
	}

	u := q.usage[userID]
	if u == nil || now.Sub(u.start) >= q.window {
		u = &quotaUsage{start: now}
		q.usage[userID] = u
	}
	if u.bytes+n > q.limit {
		return u.start, false
	}
	u.bytes += n
	return u.start, true
}

// release gives back n bytes reserved for userID in the window that started
// at window, when nothing was stored. A newer window keeps its bytes.
func (q *uploadQuota) release(userID string, n int64, window time.Time) {
	q.mu.Lock()
	defer q.mu.Unlock()

	if u := q.usage[userID]; u != nil && u.start.Equal(window) {
		u.bytes = max(0, u.bytes-n)
	}
}
