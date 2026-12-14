package storageclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

var (
	ErrNotFound         = errors.New("object not found on storage node")
	ErrArchiveImmutable = errors.New("archive object is immutable")
	ErrForbidden        = errors.New("forbidden on storage node")
	ErrChecksumMismatch = errors.New("checksum mismatch on storage node")
)

// NodeTarget identifies a storage server endpoint and credentials.
type NodeTarget struct {
	Role  string
	URL   string
	Token string
}

// HealthResponse reflects /internal/v1/health payload.
type HealthResponse struct {
	Status     string    `json:"status"`
	NodeName   string    `json:"node_name"`
	Role       string    `json:"role"`
	Region     string    `json:"region"`
	TotalBytes int64     `json:"total_bytes"`
	UsedBytes  int64     `json:"used_bytes"`
	FreeBytes  int64     `json:"free_bytes"`
	Timestamp  time.Time `json:"timestamp"`
}

// ObjectMetadata reflects stored object metadata from a storage node.
type ObjectMetadata struct {
	Key            string    `json:"key"`
	FileID         string    `json:"file_id,omitempty"`
	VersionID      string    `json:"version_id,omitempty"`
	FolderID       string    `json:"folder_id,omitempty"`
	Filename       string    `json:"filename,omitempty"`
	SizeBytes      int64     `json:"size_bytes"`
	SHA256Checksum string    `json:"sha256_checksum"`
	StoredAt       time.Time `json:"stored_at"`
}

// VerifyResult reflects /verify output from a storage node.
type VerifyResult struct {
	Key            string `json:"key"`
	Exists         bool   `json:"exists"`
	SizeBytes      int64  `json:"size_bytes"`
	ActualSHA256   string `json:"actual_sha256"`
	ExpectedSHA256 string `json:"expected_sha256,omitempty"`
	Valid          bool   `json:"valid"`
}

// FolderMetadata reflects folder metadata persisted on a storage node.
type FolderMetadata struct {
	FolderID      string    `json:"folder_id"`
	Name          string    `json:"name"`
	ParentID      string    `json:"parent_id,omitempty"`
	LogicalPath   string    `json:"logical_path"`
	DeletedInLive bool      `json:"deleted_in_live,omitempty"`
	CreatedAt     time.Time `json:"created_at,omitempty"`
	UpdatedAt     time.Time `json:"updated_at,omitempty"`
}

// Client defines storage node operations for dependency injection and testing.
type Client interface {
	Health(ctx context.Context, node NodeTarget) (*HealthResponse, int, error)
	PutObject(ctx context.Context, node NodeTarget, key, expectedSHA256, folderID, filename string, size int64, body io.Reader) (*ObjectMetadata, error)
	GetObject(ctx context.Context, node NodeTarget, key string) (io.ReadCloser, int64, string, error)
	VerifyObject(ctx context.Context, node NodeTarget, key, expectedSHA256 string) (*VerifyResult, error)
	DeleteObject(ctx context.Context, node NodeTarget, key string) error
	ListObjects(ctx context.Context, node NodeTarget) ([]ObjectMetadata, error)

	PutArchive(ctx context.Context, node NodeTarget, fileID, versionID, expectedSHA256, filename string, size int64, body io.Reader) (*ObjectMetadata, error)
	GetArchive(ctx context.Context, node NodeTarget, fileID, versionID string) (io.ReadCloser, int64, string, error)
	VerifyArchive(ctx context.Context, node NodeTarget, fileID, versionID, expectedSHA256 string) (*VerifyResult, error)
	ListArchive(ctx context.Context, node NodeTarget) ([]ObjectMetadata, error)

	PutFolder(ctx context.Context, node NodeTarget, meta FolderMetadata) (*FolderMetadata, error)
	DeleteFolder(ctx context.Context, node NodeTarget, folderID string) error
	ListFolders(ctx context.Context, node NodeTarget) ([]FolderMetadata, error)
}

// HTTPClient implements Client over HTTP/HTTPS with streaming and timeouts.
type HTTPClient struct {
	metaClient   *http.Client
	streamClient *http.Client
}

// NewHTTPClient creates a production HTTPClient.
func NewHTTPClient() *HTTPClient {
	return &HTTPClient{
		metaClient: &http.Client{
			Timeout: 10 * time.Second,
		},
		streamClient: &http.Client{
			Timeout: 10 * time.Minute,
		},
	}
}

func (c *HTTPClient) Health(ctx context.Context, node NodeTarget) (*HealthResponse, int, error) {
	start := time.Now()
	req, err := c.newRequest(ctx, http.MethodGet, node, "/internal/v1/health", nil)
	if err != nil {
		return nil, 0, err
	}
	resp, err := c.metaClient.Do(req)
	latency := int(time.Since(start).Milliseconds())
	if err != nil {
		return nil, latency, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, latency, decodeAPIError(resp)
	}
	var out HealthResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, latency, err
	}
	return &out, latency, nil
}

func (c *HTTPClient) PutObject(ctx context.Context, node NodeTarget, key, expectedSHA256, folderID, filename string, size int64, body io.Reader) (*ObjectMetadata, error) {
	req, err := c.newRequest(ctx, http.MethodPut, node, "/internal/v1/objects/"+key, body)
	if err != nil {
		return nil, err
	}
	if size >= 0 {
		req.ContentLength = size
	}
	if expectedSHA256 != "" {
		req.Header.Set("X-Expected-SHA256", expectedSHA256)
	}
	if folderID != "" {
		req.Header.Set("X-Folder-ID", folderID)
	}
	if filename != "" {
		req.Header.Set("X-Original-Filename", filename)
	}
	resp, err := c.streamClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, decodeAPIError(resp)
	}
	var meta ObjectMetadata
	if err := json.NewDecoder(resp.Body).Decode(&meta); err != nil {
		return nil, err
	}
	return &meta, nil
}

func (c *HTTPClient) GetObject(ctx context.Context, node NodeTarget, key string) (io.ReadCloser, int64, string, error) {
	req, err := c.newRequest(ctx, http.MethodGet, node, "/internal/v1/objects/"+key, nil)
	if err != nil {
		return nil, 0, "", err
	}
	resp, err := c.streamClient.Do(req)
	if err != nil {
		return nil, 0, "", err
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		return nil, 0, "", decodeAPIError(resp)
	}
	size, _ := strconv.ParseInt(resp.Header.Get("Content-Length"), 10, 64)
	sum := resp.Header.Get("X-SHA256-Checksum")
	return resp.Body, size, sum, nil
}

func (c *HTTPClient) VerifyObject(ctx context.Context, node NodeTarget, key, expectedSHA256 string) (*VerifyResult, error) {
	payload, _ := json.Marshal(map[string]string{"expected_sha256": expectedSHA256})
	req, err := c.newRequest(ctx, http.MethodPost, node, "/internal/v1/objects/"+key+"/verify", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.metaClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, decodeAPIError(resp)
	}
	var out VerifyResult
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *HTTPClient) DeleteObject(ctx context.Context, node NodeTarget, key string) error {
	req, err := c.newRequest(ctx, http.MethodDelete, node, "/internal/v1/objects/"+key, nil)
	if err != nil {
		return err
	}
	resp, err := c.metaClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return decodeAPIError(resp)
	}
	return nil
}

func (c *HTTPClient) ListObjects(ctx context.Context, node NodeTarget) ([]ObjectMetadata, error) {
	req, err := c.newRequest(ctx, http.MethodGet, node, "/internal/v1/objects", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.metaClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, decodeAPIError(resp)
	}
	var out struct {
		Objects []ObjectMetadata `json:"objects"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out.Objects, nil
}

func (c *HTTPClient) PutArchive(ctx context.Context, node NodeTarget, fileID, versionID, expectedSHA256, filename string, size int64, body io.Reader) (*ObjectMetadata, error) {
	req, err := c.newRequest(ctx, http.MethodPut, node, fmt.Sprintf("/internal/v1/archive/%s/%s", fileID, versionID), body)
	if err != nil {
		return nil, err
	}
	if size >= 0 {
		req.ContentLength = size
	}
	if expectedSHA256 != "" {
		req.Header.Set("X-Expected-SHA256", expectedSHA256)
	}
	if filename != "" {
		req.Header.Set("X-Original-Filename", filename)
	}
	resp, err := c.streamClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, decodeAPIError(resp)
	}
	var meta ObjectMetadata
	if err := json.NewDecoder(resp.Body).Decode(&meta); err != nil {
		return nil, err
	}
	return &meta, nil
}

func (c *HTTPClient) GetArchive(ctx context.Context, node NodeTarget, fileID, versionID string) (io.ReadCloser, int64, string, error) {
	req, err := c.newRequest(ctx, http.MethodGet, node, fmt.Sprintf("/internal/v1/archive/%s/%s", fileID, versionID), nil)
	if err != nil {
		return nil, 0, "", err
	}
	resp, err := c.streamClient.Do(req)
	if err != nil {
		return nil, 0, "", err
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		return nil, 0, "", decodeAPIError(resp)
	}
	size, _ := strconv.ParseInt(resp.Header.Get("Content-Length"), 10, 64)
	sum := resp.Header.Get("X-SHA256-Checksum")
	return resp.Body, size, sum, nil
}

func (c *HTTPClient) VerifyArchive(ctx context.Context, node NodeTarget, fileID, versionID, expectedSHA256 string) (*VerifyResult, error) {
	payload, _ := json.Marshal(map[string]string{"expected_sha256": expectedSHA256})
	req, err := c.newRequest(ctx, http.MethodPost, node, fmt.Sprintf("/internal/v1/archive/%s/%s/verify", fileID, versionID), bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.metaClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, decodeAPIError(resp)
	}
	var out VerifyResult
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *HTTPClient) ListArchive(ctx context.Context, node NodeTarget) ([]ObjectMetadata, error) {
	req, err := c.newRequest(ctx, http.MethodGet, node, "/internal/v1/archive", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.metaClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, decodeAPIError(resp)
	}
	var out struct {
		Archives []ObjectMetadata `json:"archives"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out.Archives, nil
}

func (c *HTTPClient) PutFolder(ctx context.Context, node NodeTarget, meta FolderMetadata) (*FolderMetadata, error) {
	payload, err := json.Marshal(meta)
	if err != nil {
		return nil, err
	}
	req, err := c.newRequest(ctx, http.MethodPut, node, "/internal/v1/folders/"+meta.FolderID, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.metaClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return nil, decodeAPIError(resp)
	}
	var saved FolderMetadata
	if err := json.NewDecoder(resp.Body).Decode(&saved); err != nil {
		return nil, err
	}
	return &saved, nil
}

func (c *HTTPClient) DeleteFolder(ctx context.Context, node NodeTarget, folderID string) error {
	req, err := c.newRequest(ctx, http.MethodDelete, node, "/internal/v1/folders/"+folderID, nil)
	if err != nil {
		return err
	}
	resp, err := c.metaClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return decodeAPIError(resp)
	}
	return nil
}

func (c *HTTPClient) ListFolders(ctx context.Context, node NodeTarget) ([]FolderMetadata, error) {
	req, err := c.newRequest(ctx, http.MethodGet, node, "/internal/v1/folders", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.metaClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, decodeAPIError(resp)
	}
	var out struct {
		Folders []FolderMetadata `json:"folders"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out.Folders, nil
}

func (c *HTTPClient) newRequest(ctx context.Context, method string, node NodeTarget, path string, body io.Reader) (*http.Request, error) {
	u := strings.TrimRight(node.URL, "/") + path
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+node.Token)
	return req, nil
}

func decodeAPIError(resp *http.Response) error {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	var payload struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &payload)
	msg := payload.Error.Message
	if msg == "" {
		msg = strings.TrimSpace(string(raw))
	}
	switch resp.StatusCode {
	case http.StatusNotFound:
		return fmt.Errorf("%w: %s", ErrNotFound, msg)
	case http.StatusConflict:
		return fmt.Errorf("%w: %s", ErrArchiveImmutable, msg)
	case http.StatusForbidden:
		if payload.Error.Code == "archive_immutable" {
			return fmt.Errorf("%w: %s", ErrArchiveImmutable, msg)
		}
		return fmt.Errorf("%w: %s", ErrForbidden, msg)
	case http.StatusUnprocessableEntity:
		return fmt.Errorf("%w: %s", ErrChecksumMismatch, msg)
	default:
		return fmt.Errorf("storage node HTTP %d: %s", resp.StatusCode, msg)
	}
}

