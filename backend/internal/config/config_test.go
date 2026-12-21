package config

import (
	"errors"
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
			name: "uses default HTTP address when HTTP_ADDR is unset",
			env:  map[string]string{"DATABASE_URL": dbURL},
			want: Config{HTTPAddr: ":8080", DatabaseURL: dbURL},
		},
		{
			name: "uses HTTP_ADDR when set",
			env:  map[string]string{"DATABASE_URL": dbURL, "HTTP_ADDR": "127.0.0.1:9000"},
			want: Config{HTTPAddr: "127.0.0.1:9000", DatabaseURL: dbURL},
		},
		{
			name:    "fails when DATABASE_URL is unset",
			env:     map[string]string{"HTTP_ADDR": ":9000"},
			wantErr: ErrMissingDatabaseURL,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			getenv := func(key string) string { return tt.env[key] }

			got, err := Load(getenv)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Load() error = %v, want %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Fatalf("Load() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
