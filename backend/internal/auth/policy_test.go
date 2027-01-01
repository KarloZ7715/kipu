package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"testing"
)

// The database records which policy each user accepted, so a published one
// never changes: add a new version instead of editing it.
func TestPublishedPoliciesNeverChange(t *testing.T) {
	published := map[string]string{
		"policies/2026-12-v1.md": "b56d87d34e729ad17b0eb1168abe6940e9021c64857dcdbda30017d45821cd86",
	}
	names, err := fs.Glob(policyFiles, "policies/*.md")
	if err != nil {
		t.Fatalf("list policies: %v", err)
	}
	if len(names) != len(published) {
		t.Errorf("embedded policies = %v, want the %d published ones", names, len(published))
	}
	for name, want := range published {
		data, err := policyFiles.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if got := sha256.Sum256(data); hex.EncodeToString(got[:]) != want {
			t.Errorf("%s: SHA-256 = %x, want %s", name, got, want)
		}
	}
}

func TestParsePolicy(t *testing.T) {
	const valid = "# Title\n\nVigente desde: 2026-12-31\n\n## Resumen\n\n- One\n- Two\n\n## Texto\n\nBody.\n"
	p, err := parsePolicy("v", valid)
	if err != nil {
		t.Fatalf("parsePolicy() error = %v", err)
	}
	if p.Title != "Title" || p.EffectiveDate != "2026-12-31" || len(p.SummaryPoints) != 2 || p.Body != "Body." {
		t.Errorf("parsePolicy() = %+v", p)
	}
	for _, broken := range []string{
		"",
		"# Title\n\n## Resumen\n- One\n## Texto\nBody.\n",
		"# Title\nVigente desde: 2026-12-31\n## Texto\nBody.\n",
		"# Title\nVigente desde: 2026-12-31\n## Resumen\n- One\n",
		"# Title\nVigente desde: 2026-12-31\n## Resumen\n## Texto\nBody.\n",
	} {
		if _, err := parsePolicy("v", broken); err == nil {
			t.Errorf("parsePolicy(%q) error = nil", broken)
		}
	}
}
