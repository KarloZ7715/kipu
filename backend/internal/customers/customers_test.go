package customers

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"testing"
)

func TestNormalizeDocument(t *testing.T) {
	tests := []struct {
		docType, number, want string
	}{
		{"cc", "1.012.345.678", "1012345678"},
		{"cc", " 1012 345-678 ", "1012345678"},
		{"nit", "900.123.456-7", "900123456"},
		{"nit", "900123456", "900123456"},
		{"passport", "ab123456", "AB123456"},
		{"cc", "12", ""},
		{"cc", "123456789012345678901", ""},
		{"cc", "10123_45", ""},
		{"cc", "", ""},
		// A tarjeta de identidad identifies a minor.
		{"ti", "1012345678", ""},
		{"dni", "1012345678", ""},
	}
	for _, tt := range tests {
		got, err := NormalizeDocument(tt.docType, tt.number)
		if got != tt.want || (err == nil) != (tt.want != "") {
			t.Errorf("NormalizeDocument(%q, %q) = %q, %v; want %q", tt.docType, tt.number, got, err, tt.want)
		}
	}
}

// The database records which notice each customer authorized, so a published
// one never changes: add a new version instead of editing it.
func TestPublishedNoticesNeverChange(t *testing.T) {
	published := map[string]string{
		"notices/2026-12-v1.md": "6e0d4ac0d4a293589369b1cfc254aa5ffc51dfbc5c30eeb6a13060dc10178623",
	}
	requireUnchanged(t, noticeFiles, "notices/*.md", published)
}

func requireUnchanged(t *testing.T, files fs.FS, pattern string, published map[string]string) {
	t.Helper()
	names, err := fs.Glob(files, pattern)
	if err != nil {
		t.Fatalf("list files: %v", err)
	}
	if len(names) != len(published) {
		t.Errorf("embedded files = %v, want the %d published ones", names, len(published))
	}
	for name, want := range published {
		data, err := fs.ReadFile(files, name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if got := sha256.Sum256(data); hex.EncodeToString(got[:]) != want {
			t.Errorf("%s: SHA-256 = %x, want %s", name, got, want)
		}
	}
}
