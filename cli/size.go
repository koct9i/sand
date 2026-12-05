package cli

import (
	"context"
	"fmt"
	"math"
	"strings"
	"unicode"

	"github.com/urfave/cli/v3"

	"github.com/koct9i/sand/cli/humanize"
)

func ParseSize(s string, bitSize int) (uint64, error) {
	return humanize.ParseSize(s, bitSize)
}

func ParseSSize(s string, bitSize int) (int64, error) {
	return humanize.ParseSSize(s, bitSize)
}

func FormatSize(s uint64) string {
	return humanize.FormatSize(s)
}

func FormatSSize(s int64) string {
	return humanize.FormatSSize(s)
}

type (
	SizeFlag = struct {
		cli.FlagBase[uint64, SizeConfig[uint64], sizeValue[uint64]]
		sizeCompletion
	}
	SizeArg = struct {
		cli.ArgumentBase[uint64, SizeConfig[uint64], sizeValue[uint64]]
		sizeCompletion
	}
	SizeArgs = struct {
		cli.ArgumentsBase[uint64, SizeConfig[uint64], sizeValue[uint64]]
		sizeCompletion
	}

	SSizeFlag = struct {
		cli.FlagBase[int64, SizeConfig[int64], sizeValue[int64]]
		sizeCompletion
	}
	SSizeArg = struct {
		cli.ArgumentBase[int64, SizeConfig[int64], sizeValue[int64]]
		sizeCompletion
	}
	SSizeArgs = struct {
		cli.ArgumentsBase[int64, SizeConfig[int64], sizeValue[int64]]
		sizeCompletion
	}

	IntSizeFlag = struct {
		cli.FlagBase[int, SizeConfig[int], sizeValue[int]]
		sizeCompletion
	}
	IntSizeArg = struct {
		cli.ArgumentBase[int, SizeConfig[int], sizeValue[int]]
		sizeCompletion
	}
	IntSizeArgs = struct {
		cli.ArgumentsBase[int, SizeConfig[int], sizeValue[int]]
		sizeCompletion
	}

	UintSizeFlag = struct {
		cli.FlagBase[uint, SizeConfig[uint], sizeValue[uint]]
		sizeCompletion
	}
	UintSizeArg = struct {
		cli.ArgumentBase[uint, SizeConfig[uint], sizeValue[uint]]
		sizeCompletion
	}
	UintSizeArgs = struct {
		cli.ArgumentsBase[uint, SizeConfig[uint], sizeValue[uint]]
		sizeCompletion
	}
)

// SizeConfig sets inclusive size limits in bytes for flags and arguments.
// Limits are unrestricted only when both Min and Max are zero.
type SizeConfig[T int | int64 | uint | uint64] struct {
	Min T
	Max T
}

var sizeSuffixes = []Suggestion{
	{Text: "B", Note: "Bytes"},
	{Text: "kB", Note: "Kilobytes (1000 bytes)"},
	{Text: "KiB", Note: "Kibibytes (1024 bytes)"},
	{Text: "MB", Note: "Megabytes (1000^2 bytes)"},
	{Text: "MiB", Note: "Mebibytes (1024^2 bytes)"},
	{Text: "GB", Note: "Gigabytes (1000^3 bytes)"},
	{Text: "GiB", Note: "Gibibytes (1024^3 bytes)"},
	{Text: "TB", Note: "Terabytes (1000^4 bytes)"},
	{Text: "TiB", Note: "Tebibytes (1024^4 bytes)"},
	{Text: "PB", Note: "Petabytes (1000^5 bytes)"},
	{Text: "PiB", Note: "Pebibytes (1024^5 bytes)"},
}

type sizeCompletion struct{}

// Complete matches trailing letters against known size suffixes.
func (sizeCompletion) Complete(_ context.Context, completion *Completion) {
	input := completion.Input
	prefix := strings.TrimRightFunc(input, unicode.IsLetter)
	suffix := strings.ToLower(input[len(prefix):])
	for _, unit := range sizeSuffixes {
		if strings.HasPrefix(strings.ToLower(unit.Text), suffix) {
			text, note := input+unit.Text[len(suffix):], unit.Note
			if size, err := ParseSize(text, 64); err == nil {
				note = fmt.Sprintf("%s; %d bytes total", note, size)
			}
			completion.Suggest(text, note)
		}
	}
}

type sizeValue[T int | int64 | uint | uint64] struct {
	val    *T
	config SizeConfig[T]
}

func (sizeValue[T]) Create(value T, dst *T, config SizeConfig[T]) cli.Value {
	if dst == nil {
		dst = new(T)
	}
	*dst = value
	return &sizeValue[T]{val: dst, config: config}
}

func (sizeValue[T]) ToString(value T) string {
	if value < 0 {
		return "-" + FormatSize(-uint64(value))
	}
	return FormatSize(uint64(value))
}

func (v *sizeValue[T]) Set(s string) error {
	signed := false
	limit := uint64(math.MaxUint64)
	switch any(T(0)).(type) {
	case int:
		signed, limit = true, math.MaxInt
	case int64:
		signed, limit = true, math.MaxInt64
	case uint:
		limit = math.MaxUint
	}
	input := s
	negative := signed && strings.HasPrefix(s, "-")
	if negative {
		s = s[1:]
	}
	n, err := ParseSize(s, 64)
	if err != nil {
		return err
	}
	if negative {
		limit++
	}
	if n > limit {
		return fmt.Errorf("size %q overflows %T", input, T(0))
	}
	value := T(n)
	if negative {
		value = -value
	}
	if v.config.Min != 0 || v.config.Max != 0 {
		if value < v.config.Min {
			return fmt.Errorf("size %d bytes is less than minimum %d bytes", value, v.config.Min)
		}
		if value > v.config.Max {
			return fmt.Errorf("size %d bytes exceeds maximum %d bytes", value, v.config.Max)
		}
	}
	*v.val = value
	return nil
}

func (v *sizeValue[T]) String() string {
	if v == nil || v.val == nil {
		return "0"
	}
	return v.ToString(*v.val)
}

func (v *sizeValue[T]) Get() any {
	if v == nil || v.val == nil {
		return T(0)
	}
	return *v.val
}
