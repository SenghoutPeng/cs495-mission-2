package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"vaultsync/storage/internal/config"
	"vaultsync/storage/internal/safepath"
)

var (
	ErrNotFound         = errors.New("not found")
	ErrTooLarge         = errors.New("file exceeds maximum allowed size")
	ErrChecksumMismatch = errors.New("sha256 checksum mismatch")
	ErrForbiddenRole    = errors.New("operation not permitted on this storage role")
	ErrArchiveImmutable = errors.New("archive storage objects are immutable")
)

// ObjectMetadata describes a stored file or archive version on disk.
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

// FolderMetadata describes a logical folder persisted on the storage node.
type FolderMetadata struct {
	FolderID      string    `json:"folder_id"`
	Name          string    `json:"name"`
	ParentID      string    `json:"parent_id,omitempty"`
	LogicalPath   string    `json:"logical_path"`
	DeletedInLive bool      `json:"deleted_in_live,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// DiskStats holds filesystem capacity metrics for the storage root.
type DiskStats struct {
	TotalBytes uint64 `json:"total_bytes"`
	UsedBytes  uint64 `json:"used_bytes"`
	FreeBytes  uint64 `json:"free_bytes"`
}

// VerifyResult contains the outcome of re-hashing an object on disk.
type VerifyResult struct {
	Key            string `json:"key"`
	Exists         bool   `json:"exists"`
	SizeBytes      int64  `json:"size_bytes"`
	ActualSHA256   string `json:"actual_sha256"`
	ExpectedSHA256 string `json:"expected_sha256,omitempty"`
	Valid          bool   `json:"valid"`
}

// Store provides safe, atomic, checksum-verified filesystem storage.
type Store struct {
	root        string
	role        config.Role
	maxFileSize int64
	mu          sync.RWMutex
}

// New initializes a Store and ensures required subdirectories exist.
func New(root string, role config.Role, maxFileSize int64) (*Store, error) {
	absRoot, err := filepath.Abs(filepath.Clean(root))
	if err != nil {
		return nil, fmt.Errorf("resolve storage root: %w", err)
	}

	dirs := []string{
		filepath.Join(absRoot, "files"),
		filepath.Join(absRoot, "files", "folders"),
		filepath.Join(absRoot, "temporary"),
		filepath.Join(absRoot, "archive"),
		filepath.Join(absRoot, "archive", "folders"),
		filepath.Join(absRoot, "metadata", "files"),
		filepath.Join(absRoot, "metadata", "folders"),
		filepath.Join(absRoot, "metadata", "archive"),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o750); err != nil {
			return nil, fmt.Errorf("create storage dir %s: %w", d, err)
		}
	}

	return &Store{
		root:        absRoot,
		role:        role,
		maxFileSize: maxFileSize,
	}, nil
}

// Root returns the absolute storage root path.
func (s *Store) Root() string {
	return s.root
}

// Role returns the configured storage role.
func (s *Store) Role() config.Role {
	return s.role
}

// PutObject streams an active object to temporary storage, verifies size & SHA-256,
// and atomically commits both data and sidecar metadata.
func (s *Store) PutObject(key, expectedSHA256, folderID, filename string, r io.Reader) (*ObjectMetadata, error) {
	if s.role == config.RoleArchive {
		return nil, fmt.Errorf("%w: cannot write active objects to archive node", ErrForbiddenRole)
	}
	if err := safepath.ValidateKey(key); err != nil {
		return nil, err
	}
	if folderID != "" {
		if err := safepath.ValidateKey(folderID); err != nil {
			return nil, err
		}
	}

	dataPath, err := safepath.ResolveUnder(s.root, "files", key)
	if err != nil {
		return nil, err
	}
	metaPath, err := safepath.ResolveUnder(s.root, "metadata", "files", key+".json")
	if err != nil {
		return nil, err
	}

	sizeBytes, actualHash, tmpPath, err := s.writeTempAndHash(r, expectedSHA256)
	if err != nil {
		return nil, err
	}
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.Rename(tmpPath, dataPath); err != nil {
		return nil, fmt.Errorf("commit object %s: %w", key, err)
	}
	cleanupTmp = false

	meta := &ObjectMetadata{
		Key:            key,
		FolderID:       folderID,
		Filename:       filename,
		SizeBytes:      sizeBytes,
		SHA256Checksum: actualHash,
		StoredAt:       time.Now().UTC(),
	}
	if err := s.writeMetadataAtomic(metaPath, meta); err != nil {
		return nil, err
	}
	return meta, nil
}

// GetObject opens an active object for streaming and returns its metadata.
func (s *Store) GetObject(key string) (io.ReadCloser, *ObjectMetadata, error) {
	if s.role == config.RoleArchive {
		return nil, nil, fmt.Errorf("%w: archive node does not serve active objects", ErrForbiddenRole)
	}
	if err := safepath.ValidateKey(key); err != nil {
		return nil, nil, err
	}
	dataPath, err := safepath.ResolveUnder(s.root, "files", key)
	if err != nil {
		return nil, nil, err
	}
	metaPath, err := safepath.ResolveUnder(s.root, "metadata", "files", key+".json")
	if err != nil {
		return nil, nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	f, err := os.Open(dataPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, ErrNotFound
		}
		return nil, nil, fmt.Errorf("open object %s: %w", key, err)
	}

	meta, err := readObjectMetadata(metaPath, dataPath, key)
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	return f, meta, nil
}

// HeadObject returns metadata for an active object without streaming its bytes.
func (s *Store) HeadObject(key string) (*ObjectMetadata, error) {
	if s.role == config.RoleArchive {
		return nil, fmt.Errorf("%w: archive node does not store active objects", ErrForbiddenRole)
	}
	if err := safepath.ValidateKey(key); err != nil {
		return nil, err
	}
	dataPath, err := safepath.ResolveUnder(s.root, "files", key)
	if err != nil {
		return nil, err
	}
	metaPath, err := safepath.ResolveUnder(s.root, "metadata", "files", key+".json")
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	if _, err := os.Stat(dataPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return readObjectMetadata(metaPath, dataPath, key)
}

// VerifyObject recomputes the SHA-256 checksum of an active object directly from disk.
func (s *Store) VerifyObject(key, expectedSHA256 string) (*VerifyResult, error) {
	if s.role == config.RoleArchive {
		return nil, fmt.Errorf("%w: archive node does not store active objects", ErrForbiddenRole)
	}
	if err := safepath.ValidateKey(key); err != nil {
		return nil, err
	}
	dataPath, err := safepath.ResolveUnder(s.root, "files", key)
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	return verifyFileOnDisk(key, dataPath, expectedSHA256)
}

// DeleteObject removes an active object and its metadata (idempotent if absent).
func (s *Store) DeleteObject(key string) error {
	if s.role == config.RoleArchive {
		return fmt.Errorf("%w: cannot delete active objects on archive node", ErrForbiddenRole)
	}
	if err := safepath.ValidateKey(key); err != nil {
		return err
	}
	dataPath, err := safepath.ResolveUnder(s.root, "files", key)
	if err != nil {
		return err
	}
	metaPath, err := safepath.ResolveUnder(s.root, "metadata", "files", key+".json")
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.Remove(dataPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove object %s: %w", key, err)
	}
	if err := os.Remove(metaPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove object metadata %s: %w", key, err)
	}
	return nil
}

// ListObjects returns metadata for all active file objects currently on disk.
func (s *Store) ListObjects() ([]ObjectMetadata, error) {
	if s.role == config.RoleArchive {
		return []ObjectMetadata{}, nil
	}
	filesDir, err := safepath.ResolveUnder(s.root, "files")
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	entries, err := os.ReadDir(filesDir)
	if err != nil {
		return nil, err
	}

	out := make([]ObjectMetadata, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		key := entry.Name()
		if err := safepath.ValidateKey(key); err != nil {
			continue
		}
		dataPath := filepath.Join(filesDir, key)
		metaPath, err := safepath.ResolveUnder(s.root, "metadata", "files", key+".json")
		if err != nil {
			continue
		}
		meta, err := readObjectMetadata(metaPath, dataPath, key)
		if err != nil {
			continue
		}
		out = append(out, *meta)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// PutArchive writes an immutable versioned file snapshot into archive/<fileID>/<versionID>.
func (s *Store) PutArchive(fileID, versionID, expectedSHA256, filename string, r io.Reader) (*ObjectMetadata, error) {
	if err := safepath.ValidateKey(fileID); err != nil {
		return nil, err
	}
	if err := safepath.ValidateKey(versionID); err != nil {
		return nil, err
	}

	archiveDir, err := safepath.ResolveUnder(s.root, "archive", fileID)
	if err != nil {
		return nil, err
	}
	dataPath, err := safepath.ResolveUnder(s.root, "archive", fileID, versionID)
	if err != nil {
		return nil, err
	}
	metaKey := fileID + "__" + versionID
	metaPath, err := safepath.ResolveUnder(s.root, "metadata", "archive", metaKey+".json")
	if err != nil {
		return nil, err
	}

	sizeBytes, actualHash, tmpPath, err := s.writeTempAndHash(r, expectedSHA256)
	if err != nil {
		return nil, err
	}
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	s.mu.Lock()
	defer s.mu.Unlock()

	// Enforce archive immutability: identical hash is idempotent; different hash is rejected.
	if _, statErr := os.Stat(dataPath); statErr == nil {
		existing, verErr := verifyFileOnDisk(metaKey, dataPath, "")
		if verErr == nil && existing.ActualSHA256 == actualHash {
			meta, err := readObjectMetadata(metaPath, dataPath, metaKey)
			if err == nil {
				meta.FileID = fileID
				meta.VersionID = versionID
				return meta, nil
			}
		}
		return nil, fmt.Errorf("%w: version %s of file %s already exists with different content", ErrArchiveImmutable, versionID, fileID)
	}

	if err := os.MkdirAll(archiveDir, 0o750); err != nil {
		return nil, fmt.Errorf("create archive dir: %w", err)
	}
	if err := os.Rename(tmpPath, dataPath); err != nil {
		return nil, fmt.Errorf("commit archive object: %w", err)
	}
	cleanupTmp = false

	meta := &ObjectMetadata{
		Key:            fileID + "/" + versionID,
		FileID:         fileID,
		VersionID:      versionID,
		Filename:       filename,
		SizeBytes:      sizeBytes,
		SHA256Checksum: actualHash,
		StoredAt:       time.Now().UTC(),
	}
	if err := s.writeMetadataAtomic(metaPath, meta); err != nil {
		return nil, err
	}
	return meta, nil
}

// GetArchive opens an archived version for streaming.
func (s *Store) GetArchive(fileID, versionID string) (io.ReadCloser, *ObjectMetadata, error) {
	if err := safepath.ValidateKey(fileID); err != nil {
		return nil, nil, err
	}
	if err := safepath.ValidateKey(versionID); err != nil {
		return nil, nil, err
	}

	dataPath, err := safepath.ResolveUnder(s.root, "archive", fileID, versionID)
	if err != nil {
		return nil, nil, err
	}
	metaKey := fileID + "__" + versionID
	metaPath, err := safepath.ResolveUnder(s.root, "metadata", "archive", metaKey+".json")
	if err != nil {
		return nil, nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	f, err := os.Open(dataPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil, ErrNotFound
		}
		return nil, nil, err
	}
	meta, err := readObjectMetadata(metaPath, dataPath, fileID+"/"+versionID)
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	meta.FileID = fileID
	meta.VersionID = versionID
	return f, meta, nil
}

// VerifyArchive re-hashes an archived version directly from disk.
func (s *Store) VerifyArchive(fileID, versionID, expectedSHA256 string) (*VerifyResult, error) {
	if err := safepath.ValidateKey(fileID); err != nil {
		return nil, err
	}
	if err := safepath.ValidateKey(versionID); err != nil {
		return nil, err
	}

	dataPath, err := safepath.ResolveUnder(s.root, "archive", fileID, versionID)
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	return verifyFileOnDisk(fileID+"/"+versionID, dataPath, expectedSHA256)
}

// ListArchive returns metadata for all archived versions on disk.
func (s *Store) ListArchive() ([]ObjectMetadata, error) {
	archiveRoot, err := safepath.ResolveUnder(s.root, "archive")
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	fileDirs, err := os.ReadDir(archiveRoot)
	if err != nil {
		return nil, err
	}

	var out []ObjectMetadata
	for _, fd := range fileDirs {
		if !fd.IsDir() || fd.Name() == "folders" {
			continue
		}
		fileID := fd.Name()
		if err := safepath.ValidateKey(fileID); err != nil {
			continue
		}
		verEntries, err := os.ReadDir(filepath.Join(archiveRoot, fileID))
		if err != nil {
			continue
		}
		for _, ve := range verEntries {
			if ve.IsDir() {
				continue
			}
			versionID := ve.Name()
			if err := safepath.ValidateKey(versionID); err != nil {
				continue
			}
			dataPath := filepath.Join(archiveRoot, fileID, versionID)
			metaPath, err := safepath.ResolveUnder(s.root, "metadata", "archive", fileID+"__"+versionID+".json")
			if err != nil {
				continue
			}
			meta, err := readObjectMetadata(metaPath, dataPath, fileID+"/"+versionID)
			if err != nil {
				continue
			}
			meta.FileID = fileID
			meta.VersionID = versionID
			out = append(out, *meta)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// DeleteArchive always rejects deletion to protect historical archive integrity.
func (s *Store) DeleteArchive(_, _ string) error {
	return fmt.Errorf("%w: deleting archived versions is prohibited", ErrArchiveImmutable)
}

// PutFolder persists folder presence and metadata on this storage node.
func (s *Store) PutFolder(meta FolderMetadata) (*FolderMetadata, error) {
	if err := safepath.ValidateKey(meta.FolderID); err != nil {
		return nil, err
	}
	if meta.ParentID != "" {
		if err := safepath.ValidateKey(meta.ParentID); err != nil {
			return nil, err
		}
	}

	baseSubdir := "files"
	if s.role == config.RoleArchive {
		baseSubdir = "archive"
	}
	folderDir, err := safepath.ResolveUnder(s.root, baseSubdir, "folders", meta.FolderID)
	if err != nil {
		return nil, err
	}
	metaPath, err := safepath.ResolveUnder(s.root, "metadata", "folders", meta.FolderID+".json")
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := os.MkdirAll(folderDir, 0o750); err != nil {
		return nil, fmt.Errorf("create folder dir: %w", err)
	}

	now := time.Now().UTC()
	if meta.CreatedAt.IsZero() {
		if existingBytes, readErr := os.ReadFile(metaPath); readErr == nil {
			var existing FolderMetadata
			if json.Unmarshal(existingBytes, &existing) == nil && !existing.CreatedAt.IsZero() {
				meta.CreatedAt = existing.CreatedAt
			}
		}
		if meta.CreatedAt.IsZero() {
			meta.CreatedAt = now
		}
	}
	meta.UpdatedAt = now

	if err := s.writeMetadataAtomic(metaPath, &meta); err != nil {
		return nil, err
	}
	return &meta, nil
}

// GetFolder retrieves folder metadata if present on this node.
func (s *Store) GetFolder(folderID string) (*FolderMetadata, error) {
	if err := safepath.ValidateKey(folderID); err != nil {
		return nil, err
	}
	metaPath, err := safepath.ResolveUnder(s.root, "metadata", "folders", folderID+".json")
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	raw, err := os.ReadFile(metaPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	var meta FolderMetadata
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, err
	}
	return &meta, nil
}

// DeleteFolder removes a live folder from primary/secondary, or marks it deleted_in_live on archive.
func (s *Store) DeleteFolder(folderID string) error {
	if err := safepath.ValidateKey(folderID); err != nil {
		return err
	}
	metaPath, err := safepath.ResolveUnder(s.root, "metadata", "folders", folderID+".json")
	if err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.role == config.RoleArchive {
		raw, err := os.ReadFile(metaPath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		var meta FolderMetadata
		if err := json.Unmarshal(raw, &meta); err != nil {
			return err
		}
		meta.DeletedInLive = true
		meta.UpdatedAt = time.Now().UTC()
		return s.writeMetadataAtomic(metaPath, &meta)
	}

	folderDir, err := safepath.ResolveUnder(s.root, "files", "folders", folderID)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(folderDir); err != nil {
		return fmt.Errorf("remove folder dir: %w", err)
	}
	if err := os.Remove(metaPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove folder metadata: %w", err)
	}
	return nil
}

// ListFolders returns all folder metadata entries on this node.
func (s *Store) ListFolders() ([]FolderMetadata, error) {
	metaDir, err := safepath.ResolveUnder(s.root, "metadata", "folders")
	if err != nil {
		return nil, err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	entries, err := os.ReadDir(metaDir)
	if err != nil {
		return nil, err
	}

	out := make([]FolderMetadata, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(metaDir, entry.Name()))
		if err != nil {
			continue
		}
		var meta FolderMetadata
		if err := json.Unmarshal(raw, &meta); err != nil {
			continue
		}
		out = append(out, meta)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].FolderID < out[j].FolderID })
	return out, nil
}

// DiskStats queries filesystem capacity using statfs on the storage root.
func (s *Store) DiskStats() (DiskStats, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(s.root, &stat); err != nil {
		return DiskStats{}, fmt.Errorf("statfs %s: %w", s.root, err)
	}
	total := stat.Blocks * uint64(stat.Bsize)
	free := stat.Bavail * uint64(stat.Bsize)
	used := uint64(0)
	if total >= free {
		used = total - free
	}
	return DiskStats{
		TotalBytes: total,
		UsedBytes:  used,
		FreeBytes:  free,
	}, nil
}

func (s *Store) writeTempAndHash(r io.Reader, expectedSHA256 string) (int64, string, string, error) {
	tmpDir, err := safepath.ResolveUnder(s.root, "temporary")
	if err != nil {
		return 0, "", "", err
	}
	tmpFile, err := os.CreateTemp(tmpDir, "upload-*")
	if err != nil {
		return 0, "", "", fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmpFile.Name()

	cleanup := true
	defer func() {
		if cleanup {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	hasher := sha256.New()
	limited := io.LimitReader(r, s.maxFileSize+1)
	written, err := io.Copy(tmpFile, io.TeeReader(limited, hasher))
	if err != nil {
		return 0, "", "", fmt.Errorf("stream to temp: %w", err)
	}
	if written > s.maxFileSize {
		return 0, "", "", ErrTooLarge
	}

	if err := tmpFile.Sync(); err != nil {
		return 0, "", "", fmt.Errorf("sync temp file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return 0, "", "", fmt.Errorf("close temp file: %w", err)
	}

	actualHash := hex.EncodeToString(hasher.Sum(nil))
	if expectedSHA256 != "" && !strings.EqualFold(strings.TrimSpace(expectedSHA256), actualHash) {
		return 0, "", "", fmt.Errorf("%w: expected %s got %s", ErrChecksumMismatch, expectedSHA256, actualHash)
	}

	cleanup = false
	return written, actualHash, tmpPath, nil
}

func (s *Store) writeMetadataAtomic(metaPath string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmpDir, err := safepath.ResolveUnder(s.root, "temporary")
	if err != nil {
		return err
	}
	tmpMeta, err := os.CreateTemp(tmpDir, "meta-*")
	if err != nil {
		return err
	}
	tmpPath := tmpMeta.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmpMeta.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpMeta.Write(raw); err != nil {
		return err
	}
	if err := tmpMeta.Sync(); err != nil {
		return err
	}
	if err := tmpMeta.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, metaPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func readObjectMetadata(metaPath, dataPath, key string) (*ObjectMetadata, error) {
	if raw, err := os.ReadFile(metaPath); err == nil {
		var meta ObjectMetadata
		if err := json.Unmarshal(raw, &meta); err == nil {
			return &meta, nil
		}
	}
	res, err := verifyFileOnDisk(key, dataPath, "")
	if err != nil {
		return nil, err
	}
	if !res.Exists {
		return nil, ErrNotFound
	}
	info, err := os.Stat(dataPath)
	if err != nil {
		return nil, err
	}
	return &ObjectMetadata{
		Key:            key,
		SizeBytes:      res.SizeBytes,
		SHA256Checksum: res.ActualSHA256,
		StoredAt:       info.ModTime().UTC(),
	}, nil
}

func verifyFileOnDisk(key, dataPath, expectedSHA256 string) (*VerifyResult, error) {
	f, err := os.Open(dataPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &VerifyResult{
				Key:            key,
				Exists:         false,
				ExpectedSHA256: expectedSHA256,
				Valid:          false,
			}, nil
		}
		return nil, err
	}
	defer f.Close()

	hasher := sha256.New()
	n, err := io.Copy(hasher, f)
	if err != nil {
		return nil, err
	}
	actual := hex.EncodeToString(hasher.Sum(nil))
	valid := true
	if expectedSHA256 != "" {
		valid = strings.EqualFold(strings.TrimSpace(expectedSHA256), actual)
	}
	return &VerifyResult{
		Key:            key,
		Exists:         true,
		SizeBytes:      n,
		ActualSHA256:   actual,
		ExpectedSHA256: expectedSHA256,
		Valid:          valid,
	}, nil
}

