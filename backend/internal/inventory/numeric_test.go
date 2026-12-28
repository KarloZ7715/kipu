package inventory

import (
	"errors"
	"testing"
)

func TestParseCost(t *testing.T) {
	for raw, want := range map[string]struct {
		micros    int64
		formatted string
	}{
		"0":                   {0, "0.000000"},
		"0.000000":            {0, "0.000000"},
		"12.5":                {12_500_000, "12.500000"},
		"0.000001":            {1, "0.000001"},
		"999999999999.999999": {maxCostMicros, "999999999999.999999"},
	} {
		got, err := ParseCost("new_unit_cost", raw)
		if err != nil || got != want.micros || FormatCost(got) != want.formatted {
			t.Errorf("ParseCost(%q) = %d (%s), %v, want %d (%s)", raw, got, FormatCost(got), err, want.micros, want.formatted)
		}
	}

	for _, raw := range []string{
		"", "-1", "+1", "1e3", "NaN", "Inf", "1,5", "1.", ".5", "1.1.1", " 1", "1 ", "1_000", "abc", "١",
		"1234567890123", "1.1234567",
	} {
		var ve *ValidationError
		if got, err := ParseCost("new_unit_cost", raw); !errors.As(err, &ve) || ve.Field != "new_unit_cost" {
			t.Errorf("ParseCost(%q) = %d, %v, want a ValidationError", raw, got, err)
		}
	}
}
