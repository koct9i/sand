package cli_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/koct9i/sand/cli"
	"github.com/koct9i/sand/jsonr"
)

func TestRelaxedJSONFlagParse(t *testing.T) {
	want := jsonrConfig{Name: "demo", Enabled: true, Server: jsonrServer{Host: "localhost", Ports: []int{80, 443}}}
	for _, args := range [][]string{
		{"--config", "{name:demo,enabled:true,server:{host:localhost,ports:[80,443]}}"},
		{"--config={name:'demo' enabled:true server:{host:'localhost' ports:[80 443,]}}"},
		{"-c", "{/* config */ name:demo enabled:true server:{host:localhost ports:[80 443]}}"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var got jsonrConfig
			flag := &cli.RelaxedJSONFlag[jsonrConfig]{Name: "config", Aliases: []string{"c"}, Destination: &got}
			root := &cli.Command{Name: "sand", Writer: io.Discard, ErrWriter: io.Discard, Flags: []cli.Flag{flag}}
			if err := root.Run(t.Context(), append([]string{"sand"}, args...)); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(flag.Get(), want) || !flag.IsSet() {
				t.Fatalf("destination = %#v, Get = %#v, IsSet = %t; want %#v", got, flag.Get(), flag.IsSet(), want)
			}
		})
	}
}

func testRelaxedJSONFlagValue[T any](t *testing.T, input string, want T) {
	t.Helper()
	var got T
	flag := &cli.RelaxedJSONFlag[T]{Name: "config", Destination: &got}
	root := &cli.Command{Name: "sand", Writer: io.Discard, ErrWriter: io.Discard, Flags: []cli.Flag{flag}}
	if err := root.Run(t.Context(), []string{"sand", "--config", input}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(root.Value("config"), want) {
		t.Fatalf("destination = %#v, command value = %#v; want %#v", got, root.Value("config"), want)
	}
	if !flag.TakesValue() || flag.IsBoolFlag() || flag.IsMultiValueFlag() {
		t.Fatal("a JSON flag must consume one explicit document")
	}
	if help := flag.String(); !strings.Contains(help, "--config json") {
		t.Fatalf("help does not describe a JSON value: %q", help)
	}
}

func TestRelaxedJSONFlagValueTypes(t *testing.T) {
	t.Run("boolean", func(t *testing.T) { testRelaxedJSONFlagValue(t, "true", true) })
	t.Run("number", func(t *testing.T) { testRelaxedJSONFlagValue(t, "-12", -12) })
	t.Run("bare string", func(t *testing.T) { testRelaxedJSONFlagValue(t, "demo", "demo") })
	t.Run("quoted string", func(t *testing.T) { testRelaxedJSONFlagValue(t, "'two words'", "two words") })
	t.Run("array", func(t *testing.T) { testRelaxedJSONFlagValue(t, "[1 2,3,]", []int{1, 2, 3}) })
	t.Run("map", func(t *testing.T) { testRelaxedJSONFlagValue(t, "{abc:1 def:2}", map[string]int{"abc": 1, "def": 2}) })
	t.Run("null", func(t *testing.T) { testRelaxedJSONFlagValue(t, "null", (*jsonrConfig)(nil)) })
	t.Run("any", func(t *testing.T) { testRelaxedJSONFlagValue[any](t, "true", true) })
}

func TestRelaxedJSONFlagRequiresBooleanValue(t *testing.T) {
	flag := &cli.RelaxedJSONFlag[bool]{Name: "config"}
	root := &cli.Command{
		Name: "sand", Writer: io.Discard, ErrWriter: io.Discard, Flags: []cli.Flag{flag},
		ExitErrHandler: func(context.Context, *cli.Command, error) {},
	}
	if err := root.Run(t.Context(), []string{"sand", "--config"}); err == nil {
		t.Fatal("bare JSON boolean flag accepted without a value")
	}
}

func TestRelaxedJSONFlagDefaultsAndReplacement(t *testing.T) {
	type config struct {
		Name    string `json:"name"`
		Enabled bool   `json:"enabled"`
	}
	initial := config{Name: "default", Enabled: true}
	for _, args := range [][]string{nil, {"--config={name:first,enabled:true}", "--config={name:second}"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			flag := &cli.RelaxedJSONFlag[config]{Name: "config", Value: initial}
			var actionValue config
			flag.Action = func(_ context.Context, _ *cli.Command, value config) error {
				actionValue = value
				return nil
			}
			root := &cli.Command{Name: "sand", Writer: io.Discard, ErrWriter: io.Discard, Flags: []cli.Flag{flag}}
			if err := root.Run(t.Context(), append([]string{"sand"}, args...)); err != nil {
				t.Fatal(err)
			}
			want := initial
			if len(args) > 0 {
				want = config{Name: "second"}
				if !reflect.DeepEqual(actionValue, want) {
					t.Fatalf("flag action value = %#v, want %#v", actionValue, want)
				}
			}
			if !reflect.DeepEqual(flag.Get(), want) || !reflect.DeepEqual(flag.Value, initial) {
				t.Fatalf("Get = %#v, default = %#v; want %#v, %#v", flag.Get(), flag.Value, want, initial)
			}
			var decoded config
			if err := jsonr.Unmarshal([]byte(flag.GetValue()), &decoded); err != nil || !reflect.DeepEqual(decoded, initial) {
				t.Fatalf("formatted default %q: value %#v, error %v", flag.GetValue(), decoded, err)
			}
		})
	}
}

func TestRelaxedJSONFlagFailedDecodePreservesValue(t *testing.T) {
	initial := jsonrConfig{Name: "default", ByName: map[string]jsonrServer{"main": {Host: "original"}}}
	var got jsonrConfig
	flag := &cli.RelaxedJSONFlag[jsonrConfig]{
		Name: "config", Value: initial, Destination: &got,
		Config: cli.RelaxedJSONConfig{Options: []json.Options{json.RejectUnknownMembers(true)}},
	}
	if err := flag.PreParse(); err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{
		"{", "{name:first name:second}", "{unknown:true}",
		"{byName:{main:{host:changed}},enabled:hello}",
	} {
		if err := flag.Set("config", input); err == nil || !strings.Contains(err.Error(), "invalid relaxed JSON") {
			t.Fatalf("Set(%q) error = %v", input, err)
		}
		if !reflect.DeepEqual(got, initial) || flag.Value.ByName["main"].Host != "original" || flag.IsSet() {
			t.Fatalf("failed decode mutated destination %#v or default %#v", got, flag.Value)
		}
	}
}

func TestRelaxedJSONFlagCompletion(t *testing.T) {
	type config struct {
		ABC string `json:"abc"`
		Def bool   `json:"def"`
	}
	for _, shell := range []string{"bash", "fish", "zsh"} {
		for _, tt := range []struct {
			words []string
			want  []string
		}{
			{[]string{"--config", ""}, []string{"{", "{}", "{abc:", "{def:"}},
			{[]string{"--config", "{"}, []string{"{}", "{abc:", "{def:"}},
			{[]string{"--config", "{a"}, []string{"{abc", "{abc:"}},
			{[]string{"--config", "{abc"}, []string{"{abc", "{abc:"}},
			{[]string{"--config={abc:"}, []string{"{abc:", "{abc:_str_"}},
			{[]string{"-c", "{abc:x"}, []string{"{abc:x", "{abc:x,", "{abc:x}"}},
			{[]string{"--config={abc:x,"}, []string{"{abc:x,def", "{abc:x,def:", "{abc:x,}"}},
			{[]string{"--config={def:"}, []string{"{def:false", "{def:true"}},
			{[]string{"--config={def:t"}, []string{"{def:true", "{def:true,", "{def:true}"}},
			{[]string{"--config={def:true"}, []string{"{def:true", "{def:true,", "{def:true}"}},
			{[]string{"--config", "{unknown"}, []string{"{unknown"}},
			{[]string{"--config", "{abc:x}", "--n"}, []string{"--next"}},
		} {
			t.Run(shell+"/"+strings.Join(tt.words, " "), func(t *testing.T) {
				destination := config{ABC: "unchanged"}
				flag := &cli.RelaxedJSONFlag[config]{
					Name: "config", Aliases: []string{"c"}, Destination: &destination,
					Action: func(context.Context, *cli.Command, config) error { t.Fatal("completion ran flag action"); return nil },
				}
				root := &cli.Command{Name: "sand", Flags: []cli.Flag{flag, &cli.BoolFlag{Name: "next"}}}
				completion := cli.MakeCompletion(t.Context(), root, shell, tt.words, nil)
				got := make([]string, 0, len(completion.Output))
				for _, suggestion := range completion.Output {
					got = append(got, suggestion.Text)
				}
				want := slices.Sorted(slices.Values(tt.want))
				if !slices.Equal(got, want) || destination.ABC != "unchanged" || flag.IsSet() {
					t.Fatalf("completion = %q, want %q; destination %#v, IsSet %t", got, want, destination, flag.IsSet())
				}
			})
		}
	}
}

func TestRelaxedJSONFlagBashWordBreaks(t *testing.T) {
	type config struct {
		ABC string `json:"abc"`
		Def bool   `json:"def"`
	}
	root := &cli.Command{
		Name:      "sand",
		Flags:     []cli.Flag{&cli.RelaxedJSONFlag[config]{Name: "config", Aliases: []string{"c"}}},
		Arguments: []cli.Argument{&cli.StringArg{Name: "tail", Suggestions: []cli.Suggestion{{Text: "tail"}}}},
	}
	for _, tt := range []struct {
		words []string
		input string
		cut   string
		reply string
	}{
		{[]string{"--config", `\{a`}, `\{a`, "", "\\{abc\n\\{abc:   (/abc)\n"},
		{[]string{"--config", `\{abc`, ":"}, `\{abc:`, `\{abc:`, "        (/abc)\n_str_   (/abc)\n"},
		{[]string{"--config", `\{def`, ":"}, `\{def:`, `\{def:`, "false   (/def)\ntrue    (/def)\n"},
		{[]string{"--config", `\{def`, ":", "t"}, `\{def:t`, `\{def:`, "true     (/def)\ntrue,    (comma /)\ntrue\\}   (close /)\n"},
		{[]string{"--config", "=", `\{def`, ":", "t"}, `\{def:t`, `--config=\{def:`, "true     (/def)\ntrue,    (comma /)\ntrue\\}   (close /)\n"},
		{[]string{"-c", "=", `\{abc`, ":", "x,de"}, `\{abc:x,de`, `-c=\{abc:`, "x,def\nx,def:   (/def)\n"},
		{[]string{"--config", `\{abc`, ":", "x,def", ":", "t"}, `\{abc:x,def:t`, `\{abc:x,def:`, "true     (/def)\ntrue,    (comma /)\ntrue\\}   (close /)\n"},
		{[]string{"--config", `\{abc`, ":", "x}", "t"}, "t", "", "tail\n"},
		{[]string{"--config", "=", `\{abc`, ":", "x}", "t"}, "t", "", "tail\n"},
	} {
		t.Run(strings.Join(tt.words, " "), func(t *testing.T) {
			completion := cli.MakeCompletion(t.Context(), root, "bash", tt.words, nil)
			var reply bytes.Buffer
			if err := completion.Reply(&reply); err != nil {
				t.Fatal(err)
			}
			if completion.Input != tt.input || completion.CutPrefix != tt.cut || reply.String() != tt.reply {
				t.Fatalf("input %q, cut %q, reply %q; want %q, %q, %q", completion.Input, completion.CutPrefix, reply.String(), tt.input, tt.cut, tt.reply)
			}
		})
	}
}
