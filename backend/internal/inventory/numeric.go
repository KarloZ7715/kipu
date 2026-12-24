package inventory

import (
	"errors"
	"math/big"

	"github.com/jackc/pgx/v5/pgtype"
)

var (
	errNotFinite  = errors.New("numeric is NULL, NaN, or infinite")
	errPrecision  = errors.New("numeric has more decimals than expected")
	errOutOfRange = errors.New("numeric does not fit int64")
	bigTen        = big.NewInt(10)
)

// toNumeric returns v / 10^exp as a NUMERIC, without any float conversion.
func toNumeric(v int64, exp int32) pgtype.Numeric {
	return pgtype.Numeric{Int: big.NewInt(v), Exp: -exp, Valid: true}
}

// fromNumeric returns n * 10^exp as an int64. It fails instead of rounding
// when n has more than exp decimals.
func fromNumeric(n pgtype.Numeric, exp int32) (int64, error) {
	if !n.Valid || n.NaN || n.InfinityModifier != pgtype.Finite {
		return 0, errNotFinite
	}

	v := new(big.Int)
	if n.Int != nil {
		v.Set(n.Int)
	}
	if v.Sign() == 0 {
		return 0, nil
	}

	shift := int64(n.Exp) + int64(exp)
	switch {
	case shift > 19:
		return 0, errOutOfRange
	case shift > 0:
		v.Mul(v, new(big.Int).Exp(bigTen, big.NewInt(shift), nil))
	case shift < 0:
		var rem big.Int
		v.QuoRem(v, new(big.Int).Exp(bigTen, big.NewInt(-shift), nil), &rem)
		if rem.Sign() != 0 {
			return 0, errPrecision
		}
	}

	if !v.IsInt64() {
		return 0, errOutOfRange
	}
	return v.Int64(), nil
}
