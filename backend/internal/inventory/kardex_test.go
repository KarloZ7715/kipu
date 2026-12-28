package inventory

import (
	"errors"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/google/uuid"
)

func TestDayRangeBogotaBoundaries(t *testing.T) {
	day := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	start, end := dayRange(&day, &day, colombiaTZ)
	if start == nil || end == nil {
		t.Fatalf("dayRange returned nil: start=%v end=%v", start, end)
	}

	// 2026-12-26 00:00:00 COT == 2026-12-26 05:00:00Z
	// 2026-12-27 00:00:00 COT == 2026-12-27 05:00:00Z
	wantStart := time.Date(2026, 12, 26, 5, 0, 0, 0, time.UTC)
	wantEnd := time.Date(2026, 12, 27, 5, 0, 0, 0, time.UTC)
	if !start.Equal(wantStart) || !end.Equal(wantEnd) {
		t.Fatalf("dayRange = [%s, %s), want [%s, %s)", start, end, wantStart, wantEnd)
	}

	// 04:59:59Z belongs to Dec 25 in Bogota; 05:00:00Z belongs to Dec 26.
	beforeMidnight := time.Date(2026, 12, 26, 4, 59, 59, 0, time.UTC)
	atMidnight := time.Date(2026, 12, 26, 5, 0, 0, 0, time.UTC)
	if !beforeMidnight.Before(*start) {
		t.Errorf("04:59:59Z should be before start of Dec 26 COT")
	}
	if atMidnight.Before(*start) {
		t.Errorf("05:00:00Z should be inside Dec 26 COT")
	}
}

func TestDayRangeDSTTimezone(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("LoadLocation(America/New_York): %v", err)
	}

	// Spring-forward day in 2026: March 8 (23-hour day in America/New_York).
	spring := time.Date(2026, 3, 8, 0, 0, 0, 0, time.UTC)
	start, end := dayRange(&spring, &spring, ny)
	if got := end.Sub(*start); got != 23*time.Hour {
		t.Fatalf("spring-forward day duration = %v, want 23h", got)
	}

	// Fall-back day in 2026: November 1 (25-hour day in America/New_York).
	fall := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	start, end = dayRange(&fall, &fall, ny)
	if got := end.Sub(*start); got != 25*time.Hour {
		t.Fatalf("fall-back day duration = %v, want 25h", got)
	}
}

func TestFormatScaledInt(t *testing.T) {
	tests := []struct {
		v    int64
		exp  int32
		want string
	}{
		{0, 3, "0.000"},
		{1500, 3, "1.500"},
		{-3500, 3, "-3.500"},
		{-5, 3, "-0.005"},
		{1_250_500_000, 6, "1250.500000"},
		{7, 6, "0.000007"},
	}
	for _, tt := range tests {
		if got := formatScaledInt(tt.v, tt.exp); got != tt.want {
			t.Errorf("formatScaledInt(%d, %d) = %q, want %q", tt.v, tt.exp, got, tt.want)
		}
	}
}

func TestListProductMovementsValidationBeforeDB(t *testing.T) {
	zero := uuid.Nil
	badType := MovementType("transfer")

	tests := map[string]struct {
		filter KardexFilter
		field  string
	}{
		"zero location":   {KardexFilter{LocationID: &zero}, "location_id"},
		"zero batch":      {KardexFilter{BatchID: &zero}, "batch_id"},
		"unknown type":    {KardexFilter{MovementType: &badType}, "type"},
		"bad date_from":   {KardexFilter{DateFrom: "2026-13-01"}, "date_from"},
		"bad date_to":     {KardexFilter{DateTo: "not-a-date"}, "date_to"},
		"from after to":   {KardexFilter{DateFrom: "2026-12-27", DateTo: "2026-12-26"}, "date_from"},
		"limit too large": {KardexFilter{Limit: maxKardexLimit + 1}, "limit"},
		"negative limit":  {KardexFilter{Limit: -1}, "limit"},
		"negative offset": {KardexFilter{Offset: -1}, "offset"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var ve *ValidationError
			if _, err := ListProductMovements(t.Context(), nil, uuid.New(), uuid.New(), tt.filter); !errors.As(err, &ve) || ve.Field != tt.field {
				t.Fatalf("err = %v, want ValidationError on %s", err, tt.field)
			}
		})
	}
}
