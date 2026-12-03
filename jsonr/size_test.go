package jsonr_test

import (
	"encoding/json/v2"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/koct9i/sand/jsonr"
)

type sizeBytes int64

func TestSizeMarshalFunc(t *testing.T) {
	marshal := json.WithMarshalers(jsonr.SizeMarshalFunc[sizeBytes]())
	unmarshal := json.WithUnmarshalers(jsonr.SizeUnmarshalFunc[sizeBytes]())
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
	option := json.WithUnmarshalers(jsonr.SizeUnmarshalFunc[sizeBytes]())
	for _, tt := range []struct {
		input string
		want  sizeBytes
		err   string
	}{
		{input: `1024`, want: 1024},
		{input: `'1024'`, want: 1024},
		{input: `1Ki`, want: 1024},
		{input: `1KiB`, want: 1024},
		{input: `1.5Mi`, want: 1572864},
		{input: `1G`, want: 1_000_000_000},
		{input: `"2 MiB"`, want: 2 << 20},
		{input: `-1Ki`, want: -1024},
		{input: `+1Ki`, want: 1024},
		{input: `"9223372036854775807"`, want: math.MaxInt64},
		{input: `"-9223372036854775808"`, want: math.MinInt64},
		{input: `null`},
		{input: `100m`, err: "milli"},
		{input: `1XB`, err: "invalid size"},
		{input: `'1e3'`, err: "invalid size"},
		{input: `''`, err: "invalid size"},
		{input: `true`, err: "bool"},
		{input: `[1]`, err: "array"},
		{input: `8Ei`, err: "overflows"},
		{input: `-9Ei`, err: "overflows"},
		{input: `'- 1Ki'`, err: "invalid size"},
	} {
		t.Run(tt.input, func(t *testing.T) {
			got := sizeBytes(17)
			err := jsonr.Unmarshal([]byte(tt.input), &got, option)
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

func TestSizeParsing(t *testing.T) {
	option := json.WithUnmarshalers(jsonr.SizeUnmarshalFunc[uint64]())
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
	marshal := json.WithMarshalers(jsonr.SizeMarshalFunc[T]())
	unmarshal := json.WithUnmarshalers(jsonr.SizeUnmarshalFunc[T]())
	encoded, err := jsonr.Marshal(want, marshal)
	if err != nil {
		t.Fatal(err)
	}
	var got T
	if err := jsonr.Unmarshal(encoded, &got, unmarshal); err != nil || got != want {
		t.Fatalf("round trip of %q = %v, %v; want %v", encoded, got, err, want)
	}
	for _, input := range invalid {
		got = 17
		if err := jsonr.Unmarshal([]byte(input), &got, unmarshal); err == nil || got != 17 {
			t.Errorf("invalid size %q: value %v, error %v", input, got, err)
		}
	}
}

func TestSizeLargeRoundNumbers(t *testing.T) {
	option := json.WithUnmarshalers(jsonr.SizeUnmarshalFunc[uint64]())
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
			if err := jsonr.Unmarshal([]byte(tt.input), &got, option); err != nil || got != tt.want {
				t.Fatalf("Unmarshal = %d, %v; want %d", got, err, tt.want)
			}
			testSizeRange(t, tt.want)
		})
	}
}

func TestSizeIntegerRanges(t *testing.T) {
	t.Run("signed byte", func(t *testing.T) {
		testSizeRange[int8](t, math.MinInt8, `"128"`, `"-129"`, `1Ki`)
	})
	t.Run("unsigned byte", func(t *testing.T) {
		testSizeRange[uint8](t, math.MaxUint8, `"256"`, `-1`, `"-1"`, `1Ki`)
	})
	t.Run("unsigned 64 bits", func(t *testing.T) {
		testSizeRange[uint64](t, math.MaxUint64, `16Ei`, `-1Ki`, `"18446744073709551616"`)
	})
}

func FuzzSizeRoundTrip(f *testing.F) {
	for _, value := range []uint64{0, 1, 1000, 1024, 1536, 1 << 40, 1 << 53} {
		f.Add(value)
	}
	marshal := json.WithMarshalers(jsonr.SizeMarshalFunc[uint64]())
	unmarshal := json.WithUnmarshalers(jsonr.SizeUnmarshalFunc[uint64]())
	f.Fuzz(func(t *testing.T, want uint64) {
		if want > 1<<53 {
			t.Skip("scaled sizes use float64 precision")
		}
		encoded, err := jsonr.Marshal(want, marshal)
		if err != nil {
			t.Fatal(err)
		}
		var got uint64
		if err := jsonr.Unmarshal(encoded, &got, unmarshal); err != nil || got != want {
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
	if err := jsonr.Unmarshal([]byte(`{memory:1Mi count:3}`), &config,
		json.WithUnmarshalers(jsonr.SizeUnmarshalFunc[Bytes]())); err != nil {
		panic(err)
	}
	encoded, err := jsonr.Marshal(config,
		json.WithMarshalers(jsonr.SizeMarshalFunc[Bytes]()))
	if err != nil {
		panic(err)
	}
	fmt.Println(config.Memory)
	fmt.Println(string(encoded))
	// Output:
	// 1048576
	// {memory:1MiB count:3}
}
