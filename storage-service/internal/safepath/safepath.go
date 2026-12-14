package safepath

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	// ErrInvalidKey indicates a storage key or identifier failed strict allowlist validation.
	ErrInvalidKey = errors.New("invalid storage key")
	// ErrPathTraversal indicates a resolved path attempted to escape the storage root.
	ErrPathTraversal = errors.New("path escapes storage root")

	keyPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)
)

// ValidateKey ensures a storage key (file ID, version ID, folder ID, or object key)
// contains only safe characters and no path separators or traversal sequences.
func ValidateKey(key string) error {
	if !keyPattern.MatchString(key) {
		return fmt.Errorf("%w: %q", ErrInvalidKey, key)
	}
	if key == "." || key == ".." {
		return fmt.Errorf("%w: %q", ErrInvalidKey, key)
	}
	return nil
}

// ResolveUnder joins parts beneath root and verifies the cleaned absolute path remains
// strictly contained inside root.
func ResolveUnder(root string, parts ...string) (string, error) {
	absRoot, err := filepath.Abs(filepath.Clean(root))
	if err != nil {
		return "", fmt.Errorf("resolve root: %w", err)
	}

	joined := absRoot
	for _, p := range parts {
		if strings.ContainsRune(p, '\x00') || strings.Contains(p, "/") || strings.Contains(p, `\`) {
			return "", fmt.Errorf("%w: illegal separator in %q", ErrInvalidKey, p)
		}
		joined = filepath.Join(joined, p)
	}

	absTarget, err := filepath.Abs(filepath.Clean(joined))
	if err != nil {
		return "", fmt.Errorf("resolve target: %w", err)
	}

	rel, err := filepath.Rel(absRoot, absTarget)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrPathTraversal, err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("%w: %s", ErrPathTraversal, rel)
	}
	return absTarget, nil
}

