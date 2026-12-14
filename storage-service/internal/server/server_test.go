package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"vaultsync/storage/internal/config"
	"vaultsync/storage/internal/store"
)

func newTestServer(t *testing.T, role config.Role) *httptest.Server {
	t.Helper()
	cfg := &config.Config{
		NodeName:    "test-" + string(role),
		Role:        role,
		Region:      "nyc3",
		StorageRoot: t.TempDir(),
		AuthToken:   "test-secret-token-0123456789",
		MaxFileSize: 1024 * 1024,
	}
	st, err := store.New(cfg.StorageRoot, cfg.Role, cfg.MaxFileSize)
	if err != nil {
		t.Fatal(err)
	}
	srv := New(cfg, st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return httptest.NewServer(srv.Handler())
}

func TestAuthEnforcementAndHealth(t *testing.T) {
	ts := newTestServer(t, config.RolePrimary)
	defer ts.Close()

	// Unauthenticated request rejected
	resp, err := http.Get(ts.URL + "/internal/v1/health")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", resp.StatusCode)
	}

	// Authenticated request succeeds
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/internal/v1/health", nil)
	req.Header.Set("Authorization", "Bearer test-secret-token-0123456789")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with valid token, got %d", resp.StatusCode)
	}
}

func TestHTTPObjectAndArchiveEndpoints(t *testing.T) {
	primary := newTestServer(t, config.RolePrimary)
	defer primary.Close()
	archive := newTestServer(t, config.RoleArchive)
	defer archive.Close()

	const token = "Bearer test-secret-token-0123456789"

	// Put folder on primary
	folderBody, _ := json.Marshal(map[string]string{
		"name":         "Private folder",
		"logical_path": "/Private folder",
	})
	req, _ := http.NewRequest(http.MethodPut, primary.URL+"/internal/v1/folders/fld_1", bytes.NewReader(folderBody))
	req.Header.Set("Authorization", token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("put folder failed: status=%v err=%v", resp.StatusCode, err)
	}
	_ = resp.Body.Close()

	// Put object on primary
	req, _ = http.NewRequest(http.MethodPut, primary.URL+"/internal/v1/objects/obj_1", bytes.NewReader([]byte("file-bytes")))
	req.Header.Set("Authorization", token)
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("put object failed: err=%v", err)
	}
	_ = resp.Body.Close()

	// Put archive version
	req, _ = http.NewRequest(http.MethodPut, archive.URL+"/internal/v1/archive/file_1/ver_1", bytes.NewReader([]byte("file-bytes")))
	req.Header.Set("Authorization", token)
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("put archive failed: err=%v", err)
	}
	_ = resp.Body.Close()

	// Delete archive version is forbidden
	req, _ = http.NewRequest(http.MethodDelete, archive.URL+"/internal/v1/archive/file_1/ver_1", nil)
	req.Header.Set("Authorization", token)
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 deleting archive, got %v err=%v", resp.StatusCode, err)
	}
	_ = resp.Body.Close()
}

