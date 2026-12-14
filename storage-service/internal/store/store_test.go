package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vaultsync/storage/internal/config"
	"vaultsync/storage/internal/safepath"
)

func sha256Hex(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func TestStoreObjectLifecycleAndVerification(t *testing.T) {
	root := t.TempDir()
	st, err := New(root, config.RolePrimary, 1024*1024)
	if err != nil {
		t.Fatalf("New store failed: %v", err)
	}

	payload := []byte("hello distributed storage world")
	sum := sha256Hex(payload)

	// Wrong expected checksum fails without committing
	if _, err := st.PutObject("obj_1", strings.Repeat("0", 64), "folder_1", "hello.txt", bytes.NewReader(payload)); !errors.Is(err, ErrChecksumMismatch) {
		t.Fatalf("expected ErrChecksumMismatch, got %v", err)
	}
	if _, err := st.HeadObject("obj_1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after failed put, got %v", err)
	}

	// Valid upload commits atomically
	meta, err := st.PutObject("obj_1", sum, "folder_1", "hello.txt", bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("PutObject failed: %v", err)
	}
	if meta.SHA256Checksum != sum || meta.SizeBytes != int64(len(payload)) {
		t.Fatalf("unexpected metadata: %+v", meta)
	}

	// Read back
	rc, gotMeta, err := st.GetObject("obj_1")
	if err != nil {
		t.Fatalf("GetObject failed: %v", err)
	}
	gotBytes, _ := io.ReadAll(rc)
	_ = rc.Close()
	if !bytes.Equal(gotBytes, payload) || gotMeta.SHA256Checksum != sum {
		t.Fatalf("read back mismatch")
	}

	// Verify checksum
	ver, err := st.VerifyObject("obj_1", sum)
	if err != nil || !ver.Exists || !ver.Valid {
		t.Fatalf("expected valid verification, got %+v err=%v", ver, err)
	}

	// Simulate bitrot corruption on disk
	if err := os.WriteFile(filepath.Join(root, "files", "obj_1"), []byte("corrupted"), 0o640); err != nil {
		t.Fatal(err)
	}
	ver, err = st.VerifyObject("obj_1", sum)
	if err != nil || !ver.Exists || ver.Valid {
		t.Fatalf("expected invalid verification after corruption, got %+v err=%v", ver, err)
	}

	// Delete object
	if err := st.DeleteObject("obj_1"); err != nil {
		t.Fatalf("DeleteObject failed: %v", err)
	}
	if _, err := st.HeadObject("obj_1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestStoreSizeLimitAndPathTraversal(t *testing.T) {
	root := t.TempDir()
	st, err := New(root, config.RoleSecondary, 10)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := st.PutObject("big_obj", "", "", "big.bin", bytes.NewReader(make([]byte, 11))); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("expected ErrTooLarge, got %v", err)
	}
	if _, err := st.PutObject("../escape", "", "", "evil.txt", bytes.NewReader([]byte("x"))); !errors.Is(err, safepath.ErrInvalidKey) {
		t.Fatalf("expected ErrInvalidKey, got %v", err)
	}
}

func TestArchiveImmutabilityAndFolders(t *testing.T) {
	root := t.TempDir()
	st, err := New(root, config.RoleArchive, 1024*1024)
	if err != nil {
		t.Fatal(err)
	}

	// Active object ops prohibited on archive role
	if _, err := st.PutObject("obj_1", "", "", "a.txt", bytes.NewReader([]byte("hi"))); !errors.Is(err, ErrForbiddenRole) {
		t.Fatalf("expected ErrForbiddenRole on PutObject, got %v", err)
	}
	if err := st.DeleteObject("obj_1"); !errors.Is(err, ErrForbiddenRole) {
		t.Fatalf("expected ErrForbiddenRole on DeleteObject, got %v", err)
	}

	v1 := []byte("version 1 data")
	v1Sum := sha256Hex(v1)
	if _, err := st.PutArchive("file_1", "ver_1", v1Sum, "doc.txt", bytes.NewReader(v1)); err != nil {
		t.Fatalf("PutArchive failed: %v", err)
	}

	// Idempotent re-put with same checksum succeeds
	if _, err := st.PutArchive("file_1", "ver_1", v1Sum, "doc.txt", bytes.NewReader(v1)); err != nil {
		t.Fatalf("idempotent PutArchive failed: %v", err)
	}

	// Overwrite with different content fails
	v2 := []byte("tampered data")
	if _, err := st.PutArchive("file_1", "ver_1", sha256Hex(v2), "doc.txt", bytes.NewReader(v2)); !errors.Is(err, ErrArchiveImmutable) {
		t.Fatalf("expected ErrArchiveImmutable, got %v", err)
	}

	// Delete archive always fails
	if err := st.DeleteArchive("file_1", "ver_1"); !errors.Is(err, ErrArchiveImmutable) {
		t.Fatalf("expected ErrArchiveImmutable on delete, got %v", err)
	}

	// Folder creation & soft-delete on archive
	if _, err := st.PutFolder(FolderMetadata{
		FolderID:    "fld_1",
		Name:        "Private folder",
		LogicalPath: "/Private folder",
	}); err != nil {
		t.Fatalf("PutFolder failed: %v", err)
	}
	if err := st.DeleteFolder("fld_1"); err != nil {
		t.Fatalf("DeleteFolder on archive failed: %v", err)
	}
	fm, err := st.GetFolder("fld_1")
	if err != nil || !fm.DeletedInLive {
		t.Fatalf("expected folder metadata retained with DeletedInLive=true, got %+v err=%v", fm, err)
	}
}

