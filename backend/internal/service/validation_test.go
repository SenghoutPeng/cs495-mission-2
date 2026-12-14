package service

import (
	"errors"
	"testing"
)

func TestValidateResourceName(t *testing.T) {
	valid := []string{"Private folder", "report_2026-Q1.pdf", "readme.md", "my-archive (1)"}
	for _, v := range valid {
		got, err := ValidateResourceName("  " + v + "  ")
		if err != nil || got != v {
			t.Fatalf("expected valid %q, got %q err=%v", v, got, err)
		}
	}

	invalid := []string{"", "   ", ".", "..", "a/b", `a\b`, "a\x00b"}
	for _, inv := range invalid {
		if _, err := ValidateResourceName(inv); !errors.Is(err, ErrBadInput) {
			t.Fatalf("expected ErrBadInput for %q, got %v", inv, err)
		}
	}
}

