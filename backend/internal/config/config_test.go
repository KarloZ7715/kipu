package config

import (
	"errors"
	"net/netip"
	"reflect"
	"testing"
)

func TestLoad(t *testing.T) {
	const dbURL = "postgres://kipu_app@localhost:5432/kipu"

	tests := []struct {
		name    string
		env     map[string]string
		want    Config
		wantErr error
	}{
		{
			name: "uses default HTTP address and secure cookies when optional vars are unset",
			env:  map[string]string{"DATABASE_URL": dbURL},
			want: Config{HTTPAddr: ":8080", DatabaseURL: dbURL, CookieSecure: true},
		},
		{
			name: "uses HTTP_ADDR and COOKIE_SECURE when set",
			env:  map[string]string{"DATABASE_URL": dbURL, "HTTP_ADDR": "127.0.0.1:9000", "COOKIE_SECURE": "false"},
			want: Config{HTTPAddr: "127.0.0.1:9000", DatabaseURL: dbURL, CookieSecure: false},
		},
		{
			name:    "fails when DATABASE_URL is unset",
			env:     map[string]string{"HTTP_ADDR": ":9000"},
			wantErr: ErrMissingDatabaseURL,
		},
		{
			name:    "fails when COOKIE_SECURE is not a boolean",
			env:     map[string]string{"DATABASE_URL": dbURL, "COOKIE_SECURE": "maybe"},
			wantErr: ErrInvalidCookieSecure,
		},
		{
			name: "reads TRUSTED_PROXY_CIDRS as CIDRs and single addresses",
			env:  map[string]string{"DATABASE_URL": dbURL, "TRUSTED_PROXY_CIDRS": " 172.16.0.0/12, 127.0.0.1 ,::1,"},
			want: Config{HTTPAddr: ":8080", DatabaseURL: dbURL, CookieSecure: true, TrustedProxies: []netip.Prefix{
				netip.MustParsePrefix("172.16.0.0/12"),
				netip.MustParsePrefix("127.0.0.1/32"),
				netip.MustParsePrefix("::1/128"),
			}},
		},
		{
			name: "reads PRIVACY_POLICY_REQUIRED",
			env:  map[string]string{"DATABASE_URL": dbURL, "PRIVACY_POLICY_REQUIRED": "true"},
			want: Config{HTTPAddr: ":8080", DatabaseURL: dbURL, CookieSecure: true, PrivacyPolicyRequired: true},
		},
		{
			name:    "fails when PRIVACY_POLICY_REQUIRED is not a boolean",
			env:     map[string]string{"DATABASE_URL": dbURL, "PRIVACY_POLICY_REQUIRED": "yes please"},
			wantErr: ErrInvalidPrivacyPolicyRequired,
		},
		{
			name:    "fails when TRUSTED_PROXY_CIDRS has an invalid entry",
			env:     map[string]string{"DATABASE_URL": dbURL, "TRUSTED_PROXY_CIDRS": "127.0.0.1,caddy"},
			wantErr: ErrInvalidTrustedProxies,
		},
		{
			name:    "fails when TRUSTED_PROXY_CIDRS has an IPv4-mapped address",
			env:     map[string]string{"DATABASE_URL": dbURL, "TRUSTED_PROXY_CIDRS": "::ffff:127.0.0.1"},
			wantErr: ErrInvalidTrustedProxies,
		},
		{
			name:    "fails when TRUSTED_PROXY_CIDRS has an IPv4-mapped CIDR",
			env:     map[string]string{"DATABASE_URL": dbURL, "TRUSTED_PROXY_CIDRS": "::ffff:127.0.0.0/104"},
			wantErr: ErrInvalidTrustedProxies,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			getenv := func(key string) string { return tt.env[key] }

			got, err := Load(getenv)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Load() error = %v, want %v", err, tt.wantErr)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Load() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
