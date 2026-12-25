package catalog

import (
	"errors"
	"math/big"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestParseDecimal(t *testing.T) {
	tests := []struct {
		name      string
		raw       string
		maxInt    int
		scale     int
		wantScale int64
		wantFmt   string
		wantErr   bool
	}{
		{name: "integer quantity", raw: "10", maxInt: 11, scale: 3, wantScale: 10_000, wantFmt: "10.000"},
		{name: "fractional quantity", raw: "0.5", maxInt: 11, scale: 3, wantScale: 500, wantFmt: "0.500"},
		{name: "smallest milli", raw: "0.001", maxInt: 11, scale: 3, wantScale: 1, wantFmt: "0.001"},
		{name: "zero", raw: "0", maxInt: 11, scale: 3, wantScale: 0, wantFmt: "0.000"},
		{name: "iva 19", raw: "19", maxInt: 3, scale: 2, wantScale: 1900, wantFmt: "19.00"},
		{name: "inc 8.00", raw: "8.00", maxInt: 3, scale: 2, wantScale: 800, wantFmt: "8.00"},
		{name: "too many frac digits", raw: "1.0001", maxInt: 11, scale: 3, wantErr: true},
		{name: "negative", raw: "-1", maxInt: 11, scale: 3, wantErr: true},
		{name: "scientific", raw: "1e3", maxInt: 11, scale: 3, wantErr: true},
		{name: "trailing dot", raw: "1.", maxInt: 11, scale: 3, wantErr: true},
		{name: "leading dot", raw: ".5", maxInt: 11, scale: 3, wantErr: true},
		{name: "empty", raw: "", maxInt: 11, scale: 3, wantErr: true},
		{name: "too many int digits", raw: "1000", maxInt: 3, scale: 2, wantErr: true},
		{name: "spaces", raw: " 1 ", maxInt: 11, scale: 3, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotScaled, gotNum, err := parseDecimal(tt.raw, tt.maxInt, tt.scale)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("parseDecimal(%q) succeeded (%d), want error", tt.raw, gotScaled)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseDecimal(%q) unexpected error: %v", tt.raw, err)
			}
			if gotScaled != tt.wantScale {
				t.Errorf("scaled = %d, want %d", gotScaled, tt.wantScale)
			}
			gotFmt, err := formatNumeric(gotNum, tt.scale)
			if err != nil {
				t.Fatalf("formatNumeric unexpected error: %v", err)
			}
			if gotFmt != tt.wantFmt {
				t.Errorf("formatNumeric = %q, want %q", gotFmt, tt.wantFmt)
			}
		})
	}
}

func TestFormatNumericExponents(t *testing.T) {
	tests := []struct {
		name  string
		num   pgtype.Numeric
		scale int
		want  string
	}{
		{name: "exp 0 to scale 3", num: pgtype.Numeric{Int: big.NewInt(10), Exp: 0, Valid: true}, scale: 3, want: "10.000"},
		{name: "exp -1 to scale 3", num: pgtype.Numeric{Int: big.NewInt(5), Exp: -1, Valid: true}, scale: 3, want: "0.500"},
		{name: "exp +1 to scale 2", num: pgtype.Numeric{Int: big.NewInt(1), Exp: 1, Valid: true}, scale: 2, want: "10.00"},
		{name: "zero", num: pgtype.Numeric{Int: big.NewInt(0), Exp: 0, Valid: true}, scale: 3, want: "0.000"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := formatNumeric(tt.num, tt.scale)
			if err != nil {
				t.Fatalf("formatNumeric error: %v", err)
			}
			if got != tt.want {
				t.Errorf("formatNumeric = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestNormalizeOptionalBarcode(t *testing.T) {
	ptr := func(s string) *string { return &s }

	got, err := normalizeOptionalBarcode(nil)
	if err != nil || got != nil {
		t.Fatalf("nil barcode = (%v, %v), want (nil, nil)", got, err)
	}
	got, err = normalizeOptionalBarcode(ptr(""))
	if err != nil || got != nil {
		t.Fatalf("empty barcode = (%v, %v), want (nil, nil)", got, err)
	}
	got, err = normalizeOptionalBarcode(ptr(" 770/123 "))
	if err != nil || got == nil || *got != "770/123" {
		t.Fatalf("trimmed barcode = (%v, %v), want (770/123, nil)", got, err)
	}
	if _, err := normalizeOptionalBarcode(ptr("   ")); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("whitespace barcode error = %v, want ErrInvalidInput", err)
	}
	if _, err := normalizeOptionalBarcode(ptr("770\n123")); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("non-printable barcode error = %v, want ErrInvalidInput", err)
	}
}

func TestEscapeLike(t *testing.T) {
	if got := escapeLike(`50%_off\item`); got != `50\%\_off\\item` {
		t.Errorf("escapeLike = %q, want %q", got, `50\%\_off\\item`)
	}
}

func TestMapPgErrors(t *testing.T) {
	if err := mapWriteError("op", pgx.ErrNoRows); !errors.Is(err, ErrNotFound) {
		t.Errorf("ErrNoRows -> %v, want ErrNotFound", err)
	}
	if err := mapWriteError("op", &pgconn.PgError{Code: pgUniqueViolation, ConstraintName: constraintCategoryName}); !errors.Is(err, ErrDuplicateName) {
		t.Errorf("category unique -> %v, want ErrDuplicateName", err)
	}
	if err := mapWriteError("op", &pgconn.PgError{Code: pgUniqueViolation, ConstraintName: constraintPresentationName}); !errors.Is(err, ErrDuplicateName) {
		t.Errorf("presentation name unique -> %v, want ErrDuplicateName", err)
	}
	if err := mapWriteError("op", &pgconn.PgError{Code: pgUniqueViolation, ConstraintName: constraintBarcode}); !errors.Is(err, ErrDuplicateBarcode) {
		t.Errorf("barcode unique -> %v, want ErrDuplicateBarcode", err)
	}
	if err := mapWriteError("op", &pgconn.PgError{Code: pgForeignKeyViolation, ConstraintName: constraintProductCategory}); !errors.Is(err, ErrCategoryNotFound) {
		t.Errorf("category fk -> %v, want ErrCategoryNotFound", err)
	}
	if err := mapWriteError("op", &pgconn.PgError{Code: pgForeignKeyViolation, ConstraintName: constraintPresProduct}); !errors.Is(err, ErrProductNotFound) {
		t.Errorf("presentation product fk -> %v, want ErrProductNotFound", err)
	}
	if err := mapDeleteError("op", &pgconn.PgError{Code: pgForeignKeyViolation}); !errors.Is(err, ErrInUse) {
		t.Errorf("delete fk -> %v, want ErrInUse", err)
	}
	if _, err := normalizeName("name", "bad\x00name"); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("NUL name -> %v, want ErrInvalidInput", err)
	}
}

func TestBuildSearchPatterns(t *testing.T) {
	if got := buildSearchPatterns("   "); got == nil || len(got) != 0 {
		t.Fatalf("blank query = %#v, want non-nil empty slice", got)
	}

	got := buildSearchPatterns(`  diana   50%_arroz  `)
	if len(got) != 2 || got[0] != "%diana%" || got[1] != `%50\%\_arroz%` {
		t.Fatalf("buildSearchPatterns = %#v, want [%%diana%%, %%50\\%%\\_arroz%%]", got)
	}

	many := buildSearchPatterns("a b c d e f g h i j k l")
	if len(many) != MaxSearchTokens {
		t.Fatalf("token cap len = %d, want %d", len(many), MaxSearchTokens)
	}
}

func TestMapIndexedPresentationWriteError(t *testing.T) {
	err := mapIndexedPresentationWriteError(2, &pgconn.PgError{Code: pgUniqueViolation, ConstraintName: constraintBarcode})
	var fc *FieldConflictError
	if !errors.As(err, &fc) || !errors.Is(err, ErrDuplicateBarcode) || fc.Field != "presentations[2].barcode" {
		t.Fatalf("indexed barcode error = %v, want FieldConflictError(presentations[2].barcode, ErrDuplicateBarcode)", err)
	}

	err = mapIndexedPresentationWriteError(1, &pgconn.PgError{Code: pgUniqueViolation, ConstraintName: constraintPresentationName})
	if !errors.As(err, &fc) || !errors.Is(err, ErrDuplicateName) || fc.Field != "presentations[1].name" {
		t.Fatalf("indexed name error = %v, want FieldConflictError(presentations[1].name, ErrDuplicateName)", err)
	}
}

func TestIsValidProductSort(t *testing.T) {
	for _, valid := range []string{SortNameAsc, SortNameDesc, SortCreatedDesc, SortCreatedAsc, SortUpdatedDesc} {
		if !IsValidProductSort(valid) {
			t.Errorf("IsValidProductSort(%q) = false, want true", valid)
		}
	}
	for _, bad := range []string{"", "name", "price_asc", "created_at", "name_asc; DROP TABLE products"} {
		if IsValidProductSort(bad) {
			t.Errorf("IsValidProductSort(%q) = true, want false", bad)
		}
	}
}

func TestListProductsInvalidSort(t *testing.T) {
	_, err := ListProducts(t.Context(), nil, [16]byte{}, ListProductsFilter{Sort: "price_asc"})
	var ve *ValidationError
	if !errors.As(err, &ve) || !errors.Is(err, ErrInvalidInput) || ve.Field != "sort" {
		t.Fatalf("ListProducts(invalid sort) = %v, want ValidationError on sort", err)
	}
}
