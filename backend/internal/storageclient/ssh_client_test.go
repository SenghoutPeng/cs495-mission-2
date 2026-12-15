package storageclient

import "testing"

func TestSanitizeBrowseSegment(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"Private folder", "Private folder"},
		{"photo.png", "photo.png"},
		{"  report 2026.pdf  ", "report 2026.pdf"},
		{"..", ""},
		{".", ""},
		{"", ""},
		{"a/b\\c", "a_b_c"},
		{"bad\x00name.txt", "badname.txt"},
	}
	for _, tc := range cases {
		if got := sanitizeBrowseSegment(tc.in); got != tc.want {
			t.Errorf("sanitizeBrowseSegment(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestBrowseFolderPath(t *testing.T) {
	got, ok := browseFolderPath("/srv/distributed-storage", "/Private folder/Sub 1")
	if !ok || got != "/srv/distributed-storage/browse/Private folder/Sub 1" {
		t.Fatalf("unexpected browseFolderPath: %q, ok=%v", got, ok)
	}

	if got, ok := browseFolderPath("/srv/distributed-storage", "/../../.."); ok {
		t.Fatalf("expected traversal path to be rejected, got %q", got)
	}

	if got, ok := browseFolderPath("/srv/distributed-storage", "/"); ok {
		t.Fatalf("expected root-only path to return ok=false, got %q", got)
	}
}

