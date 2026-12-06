package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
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

func isAllowedUploadContent(data []byte) bool {
	contentType := http.DetectContentType(data)
	if strings.HasPrefix(contentType, "text/") || contentType == "application/pdf" {
		return false
	}

	switch contentType {
	case "image/jpeg", "image/png", "image/gif", "image/webp",
		"audio/mpeg", "audio/wave", "audio/aiff", "audio/midi", "application/ogg":
		return true
	}

	// FLAC audio
	if len(data) >= 4 && string(data[:4]) == "fLaC" {
		return true
	}

	// Raw MP3 (MPEG audio frame sync) / AAC ADTS without an ID3 tag
	if len(data) >= 2 && data[0] == 0xff && (data[1]&0xe0) == 0xe0 && (data[1]&0x06) != 0 {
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
