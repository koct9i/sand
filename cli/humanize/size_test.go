package humanize_test

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/koct9i/sand/cli/humanize"
)

type sizeBytes int64

func TestSizeMarshalFunc(t *testing.T) {
	marshal := json.WithMarshalers(humanize.SizeMarshalFunc[sizeBytes]())
	unmarshal := json.WithUnmarshalers(humanize.SizeUnmarshalFunc[sizeBytes]())
	for _, tt := range []struct {
		value sizeBytes
		want  string
	}{
		{0, `0`},
		{1, `1`},
		{1000, `"1kB"`},
		{1024, `"1KiB"`},
		{1 << 20, `"1MiB"`},
		{1_500_000, `"1500kB"`},
		{1025, `1025`},
		{1536, `1536`},
		{-1024, `"-1KiB"`},
		{-1025, `-1025`},
		{-(1 << 60), `"-1EiB"`},
		{-9_000_000_000_000_000_000, `"-9EB"`},
		{math.MinInt64, `"-8EiB"`},
		{math.MaxInt64, `9223372036854775807`},
	} {
		t.Run(strconv.FormatInt(int64(tt.value), 10), func(t *testing.T) {
			encoded, err := json.Marshal(tt.value, marshal)
			if err != nil || string(encoded) != tt.want {
				t.Fatalf("Marshal = %s, %v; want %s", encoded, err, tt.want)
			}
			var got sizeBytes
			if err := json.Unmarshal(encoded, &got, unmarshal); err != nil || got != tt.value {
				t.Fatalf("round trip = %d, %v; want %d", got, err, tt.value)
			}
		})
	}
}

func TestSizeUnmarshalFunc(t *testing.T) {
	option := json.WithUnmarshalers(humanize.SizeUnmarshalFunc[sizeBytes]())
	for _, tt := range []struct {
		input string
		want  sizeBytes
		err   string
	}{
		{input: `1024`, want: 1024},
		{input: `"1024"`, want: 1024},
		{input: `"1Ki"`, want: 1024},
		{input: `"1KiB"`, want: 1024},
		{input: `"1.5Mi"`, want: 1572864},
		{input: `"1G"`, want: 1_000_000_000},
		{input: `"2 MiB"`, want: 2 << 20},
		{input: `"-1Ki"`, want: -1024},
		{input: `"+1Ki"`, want: 1024},
		{input: `"9223372036854775807"`, want: math.MaxInt64},
		{input: `"-9223372036854775808"`, want: math.MinInt64},
		{input: `null`},
		{input: `"100m"`, err: "milli"},
		{input: `"1XB"`, err: "invalid size"},
		{input: `"1e3"`, err: "invalid size"},
		{input: `""`, err: "invalid size"},
		{input: `true`, err: "bool"},
		{input: `[1]`, err: "array"},
		{input: `"8Ei"`, err: "overflows"},
		{input: `"-9Ei"`, err: "overflows"},
		{input: `"- 1Ki"`, err: "invalid size"},
	} {
		t.Run(tt.input, func(t *testing.T) {
			got := sizeBytes(17)
			err := json.Unmarshal([]byte(tt.input), &got, option)
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("error = %v; want %q", err, tt.err)
				}
				if got != 17 {
					t.Fatalf("failed decode changed value to %d", got)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("Unmarshal = %d, %v; want %d", got, err, tt.want)
			}
		})
	}
}

func TestParseSizeRejectsNegative(t *testing.T) {
	for _, input := range []string{"-1", "-1B", "-0KiB", "-1KiB", "-1.5MiB"} {
		t.Run(input, func(t *testing.T) {
			if got, err := humanize.ParseSize(input, 64); err == nil || got != 0 {
				t.Fatalf("ParseSize(%q) = %d, %v; want an error", input, got, err)
			}
		})
	}
}

func TestParseSizeBitSize(t *testing.T) {
	nativeOverflow := "16EiB"
	if strconv.IntSize == 32 {
		nativeOverflow = "4GiB"
	}
	for _, tt := range []struct {
		input   string
		bitSize int
		want    uint64
		err     error
	}{
		{input: "1", bitSize: 1, want: 1},
		{input: "1.9B", bitSize: 1, want: 1},
		{input: "2", bitSize: 1, err: strconv.ErrRange},
		{input: "255", bitSize: 8, want: math.MaxUint8},
		{input: "255B", bitSize: 8, want: math.MaxUint8},
		{input: "255.9B", bitSize: 8, want: math.MaxUint8},
		{input: "256", bitSize: 8, err: strconv.ErrRange},
		{input: "256B", bitSize: 8, err: strconv.ErrRange},
		{input: "0.25KiB", bitSize: 8, err: strconv.ErrRange},
		{input: "1023", bitSize: 10, want: 1023},
		{input: "1KiB", bitSize: 10, err: strconv.ErrRange},
		{input: "65535B", bitSize: 16, want: math.MaxUint16},
		{input: "63KiB", bitSize: 16, want: 63 << 10},
		{input: "64KiB", bitSize: 16, err: strconv.ErrRange},
		{input: "4294967295", bitSize: 32, want: math.MaxUint32},
		{input: "3GiB", bitSize: 32, want: 3 << 30},
		{input: "4GiB", bitSize: 32, err: strconv.ErrRange},
		{input: "18446744073709551615", bitSize: 64, want: math.MaxUint64},
		{input: "8EiB", bitSize: 64, want: 1 << 63},
		{input: "16EiB", bitSize: 64, err: strconv.ErrRange},
		{input: strconv.FormatUint(math.MaxUint, 10), want: math.MaxUint},
		{input: nativeOverflow, err: strconv.ErrRange},
	} {
		t.Run(fmt.Sprintf("%s/%d", tt.input, tt.bitSize), func(t *testing.T) {
			got, err := humanize.ParseSize(tt.input, tt.bitSize)
			if !errors.Is(err, tt.err) {
				t.Fatalf("ParseSize error = %v; want %v", err, tt.err)
			}
			if err == nil && got != tt.want {
				t.Fatalf("ParseSize = %d; want %d", got, tt.want)
			}
		})
	}
}

func TestParseSizeInvalidBitSize(t *testing.T) {
	for _, bitSize := range []int{-1, 65} {
		for _, input := range []string{"1", "1KiB"} {
			if _, err := humanize.ParseSize(input, bitSize); err == nil {
				t.Errorf("ParseSize(%q, %d) accepted an invalid bit size", input, bitSize)
			}
		}
	}
}

func TestParseSSize(t *testing.T) {
	for _, tt := range []struct {
		input string
		want  int64
		err   error
	}{
		{input: "0"},
		{input: "-0"},
		{input: "+0"},
		{input: "42", want: 42},
		{input: "-42", want: -42},
		{input: "+42", want: 42},
		{input: "1KiB", want: 1024},
		{input: "-1KiB", want: -1024},
		{input: "+1KiB", want: 1024},
		{input: "-1_024 KiB", want: -(1 << 20)},
		{input: "1.5MiB", want: 1572864},
		{input: "-1.5MiB", want: -1572864},
		{input: "-1.9B", want: -1},
		{input: "-0.5B"},
		{input: "9223372036854775807B", want: math.MaxInt64},
		{input: "-9223372036854775808", want: math.MinInt64},
		{input: "7EiB", want: 7 << 60},
		{input: "-8EiB", want: math.MinInt64},
		{input: "9223372036854775808", err: strconv.ErrRange},
		{input: "-9223372036854775809", err: strconv.ErrRange},
		{input: "18446744073709551615", err: strconv.ErrRange},
		{input: "-18446744073709551615", err: strconv.ErrRange},
		{input: "8EiB", err: strconv.ErrRange},
		{input: "-9EiB", err: strconv.ErrRange},
		{input: "16EiB", err: strconv.ErrRange},
		{input: "", err: strconv.ErrSyntax},
		{input: "-", err: strconv.ErrSyntax},
		{input: "+", err: strconv.ErrSyntax},
		{input: "1XB", err: strconv.ErrSyntax},
	} {
		t.Run(tt.input, func(t *testing.T) {
			got, err := humanize.ParseSSize(tt.input, 64)
			if got != tt.want || !errors.Is(err, tt.err) {
				t.Fatalf("ParseSSize = %d, %v; want %d, %v", got, err, tt.want, tt.err)
			}
		})
	}
}

func TestParseSSizeBitSize(t *testing.T) {
	positiveOverflow, negativeOverflow := "8EiB", "-9EiB"
	if strconv.IntSize == 32 {
		positiveOverflow, negativeOverflow = "2GiB", "-3GiB"
	}
	for _, tt := range []struct {
		input   string
		bitSize int
		want    int64
		err     error
	}{
		{input: "0", bitSize: 1},
		{input: "-1", bitSize: 1, want: -1},
		{input: "-1.9B", bitSize: 1, want: -1},
		{input: "1", bitSize: 1, err: strconv.ErrRange},
		{input: "-2", bitSize: 1, err: strconv.ErrRange},
		{input: "127", bitSize: 8, want: math.MaxInt8},
		{input: "-128B", bitSize: 8, want: math.MinInt8},
		{input: "127.9B", bitSize: 8, want: math.MaxInt8},
		{input: "-128.9B", bitSize: 8, want: math.MinInt8},
		{input: "128", bitSize: 8, err: strconv.ErrRange},
		{input: "-129B", bitSize: 8, err: strconv.ErrRange},
		{input: "0.125KiB", bitSize: 8, err: strconv.ErrRange},
		{input: "-0.125KiB", bitSize: 8, want: math.MinInt8},
		{input: "0.5KiB", bitSize: 10, err: strconv.ErrRange},
		{input: "-0.5KiB", bitSize: 10, want: -512},
		{input: "31KiB", bitSize: 16, want: 31 << 10},
		{input: "32KiB", bitSize: 16, err: strconv.ErrRange},
		{input: "-32KiB", bitSize: 16, want: math.MinInt16},
		{input: "-33KiB", bitSize: 16, err: strconv.ErrRange},
		{input: "2147483647B", bitSize: 32, want: math.MaxInt32},
		{input: "-2147483648", bitSize: 32, want: math.MinInt32},
		{input: "1GiB", bitSize: 32, want: 1 << 30},
		{input: "2GiB", bitSize: 32, err: strconv.ErrRange},
		{input: "-2GiB", bitSize: 32, want: math.MinInt32},
		{input: "-3GiB", bitSize: 32, err: strconv.ErrRange},
		{input: strconv.Itoa(math.MaxInt), want: math.MaxInt},
		{input: strconv.Itoa(math.MinInt), want: math.MinInt},
		{input: positiveOverflow, err: strconv.ErrRange},
		{input: negativeOverflow, err: strconv.ErrRange},
	} {
		t.Run(fmt.Sprintf("%s/%d", tt.input, tt.bitSize), func(t *testing.T) {
			got, err := humanize.ParseSSize(tt.input, tt.bitSize)
			if got != tt.want || !errors.Is(err, tt.err) {
				t.Fatalf("ParseSSize = %d, %v; want %d, %v", got, err, tt.want, tt.err)
			}
		})
	}
}

func TestParseSSizeInvalidBitSize(t *testing.T) {
	for _, bitSize := range []int{-1, 65} {
		for _, input := range []string{"1", "-1KiB"} {
			if _, err := humanize.ParseSSize(input, bitSize); err == nil {
				t.Errorf("ParseSSize(%q, %d) accepted an invalid bit size", input, bitSize)
			}
		}
	}
}

func TestFormatSSize(t *testing.T) {
	for _, tt := range []struct {
		value int64
		want  string
	}{
		{0, "0"},
		{1, "1"},
		{-1, "-1"},
		{1000, "1kB"},
		{-1000, "-1kB"},
		{1024, "1KiB"},
		{-1024, "-1KiB"},
		{1536, "1536"},
		{-1536, "-1536"},
		{-(1 << 20), "-1MiB"},
		{-9_000_000_000_000_000_000, "-9EB"},
		{math.MaxInt64, "9223372036854775807"},
		{math.MinInt64, "-8EiB"},
	} {
		t.Run(strconv.FormatInt(tt.value, 10), func(t *testing.T) {
			got := humanize.FormatSSize(tt.value)
			if got != tt.want {
				t.Fatalf("FormatSSize = %q; want %q", got, tt.want)
			}
			if value, err := humanize.ParseSSize(got, 64); err != nil || value != tt.value {
				t.Fatalf("round trip = %d, %v; want %d", value, err, tt.value)
			}
		})
	}
}

func TestSizeParsing(t *testing.T) {
	option := json.WithUnmarshalers(humanize.SizeUnmarshalFunc[uint64]())
	for _, tt := range []struct {
		input string
		want  uint64
	}{
		{"1k", 1000},
		{"1K", 1000},
		{"1M", 1_000_000},
		{"1G", 1_000_000_000},
		{"1T", 1_000_000_000_000},
		{"1P", 1_000_000_000_000_000},
		{"1E", 1_000_000_000_000_000_000},
		{"1Ki", 1 << 10},
		{"1Mi", 1 << 20},
		{"1Gi", 1 << 30},
		{"1Ti", 1 << 40},
		{"1Pi", 1 << 50},
		{"1Ei", 1 << 60},
		{"42B", 42},
		{"01", 1},
		{"08", 8},
		{"2 mib", 2 << 20},
		{"2\tMiB", 2 << 20},
		{"2\u00a0MiB", 2 << 20},
		{"1_024", 1024},
		{"1_024Ki", 1 << 20},
		{"1_024 KiB", 1 << 20},
		{"1_000.5k", 1_000_500},
		{"1e3Ki", 1_024_000},
		{"  +2 KiB  ", 2048},
		{"1.5k", 1500},
		{"1.", 1},
		{".5Ki", 512},
		{"1.9B", 1},
		{"1.9999Ki", 2047},
		{"0.999B", 0},
		{"0.000000000000000001E", 1},
		{"0.0000000000000000009E", 0},
		{"9007199254740993B", 1<<53 + 1},
		{"9007199254740993Ki", 1 << 63},
		{"18446744073709551615B", math.MaxUint64},
		{"15Ei", 15 << 60},
	} {
		t.Run(tt.input, func(t *testing.T) {
			encoded, err := json.Marshal(tt.input)
			if err != nil {
				t.Fatal(err)
			}
			var got uint64
			if err := json.Unmarshal(encoded, &got, option); err != nil || got != tt.want {
				t.Fatalf("Unmarshal = %d, %v; want %d", got, err, tt.want)
			}
		})
	}
	for _, input := range []string{
		"", ".", "1.2.3Mi", "1XB", "1e3", "1m", "100m", "1u", "1n", "1/2Ki",
		"0x10", "1,024Ki", "1,024 KiB", "1KiBB", "1 Ki B", "1I", "1IB", "16Ei", "18446744073709552k",
		"18446744073709551616B", "16.000000000000000001Ei", "١Ki", "1Ki\x00",
		"18446744073709551615.999B", "15.999999999999999999Ei", "NaN", "Inf",
	} {
		t.Run(input, func(t *testing.T) {
			encoded, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			got := uint64(17)
			if err := json.Unmarshal(encoded, &got, option); err == nil || got != 17 {
				t.Fatalf("invalid size %q: value %d, error %v", input, got, err)
			}
		})
	}
}

func testSizeRange[T ~int8 | ~uint8 | ~uint64](t *testing.T, want T, invalid ...string) {
	t.Helper()
	marshal := json.WithMarshalers(humanize.SizeMarshalFunc[T]())
	unmarshal := json.WithUnmarshalers(humanize.SizeUnmarshalFunc[T]())
	encoded, err := json.Marshal(want, marshal)
	if err != nil {
		t.Fatal(err)
	}
	var got T
	if err := json.Unmarshal(encoded, &got, unmarshal); err != nil || got != want {
		t.Fatalf("round trip of %q = %v, %v; want %v", encoded, got, err, want)
	}
	for _, input := range invalid {
		got = 17
		if err := json.Unmarshal([]byte(input), &got, unmarshal); err == nil || got != 17 {
			t.Errorf("invalid size %q: value %v, error %v", input, got, err)
		}
	}
}

func TestSizeLargeRoundNumbers(t *testing.T) {
	option := json.WithUnmarshalers(humanize.SizeUnmarshalFunc[uint64]())
	for _, tt := range []struct {
		input string
		want  uint64
	}{
		{"10PB", 10_000_000_000_000_000},
		{"100PB", 100_000_000_000_000_000},
		{"1EB", 1_000_000_000_000_000_000},
		{"1.5EB", 1_500_000_000_000_000_000},
		{"9EB", 9_000_000_000_000_000_000},
		{"18EB", 18_000_000_000_000_000_000},
		{"8PiB", 1 << 53},
		{"16PiB", 1 << 54},
		{"1EiB", 1 << 60},
		{"1.5EiB", 3 << 59},
		{"8EiB", 1 << 63},
		{"15EiB", 15 << 60},
	} {
		t.Run(tt.input, func(t *testing.T) {
			var got uint64
			if err := json.Unmarshal([]byte(strconv.Quote(tt.input)), &got, option); err != nil || got != tt.want {
				t.Fatalf("Unmarshal = %d, %v; want %d", got, err, tt.want)
			}
			testSizeRange(t, tt.want)
		})
	}
}

func TestSizeIntegerRanges(t *testing.T) {
	t.Run("signed byte", func(t *testing.T) {
		testSizeRange[int8](t, math.MinInt8, `"128"`, `"-129"`, `"1Ki"`)
	})
	t.Run("unsigned byte", func(t *testing.T) {
		testSizeRange[uint8](t, math.MaxUint8, `"256"`, `-1`, `"-1"`, `"1Ki"`)
	})
	t.Run("unsigned 64 bits", func(t *testing.T) {
		testSizeRange[uint64](t, math.MaxUint64, `"16Ei"`, `"-1Ki"`, `"18446744073709551616"`)
	})
}

func FuzzSizeRoundTrip(f *testing.F) {
	for _, value := range []uint64{0, 1, 1000, 1024, 1536, 1 << 40, 1 << 53} {
		f.Add(value)
	}
	marshal := json.WithMarshalers(humanize.SizeMarshalFunc[uint64]())
	unmarshal := json.WithUnmarshalers(humanize.SizeUnmarshalFunc[uint64]())
	f.Fuzz(func(t *testing.T, want uint64) {
		if want > 1<<53 {
			t.Skip("scaled sizes use float64 precision")
		}
		encoded, err := json.Marshal(want, marshal)
		if err != nil {
			t.Fatal(err)
		}
		var got uint64
		if err := json.Unmarshal(encoded, &got, unmarshal); err != nil || got != want {
			t.Fatalf("round trip of %q = %d, %v; want %d", encoded, got, err, want)
		}
	})
}

func ExampleSizeUnmarshalFunc() {
	type Bytes int64
	var config struct {
		Memory Bytes `json:"memory"`
		Count  int   `json:"count"`
	}
	if err := json.Unmarshal([]byte(`{"memory":"1Mi","count":3}`), &config,
		json.WithUnmarshalers(humanize.SizeUnmarshalFunc[Bytes]())); err != nil {
		panic(err)
	}
	encoded, err := json.Marshal(config,
		json.WithMarshalers(humanize.SizeMarshalFunc[Bytes]()))
	if err != nil {
		panic(err)
	}
	fmt.Println(config.Memory)
	fmt.Println(string(encoded))
	// Output:
	// 1048576
	// {"memory":"1MiB","count":3}
}
