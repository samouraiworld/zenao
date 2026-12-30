package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ipfs/go-cid"
	"github.com/multiformats/go-multihash"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"google.golang.org/protobuf/encoding/protowire"
)

// ErrStorageFull is returned by FileStore.Add when the store has no room left.
var ErrStorageFull = errors.New("file storage is full")

// errNothingStored wraps FileStore.Add errors that happen before any byte of
// the file reaches the store: the caller can give back the upload quotas.
var errNothingStored = errors.New("nothing stored")

// nothingStored marks err as happening before the file was sent.
func nothingStored(err error) error {
	return fmt.Errorf("%w: %w", errNothingStored, err)
}

// sendRequest sends req with client. When it fails before the request headers
// were written (connection refused, TLS handshake failure, cancelled context),
// the store received nothing and the error is marked so. After that point the
// store may have received part of the file.
func sendRequest(client *http.Client, req *http.Request, prefix string) (*http.Response, error) {
	var wrote atomic.Bool
	trace := &httptrace.ClientTrace{WroteHeaders: func() { wrote.Store(true) }}
	resp, err := client.Do(req.WithContext(httptrace.WithClientTrace(req.Context(), trace)))
	if err != nil {
		err = fmt.Errorf("%s: %w", prefix, err)
		if !wrote.Load() {
			return nil, nothingStored(err)
		}
		return nil, err
	}
	return resp, nil
}

// FileStore adds a file to IPFS, pins it and returns its CID.
//
// Every implementation must produce the same CID for the same bytes (CIDv1,
// raw leaves, 256 KiB chunks, sha2-256), so that the ipfs://<cid> URIs stored
// in the database stay valid when switching from one store to the other.
type FileStore interface {
	Add(ctx context.Context, name string, data []byte) (string, error)
}

const (
	fileStoreKubo   = "kubo"
	fileStorePinata = "pinata"
	fileStoreKura   = "kura"

	// defaultIPFSAPIURL is the kubo RPC API of dev.docker-compose.yml.
	defaultIPFSAPIURL = "http://127.0.0.1:5001"

	// defaultPinataAPIURL is the Pinata pinning API used by the former
	// pinata-web3 SDK; it produces the same CIDs as kuboAddParams.
	defaultPinataAPIURL = "https://api.pinata.cloud"

	// defaultKuraAPIURL is the Kura API. Kura adds files through IPFS Cluster
	// with CIDv1 and raw leaves, and the cluster defaults for the rest (256 KiB
	// chunks, sha2-256, balanced layout): the same CIDs as kuboAddParams.
	defaultKuraAPIURL = "https://kura-api.samourai.app"
)

// kuboAddParams are the /api/v0/add parameters. They match the parameters
// Pinata used for Zenao uploads (cidVersion 1), so both stores yield identical
// CIDs. They are explicit so that a change of kubo defaults cannot alter CIDs.
var kuboAddParams = url.Values{
	"cid-version": {"1"},
	"raw-leaves":  {"true"},
	"chunker":     {"size-262144"},
	"hash":        {"sha2-256"},
	"pin":         {"true"},
}

func newFileStoreHTTPClient() *http.Client {
	return &http.Client{
		Timeout:   2 * time.Minute,
		Transport: otelhttp.NewTransport(http.DefaultTransport),
	}
}

// newFileStore returns the FileStore selected by kind.
func newFileStore(kind, kuboAPIURL, pinataJWT, pinataGroup, kuraAPIURL, kuraAPIKey string) (FileStore, error) {
	switch kind {
	case fileStoreKura:
		if kuraAPIURL == "" {
			return nil, errors.New("kura file store needs a Kura API URL")
		}
		if kuraAPIKey == "" {
			return nil, errors.New("kura file store needs a Kura API key")
		}
		if u, err := url.Parse(kuraAPIURL); err != nil || u.Scheme != "https" || u.Host == "" {
			return nil, fmt.Errorf("kura file store needs an https API URL, got %q", kuraAPIURL)
		}
		client := newFileStoreHTTPClient()
		// Never follow a redirect with the API key.
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		return newKuraFileStore(kuraAPIURL, kuraAPIKey, client), nil
	case fileStoreKubo:
		if kuboAPIURL == "" {
			return nil, errors.New("kubo file store needs an IPFS API URL")
		}
		return newKuboFileStore(kuboAPIURL, newFileStoreHTTPClient()), nil
	case fileStorePinata:
		if pinataJWT == "" {
			return nil, errors.New("pinata file store needs a Pinata JWT")
		}
		return &pinataFileStore{apiURL: defaultPinataAPIURL, jwt: pinataJWT, group: pinataGroup, client: newFileStoreHTTPClient()}, nil
	default:
		return nil, fmt.Errorf("unknown file store %q, expected %q, %q or %q", kind, fileStoreKura, fileStoreKubo, fileStorePinata)
	}
}

// kuboFileStore adds files through the RPC API of a kubo node. The RPC API
// gives full control of the node: it must only be reachable from the backend.
type kuboFileStore struct {
	apiURL string
	client *http.Client

	// addSlot makes the free-space check and the add one step, so that
	// concurrent uploads cannot all pass the check and overshoot StorageMax.
	// A channel, unlike a mutex, lets a cancelled request stop waiting.
	addSlot chan struct{}
}

func newKuboFileStore(apiURL string, client *http.Client) *kuboFileStore {
	return &kuboFileStore{apiURL: strings.TrimSuffix(apiURL, "/"), client: client, addSlot: make(chan struct{}, 1)}
}

var _ FileStore = (*kuboFileStore)(nil)

func (k *kuboFileStore) Add(ctx context.Context, name string, data []byte) (string, error) {
	select {
	case k.addSlot <- struct{}{}:
	case <-ctx.Done():
		return "", nothingStored(ctx.Err())
	}
	defer func() { <-k.addSlot }()

	if err := k.checkSpace(ctx, len(data)); err != nil {
		return "", nothingStored(err)
	}

	body, contentType, err := multipartFile(data, nil)
	if err != nil {
		return "", nothingStored(err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, k.apiURL+"/api/v0/add?"+kuboAddParams.Encode(), body)
	if err != nil {
		return "", nothingStored(err)
	}
	req.Header.Set("Content-Type", contentType)

	resp, err := sendRequest(k.client, req, "kubo add")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		if strings.Contains(string(msg), "no space left on device") {
			return "", ErrStorageFull
		}
		return "", fmt.Errorf("kubo add: status %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}

	// kubo streams the result and reports late errors (for example a failed
	// pin) in the X-Stream-Error trailer, available once the body is read.
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("kubo add: read response: %w", err)
	}
	if streamErr := resp.Trailer.Get("X-Stream-Error"); streamErr != "" {
		if strings.Contains(streamErr, "no space left on device") {
			return "", ErrStorageFull
		}
		return "", fmt.Errorf("kubo add: %s", streamErr)
	}

	// One JSON object per added entry; the last one is the root.
	var hash string
	dec := json.NewDecoder(bytes.NewReader(raw))
	for dec.More() {
		var res struct {
			Hash string `json:"Hash"`
		}
		if err := dec.Decode(&res); err != nil {
			return "", fmt.Errorf("kubo add: decode response: %w", err)
		}
		hash = res.Hash
	}
	if hash == "" {
		return "", errors.New("kubo add: empty CID in response")
	}
	parsed, err := cid.Decode(hash)
	if err != nil {
		return "", fmt.Errorf("kubo add: invalid CID %q in response: %w", hash, err)
	}
	return parsed.String(), nil
}

// checkSpace returns ErrStorageFull when adding size bytes would exceed the
// Datastore.StorageMax of the node.
func (k *kuboFileStore) checkSpace(ctx context.Context, size int) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, k.apiURL+"/api/v0/repo/stat?size-only=true", nil)
	if err != nil {
		return err
	}
	resp, err := k.client.Do(req)
	if err != nil {
		return fmt.Errorf("kubo repo stat: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("kubo repo stat: status %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}

	var stat struct {
		RepoSize   uint64 `json:"RepoSize"`
		StorageMax uint64 `json:"StorageMax"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&stat); err != nil {
		return fmt.Errorf("kubo repo stat: decode response: %w", err)
	}
	headroom := max(uint64(size)/10, 64<<10)
	if stat.StorageMax > 0 && stat.RepoSize+uint64(size)+headroom > stat.StorageMax {
		return ErrStorageFull
	}
	return nil
}

// errNotOnNode is returned by Cat when the node does not hold the file.
var errNotOnNode = errors.New("not on the kubo node")

// Cat returns the content of a file stored on the kubo node. It only reads
// local blocks: it never waits for the network.
func (k *kuboFileStore) Cat(ctx context.Context, c string) ([]byte, error) {
	parsed, err := cid.Decode(c)
	if err != nil {
		return nil, fmt.Errorf("invalid CID %q: %w", c, err)
	}

	query := url.Values{"arg": {parsed.String()}, "offline": {"true"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, k.apiURL+"/api/v0/cat?"+query.Encode(), nil)
	if err != nil {
		return nil, err
	}

	resp, err := k.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("kubo cat: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		if strings.Contains(string(msg), "not found locally") {
			return nil, errNotOnNode
		}
		return nil, fmt.Errorf("kubo cat: status %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("kubo cat: read response: %w", err)
	}
	if streamErr := resp.Trailer.Get("X-Stream-Error"); streamErr != "" {
		return nil, fmt.Errorf("kubo cat: %s", streamErr)
	}
	return data, nil
}

// pinataFileStore adds files to Pinata. It is kept so that Zenao can move
// back to Pinata with a configuration change only.
type pinataFileStore struct {
	apiURL string
	jwt    string
	group  string
	client *http.Client
}

var _ FileStore = (*pinataFileStore)(nil)

func (p *pinataFileStore) Add(ctx context.Context, name string, data []byte) (string, error) {
	options := map[string]any{"cidVersion": 1}
	if p.group != "" {
		options["groupId"] = p.group
	}
	optionsJSON, err := json.Marshal(options)
	if err != nil {
		return "", nothingStored(err)
	}
	metadataJSON, err := json.Marshal(map[string]string{"name": name})
	if err != nil {
		return "", nothingStored(err)
	}

	body, contentType, err := multipartFile(data, map[string]string{
		"pinataOptions":  string(optionsJSON),
		"pinataMetadata": string(metadataJSON),
	})
	if err != nil {
		return "", nothingStored(err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.apiURL+"/pinning/pinFileToIPFS", body)
	if err != nil {
		return "", nothingStored(err)
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "Bearer "+p.jwt)

	resp, err := sendRequest(p.client, req, "pinata upload")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return "", fmt.Errorf("pinata upload: status %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}

	var res struct {
		IpfsHash string `json:"IpfsHash"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return "", fmt.Errorf("pinata upload: decode response: %w", err)
	}
	if res.IpfsHash == "" {
		return "", errors.New("pinata upload: empty CID in response")
	}
	parsed, err := cid.Decode(res.IpfsHash)
	if err != nil {
		return "", fmt.Errorf("pinata upload: invalid CID %q in response: %w", res.IpfsHash, err)
	}
	return parsed.String(), nil
}

// kuraFileStore adds files to Kura (https://kura-api.samourai.app), the
// pinning service of Samourai Coop. Its gateway serves only the CIDs pinned on
// the account.
type kuraFileStore struct {
	apiURL string
	apiKey string
	client *http.Client
}

func newKuraFileStore(apiURL, apiKey string, client *http.Client) *kuraFileStore {
	return &kuraFileStore{apiURL: strings.TrimSuffix(apiURL, "/"), apiKey: apiKey, client: client}
}

var _ FileStore = (*kuraFileStore)(nil)

// kuraFile is the part of the Kura File object that Zenao reads.
type kuraFile struct {
	ID            string `json:"id"`
	CID           string `json:"cid"`
	Status        string `json:"status"`
	FailureReason string `json:"failure_reason"`
}

// kuraError is the error shape of the Kura API.
type kuraError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
	Details   struct {
		FileID string `json:"file_id"`
	} `json:"details"`
}

// Add uploads data with a neutral multipart file name, never the user's:
// Kura shows the name in its console. The name does not change the CID.
func (k *kuraFileStore) Add(ctx context.Context, name string, data []byte) (string, error) {
	body, contentType, err := multipartFile(data, nil)
	if err != nil {
		return "", nothingStored(err)
	}

	// A *bytes.Buffer body sets Content-Length, which Kura requires.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, k.apiURL+"/v1/files", body)
	if err != nil {
		return "", nothingStored(err)
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "Bearer "+k.apiKey)

	resp, err := sendRequest(k.client, req, "kura upload")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var got string
	switch resp.StatusCode {
	case http.StatusCreated:
		var file kuraFile
		if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&file); err != nil {
			return "", fmt.Errorf("kura upload: decode response: %w", err)
		}
		if got, err = file.pinnedCID("kura upload"); err != nil {
			return "", err
		}
	case http.StatusConflict:
		// The account already holds these bytes (file_already_pinned): the
		// answer names the existing file but not its CID.
		kerr := decodeKuraError(resp.Body)
		if kerr.Code != "file_already_pinned" || kerr.Details.FileID == "" {
			return "", kerr.asError("kura upload", resp.StatusCode)
		}
		if got, err = k.fileCID(ctx, kerr.Details.FileID); err != nil {
			return "", err
		}
	default:
		// Kura keeps no file of a refused upload (4xx, or a full store):
		// the caller can give the upload quotas back.
		kerr := decodeKuraError(resp.Body)
		switch kerr.Code {
		case "quota_storage_exceeded", "quota_files_exceeded", "capacity_exhausted":
			return "", nothingStored(ErrStorageFull)
		}
		err := kerr.asError("kura upload", resp.StatusCode)
		if resp.StatusCode >= 400 && resp.StatusCode < 500 {
			return "", nothingStored(err)
		}
		return "", err
	}

	// The ipfs:// URIs must keep their meaning on every store: refuse a CID
	// that differs from the one kuboAddParams give for the same bytes.
	want, err := unixfsCID(data)
	if err != nil {
		return "", fmt.Errorf("kura upload: compute expected CID: %w", err)
	}
	if got != want {
		return "", fmt.Errorf("kura upload: Kura returned CID %s, expected %s for the same bytes", got, want)
	}
	return got, nil
}

// unixfsMaxLinks is the number of links of a balanced UnixFS node (kubo
// default): unixfsCID builds the one-level DAGs only, up to 174 chunks.
const (
	unixfsChunkSize = 256 << 10
	unixfsMaxLinks  = 174
)

// unixfsCID returns the CID that kuboAddParams give for data: raw leaves of
// 256 KiB, under one dag-pb UnixFS file node when there is more than one
// chunk. It covers files up to 174 chunks (43.5 MiB), far above the upload
// limit.
func unixfsCID(data []byte) (string, error) {
	sum := func(codec uint64, b []byte) (cid.Cid, error) {
		h, err := multihash.Sum(b, multihash.SHA2_256, -1)
		if err != nil {
			return cid.Undef, err
		}
		return cid.NewCidV1(codec, h), nil
	}
	if len(data) <= unixfsChunkSize {
		c, err := sum(cid.Raw, data)
		return c.String(), err
	}
	if len(data) > unixfsMaxLinks*unixfsChunkSize {
		return "", fmt.Errorf("file of %d bytes needs more than one DAG level", len(data))
	}

	var links, unixfs []byte
	unixfs = protowire.AppendTag(unixfs, 1, protowire.VarintType)
	unixfs = protowire.AppendVarint(unixfs, 2) // Type: File
	unixfs = protowire.AppendTag(unixfs, 3, protowire.VarintType)
	unixfs = protowire.AppendVarint(unixfs, uint64(len(data)))
	for start := 0; start < len(data); start += unixfsChunkSize {
		leaf := data[start:min(start+unixfsChunkSize, len(data))]
		leafCID, err := sum(cid.Raw, leaf)
		if err != nil {
			return "", err
		}
		// PBLink: Hash, Name (empty), Tsize.
		var link []byte
		link = protowire.AppendTag(link, 1, protowire.BytesType)
		link = protowire.AppendBytes(link, leafCID.Bytes())
		link = protowire.AppendTag(link, 2, protowire.BytesType)
		link = protowire.AppendString(link, "")
		link = protowire.AppendTag(link, 3, protowire.VarintType)
		link = protowire.AppendVarint(link, uint64(len(leaf)))
		links = protowire.AppendTag(links, 2, protowire.BytesType)
		links = protowire.AppendBytes(links, link)
		unixfs = protowire.AppendTag(unixfs, 4, protowire.VarintType) // blocksizes
		unixfs = protowire.AppendVarint(unixfs, uint64(len(leaf)))
	}
	// PBNode: Links first, then Data, as dag-pb encodes them.
	node := protowire.AppendTag(links, 1, protowire.BytesType)
	node = protowire.AppendBytes(node, unixfs)
	c, err := sum(cid.DagProtobuf, node)
	return c.String(), err
}

// fileCID returns the CID of an existing Kura file.
func (k *kuraFileStore) fileCID(ctx context.Context, fileID string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, k.apiURL+"/v1/files/"+url.PathEscape(fileID), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+k.apiKey)

	resp, err := k.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("kura get file: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", decodeKuraError(resp.Body).asError("kura get file", resp.StatusCode)
	}
	var file kuraFile
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&file); err != nil {
		return "", fmt.Errorf("kura get file: decode response: %w", err)
	}
	return file.pinnedCID("kura get file")
}

// pinnedCID returns the CID of a file that is pinned or on its way to be:
// Kura answers an upload before the cluster has replicated it.
func (f kuraFile) pinnedCID(prefix string) (string, error) {
	switch f.Status {
	case "queued", "pinning", "pinned":
	case "failed":
		return "", fmt.Errorf("%s: file %s failed: %s", prefix, f.ID, f.FailureReason)
	default:
		return "", fmt.Errorf("%s: file %s has unknown status %q", prefix, f.ID, f.Status)
	}
	parsed, err := cid.Decode(f.CID)
	if err != nil {
		return "", fmt.Errorf("%s: invalid CID %q in response: %w", prefix, f.CID, err)
	}
	return parsed.String(), nil
}

func decodeKuraError(body io.Reader) kuraError {
	var kerr kuraError
	_ = json.NewDecoder(io.LimitReader(body, 64<<10)).Decode(&kerr)
	return kerr
}

func (e kuraError) asError(prefix string, status int) error {
	if e.Code == "" {
		return fmt.Errorf("%s: status %d", prefix, status)
	}
	return fmt.Errorf("%s: status %d: %s: %s (request %s)", prefix, status, e.Code, e.Message, e.RequestID)
}

// multipartFile builds a multipart body with the file in the "file" field,
// followed by the given extra fields. The multipart file name is fixed: the
// stores read paths from it (a "/" would create a directory), and the name
// does not change the CID of a single file.
func multipartFile(data []byte, fields map[string]string) (io.Reader, string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)

	part, err := w.CreateFormFile("file", "file")
	if err != nil {
		return nil, "", err
	}
	if _, err := part.Write(data); err != nil {
		return nil, "", err
	}
	for key, value := range fields {
		if err := w.WriteField(key, value); err != nil {
			return nil, "", err
		}
	}
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return &buf, w.FormDataContentType(), nil
}
