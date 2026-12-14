package safepath

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateKey(t *testing.T) {
	valid := []string{
		"abc123",
		"550e8400-e29b-41d4-a716-446655440000",
		"folder_01-a",
		strings.Repeat("a", 128),
	}
	for _, k := range valid {
		if err := ValidateKey(k); err != nil {
			t.Fatalf("expected valid key %q, got error: %v", k, err)
		}
	}

	invalid := []string{
		"",
		".",
		"..",
		"../etc/passwd",
		"foo/bar",
		`foo\bar`,
		"foo bar",
		"foo\x00bar",
		"foo.txt",
		strings.Repeat("a", 129),
	}
	for _, k := range invalid {
		err := ValidateKey(k)
		if !errors.Is(err, ErrInvalidKey) {
			t.Fatalf("expected ErrInvalidKey for %q, got: %v", k, err)
		}
	}
}

func TestResolveUnder(t *testing.T) {
	root := t.TempDir()

	p, err := ResolveUnder(root, "files", "abc-123")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := filepath.Join(root, "files", "abc-123")
	if p != want {
		t.Fatalf("got %q, want %q", p, want)
	}

	bad := [][]string{
		{"..", "etc"},
		{"files", "../../etc"},
		{"files", "a/b"},
		{"files", "a\x00b"},
	}
	for _, parts := range bad {
		if _, err := ResolveUnder(root, parts...); err == nil {
			t.Fatalf("expected error for %v, got nil", parts)
		}
	}
}

