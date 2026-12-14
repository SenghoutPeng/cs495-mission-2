package integration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const testStorageToken = "integration-test-storage-token-0123456789"

type fileRec struct {
	ID                string `json:"id"`
	FolderID          string `json:"folder_id"`
	Name              string `json:"name"`
	SHA256Checksum    string `json:"sha256_checksum"`
	StorageKey        string `json:"storage_key"`
	CurrentVersion    int    `json:"current_version"`
	UploadStatus      string `json:"upload_status"`
	ReplicationStatus string `json:"replication_status"`
	ArchiveStatus     string `json:"archive_status"`
}

type folderRec struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	StorageKey string `json:"storage_key"`
}

type versionRec struct {
	ID              string `json:"id"`
	VersionNumber   int    `json:"version_number"`
	SHA256Checksum  string `json:"sha256_checksum"`
	OperationType   string `json:"operation_type"`
	ArchiveVerified bool   `json:"archive_verified"`
}

type syncRunRec struct {
	ID            string `json:"id"`
	Status        string `json:"status"`
	CheckedItems  int    `json:"checked_items"`
	RepairedItems int    `json:"repaired_items"`
	FailedItems   int    `json:"failed_items"`
	Summary       string `json:"summary"`
}

type proc struct {
	cmd  *exec.Cmd
	addr string
	root string
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func buildBinary(t *testing.T, dir, pkg, outPath string) {
	t.Helper()
	cmd := exec.Command("go", "build", "-o", outPath, pkg)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build %s in %s failed: %v\n%s", pkg, dir, err, string(out))
	}
}

func startStorageProc(t *testing.T, bin, role, root, addr string) *proc {
	t.Helper()
	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(),
		"STORAGE_NODE_NAME=test-"+role,
		"STORAGE_ROLE="+role,
		"STORAGE_REGION=test-"+role,
		"STORAGE_ROOT="+root,
		"STORAGE_AUTH_TOKEN="+testStorageToken,
		"STORAGE_LISTEN_ADDR="+addr,
		"MAX_FILE_SIZE_BYTES=67108864",
	)
	var logBuf bytes.Buffer
	cmd.Stdout = &logBuf
	cmd.Stderr = &logBuf
	if err := cmd.Start(); err != nil {
		t.Fatalf("start storage %s: %v", role, err)
	}

	waitHealthy(t, "http://"+addr+"/internal/v1/health", testStorageToken, &logBuf)
	return &proc{cmd: cmd, addr: addr, root: root}
}

func (p *proc) stop() {
	if p == nil || p.cmd == nil || p.cmd.Process == nil {
		return
	}
	_ = p.cmd.Process.Signal(os.Interrupt)
	done := make(chan error, 1)
	go func() { done <- p.cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		_ = p.cmd.Process.Kill()
		<-done
	}
}

func waitHealthy(t *testing.T, url, bearer string, logBuf *bytes.Buffer) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		req, _ := http.NewRequest(http.MethodGet, url, nil)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("service %s failed healthcheck within 15s; logs:\n%s", url, logBuf.String())
}

func shaHex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func TestDistributedSystemLifecycle(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://vaultsync:vaultsync_dev_pg_pass@localhost:5433/vaultsync?sslmode=disable"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatalf("connect postgres (%s): %v", dbURL, err)
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("ping postgres: %v", err)
	}

	// Build real binaries
	binDir := t.TempDir()
	storageBin := filepath.Join(binDir, "storage-service")
	apiBin := filepath.Join(binDir, "vaultsync-api")
	migrateBin := filepath.Join(binDir, "vaultsync-migrate")

	buildBinary(t, "../../storage-service", "./cmd/storage", storageBin)
	buildBinary(t, "../../backend", "./cmd/api", apiBin)
	buildBinary(t, "../../backend", "./cmd/migrate", migrateBin)

	// Reset DB & run real migrations + dev seed
	resetDatabase(t, ctx, pool)
	migCmd := exec.Command(migrateBin, "--database-url", dbURL, "--migrations-dir", "../../migrations", "--seed=true", "--env=test")
	if out, err := migCmd.CombinedOutput(); err != nil {
		t.Fatalf("migrate failed: %v\n%s", err, string(out))
	}

	// Start 3 independent storage-service processes
	priRoot := t.TempDir()
	secRoot := t.TempDir()
	arcRoot := t.TempDir()

	priProc := startStorageProc(t, storageBin, "primary", priRoot, freeAddr(t))
	defer priProc.stop()
	secAddr := freeAddr(t)
	secProc := startStorageProc(t, storageBin, "secondary", secRoot, secAddr)
	defer func() { secProc.stop() }()
	arcProc := startStorageProc(t, storageBin, "archive", arcRoot, freeAddr(t))
	defer arcProc.stop()

	// Start real vaultsync-api process
	apiAddr := freeAddr(t)
	apiCmd := exec.Command(apiBin)
	apiCmd.Env = append(os.Environ(),
		"APP_ENV=test",
		"API_LISTEN_ADDR="+apiAddr,
		"DATABASE_URL="+dbURL,
		"JWT_SECRET=integration-test-jwt-secret-key-at-least-32-chars",
		"COOKIE_SECURE=false",
		"CORS_ALLOWED_ORIGINS=http://localhost:3000",
		"MAX_UPLOAD_SIZE_BYTES=67108864",
		"UPLOAD_TEMP_DIR="+t.TempDir(),
		"MIGRATIONS_DIR=../../migrations",
		"OPENAPI_SPEC_PATH=../../docs/openapi.yaml",
		"PRIMARY_STORAGE_NAME=test-primary",
		"PRIMARY_STORAGE_REGION=nyc3",
		"PRIMARY_STORAGE_URL=http://"+priProc.addr,
		"PRIMARY_STORAGE_TOKEN="+testStorageToken,
		"SECONDARY_STORAGE_NAME=test-secondary",
		"SECONDARY_STORAGE_REGION=sfo3",
		"SECONDARY_STORAGE_URL=http://"+secProc.addr,
		"SECONDARY_STORAGE_TOKEN="+testStorageToken,
		"ARCHIVE_STORAGE_NAME=test-archive",
		"ARCHIVE_STORAGE_REGION=fra1",
		"ARCHIVE_STORAGE_URL=http://"+arcProc.addr,
		"ARCHIVE_STORAGE_TOKEN="+testStorageToken,
		"WORKER_POLL_INTERVAL_MS=150",
		"WORKER_BACKOFF_BASE_MS=200",
		"HEALTH_CHECK_INTERVAL_S=2",
		"LOGIN_RATE_LIMIT_PER_MIN=100",
	)
	var apiLog bytes.Buffer
	apiCmd.Stdout = &apiLog
	apiCmd.Stderr = &apiLog
	if err := apiCmd.Start(); err != nil {
		t.Fatalf("start vaultsync-api: %v", err)
	}
	defer func() {
		_ = apiCmd.Process.Signal(os.Interrupt)
		_ = apiCmd.Wait()
	}()

	apiURL := "http://" + apiAddr
	waitHealthy(t, apiURL+"/healthz", "", &apiLog)

	// Authenticate as admin & normal user
	adminToken := loginAs(t, apiURL, "admin@example.com", "password")
	aliceToken := loginAs(t, apiURL, "user@example.com", "password")

	// -------------------------------------------------------------------------
	// TEST CASE 1: Create "Private folder" -> verify on Primary, Secondary, Archive
	// -------------------------------------------------------------------------
	folderResp := doJSONRequest(t, http.MethodPost, apiURL+"/api/folders", adminToken, map[string]any{
		"name": "Private folder",
	})
	var folderPayload struct {
		Folder folderRec `json:"folder"`
	}
	decodeBody(t, folderResp, http.StatusCreated, &folderPayload)
	privateFolder := folderPayload.Folder

	// Normal user Alice without explicit grant must receive 403 Forbidden
	aliceDenied := doJSONRequest(t, http.MethodGet, apiURL+"/api/folders/"+privateFolder.ID, aliceToken, nil)
	_ = aliceDenied.Body.Close()
	if aliceDenied.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for alice on Private folder, got %d", aliceDenied.StatusCode)
	}

	for _, pair := range []struct {
		name string
		root string
		sub  string
	}{
		{"primary", priRoot, "files"},
		{"secondary", secRoot, "files"},
		{"archive", arcRoot, "archive"},
	} {
		dirPath := filepath.Join(pair.root, pair.sub, "folders", privateFolder.ID)
		metaPath := filepath.Join(pair.root, "metadata", "folders", privateFolder.ID+".json")
		if _, err := os.Stat(dirPath); err != nil {
			t.Fatalf("expected folder dir on %s at %s: %v", pair.name, dirPath, err)
		}
		if _, err := os.Stat(metaPath); err != nil {
			t.Fatalf("expected folder metadata on %s at %s: %v", pair.name, metaPath, err)
		}
	}

	// -------------------------------------------------------------------------
	// TEST CASE 2: Upload file -> verify on Primary, Secondary, Archive
	// -------------------------------------------------------------------------
	v1Bytes := []byte("VaultSync version 1 payload — distributed integrity check")
	v1Hash := shaHex(v1Bytes)
	uploaded := uploadFile(t, apiURL, adminToken, privateFolder.ID, "report.txt", v1Bytes)
	if uploaded.UploadStatus != "uploaded" || uploaded.SHA256Checksum != v1Hash {
		t.Fatalf("unexpected upload metadata: %+v", uploaded)
	}

	replicatedFile := waitForFileStatus(t, apiURL, adminToken, uploaded.ID, "replicated", "archived")
	assertFileOnDisk(t, filepath.Join(priRoot, "files", replicatedFile.StorageKey), v1Bytes)
	assertFileOnDisk(t, filepath.Join(secRoot, "files", replicatedFile.StorageKey), v1Bytes)

	versions := listVersions(t, apiURL, adminToken, replicatedFile.ID)
	if len(versions) != 1 || !versions[0].ArchiveVerified {
		t.Fatalf("expected 1 verified archive version, got %+v", versions)
	}
	v1ID := versions[0].ID
	assertFileOnDisk(t, filepath.Join(arcRoot, "archive", replicatedFile.ID, v1ID), v1Bytes)

	// -------------------------------------------------------------------------
	// VERSION REPLACE & NON-DESTRUCTIVE RESTORE
	// -------------------------------------------------------------------------
	v2Bytes := []byte("VaultSync version 2 updated payload!")
	v2Upload := uploadFile(t, apiURL, adminToken, privateFolder.ID, "report.txt", v2Bytes)
	if v2Upload.CurrentVersion != 2 {
		t.Fatalf("expected version 2 on replace, got %d", v2Upload.CurrentVersion)
	}
	waitForFileStatus(t, apiURL, adminToken, replicatedFile.ID, "replicated", "archived")

	versions = listVersions(t, apiURL, adminToken, replicatedFile.ID)
	if len(versions) != 2 {
		t.Fatalf("expected 2 versions after replace, got %d", len(versions))
	}

	restResp := doJSONRequest(t, http.MethodPost,
		fmt.Sprintf("%s/api/files/%s/versions/%s/restore", apiURL, replicatedFile.ID, v1ID),
		adminToken, nil)
	var restPayload struct {
		File fileRec `json:"file"`
	}
	decodeBody(t, restResp, http.StatusOK, &restPayload)
	if restPayload.File.CurrentVersion != 3 || restPayload.File.SHA256Checksum != v1Hash {
		t.Fatalf("expected version 3 matching v1 hash, got %+v", restPayload.File)
	}
	waitForFileStatus(t, apiURL, adminToken, replicatedFile.ID, "replicated", "archived")

	downloaded := downloadBytes(t, fmt.Sprintf("%s/api/files/%s/download", apiURL, replicatedFile.ID), adminToken)
	if !bytes.Equal(downloaded, v1Bytes) {
		t.Fatalf("downloaded restored file bytes mismatch")
	}

	// -------------------------------------------------------------------------
	// TEST CASE 3: Delete file -> removed from Primary & Secondary, preserved in Archive
	// -------------------------------------------------------------------------
	delResp := doJSONRequest(t, http.MethodDelete, apiURL+"/api/files/"+replicatedFile.ID, adminToken, nil)
	_ = delResp.Body.Close()
	if delResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 deleting file, got %d", delResp.StatusCode)
	}

	if _, err := os.Stat(filepath.Join(priRoot, "files", replicatedFile.StorageKey)); !os.IsNotExist(err) {
		t.Fatalf("expected deleted file removed from Primary")
	}
	if _, err := os.Stat(filepath.Join(secRoot, "files", replicatedFile.StorageKey)); !os.IsNotExist(err) {
		t.Fatalf("expected deleted file removed from Secondary")
	}

	archDownloaded := downloadBytes(t,
		fmt.Sprintf("%s/api/files/%s/versions/%s/download", apiURL, replicatedFile.ID, v1ID),
		adminToken)
	if !bytes.Equal(archDownloaded, v1Bytes) {
		t.Fatalf("archived v1 download mismatch after delete")
	}

	arcDelReq, _ := http.NewRequest(http.MethodDelete, fmt.Sprintf("http://%s/internal/v1/archive/%s/%s", arcProc.addr, replicatedFile.ID, v1ID), nil)
	arcDelReq.Header.Set("Authorization", "Bearer "+testStorageToken)
	arcDelResp, err := http.DefaultClient.Do(arcDelReq)
	if err != nil || arcDelResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 deleting archive object, got %v err=%v", arcDelResp, err)
	}
	_ = arcDelResp.Body.Close()

	// -------------------------------------------------------------------------
	// TEST CASE 4: Manual Sync repairs drift, purges orphans, enforces tombstones, preserves archive
	// -------------------------------------------------------------------------
	keepBytes := []byte("authoritative primary content for sync test")
	keepFile := uploadFile(t, apiURL, adminToken, privateFolder.ID, "keep.txt", keepBytes)
	keepFile = waitForFileStatus(t, apiURL, adminToken, keepFile.ID, "replicated", "archived")

	if err := os.WriteFile(filepath.Join(secRoot, "files", keepFile.StorageKey), []byte("corrupted-secondary"), 0o640); err != nil {
		t.Fatal(err)
	}
	_ = os.RemoveAll(filepath.Join(secRoot, "files", "folders", privateFolder.ID))
	_ = os.Remove(filepath.Join(secRoot, "metadata", "folders", privateFolder.ID+".json"))
	if err := os.WriteFile(filepath.Join(secRoot, "files", "obj_orphan_999"), []byte("orphan"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(secRoot, "files", replicatedFile.StorageKey), v1Bytes, 0o640); err != nil {
		t.Fatal(err)
	}

	syncResp := doJSONRequest(t, http.MethodPost, apiURL+"/api/sync", adminToken, nil)
	var syncPayload struct {
		Run syncRunRec `json:"run"`
	}
	decodeBody(t, syncResp, http.StatusOK, &syncPayload)
	if syncPayload.Run.Status != "completed" || syncPayload.Run.FailedItems != 0 || syncPayload.Run.RepairedItems < 4 {
		t.Fatalf("unexpected sync run outcome: %+v", syncPayload.Run)
	}

	assertFileOnDisk(t, filepath.Join(secRoot, "files", keepFile.StorageKey), keepBytes)
	if _, err := os.Stat(filepath.Join(secRoot, "metadata", "folders", privateFolder.ID+".json")); err != nil {
		t.Fatalf("expected Private folder repaired on Secondary: %v", err)
	}
	if _, err := os.Stat(filepath.Join(secRoot, "files", "obj_orphan_999")); !os.IsNotExist(err) {
		t.Fatalf("expected orphan object removed from Secondary")
	}
	if _, err := os.Stat(filepath.Join(secRoot, "files", replicatedFile.StorageKey)); !os.IsNotExist(err) {
		t.Fatalf("expected tombstoned object purged from Secondary")
	}
	assertFileOnDisk(t, filepath.Join(arcRoot, "archive", replicatedFile.ID, v1ID), v1Bytes)

	// -------------------------------------------------------------------------
	// SECONDARY DOWNTIME & AUTOMATIC RECOVERY TEST
	// -------------------------------------------------------------------------
	secProc.stop()
	secProc = nil

	resBytes := []byte("uploaded while secondary storage was offline")
	resFile := uploadFile(t, apiURL, adminToken, privateFolder.ID, "resilience.txt", resBytes)
	if resFile.UploadStatus != "uploaded" {
		t.Fatalf("expected primary upload to succeed while secondary is offline, got %+v", resFile)
	}

	time.Sleep(500 * time.Millisecond)
	statusResp := doJSONRequest(t, http.MethodGet, apiURL+"/api/files/"+resFile.ID, adminToken, nil)
	var curFilePayload struct {
		File fileRec `json:"file"`
	}
	decodeBody(t, statusResp, http.StatusOK, &curFilePayload)
	if curFilePayload.File.ReplicationStatus == "replicated" {
		t.Fatalf("expected replication NOT marked replicated while secondary is offline")
	}

	// Bring Secondary back online at the exact same endpoint
	secProc = startStorageProc(t, storageBin, "secondary", secRoot, secAddr)
	// Probe health so monitor releases retry backoff & nudges worker
	hcResp := doJSONRequest(t, http.MethodGet, apiURL+"/api/storage/health", adminToken, nil)
	_ = hcResp.Body.Close()

	resFile = waitForFileStatus(t, apiURL, adminToken, resFile.ID, "replicated", "archived")
	assertFileOnDisk(t, filepath.Join(secRoot, "files", resFile.StorageKey), resBytes)
}

func resetDatabase(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	_, err := pool.Exec(ctx, `
		DROP SCHEMA public CASCADE;
		CREATE SCHEMA public;
	`)
	if err != nil {
		t.Fatalf("reset schema: %v", err)
	}
}

func loginAs(t *testing.T, baseURL, identifier, password string) string {
	t.Helper()
	resp := doJSONRequest(t, http.MethodPost, baseURL+"/api/auth/login", "", map[string]string{
		"identifier": identifier,
		"password":   password,
	})
	var payload struct {
		Token string `json:"token"`
	}
	decodeBody(t, resp, http.StatusOK, &payload)
	return payload.Token
}

func doJSONRequest(t *testing.T, method, url, bearer string, body any) *http.Response {
	t.Helper()
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, r)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s failed: %v", method, url, err)
	}
	return resp
}

func decodeBody(t *testing.T, resp *http.Response, wantStatus int, dst any) {
	t.Helper()
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != wantStatus {
		t.Fatalf("unexpected HTTP status %d (want %d): %s", resp.StatusCode, wantStatus, string(raw))
	}
	if dst != nil {
		if err := json.Unmarshal(raw, dst); err != nil {
			t.Fatalf("decode response JSON: %v (body=%s)", err, string(raw))
		}
	}
}

func uploadFile(t *testing.T, baseURL, bearer, folderID, filename string, data []byte) fileRec {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("folder_id", folderID)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(data); err != nil {
		t.Fatal(err)
	}
	_ = mw.Close()

	req, err := http.NewRequest(http.MethodPost, baseURL+"/api/files/upload", &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		File fileRec `json:"file"`
	}
	decodeBody(t, resp, http.StatusCreated, &payload)
	return payload.File
}

func waitForFileStatus(t *testing.T, baseURL, bearer, fileID, wantRep, wantArch string) fileRec {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		resp := doJSONRequest(t, http.MethodGet, baseURL+"/api/files/"+fileID, bearer, nil)
		var payload struct {
			File fileRec `json:"file"`
		}
		decodeBody(t, resp, http.StatusOK, &payload)
		if payload.File.ReplicationStatus == wantRep && payload.File.ArchiveStatus == wantArch {
			return payload.File
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for file %s to reach replication=%s archive=%s", fileID, wantRep, wantArch)
	return fileRec{}
}

func listVersions(t *testing.T, baseURL, bearer, fileID string) []versionRec {
	t.Helper()
	resp := doJSONRequest(t, http.MethodGet, fmt.Sprintf("%s/api/files/%s/versions", baseURL, fileID), bearer, nil)
	var payload struct {
		Versions []versionRec `json:"versions"`
	}
	decodeBody(t, resp, http.StatusOK, &payload)
	return payload.Versions
}

func downloadBytes(t *testing.T, url, bearer string) []byte {
	t.Helper()
	resp := doJSONRequest(t, http.MethodGet, url, bearer, nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("download %s returned status %d", url, resp.StatusCode)
	}
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func assertFileOnDisk(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("disk content mismatch at %s", path)
	}
}
