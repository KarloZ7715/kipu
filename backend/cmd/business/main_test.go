package main

import (
	"io"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
)

func TestRunRejectsBadArguments(t *testing.T) {
	// Arguments are checked before connecting.
	t.Setenv("DATABASE_URL", "")

	tests := []struct {
		name string
		args []string
		want string
	}{
		{"no subcommand", nil, "expected create, renew-access, or modules"},
		{"unknown subcommand", []string{"delete"}, "expected create, renew-access, or modules"},
		{"missing app URL", []string{"create"}, "-app-url"},
		{"app URL without scheme", []string{"renew-access", "-app-url", "app.example.com"}, "-app-url"},
		{"check digit is not a number", []string{"create", "-dv", "x"}, "must be a digit"},
		{
			"unquoted value",
			[]string{"create", "-app-url", "https://app.example.com", "-legal-name", "Mi", "Droguería"},
			`unexpected argument "Droguería"`,
		},
		{"modules without an action", []string{"modules", "-tenant", "x"}, "modules enable"},
		{"modules without a tenant", []string{"modules", "enable", "-module", "lots"}, "-tenant"},
		{"modules without a module", []string{"modules", "enable", "-tenant", "0193d5a2-7c1e-7000-8000-000000000001"}, "-module"},
		{
			"valid module arguments reach the connection",
			[]string{"modules", "disable", "-tenant", "0193d5a2-7c1e-7000-8000-000000000001", "-module", "lots"},
			"DATABASE_URL",
		},
		{"valid arguments reach the connection", []string{"renew-access", "-app-url", "https://app.example.com"}, "DATABASE_URL"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := run(t.Context(), tt.args, io.Discard); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("run() error = %v, want one with %q", err, tt.want)
			}
		})
	}
}

func TestPrintAccess(t *testing.T) {
	var out strings.Builder
	base, err := url.Parse("https://app.example.com/")
	if err != nil {
		t.Fatal(err)
	}
	if err := printAccess(&out, base, "ana@example.com", auth.PasswordSetup{Token: "TOKEN", ExpiresAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if want := "https://app.example.com/crear-clave#TOKEN\n"; !strings.HasSuffix(out.String(), want) {
		t.Errorf("printAccess() = %q, want it to end with %q", out.String(), want)
	}
	if !strings.Contains(out.String(), "ana@example.com") {
		t.Errorf("printAccess() = %q, want the owner's email", out.String())
	}
}
