package storageclient

import (
	"context"
	"io"
	"strings"
)

// HybridClient routes storage operations to SSHClient for ssh:// (or bare IP) targets
// and HTTPClient for http:// / https:// targets.
type HybridClient struct {
	http *HTTPClient
	ssh  *SSHClient
}

// NewHybridClient creates a HybridClient supporting both SSH/SFTP and HTTP storage nodes.
func NewHybridClient(sshKeyPath, defaultSSHUser, defaultSSHRoot string) *HybridClient {
	return &HybridClient{
		http: NewHTTPClient(),
		ssh:  NewSSHClient(sshKeyPath, defaultSSHUser, defaultSSHRoot),
	}
}

func (h *HybridClient) pick(node NodeTarget) Client {
	u := strings.ToLower(strings.TrimSpace(node.URL))
	if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		return h.http
	}
	return h.ssh
}

func (h *HybridClient) Health(ctx context.Context, node NodeTarget) (*HealthResponse, int, error) {
	return h.pick(node).Health(ctx, node)
}

func (h *HybridClient) PutObject(ctx context.Context, node NodeTarget, key, expectedSHA256, folderID, filename string, size int64, body io.Reader) (*ObjectMetadata, error) {
	return h.pick(node).PutObject(ctx, node, key, expectedSHA256, folderID, filename, size, body)
}

func (h *HybridClient) GetObject(ctx context.Context, node NodeTarget, key string) (io.ReadCloser, int64, string, error) {
	return h.pick(node).GetObject(ctx, node, key)
}

func (h *HybridClient) VerifyObject(ctx context.Context, node NodeTarget, key, expectedSHA256 string) (*VerifyResult, error) {
	return h.pick(node).VerifyObject(ctx, node, key, expectedSHA256)
}

func (h *HybridClient) DeleteObject(ctx context.Context, node NodeTarget, key string) error {
	return h.pick(node).DeleteObject(ctx, node, key)
}

func (h *HybridClient) ListObjects(ctx context.Context, node NodeTarget) ([]ObjectMetadata, error) {
	return h.pick(node).ListObjects(ctx, node)
}

func (h *HybridClient) PutArchive(ctx context.Context, node NodeTarget, fileID, versionID, expectedSHA256, filename string, size int64, body io.Reader) (*ObjectMetadata, error) {
	return h.pick(node).PutArchive(ctx, node, fileID, versionID, expectedSHA256, filename, size, body)
}

func (h *HybridClient) GetArchive(ctx context.Context, node NodeTarget, fileID, versionID string) (io.ReadCloser, int64, string, error) {
	return h.pick(node).GetArchive(ctx, node, fileID, versionID)
}

func (h *HybridClient) VerifyArchive(ctx context.Context, node NodeTarget, fileID, versionID, expectedSHA256 string) (*VerifyResult, error) {
	return h.pick(node).VerifyArchive(ctx, node, fileID, versionID, expectedSHA256)
}

func (h *HybridClient) ListArchive(ctx context.Context, node NodeTarget) ([]ObjectMetadata, error) {
	return h.pick(node).ListArchive(ctx, node)
}

func (h *HybridClient) PutFolder(ctx context.Context, node NodeTarget, meta FolderMetadata) (*FolderMetadata, error) {
	return h.pick(node).PutFolder(ctx, node, meta)
}

func (h *HybridClient) DeleteFolder(ctx context.Context, node NodeTarget, folderID string) error {
	return h.pick(node).DeleteFolder(ctx, node, folderID)
}

func (h *HybridClient) ListFolders(ctx context.Context, node NodeTarget) ([]FolderMetadata, error) {
	return h.pick(node).ListFolders(ctx, node)
}

