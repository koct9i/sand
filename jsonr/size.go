package jsonr

import (
	"encoding/json/v2"
	"fmt"
	"math"
	"math/bits"
	"strconv"
	"strings"
	"unicode"
)

type sizeInteger interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 |
		~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uintptr
}

// SizeMarshalFunc constructs an opt-in marshaler for integer byte sizes.
// Pass it to json.WithMarshalers. Output uses exact integer coefficients with
// SI or binary prefixes when shorter, such as "1kB" and "1KiB".
func SizeMarshalFunc[T sizeInteger]() *json.Marshalers {
	return json.MarshalFunc(func(value T) ([]byte, error) {
		magnitude := uint64(value)
		if value < 0 {
			magnitude = -magnitude
		}
		if magnitude == 0 || (magnitude&1023 != 0 && magnitude%1000 != 0) {
			return json.Marshal(value)
		}
		formatted := formatSize(magnitude)
		if value < 0 {
			formatted = "-" + formatted
		}
		return json.Marshal(formatted)
	})
}

// SizeUnmarshalFunc constructs an opt-in unmarshaler for integer byte counts.
// Pass it to json.WithUnmarshalers. It accepts JSON integers and size strings
// with SI or binary suffixes, optional signs, and checked integer ranges.
// Fractional bytes are truncated. Lowercase "m" (milli) is unsupported.
func SizeUnmarshalFunc[T sizeInteger]() *json.Unmarshalers {
	return json.UnmarshalFunc(func(data []byte, dst *T) error {
		var value T
		if len(data) == 0 || data[0] != '"' {
			if err := json.Unmarshal(data, &value); err != nil {
				return err
			}
			*dst = value
			return nil
		}
		var text string
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
		input := strings.TrimSpace(text)
		input, negative := strings.CutPrefix(input, "-")
		if negative && ^T(0) >= 0 {
			return fmt.Errorf("negative size %q for %T", text, value)
		}
		if !negative {
			input = strings.TrimPrefix(input, "+")
		}
		magnitude, err := parseSize(input)
		if err != nil {
			return fmt.Errorf("invalid size %q: %w", text, err)
		}
		value = T(magnitude)
		if negative {
			value = -value
			if value > 0 || -uint64(value) != magnitude {
				return fmt.Errorf("size %q overflows %T", text, value)
			}
		} else if value < 0 || uint64(value) != magnitude {
			return fmt.Errorf("size %q overflows %T", text, value)
		}
		*dst = value
		return nil
	})
}

// parseSize parses an unsigned byte size, truncating fractional bytes.
func parseSize(s string) (uint64, error) {
	number := strings.TrimRightFunc(s, func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsSpace(r)
	})
	suffix := strings.TrimSpace(s[len(number):])
	if suffix == "m" {
		return 0, fmt.Errorf("unsupported milli suffix %q", suffix)
	}
	suffix = strings.TrimSuffix(strings.ToUpper(suffix), "B")
	number = strings.ReplaceAll(number, "_", "")
	if suffix == "" && !strings.Contains(number, ".") {
		return strconv.ParseUint(number, 10, 64)
	}
	value, err := strconv.ParseFloat(number, 64)
	if err != nil {
		return 0, err
	}
	if suffix != "" {
		suffix, binary := strings.CutSuffix(suffix, "I")
		exponent := strings.Index("KMGTPE", suffix) + 1
		if exponent == 0 || len(suffix) != 1 {
			return 0, strconv.ErrSyntax
		}
		base := 1000.0
		if binary {
			base = 1024
		}
		value *= math.Pow(base, float64(exponent))
	}
	if value >= 0x1p64 {
		return 0, strconv.ErrRange
	}
	return uint64(value), nil
}

func formatSize(n uint64) string {
	var decimal, binary [32]byte
	best := strconv.AppendUint(decimal[:0], n, 10)
	zeros := 0
	for i := len(best) - 1; i > 0 && best[i] == '0'; i-- {
		zeros++
	}
	if exp := zeros / 3; exp > 0 {
		best = append(best[:len(best)-3*exp], "kMGTPE"[exp-1], 'B')
	}
	if n != 0 && n&1023 == 0 {
		b := binary[:0]
		exp := bits.TrailingZeros64(n) / 10
		b = strconv.AppendUint(b, n>>(10*exp), 10)
		b = append(b, "KMGTPE"[exp-1], 'i', 'B')
		if len(b) <= len(best) {
			best = b
		}
	}
	return string(best)
}
