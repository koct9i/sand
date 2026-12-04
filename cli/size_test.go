package cli_test

import (
	"context"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/koct9i/sand/cli"
)

type sizeLimitCase[T int | int64 | uint | uint64] struct {
	name   string
	input  string
	config cli.SizeConfig[T]
	want   T
	err    string
}

func TestFormatSize(t *testing.T) {
	for _, tt := range []struct {
		name string
		size uint64
		want string
	}{
		{"zero", 0, "0"},
		{"one byte", 1, "1"},
		{"bytes", 42, "42"},
		{"below kilobyte", 999, "999"},
		{"kilobyte", 1000, "1kB"},
		{"below kibibyte", 1023, "1023"},
		{"kibibyte", 1024, "1KiB"},
		{"above kibibyte", 1025, "1025"},
		{"fractional kilobyte", 1536, "1536"},
		{"two kibibytes", 2048, "2KiB"},
		{"ten kilobytes", 10_000, "10kB"},
		{"ten kibibytes", 10 << 10, "10KiB"},
		{"decimal multiple of kibibyte", 128_000, "128kB"},
		{"megabyte", 1_000_000, "1MB"},
		{"below mebibyte", 1<<20 - 1, "1048575"},
		{"mebibyte", 1 << 20, "1MiB"},
		{"above mebibyte", 1<<20 + 1, "1048577"},
		{"gigabyte", 1_000_000_000, "1GB"},
		{"gibibyte", 1 << 30, "1GiB"},
		{"tebibyte", 1 << 40, "1TiB"},
		{"pebibyte", 1 << 50, "1PiB"},
		{"exbibyte", 1 << 60, "1EiB"},
		{"maximum uint64", math.MaxUint64, "18446744073709551615"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := cli.FormatSize(tt.size); got != tt.want {
				t.Errorf("FormatSize(%d) = %q, want %q", tt.size, got, tt.want)
			}
		})
	}
}

func testSizeFlagLimits[T int | int64 | uint | uint64](t *testing.T, makeFlag func(*T, cli.SizeConfig[T]) cli.Flag, cases []sizeLimitCase[T]) {
	t.Helper()
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			var got T
			root := &cli.Command{
				Name: "sand", Writer: io.Discard, ErrWriter: io.Discard,
				ExitErrHandler: func(context.Context, *cli.Command, error) {},
				Flags:          []cli.Flag{makeFlag(&got, tt.config)},
				Action:         func(context.Context, *cli.Command) error { return nil },
			}
			err := root.Run(t.Context(), []string{"sand", "--size=" + tt.input})
			if tt.err == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.err) {
				t.Fatalf("error = %v, want %q", err, tt.err)
			}
			if got != tt.want {
				t.Fatalf("destination = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestSizeFlagLimits(t *testing.T) {
	testSizeFlagLimits(t, func(dst *uint64, config cli.SizeConfig[uint64]) cli.Flag {
		return &cli.SizeFlag{Name: "size", Value: 42, Destination: dst, Config: config}
	}, []sizeLimitCase[uint64]{
		{name: "unrestricted zero", input: "0"},
		{name: "unrestricted large", input: "8EiB", want: 1 << 63},
		{name: "maximum uint64", input: strconv.FormatUint(math.MaxUint64, 10), want: math.MaxUint64},
		{name: "underscores", input: "1_024KiB", want: 1 << 20},
		{name: "commas rejected", input: "1,024KiB", want: 42, err: "invalid syntax"},
		{name: "milli unsupported", input: "100m", want: 42, err: "milli"},
		{name: "minimum inclusive", input: "1KiB", config: cli.SizeConfig[uint64]{Min: 1024, Max: 2048}, want: 1024},
		{name: "maximum inclusive", input: "2KiB", config: cli.SizeConfig[uint64]{Max: 2048}, want: 2048},
		{name: "within range", input: "1.5KiB", config: cli.SizeConfig[uint64]{Min: 1024, Max: 2048}, want: 1536},
		{name: "below minimum", input: "1kB", config: cli.SizeConfig[uint64]{Min: 1024, Max: 2048}, want: 42, err: "minimum 1024 bytes"},
		{name: "above maximum", input: "2049B", config: cli.SizeConfig[uint64]{Max: 2048}, want: 42, err: "maximum 2048 bytes"},
		{name: "equal bounds", input: "1KiB", config: cli.SizeConfig[uint64]{Min: 1024, Max: 1024}, want: 1024},
		{name: "negative rejected", input: "-1KiB", want: 42, err: "invalid syntax"},
		{name: "unsigned overflow", input: "16EiB", want: 42, err: "out of range"},
		{name: "invalid input", input: "1XB", want: 42, err: "invalid syntax"},
	})
}

func TestSignedSizeFlagLimits(t *testing.T) {
	testSizeFlagLimits(t, func(dst *int64, config cli.SizeConfig[int64]) cli.Flag {
		return &cli.SSizeFlag{Name: "size", Value: 42, Destination: dst, Config: config}
	}, []sizeLimitCase[int64]{
		{name: "unrestricted negative", input: "-1KiB", want: -1024},
		{name: "negative zero", input: "-0"},
		{name: "minimum int64", input: "-8EiB", want: math.MinInt64},
		{name: "near maximum int64", input: "9223372036854774784B", want: math.MaxInt64 - 1023},
		{name: "minimum inclusive", input: "-2KiB", config: cli.SizeConfig[int64]{Min: -2048}, want: -2048},
		{name: "maximum inclusive", input: "-1KiB", config: cli.SizeConfig[int64]{Min: -2048, Max: -1024}, want: -1024},
		{name: "within range", input: "-1.5KiB", config: cli.SizeConfig[int64]{Min: -2048, Max: -1024}, want: -1536},
		{name: "positive minimum", input: "0", config: cli.SizeConfig[int64]{Min: 1024, Max: 2048}, want: 42, err: "minimum 1024 bytes"},
		{name: "below minimum", input: "-2049B", config: cli.SizeConfig[int64]{Min: -2048}, want: 42, err: "minimum -2048 bytes"},
		{name: "above maximum", input: "-1kB", config: cli.SizeConfig[int64]{Min: -2048, Max: -1024}, want: 42, err: "maximum -1024 bytes"},
		{name: "zero minimum inclusive", input: "0", config: cli.SizeConfig[int64]{Max: 2048}},
		{name: "zero maximum inclusive", input: "0", config: cli.SizeConfig[int64]{Min: -2048}},
		{name: "below zero minimum", input: "-1B", config: cli.SizeConfig[int64]{Max: 2048}, want: 42, err: "minimum 0 bytes"},
		{name: "above zero maximum", input: "1B", config: cli.SizeConfig[int64]{Min: -2048}, want: 42, err: "maximum 0 bytes"},
		{name: "positive overflow", input: "8EiB", want: 42, err: "overflows int64"},
		{name: "negative overflow", input: "-9EiB", want: 42, err: "overflows int64"},
	})
}

func TestIntSizeFlagLimits(t *testing.T) {
	positiveOverflow, negativeOverflow := "8EiB", "-9EiB"
	if strconv.IntSize == 32 {
		positiveOverflow, negativeOverflow = "2GiB", "-2147483649B"
	}
	testSizeFlagLimits(t, func(dst *int, config cli.SizeConfig[int]) cli.Flag {
		return &cli.IntSizeFlag{Name: "size", Value: 42, Destination: dst, Config: config}
	}, []sizeLimitCase[int]{
		{name: "unrestricted zero", input: "0"},
		{name: "negative", input: "-1KiB", want: -1024},
		{name: "minimum int", input: strconv.Itoa(math.MinInt), want: math.MinInt},
		{name: "near maximum int", input: strconv.Itoa(math.MaxInt - 1023), want: math.MaxInt - 1023},
		{name: "minimum inclusive", input: "-2KiB", config: cli.SizeConfig[int]{Min: -2048}, want: -2048},
		{name: "maximum inclusive", input: "2KiB", config: cli.SizeConfig[int]{Max: 2048}, want: 2048},
		{name: "below minimum", input: "-2049B", config: cli.SizeConfig[int]{Min: -2048}, want: 42, err: "minimum -2048 bytes"},
		{name: "above maximum", input: "2049B", config: cli.SizeConfig[int]{Max: 2048}, want: 42, err: "maximum 2048 bytes"},
		{name: "zero minimum inclusive", input: "0", config: cli.SizeConfig[int]{Max: 2048}},
		{name: "zero maximum inclusive", input: "0", config: cli.SizeConfig[int]{Min: -2048}},
		{name: "below zero minimum", input: "-1B", config: cli.SizeConfig[int]{Max: 2048}, want: 42, err: "minimum 0 bytes"},
		{name: "above zero maximum", input: "1B", config: cli.SizeConfig[int]{Min: -2048}, want: 42, err: "maximum 0 bytes"},
		{name: "positive overflow", input: positiveOverflow, want: 42, err: "overflows int"},
		{name: "negative overflow", input: negativeOverflow, want: 42, err: "overflows int"},
	})
}

func TestUintSizeFlagLimits(t *testing.T) {
	overflow, overflowError := "16EiB", "out of range"
	if strconv.IntSize == 32 {
		overflow, overflowError = "4GiB", "overflows uint"
	}
	testSizeFlagLimits(t, func(dst *uint, config cli.SizeConfig[uint]) cli.Flag {
		return &cli.UintSizeFlag{Name: "size", Value: 42, Destination: dst, Config: config}
	}, []sizeLimitCase[uint]{
		{name: "unrestricted zero", input: "0"},
		{name: "above signed range", input: "2GiB", want: 1 << 31},
		{name: "near maximum uint", input: strconv.FormatUint(math.MaxUint-2047, 10), want: math.MaxUint - 2047},
		{name: "minimum inclusive", input: "1KiB", config: cli.SizeConfig[uint]{Min: 1024, Max: 2048}, want: 1024},
		{name: "maximum inclusive", input: "2KiB", config: cli.SizeConfig[uint]{Max: 2048}, want: 2048},
		{name: "below minimum", input: "1kB", config: cli.SizeConfig[uint]{Min: 1024, Max: 2048}, want: 42, err: "minimum 1024 bytes"},
		{name: "above maximum", input: "2049B", config: cli.SizeConfig[uint]{Max: 2048}, want: 42, err: "maximum 2048 bytes"},
		{name: "negative rejected", input: "-1KiB", want: 42, err: "invalid syntax"},
		{name: "overflow", input: overflow, want: 42, err: overflowError},
	})
}

func TestSizeArgumentLimits(t *testing.T) {
	for _, tt := range []struct {
		name  string
		arg   cli.Argument
		valid []string
		bad   []string
	}{
		{"unsigned", &cli.SizeArg{Config: cli.SizeConfig[uint64]{Min: 1024, Max: 2048}}, []string{"1KiB"}, []string{"1kB"}},
		{"signed", &cli.SSizeArg{Config: cli.SizeConfig[int64]{Min: -2048, Max: -1024}}, []string{"-1KiB"}, []string{"-1kB"}},
		{"repeated unsigned", &cli.SizeArgs{Min: 2, Max: 2, Config: cli.SizeConfig[uint64]{Min: 1024, Max: 2048}}, []string{"1KiB", "2KiB"}, []string{"1KiB", "3KiB"}},
		{"repeated signed", &cli.SSizeArgs{Min: 2, Max: 2, Config: cli.SizeConfig[int64]{Min: -2048, Max: -1024}}, []string{"-1KiB", "-2KiB"}, []string{"-1KiB", "-3KiB"}},
		{"int", &cli.IntSizeArg{Config: cli.SizeConfig[int]{Min: -2048, Max: -1024}}, []string{"-1KiB"}, []string{"-1kB"}},
		{"uint", &cli.UintSizeArg{Config: cli.SizeConfig[uint]{Min: 1024, Max: 2048}}, []string{"1KiB"}, []string{"1kB"}},
		{"repeated int", &cli.IntSizeArgs{Min: 2, Max: 2, Config: cli.SizeConfig[int]{Min: -2048, Max: -1024}}, []string{"-1KiB", "-2KiB"}, []string{"-1KiB", "-3KiB"}},
		{"repeated uint", &cli.UintSizeArgs{Min: 2, Max: 2, Config: cli.SizeConfig[uint]{Min: 1024, Max: 2048}}, []string{"1KiB", "2KiB"}, []string{"1KiB", "3KiB"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if rest, err := tt.arg.Parse(tt.valid); err != nil || len(rest) != 0 {
				t.Fatalf("valid input: remaining %v, error %v", rest, err)
			}
			if _, err := tt.arg.Parse(tt.bad); err == nil {
				t.Fatal("out-of-range input accepted")
			}
		})
	}
}

func TestSignedSizeFormatting(t *testing.T) {
	for _, tt := range []struct {
		value int64
		want  string
	}{
		{0, "0"},
		{-1024, "-1KiB"},
		{math.MinInt64, "-8EiB"},
	} {
		flag := &cli.SSizeFlag{Value: tt.value}
		if got := flag.GetValue(); got != tt.want {
			t.Errorf("format %d = %q, want %q", tt.value, got, tt.want)
		}
		if err := flag.PreParse(); err != nil {
			t.Fatal(err)
		}
		if got := flag.String(); !strings.Contains(got, tt.want) {
			t.Errorf("flag string = %q, want formatted default %q", got, tt.want)
		}
	}
	flag := &cli.IntSizeFlag{Value: math.MinInt}
	if got, want := flag.GetValue(), "-"+cli.FormatSize(uint64(math.MaxInt)+1); got != want {
		t.Errorf("format minimum int = %q, want %q", got, want)
	}
}

func TestSizeCompletion(t *testing.T) {
	root := &cli.Command{
		Name: "sand",
		Flags: []cli.Flag{
			&cli.SizeFlag{Name: "size", Aliases: []string{"s"}},
			&cli.SSizeFlag{Name: "signed-size"},
			&cli.IntSizeFlag{Name: "int-size"},
			&cli.UintSizeFlag{Name: "uint-size"},
		},
		Commands: []*cli.Command{
			{Name: "one", Arguments: []cli.Argument{&cli.SizeArg{Name: "size"}}},
			{Name: "many", Arguments: []cli.Argument{&cli.SizeArgs{Name: "sizes", Max: -1}}},
			{Name: "signed-one", Arguments: []cli.Argument{&cli.SSizeArg{Name: "size"}}},
			{Name: "signed-many", Arguments: []cli.Argument{&cli.SSizeArgs{Name: "sizes", Max: -1}}},
			{Name: "int-one", Arguments: []cli.Argument{&cli.IntSizeArg{Name: "size"}}},
			{Name: "int-many", Arguments: []cli.Argument{&cli.IntSizeArgs{Name: "sizes", Max: -1}}},
			{Name: "uint-one", Arguments: []cli.Argument{&cli.UintSizeArg{Name: "size"}}},
			{Name: "uint-many", Arguments: []cli.Argument{&cli.UintSizeArgs{Name: "sizes", Max: -1}}},
		},
	}
	for _, tt := range []struct {
		name  string
		words []string
		want  []string
	}{
		{"number", []string{"--size", "1"}, []string{"1B", "1GB", "1GiB", "1KiB", "1MB", "1MiB", "1PB", "1PiB", "1TB", "1TiB", "1kB"}},
		{"partial suffix", []string{"--size", "2M"}, []string{"2MB", "2MiB"}},
		{"lowercase suffix", []string{"--size", "2m"}, []string{"2mB", "2miB"}},
		{"unicode suffix", []string{"--size", "2K"}, []string{"2KB", "2KiB"}},
		{"decimal", []string{"--size", "1.5Ki"}, []string{"1.5KiB"}},
		{"grouped number", []string{"--size", "1_024G"}, []string{"1_024GB", "1_024GiB"}},
		{"space before suffix", []string{"--size", "2 Mi"}, []string{"2 MiB"}},
		{"complete suffix", []string{"--size", "2MiB"}, []string{"2MiB"}},
		{"empty", []string{"--size", ""}, []string{"B", "GB", "GiB", "KiB", "MB", "MiB", "PB", "PiB", "TB", "TiB", "kB"}},
		{"suffix only", []string{"--size", "M"}, []string{"MB", "MiB"}},
		{"prefix preserved", []string{"--size", "1..2Mi"}, []string{"1..2MiB"}},
		{"invalid suffix", []string{"--size", "2XB"}, nil},
		{"large prefix", []string{"--size", "16384Pi"}, []string{"16384PiB"}},
		{"alias", []string{"-s", "2M"}, []string{"2MB", "2MiB"}},
		{"inline flag", []string{"--size=2M"}, []string{"2MB", "2MiB"}},
		{"bash word break", []string{"--size", "=", "2M"}, []string{"2MB", "2MiB"}},
		{"signed flag", []string{"--signed-size", "2M"}, []string{"2MB", "2MiB"}},
		{"signed prefix", []string{"--signed-size", "-2Mi"}, []string{"-2MiB"}},
		{"int flag", []string{"--int-size", "2M"}, []string{"2MB", "2MiB"}},
		{"int negative prefix", []string{"--int-size=-2Mi"}, []string{"-2MiB"}},
		{"uint flag", []string{"--uint-size", "2M"}, []string{"2MB", "2MiB"}},
		{"argument", []string{"one", "2M"}, []string{"2MB", "2MiB"}},
		{"repeated argument", []string{"many", "1KiB", "2M"}, []string{"2MB", "2MiB"}},
		{"signed argument", []string{"signed-one", "2M"}, []string{"2MB", "2MiB"}},
		{"signed repeated argument", []string{"signed-many", "1KiB", "2M"}, []string{"2MB", "2MiB"}},
		{"int argument", []string{"int-one", "2M"}, []string{"2MB", "2MiB"}},
		{"int repeated argument", []string{"int-many", "1KiB", "2M"}, []string{"2MB", "2MiB"}},
		{"uint argument", []string{"uint-one", "2M"}, []string{"2MB", "2MiB"}},
		{"uint repeated argument", []string{"uint-many", "1KiB", "2M"}, []string{"2MB", "2MiB"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			completion := cli.MakeCompletion(t.Context(), root, "bash", tt.words, nil)
			var got []string
			for _, suggestion := range completion.Output {
				got = append(got, suggestion.Text)
				if suggestion.Note == "" {
					t.Errorf("suggestion %q has no unit description", suggestion.Text)
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("completion of %q = %q, want %q", tt.words, got, tt.want)
			}
		})
	}

	completion := cli.MakeCompletion(t.Context(), root, "bash", []string{"--size=1Mi"}, nil)
	var output strings.Builder
	if err := completion.Reply(&output); err != nil {
		t.Fatal(err)
	}
	if got, want := output.String(), "--size=1MiB\n"; got != want {
		t.Fatalf("inline reply = %q, want %q", got, want)
	}
}

func TestSizeCompletionPreservesParsing(t *testing.T) {
	var unsignedFlag, unsignedArg uint64
	var signedFlag, signedArg int64
	var unsignedArgs []uint64
	var signedArgs []int64
	root := &cli.Command{
		Name: "sand", Writer: io.Discard, ErrWriter: io.Discard,
		ExitErrHandler: func(context.Context, *cli.Command, error) {},
		Flags: []cli.Flag{
			&cli.SizeFlag{Name: "size", Destination: &unsignedFlag},
			&cli.SSizeFlag{Name: "signed-size", Destination: &signedFlag},
		},
		Arguments: []cli.Argument{
			&cli.SizeArg{Name: "one", Destination: &unsignedArg},
			&cli.SSizeArg{Name: "signed-one", Destination: &signedArg},
			&cli.SizeArgs{Name: "many", Max: 2, Destination: &unsignedArgs},
			&cli.SSizeArgs{Name: "signed-many", Max: -1, Destination: &signedArgs},
		},
		Action: func(context.Context, *cli.Command) error { return nil },
	}
	if err := root.Run(t.Context(), []string{"sand", "--size", "1MiB", "--signed-size", "2MB", "3KiB", "4kB", "5MB", "6MiB", "7GB", "8GiB"}); err != nil {
		t.Fatal(err)
	}
	if unsignedFlag != 1<<20 || signedFlag != 2_000_000 || unsignedArg != 3<<10 || signedArg != 4_000 ||
		!slices.Equal(unsignedArgs, []uint64{5_000_000, 6 << 20}) || !slices.Equal(signedArgs, []int64{7_000_000_000, 8 << 30}) {
		t.Fatalf("parsed sizes: flags %d, %d; arguments %d, %d, %v, %v", unsignedFlag, signedFlag, unsignedArg, signedArg, unsignedArgs, signedArgs)
	}
}
