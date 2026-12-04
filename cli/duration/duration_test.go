package duration_test

import (
	"encoding/json/v2"
	"fmt"
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/koct9i/sand/cli/duration"
	"github.com/koct9i/sand/cli/jsonr"
)

func TestDurationMarshalFunc(t *testing.T) {
	marshal := json.WithMarshalers(duration.DurationMarshalFunc())
	unmarshal := json.WithUnmarshalers(duration.DurationUnmarshalFunc())
	for _, tt := range []struct {
		value time.Duration
		text  string
	}{
		{0, "0s"},
		{time.Nanosecond, "1ns"},
		{time.Microsecond, "1µs"},
		{1500 * time.Microsecond, "1.5ms"},
		{90 * time.Second, "1m30s"},
		{time.Hour + 30*time.Minute, "1h30m0s"},
		{-time.Second, "-1s"},
		{time.Duration(math.MaxInt64), "2562047h47m16.854775807s"},
		{time.Duration(math.MinInt64), "-2562047h47m16.854775808s"},
	} {
		t.Run(tt.text, func(t *testing.T) {
			encoded, err := json.Marshal(tt.value, marshal)
			if err != nil || string(encoded) != strconv.Quote(tt.text) {
				t.Fatalf("Marshal = %s, %v; want %q", encoded, err, tt.text)
			}
			var got time.Duration
			if err := json.Unmarshal(encoded, &got, unmarshal); err != nil || got != tt.value {
				t.Fatalf("round trip = %v, %v; want %v", got, err, tt.value)
			}
			encoded, err = jsonr.Marshal(tt.value, marshal)
			if err != nil || string(encoded) != tt.text {
				t.Fatalf("relaxed Marshal = %s, %v; want %s", encoded, err, tt.text)
			}
			if err := jsonr.Unmarshal(encoded, &got, unmarshal); err != nil || got != tt.value {
				t.Fatalf("relaxed round trip = %v, %v; want %v", got, err, tt.value)
			}
		})
	}
}

func TestDurationUnmarshalFunc(t *testing.T) {
	option := json.WithUnmarshalers(duration.DurationUnmarshalFunc())
	for _, tt := range []struct {
		input string
		want  time.Duration
	}{
		{`1.5s`, 1500 * time.Millisecond},
		{`"2h45m"`, 2*time.Hour + 45*time.Minute},
		{`'250ms'`, 250 * time.Millisecond},
		{`1us`, time.Microsecond},
		{`1µs`, time.Microsecond},
		{`-5s`, -5 * time.Second},
		{`'0'`, 0},
		{`null`, 0},
	} {
		t.Run(tt.input, func(t *testing.T) {
			got := time.Second
			if err := jsonr.Unmarshal([]byte(tt.input), &got, option); err != nil || got != tt.want {
				t.Fatalf("Unmarshal = %v, %v; want %v", got, err, tt.want)
			}
		})
	}
	for _, input := range []string{
		`1d`, `'1'`, `''`, `true`, `123`, `[1s]`, `' -1s'`,
		`2562047h47m16.854775808s`, `-2562047h47m16.854775809s`,
	} {
		t.Run(input, func(t *testing.T) {
			got := time.Second
			if err := jsonr.Unmarshal([]byte(input), &got, option); err == nil || got != time.Second {
				t.Fatalf("invalid duration %q: value %v, error %v", input, got, err)
			}
		})
	}
}

func ExampleDurationUnmarshalFunc() {
	var config struct {
		Timeout time.Duration `json:"timeout"`
		Count   int64         `json:"count"`
	}
	if err := jsonr.Unmarshal([]byte(`{timeout:1.5s count:3}`), &config,
		json.WithUnmarshalers(duration.DurationUnmarshalFunc())); err != nil {
		panic(err)
	}
	encoded, err := jsonr.Marshal(config,
		json.WithMarshalers(duration.DurationMarshalFunc()))
	if err != nil {
		panic(err)
	}
	fmt.Println(config.Timeout)
	fmt.Println(string(encoded))
	// Output:
	// 1.5s
	// {timeout:1.5s count:3}
}
