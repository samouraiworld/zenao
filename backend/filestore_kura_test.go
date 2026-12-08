package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ipfs/go-cid"
	"github.com/multiformats/go-multihash"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protowire"
)

const testKuraKey = "kura-test-key"

// kuboVectors are CIDs computed by kubo v0.43.1 with kuboAddParams
// (ipfs add --only-hash --cid-version 1 --raw-leaves --chunker size-262144
// --hash sha2-256) for patternBytes(size).
var kuboVectors = []struct {
	size int
	cid  string
}{
	{1000, "bafkreicojquuwmy7piqjti3zx3buxh47ya64i2vumxmzr5gwqpnfgsd6nu"},
	{262144, "bafkreibruh455iawsviqslif5c7uurdcfdemh22mtnytyzvnzn75kpejxy"},
	{614400, "bafybeib7rtiuapefdrbklxz5ysik3bixpon5h6cdrim7jhclqfyaz2t5cu"},
}

func patternBytes(size int) []byte {
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(i % 251)
	}
	return data
}

// referenceCID computes the CID that kuboAddParams give, for files of at most
// 174 chunks (one level of the balanced layout): raw leaves of 256 KiB under
// a dag-pb UnixFS file node.
func referenceCID(t *testing.T, data []byte) string {
	t.Helper()
	const chunk = 256 << 10
	sum := func(codec uint64, b []byte) cid.Cid {
		h, err := multihash.Sum(b, multihash.SHA2_256, -1)
		require.NoError(t, err)
		return cid.NewCidV1(codec, h)
	}
	if len(data) <= chunk {
		return sum(cid.Raw, data).String()
	}
	require.LessOrEqual(t, len(data), 174*chunk, "referenceCID covers one level only")

	var links, unixfs []byte
	unixfs = protowire.AppendTag(unixfs, 1, protowire.VarintType)
	unixfs = protowire.AppendVarint(unixfs, 2) // Type: File
	unixfs = protowire.AppendTag(unixfs, 3, protowire.VarintType)
	unixfs = protowire.AppendVarint(unixfs, uint64(len(data)))
	for start := 0; start < len(data); start += chunk {
		leaf := data[start:min(start+chunk, len(data))]
		var link []byte
		link = protowire.AppendTag(link, 1, protowire.BytesType)
		link = protowire.AppendBytes(link, sum(cid.Raw, leaf).Bytes())
		link = protowire.AppendTag(link, 2, protowire.BytesType)
		link = protowire.AppendString(link, "")
		link = protowire.AppendTag(link, 3, protowire.VarintType)
		link = protowire.AppendVarint(link, uint64(len(leaf)))
		links = protowire.AppendTag(links, 2, protowire.BytesType)
		links = protowire.AppendBytes(links, link)
		unixfs = protowire.AppendTag(unixfs, 4, protowire.VarintType)
		unixfs = protowire.AppendVarint(unixfs, uint64(len(leaf)))
	}
	node := protowire.AppendTag(links, 1, protowire.BytesType)
	node = protowire.AppendBytes(node, unixfs)
	return sum(cid.DagProtobuf, node).String()
}

func TestReferenceCIDMatchesKubo(t *testing.T) {
	for _, v := range kuboVectors {
		require.Equal(t, v.cid, referenceCID(t, patternBytes(v.size)), "size %d", v.size)
	}
}

func writeKuraJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// TestKuraFileStoreCIDParity checks that the Kura store sends the file bytes
// unchanged, under a neutral name, and returns the CID Kura computes, which
// equals the kubo CID of the same bytes.
func TestKuraFileStoreCIDParity(t *testing.T) {
	for _, v := range kuboVectors {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, http.MethodPost, r.Method)
			assert.Equal(t, "/v1/files", r.URL.Path)
			assert.Empty(t, r.URL.RawQuery)
			assert.Equal(t, "Bearer "+testKuraKey, r.Header.Get("Authorization"))
			assert.Positive(t, r.ContentLength, "Kura requires Content-Length")
			name, data := readMultipartFile(t, r)
			assert.Equal(t, "file", name, "user file names never reach Kura")
			writeKuraJSON(w, http.StatusCreated, map[string]any{
				"id": "fil_1", "cid": referenceCID(t, data), "status": "pinning", "failure_reason": nil,
			})
		}))
		store := newKuraFileStore(srv.URL+"/", testKuraKey, srv.Client())
		got, err := store.Add(context.Background(), "Jane Doe passport.png", patternBytes(v.size))
		srv.Close()
		require.NoError(t, err)
		require.Equal(t, v.cid, got, "size %d", v.size)
	}
}

func TestKuraFileStoreAlreadyPinned(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer "+testKuraKey, r.Header.Get("Authorization"))
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/files":
			writeKuraJSON(w, http.StatusConflict, map[string]any{
				"code": "file_already_pinned", "message": "The account already pins this CID.",
				"request_id": "req_1", "details": map[string]any{"file_id": "fil_old"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/files/fil_old":
			writeKuraJSON(w, http.StatusOK, map[string]any{"id": "fil_old", "cid": testCIDA, "status": "pinned"})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	defer srv.Close()

	got, err := newKuraFileStore(srv.URL, testKuraKey, srv.Client()).Add(context.Background(), "x.png", []byte("image bytes"))
	require.NoError(t, err)
	require.Equal(t, testCIDA, got)
}

func TestKuraFileStoreErrors(t *testing.T) {
	for _, tc := range []struct {
		name        string
		status      int
		body        any
		full        bool
		errContains string
	}{
		{name: "storage quota", status: http.StatusForbidden, body: map[string]any{"code": "quota_storage_exceeded"}, full: true},
		{name: "file quota", status: http.StatusForbidden, body: map[string]any{"code": "quota_files_exceeded"}, full: true},
		{name: "capacity", status: http.StatusServiceUnavailable, body: map[string]any{"code": "capacity_exhausted"}, full: true},
		{name: "bad key", status: http.StatusUnauthorized, body: map[string]any{"code": "unauthenticated", "message": "no", "request_id": "req_2"}, errContains: "status 401: unauthenticated"},
		{name: "rate limited", status: http.StatusTooManyRequests, body: map[string]any{"code": "rate_limited"}, errContains: "status 429"},
		{name: "no body", status: http.StatusBadGateway, errContains: "status 502"},
		{name: "conflict without file", status: http.StatusConflict, body: map[string]any{"code": "file_already_pinned"}, errContains: "status 409"},
		{name: "failed pin", status: http.StatusCreated, body: map[string]any{"id": "fil_1", "cid": testCIDA, "status": "failed", "failure_reason": "cid_blocked"}, errContains: "cid_blocked"},
		{name: "unknown status", status: http.StatusCreated, body: map[string]any{"id": "fil_1", "cid": testCIDA, "status": "lost"}, errContains: "unknown status"},
		{name: "invalid CID", status: http.StatusCreated, body: map[string]any{"id": "fil_1", "cid": "not-a-cid", "status": "pinning"}, errContains: "invalid CID"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.body == nil {
					w.WriteHeader(tc.status)
					return
				}
				writeKuraJSON(w, tc.status, tc.body)
			}))
			defer srv.Close()

			_, err := newKuraFileStore(srv.URL, testKuraKey, srv.Client()).Add(context.Background(), "x.png", []byte("image bytes"))
			require.Error(t, err)
			require.NotContains(t, err.Error(), testKuraKey)
			if tc.full {
				require.ErrorIs(t, err, ErrStorageFull)
				return
			}
			require.NotErrorIs(t, err, ErrStorageFull)
			require.ErrorContains(t, err, tc.errContains)
		})
	}
}

func TestKuraFileStoreUnreachableStoresNothing(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()

	_, err := newKuraFileStore(srv.URL, testKuraKey, http.DefaultClient).Add(context.Background(), "x.png", []byte("image bytes"))
	require.Error(t, err)
	require.True(t, errors.Is(err, errNothingStored))
}

func TestNewFileStoreKura(t *testing.T) {
	_, err := newFileStore(fileStoreKura, "", "", "", "", testKuraKey)
	require.ErrorContains(t, err, "Kura API URL")

	_, err = newFileStore(fileStoreKura, "", "", "", defaultKuraAPIURL, "")
	require.ErrorContains(t, err, "Kura API key")

	store, err := newFileStore(fileStoreKura, "", "", "", defaultKuraAPIURL, testKuraKey)
	require.NoError(t, err)
	require.IsType(t, &kuraFileStore{}, store)
	require.Equal(t, defaultKuraAPIURL, store.(*kuraFileStore).apiURL)
}
