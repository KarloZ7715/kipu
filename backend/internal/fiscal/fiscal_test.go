package fiscal

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestDateOfUsesColombianCalendar(t *testing.T) {
	tests := map[string]string{
		"2026-12-26T04:59:59Z":      "2026-12-25",
		"2026-12-26T05:00:00Z":      "2026-12-26",
		"2027-01-01T03:00:00Z":      "2026-12-31",
		"2026-12-26T00:00:00-05:00": "2026-12-26",
	}
	for instant, want := range tests {
		at, err := time.Parse(time.RFC3339, instant)
		if err != nil {
			t.Fatal(err)
		}
		got := DateOf(at)
		if !got.Valid || got.Time.Format(time.DateOnly) != want {
			t.Errorf("DateOf(%s) = %v, want %s", instant, got, want)
		}
	}
}

func TestProfileOnRequiresFiniteDate(t *testing.T) {
	for name, d := range map[string]pgtype.Date{
		"null":     {},
		"infinity": {InfinityModifier: pgtype.Infinity, Valid: true},
	} {
		// A nil tx proves the date is rejected before any query runs.
		if _, err := ProfileOn(t.Context(), nil, uuid.New(), d); err == nil {
			t.Errorf("%s date accepted, want an error", name)
		}
	}
}
