package solver

import (
	"cmp"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

// Length is a non-negative length in inches, held exactly as an integer count
// of microinches. One microinch resolves 1/64 inch without rounding.
//
// The zero value is zero inches. A negative Length cannot be constructed.
type Length struct{ micro int64 }

const microPerInch = 1_000_000

var jsonNumber = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]+)?(?:[eE]([+-]?[0-9]+))?$`)

// maxExponent bounds the exponent before big.Rat expands 10^exp. A non-zero
// value with a larger exponent overflows or is finer than one microinch.
const maxExponent = 1000

// ParseLength accepts a decimal number token, such as the text of a
// store.Inches value ("96", "11.25", "0.125"). It rejects a negative value,
// a value with more precision than one microinch, and a value too large for
// int64 microinches.
func ParseLength(token string) (Length, error) {
	token = strings.TrimSpace(token)
	m := jsonNumber.FindStringSubmatch(token)
	if m == nil {
		return Length{}, ErrLength
	}
	if strings.Trim(m[1]+strings.TrimPrefix(m[2], "."), "0") == "" {
		return Length{}, nil
	}
	if m[3] != "" {
		exp, err := strconv.Atoi(m[3])
		if err != nil || exp > maxExponent || exp < -maxExponent {
			return Length{}, ErrLength
		}
	}
	r, ok := new(big.Rat).SetString(token)
	if !ok {
		return Length{}, ErrLength
	}
	r.Mul(r, big.NewRat(microPerInch, 1))
	if !r.IsInt() || !r.Num().IsInt64() {
		return Length{}, ErrLength
	}
	return Length{micro: r.Num().Int64()}, nil
}

// String formats the length as a minimal decimal token in inches.
func (l Length) String() string {
	whole := strconv.FormatInt(l.micro/microPerInch, 10)
	frac := l.micro % microPerInch
	if frac == 0 {
		return whole
	}
	digits := strconv.FormatInt(frac+microPerInch, 10)[1:]
	return whole + "." + strings.TrimRight(digits, "0")
}

// IsZero reports whether the length is zero inches.
func (l Length) IsZero() bool { return l.micro == 0 }

// Cmp reports the order of two lengths. Equal tokens such as 1.5 and 1.50 compare equal.
func (l Length) Cmp(other Length) int {
	return cmp.Compare(l.micro, other.micro)
}

// Add returns l plus other. ok is false when the sum overflows.
func (l Length) Add(other Length) (sum Length, ok bool) {
	if l.micro > math.MaxInt64-other.micro {
		return Length{}, false
	}
	return Length{micro: l.micro + other.micro}, true
}

// Sub returns l minus other. ok is false when other is longer than l.
func (l Length) Sub(other Length) (diff Length, ok bool) {
	if other.micro > l.micro {
		return Length{}, false
	}
	return Length{micro: l.micro - other.micro}, true
}

// Times returns l times n. ok is false when n is negative or the product overflows.
func (l Length) Times(n int64) (product Length, ok bool) {
	if n < 0 || (n != 0 && l.micro > math.MaxInt64/n) {
		return Length{}, false
	}
	return Length{micro: l.micro * n}, true
}

// CeilDiv returns the fewest copies of step that cover l. step must be positive.
func (l Length) CeilDiv(step Length) int64 {
	if step.micro <= 0 {
		panic("solver: CeilDiv by a zero length")
	}
	q := l.micro / step.micro
	if l.micro%step.micro != 0 {
		q++
	}
	return q
}

// Split returns l as n lengths that sum to l and differ by at most one microinch,
// longer lengths first. n must be positive.
func (l Length) Split(n int) []Length {
	if n <= 0 {
		panic("solver: Split into a non-positive count")
	}
	q, r := l.micro/int64(n), l.micro%int64(n)
	parts := make([]Length, n)
	for i := range parts {
		parts[i] = Length{micro: q}
		if int64(i) < r {
			parts[i].micro++
		}
	}
	return parts
}
