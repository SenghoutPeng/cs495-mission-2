package geo

import "testing"

func TestExtractHost(t *testing.T) {
	cases := map[string]string{
		"13.212.45.10":                               "13.212.45.10",
		"ssh://ubuntu@13.212.45.10:22/srv/storage":   "13.212.45.10",
		"http://storage-primary:8090":                "storage-primary",
		"https://54.12.34.56:8090/internal/v1":       "54.12.34.56",
	}
	for in, want := range cases {
		if got := ExtractHost(in); got != want {
			t.Fatalf("ExtractHost(%q) = %q, want %q", in, got, want)
		}
	}
}

