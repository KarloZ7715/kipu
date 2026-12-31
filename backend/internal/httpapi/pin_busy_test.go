package httpapi

import (
	"errors"
	"net/http"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
)

// Every operation that checks a PIN must say that it is busy, not that it
// failed.
func TestBusyPINCheckIsRetryable(t *testing.T) {
	for name, err := range map[string]error{
		"cash":      mapCashError(auth.ErrLoginBusy),
		"inventory": mapInventoryError(auth.ErrLoginBusy, "body"),
		"sales":     mapSalesError(auth.ErrLoginBusy),
		"returns":   mapReturnError(auth.ErrLoginBusy),
	} {
		var status huma.StatusError
		var headers huma.HeadersError
		if !errors.As(err, &status) || !errors.As(err, &headers) {
			t.Errorf("%s: %v has no status or headers", name, err)
			continue
		}
		if status.GetStatus() != http.StatusServiceUnavailable || headers.GetHeaders().Get("Retry-After") != "1" {
			t.Errorf("%s: status %d Retry-After %q, want 503 and 1", name, status.GetStatus(), headers.GetHeaders().Get("Retry-After"))
		}
	}
}
