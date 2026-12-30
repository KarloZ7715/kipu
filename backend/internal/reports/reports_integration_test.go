package reports

import (
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/database"
)

// The figures of the reports are tested in internal/httpapi, inside a single
// transaction. This checks what only shows with a real connection pool.
func TestReportsReadASingleMoment(t *testing.T) {
	url := os.Getenv("KIPU_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("KIPU_TEST_DATABASE_URL is not set; skipping database integration test")
	}
	pool, err := database.NewPool(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	if err := database.WithTenant(t.Context(), snapshot{pool}, uuid.New(), func(tx pgx.Tx) error {
		var isolation, readOnly string
		if err := tx.QueryRow(t.Context(), "SELECT current_setting('transaction_isolation'), current_setting('transaction_read_only')").Scan(&isolation, &readOnly); err != nil {
			return err
		}
		if isolation != "repeatable read" || readOnly != "on" {
			t.Errorf("transaction is %q, read only %q; want repeatable read, on", isolation, readOnly)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := Sales(t.Context(), pool, uuid.New(), Period{From: "2026-01-01", To: "2026-01-31"}); err != nil {
		t.Errorf("Sales() error = %v", err)
	}
}
