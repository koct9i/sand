package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/urfave/cli/v3"
)

func completionOutputMatches(output []Suggestion, want map[string]string) bool {
	if len(output) != len(want) {
		return false
	}
	got := make(map[string]string, len(output))
	for _, value := range output {
		got[value.Text] = value.Note
	}
	return reflect.DeepEqual(got, want)
}

func TestCompletionPreservesConfiguredSources(t *testing.T) {
	for _, shell := range []string{"bash", "fish", "zsh"} {
		for _, source := range []string{"tools", "trending"} {
			t.Run(shell+"/"+source, func(t *testing.T) {
				configHome := t.TempDir()
				t.Setenv("XDG_CONFIG_HOME", configHome)
				if runtime.GOOS == "darwin" {
					t.Setenv("HOME", configHome)
				}
				configDir, err := os.UserConfigDir()
				if err != nil {
					t.Fatal(err)
				}
				configDir = filepath.Join(configDir, "golang-tool-completion")
				if err := os.MkdirAll(configDir, 0o700); err != nil {
					t.Fatal(err)
				}
				configPath := filepath.Join(configDir, source+".txt")
				const content = "example.com/custom\tCustom entry\n"
				if err := os.WriteFile(configPath, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}

				root := &cli.Command{
					Name:           "go",
					Writer:         io.Discard,
					ErrWriter:      io.Discard,
					Commands:       []*cli.Command{CompletionCommand()},
					ExitErrHandler: func(ctx context.Context, c *cli.Command, err error) {},
				}
				args := []string{"completion", "--disable-" + source, ""}
				if err := MakeCompletion(t.Context(), root, shell, args, nil).Reply(root.Writer); err != nil {
					t.Fatal(err)
				}
				data, err := os.ReadFile(configPath)
				if err != nil {
					t.Fatal(err)
				}
				if string(data) != content {
					t.Fatalf("completion changed %s: got %q, want %q", configPath, data, content)
				}
			})
		}
	}
}

func TestCompletionInstallCreatesParentDirectories(t *testing.T) {
	dataHome := filepath.Join(t.TempDir(), "xdg-data")
	t.Setenv("XDG_DATA_HOME", dataHome)

	var output bytes.Buffer
	if err := doCompletionScript(&output, "bash", "go", "golang-tool-completion", true, false); err != nil {
		t.Fatal(err)
	}

	scriptPath := filepath.Join(dataHome, "bash-completion", "completions", "go")
	data, err := os.ReadFile(scriptPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "completion --complete bash") {
		t.Fatalf("installed script %q does not look like bash completion: %q", scriptPath, data)
	}
	if !strings.Contains(output.String(), scriptPath) {
		t.Fatalf("install output %q does not mention %q", output.String(), scriptPath)
	}
}

func TestCompletionScriptsPreserveDebug(t *testing.T) {
	for _, tt := range []struct{ shell, path string }{
		{"bash", "bash-completion/completions/tool"},
		{"fish", "fish/vendor_completions.d/tool.fish"},
		{"zsh", "zsh/site-functions/_tool"},
	} {
		for _, install := range []bool{false, true} {
			for _, debug := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/install=%t/debug=%t", tt.shell, install, debug), func(t *testing.T) {
					dataHome := filepath.Join(t.TempDir(), "xdg-data")
					t.Setenv("XDG_DATA_HOME", dataHome)
					var output bytes.Buffer
					root := &Command{
						Name: "sand", Writer: &output, ErrWriter: io.Discard,
						Commands: []*Command{CompletionCommand()},
					}
					args := []string{"sand", "completion", "--alias", "tool"}
					if install {
						args = append(args, "--install")
					}
					if debug {
						args = append(args, "--debug")
					}
					if err := root.Run(t.Context(), append(args, tt.shell)); err != nil {
						t.Fatal(err)
					}
					script := output.String()
					if install {
						scriptPath := filepath.Join(dataHome, filepath.FromSlash(tt.path))
						data, err := os.ReadFile(scriptPath)
						if err != nil {
							t.Fatal(err)
						}
						script = string(data)
						if !strings.Contains(output.String(), scriptPath) {
							t.Fatalf("install output %q does not mention %q", output.String(), scriptPath)
						}
					}
					want := `"sand" completion`
					if debug {
						want += " --debug"
					}
					want += " --complete " + tt.shell + " --"
					if !strings.Contains(script, want) || strings.Contains(script, "--debug") != debug {
						t.Fatalf("script = %q, want handler invocation %q", script, want)
					}
				})
			}
		}
	}
}

func TestCompletionDebugStaysOnStderr(t *testing.T) {
	for _, shell := range []string{"bash", "fish", "zsh"} {
		for _, debug := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/debug=%t", shell, debug), func(t *testing.T) {
				var output, diagnostics bytes.Buffer
				root := &Command{
					Name: "sand", Writer: &output, ErrWriter: &diagnostics,
					Commands: []*Command{CompletionCommand(), {
						Name: "configure",
						Arguments: []Argument{&StringArg{
							Name: "value", Suggestions: []Suggestion{{Text: "result"}},
						}},
					}},
				}
				args := []string{"sand", "completion", "--complete"}
				if debug {
					args = append(args, "--debug")
				}
				args = append(args, shell, "--", "configure", "re")
				if err := root.Run(t.Context(), args); err != nil {
					t.Fatal(err)
				}
				want := map[string]string{"bash": "result\n", "fish": "result\t\n", "zsh": "result:\n"}[shell]
				if output.String() != want {
					t.Fatalf("completion output = %q, want %q", output.String(), want)
				}
				if !debug {
					if diagnostics.Len() != 0 {
						t.Fatalf("debugging disabled, got diagnostics %q", diagnostics.String())
					}
					return
				}
				for _, message := range []string{
					"completion: request shell=", `enter command="configure"`,
					"handler=argument", `suggest text="result"`, "collected 1 candidates",
					`reply text="result"`,
				} {
					if !strings.Contains(diagnostics.String(), message) {
						t.Errorf("diagnostics %q do not contain %q", diagnostics.String(), message)
					}
				}
			})
		}
	}
}

func TestCompletionDebugExplainsDispatch(t *testing.T) {
	root := &Command{Name: "sand", Commands: []*Command{{
		Name: "configure",
		Flags: []Flag{&StringFlag{
			Name: "output", Suggestions: []Suggestion{{Text: "result"}},
		}},
		Arguments: []Argument{&StringArgs{
			Name: "values", Max: -1, Suggestions: []Suggestion{{Text: "result"}},
		}},
	}}}
	for _, tt := range []struct {
		name     string
		words    []string
		messages []string
	}{
		{"commands", []string{"co"}, []string{"handler=commands"}},
		{"flag names", []string{"configure", "--out"}, []string{"handler=flag-names"}},
		{"flag value", []string{"configure", "--output", "re"}, []string{"handler=flag-value"}},
		{"inline flag value", []string{"configure", "--output=re"}, []string{"handler=inline-flag-value"}},
		{"Bash word breaks", []string{"configure", "--output", "=", "re"}, []string{`normalized words=["configure" "--output=re"]`, "handler=inline-flag-value"}},
		{"consumed flag value", []string{"configure", "--output", "path", "re"}, []string{`consume value="path" for flag=["output"]`, "handler=argument"}},
		{"unknown flag", []string{"configure", "--missing=x"}, []string{"supported=false", "no completion handler"}},
		{"delimiter", []string{"configure", "--", "re"}, []string{"stop at flag delimiter", "no completion handler"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var diagnostics bytes.Buffer
			got := MakeCompletion(t.Context(), root, "bash", tt.words, &diagnostics)
			plain := MakeCompletion(t.Context(), root, "bash", tt.words, nil)
			if !slices.Equal(got.Output, plain.Output) {
				t.Fatalf("debugging changed candidates: got %v, want %v", got.Output, plain.Output)
			}
			for _, message := range tt.messages {
				if !strings.Contains(diagnostics.String(), message) {
					t.Errorf("diagnostics %q do not contain %q", diagnostics.String(), message)
				}
			}
		})
	}
}

func TestCompletionStateDoesNotLeakBetweenRequests(t *testing.T) {
	stopOnFirstArg := 1
	var output bytes.Buffer
	root := &cli.Command{
		Name:   "go",
		Writer: &output,
		Commands: []*cli.Command{
			{
				Name:         "run",
				Flags:        []cli.Flag{&cli.BoolFlag{Name: "v", Usage: "verbose"}},
				StopOnNthArg: &stopOnFirstArg,
				Arguments: []cli.Argument{
					&StringArgs{
						Name: "package", Max: -1,
						Completion: func(ctx context.Context, completion *Completion) {
							completion.Suggest(completion.Input+"/", "package")
						},
					},
				},
			},
		},
	}

	if err := MakeCompletion(context.Background(), root, "bash", []string{"run", "example"}, nil).Reply(root.Writer); err != nil {
		t.Fatal(err)
	}
	output.Reset()

	if err := MakeCompletion(context.Background(), root, "bash", []string{"run", "-"}, nil).Reply(root.Writer); err != nil {
		t.Fatal(err)
	}

	if got := output.String(); !strings.Contains(got, "-v") {
		t.Fatalf("second completion = %q, want flag completion", got)
	}
}

func TestCompletionDoesNotRunCommandHandlers(t *testing.T) {
	var output, errOutput bytes.Buffer
	var calls []string
	root := &cli.Command{
		Name:      "sand",
		Writer:    &output,
		ErrWriter: &errOutput,
		Before: func(ctx context.Context, c *cli.Command) (context.Context, error) {
			calls = append(calls, "before")
			return ctx, nil
		},
		After: func(ctx context.Context, c *cli.Command) error {
			calls = append(calls, "after")
			return nil
		},
		Commands: []*cli.Command{{
			Name: "configure",
			Arguments: []cli.Argument{&StringArg{
				Name:        "config",
				Suggestions: []Suggestion{{Text: "name:", Note: "Service name"}},
			}},
			Action: func(ctx context.Context, c *cli.Command) error {
				calls = append(calls, "action")
				_, err := fmt.Fprintln(c.Writer, "configured")
				return err
			},
		}},
	}
	if err := MakeCompletion(t.Context(), root, "bash", []string{"configure", ""}, nil).Reply(root.Writer); err != nil {
		t.Fatal(err)
	}
	if output.String() != "name:\n" || errOutput.Len() != 0 || len(calls) != 0 {
		t.Fatalf("completion: stdout %q, stderr %q, handlers %v", output.String(), errOutput.String(), calls)
	}
	output.Reset()
	if err := root.Run(t.Context(), []string{"sand", "configure", "name:example"}); err != nil {
		t.Fatal(err)
	}
	if output.String() != "configured\n" || strings.Join(calls, ",") != "before,action,after" {
		t.Fatalf("normal run: stdout %q, handlers %v", output.String(), calls)
	}
}

func TestCallbacksReceiveCompletion(t *testing.T) {
	for _, tt := range []struct {
		name      string
		words     []string
		current   string
		arguments []string
		candidate string
		usage     string
		calls     int
	}{
		{"positional", []string{"configure", "target", "before", "pre"}, "pre", []string{"before", "pre"}, "predone", "match", 1},
		{"flag name", []string{"configure", "--out"}, "--out", nil, "--output", "Output path", 0},
		{"flag value", []string{"configure", "--output", "pre"}, "pre", nil, "predone", "match", 1},
		{"inline flag value", []string{"configure", "--output=pre"}, "pre", nil, "predone", "match", 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := &cli.Command{Name: "sand"}
			command := &cli.Command{Name: "configure"}
			root.Commands = []*cli.Command{command}
			var received *Completion
			calls := 0
			onComplete := func(_ context.Context, completion *Completion) {
				calls++
				received = completion
				if completion.Command != command || completion.Shell != "fish" {
					t.Fatalf("callback received another session: %#v", completion)
				}
				if completion.Input != tt.current || !slices.Equal(completion.Arguments, tt.arguments) || !slices.Equal(completion.Words, tt.words) {
					t.Fatalf("callback input: prefix %q, arguments %q, words %q", completion.Input, completion.Arguments, completion.Words)
				}
				completion.Suggest(completion.Input+"done", "match")
			}
			command.Flags = []cli.Flag{&StringFlag{Name: "output", Usage: "Output path", Completion: onComplete}}
			command.Arguments = []cli.Argument{
				&StringArg{Name: "target"},
				&StringArgs{Name: "values", Max: -1, Completion: onComplete},
			}
			session := MakeCompletion(t.Context(), root, "fish", tt.words, nil)
			if calls != tt.calls || calls > 0 && received != session || !completionOutputMatches(session.Output, map[string]string{tt.candidate: tt.usage}) {
				t.Fatalf("completion: %d callback calls, candidates %v", calls, session.Output)
			}
		})
	}
}

func TestCompletionSelectsHandler(t *testing.T) {
	complete := func(label string) CompleteFunc {
		return func(_ context.Context, completion *Completion) {
			completion.Suggest(label+":"+completion.Input, "")
		}
	}
	stopOnFirst := 1
	root := &cli.Command{
		Name: "sand", HideHelp: true, UseShortOptionHandling: true,
		Flags: []cli.Flag{
			&StringFlag{Name: "profile", Aliases: []string{"p"}, Completion: complete("profile")},
			&BoolFlag{Name: "verbose", Aliases: []string{"v"}},
			&StringFlag{Name: "local", Local: true},
		},
		Commands: []*cli.Command{{
			Name: "app", Aliases: []string{"tools"},
			Flags: []cli.Flag{
				&StringFlag{Name: "output", Aliases: []string{"o"}, Completion: complete("output")},
				&cli.IntFlag{Name: "count", Required: true},
				&IntFlag{
					Name:        "limit",
					Suggestions: []Suggestion{{Text: "42", Note: "answer"}},
				},
				&BoolFlag{Name: "hidden", Hidden: true},
				&struct {
					StringFlag
					ValueOptional
				}{
					Name: "fields", Aliases: []string{"columns"},
					Completion: func(_ context.Context, completion *Completion) {
						value := completion.Input
						comma := strings.LastIndex(value, ",") + 1
						selected := strings.Split(value[:comma], ",")
						base, tail := value[:comma], value[comma:]
						for _, field := range []string{"host", "port"} {
							if strings.HasPrefix(field, tail) && !slices.Contains(selected, field) {
								completion.Suggest(base+field, "field")
							}
						}
					},
				},
			},
			Commands: []*cli.Command{
				{Name: "run", Aliases: []string{"r"}, StopOnNthArg: &stopOnFirst, Arguments: []cli.Argument{
					&StringArgs{Name: "package", Max: -1, Completion: complete("package")},
				}},
				{Name: "skip", SkipFlagParsing: true, Arguments: []cli.Argument{
					&StringArgs{Name: "raw", Max: -1, Completion: complete("raw")},
				}},
				{Name: "set", Arguments: []cli.Argument{
					&StringArg{Name: "first", Completion: complete("first")},
					&StringArgs{
						Name: "second", Max: 2,
						Completion: func(_ context.Context, completion *Completion) {
							completion.Suggest(strings.Join(completion.Arguments, "|"), "second")
						},
					},
					&StringArgs{Name: "rest", Max: -1, Completion: complete("rest")},
				}},
				{Name: "native", Arguments: []cli.Argument{
					&cli.IntArg{Name: "number"},
					&StringArgs{Name: "names", Max: 2},
					&StringArgs{Name: "tail", Max: -1, Completion: complete("tail")},
				}},
			},
		}, {Name: "secret", Hidden: true}},
	}
	for _, tt := range []struct {
		name  string
		words []string
		want  map[string]string
	}{
		{"empty", nil, map[string]string{"app": ""}},
		{"command prefix", []string{"ap"}, map[string]string{"app": ""}},
		{"current command", []string{"app"}, map[string]string{"app": ""}},
		{"command alias prefix", []string{"too"}, map[string]string{"tools": ""}},
		{"nested command", []string{"app", "ru"}, map[string]string{"run": ""}},
		{"command aliases", []string{"tools", "r", "x"}, map[string]string{"package:x": ""}},
		{"flag value resembles command", []string{"--profile", "app", "app", "ru"}, map[string]string{"run": ""}},
		{"inline flag before command", []string{"--profile=app", "app", "ru"}, map[string]string{"run": ""}},
		{"boolean flag", []string{"--verbose", "app", "ru"}, map[string]string{"run": ""}},
		{"boolean value", []string{"--verbose=false", "app", "ru"}, map[string]string{"run": ""}},
		{"short flags", []string{"-vp", "app", "app", "ru"}, map[string]string{"run": ""}},
		{"flag name", []string{"app", "--out"}, map[string]string{"--output": ""}},
		{"flag alias", []string{"app", "-o"}, map[string]string{"-o": "", "-output": ""}},
		{"inherited flag name", []string{"app", "--prof"}, map[string]string{"--profile": ""}},
		{"local flag", []string{"app", "--loc"}, map[string]string{}},
		{"hidden flag", []string{"app", "--hid"}, map[string]string{}},
		{"flag argument", []string{"app", "--output", "ru"}, map[string]string{"output:ru": ""}},
		{"flag alias argument", []string{"app", "-o", "ru"}, map[string]string{"output:ru": ""}},
		{"flag argument starts with dash", []string{"app", "--output", "--x"}, map[string]string{"output:--x": ""}},
		{"inline flag argument", []string{"app", "--output=ru"}, map[string]string{"output:ru": ""}},
		{"inline alias argument", []string{"app", "-o=ru"}, map[string]string{"output:ru": ""}},
		{"inherited flag argument", []string{"app", "--profile", "p"}, map[string]string{"profile:p": ""}},
		{"native flag argument", []string{"app", "--count", ""}, map[string]string{}},
		{"custom flag name", []string{"app", "--li"}, map[string]string{"--limit": ""}},
		{"custom flag argument", []string{"app", "--limit", "4"}, map[string]string{"42": "answer"}},
		{"custom inline argument", []string{"app", "--limit=4"}, map[string]string{"42": "answer"}},
		{"invalid flag value", []string{"app", "--count", "invalid", "ru"}, map[string]string{"run": ""}},
		{"unknown flag", []string{"app", "--unknown", "ru"}, map[string]string{"run": ""}},
		{"custom inline completion", []string{"app", "--fields=ho"}, map[string]string{"host": "field"}},
		{"custom field flag name", []string{"app", "--fi"}, map[string]string{"--fields": ""}},
		{"custom field flag alias", []string{"app", "--col"}, map[string]string{"--columns": ""}},
		{"optional field value", []string{"app", "--fields", "ru"}, map[string]string{"run": ""}},
		{"custom inline alias", []string{"app", "--columns=ho"}, map[string]string{"host": "field"}},
		{"empty custom value", []string{"app", "--fields="}, map[string]string{"host": "field", "port": "field"}},
		{"custom comma completion", []string{"app", "--fields=host,po"}, map[string]string{"host,port": "field"}},
		{"custom selected field", []string{"app", "--fields=host,ho"}, map[string]string{}},
		{"delimiter", []string{"app", "--", "ru"}, map[string]string{}},
		{"delimiter as flag value", []string{"app", "--output", "--", "ru"}, map[string]string{"run": ""}},
		{"first argument", []string{"app", "set", "x"}, map[string]string{"first:x": ""}},
		{"bounded argument", []string{"app", "set", "x", "y", "z"}, map[string]string{"y|z": "second"}},
		{"argument boundary", []string{"app", "set", "x", "y", "z", ""}, map[string]string{"rest:": ""}},
		{"interspersed flag", []string{"app", "set", "x", "--output", "out", "y", "z"}, map[string]string{"y|z": "second"}},
		{"native argument bounds", []string{"app", "native", "invalid", "one", "two", "x"}, map[string]string{"tail:x": ""}},
		{"nil callback", []string{"app", "native", "invalid", "one", ""}, map[string]string{}},
		{"negative positional", []string{"app", "native", "-1", "one", "two", "-x"}, map[string]string{"tail:-x": ""}},
		{"stop before positional", []string{"app", "run", "--profile", "value", "--out"}, map[string]string{"--output": ""}},
		{"stop after positional", []string{"app", "run", "pkg", "--out"}, map[string]string{"package:--out": ""}},
		{"skip flag parsing", []string{"app", "skip", "--out"}, map[string]string{"raw:--out": ""}},
		{"skip delimiter parsing", []string{"app", "skip", "--", "x"}, map[string]string{"raw:x": ""}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := MakeCompletion(t.Context(), root, "", tt.words, nil)
			if !completionOutputMatches(s.Output, tt.want) {
				t.Fatalf("completion of %q = %v, want %v", tt.words, s.Output, tt.want)
			}
		})
	}
}

func TestCompletionFlagValues(t *testing.T) {
	root := &Command{
		Name: "sand", UseShortOptionHandling: true,
		Flags: []Flag{
			&StringFlag{Name: "profile", Aliases: []string{"p"}, Value: "default"},
			&BoolFlag{Name: "verbose", Aliases: []string{"v"}},
			&BoolFlag{Name: "quiet", Aliases: []string{"q"}},
			&BoolWithInverseFlag{Name: "color", Aliases: []string{"c"}, Value: true},
			&cli.BoolWithInverseFlag{Name: "cache", Aliases: []string{"k"}, InversePrefix: "without-"},
			&struct {
				StringFlag
				ValueOptional
			}{Name: "fields"},
			&StringFlag{Name: "vv"},
		},
		Commands: []*Command{{Name: "build"}},
	}
	for _, shell := range []string{"bash", "fish", "zsh"} {
		for _, tt := range []struct {
			name  string
			words []string
			want  map[string]string
		}{
			{"defaults omitted", []string{""}, nil},
			{"separate value", []string{"--profile", "dev", ""}, map[string]string{"profile": "dev"}},
			{"alias", []string{"-p", "dev", ""}, map[string]string{"profile": "dev"}},
			{"inline value", []string{"--profile=dev", ""}, map[string]string{"profile": "dev"}},
			{"inline alias", []string{"-p=dev", ""}, map[string]string{"profile": "dev"}},
			{"empty value", []string{"--profile=", ""}, map[string]string{"profile": ""}},
			{"repeated value", []string{"--profile=old", "-p", "new", ""}, map[string]string{"profile": "new"}},
			{"inherited value", []string{"--profile=dev", "build", ""}, map[string]string{"profile": "dev"}},
			{"inherited alias", []string{"build", "-p", "dev", ""}, map[string]string{"profile": "dev"}},
			{"bare boolean", []string{"--verbose", ""}, map[string]string{"verbose": "true"}},
			{"boolean value", []string{"--verbose=false", ""}, map[string]string{"verbose": "false"}},
			{"unparsed boolean value", []string{"--verbose=0", ""}, map[string]string{"verbose": "0"}},
			{"empty boolean value", []string{"--verbose=", ""}, map[string]string{"verbose": "true"}},
			{"repeated boolean", []string{"--verbose=false", "-v", ""}, map[string]string{"verbose": "true"}},
			{"positive inverse flag", []string{"--color", ""}, map[string]string{"color": "true"}},
			{"positive inverse alias", []string{"-c", ""}, map[string]string{"color": "true"}},
			{"negative inverse flag", []string{"--no-color", ""}, map[string]string{"color": "false"}},
			{"negative inverse alias", []string{"--no-c", ""}, map[string]string{"color": "false"}},
			{"inverse ignores explicit value", []string{"--no-color=true", ""}, map[string]string{"color": "false"}},
			{"native inverse flag", []string{"--without-cache", ""}, map[string]string{"cache": "false"}},
			{"native inverse alias", []string{"--without-k", ""}, map[string]string{"cache": "false"}},
			{"native positive alias", []string{"-k", ""}, map[string]string{"cache": "true"}},
			{"optional value", []string{"--fields", ""}, map[string]string{"fields": "true"}},
			{"explicit optional value", []string{"--fields=host,port", ""}, map[string]string{"fields": "host,port"}},
			{"short booleans", []string{"-vq", ""}, map[string]string{"verbose": "true", "quiet": "true"}},
			{"short boolean values", []string{"-vq=false", ""}, map[string]string{"verbose": "true", "quiet": "false"}},
			{"short separate value", []string{"-vp", "dev", ""}, map[string]string{"verbose": "true", "profile": "dev"}},
			{"short inline value", []string{"-vp=dev", ""}, map[string]string{"verbose": "true", "profile": "dev"}},
			{"pending short value", []string{"-vp", ""}, map[string]string{"verbose": "true"}},
			{"exact name wins", []string{"-vv=exact", ""}, map[string]string{"vv": "exact"}},
			{"unknown flag", []string{"--unknown=value", ""}, nil},
			{"value resembles flag", []string{"--profile", "--no-color", ""}, map[string]string{"profile": "--no-color"}},
			{"flag delimiter", []string{"--profile=dev", "--", "--verbose", ""}, map[string]string{"profile": "dev"}},
			{"cursor flag", []string{"--verbose"}, nil},
			{"cursor short group", []string{"-vq"}, nil},
			{"cursor short group value", []string{"-vp=dev"}, nil},
			{"cursor group preserves prior value", []string{"--verbose=false", "-vq"}, map[string]string{"verbose": "false"}},
			{"cursor inline value", []string{"--profile=dev"}, nil},
			{"cursor separate value", []string{"--profile", "dev"}, nil},
			{"cursor preserves prior value", []string{"--profile=old", "--profile", "new"}, map[string]string{"profile": "old"}},
		} {
			t.Run(shell+"/"+tt.name, func(t *testing.T) {
				got := MakeCompletion(t.Context(), root, shell, tt.words, nil)
				if !maps.Equal(got.FlagValues, tt.want) {
					t.Fatalf("FlagValues for %q = %#v, want %#v", tt.words, got.FlagValues, tt.want)
				}
			})
		}
	}
}

func TestCompletionFlagValuesBashWordBreaks(t *testing.T) {
	root := &Command{Name: "sand", UseShortOptionHandling: true, Flags: []Flag{
		&JSONFlag[map[string]string]{Name: "config", Aliases: []string{"j"}},
		&StringFlag{Name: "profile"},
		&BoolFlag{Name: "verbose", Aliases: []string{"v"}},
	}}
	for _, tt := range []struct {
		name  string
		words []string
		want  map[string]string
	}{
		{"inline value", []string{"--config", "=", "abc", ":", "x", ""}, map[string]string{"config": "abc:x"}},
		{"separate value", []string{"--config", "abc", ":", "x", ""}, map[string]string{"config": "abc:x"}},
		{"inline alias", []string{"-j", "=", "abc", ":", "x", ""}, map[string]string{"config": "abc:x"}},
		{"short group value", []string{"-vj", "abc", ":", "x", ""}, map[string]string{"verbose": "true", "config": "abc:x"}},
		{"short group inline value", []string{"-vj", "=", "abc", ":", "x", ""}, map[string]string{"verbose": "true", "config": "abc:x"}},
		{"multiple breaks", []string{"--config", "=", "{abc", ":", "x,def", ":", "y}", "--profile", "dev", ""}, map[string]string{"config": "{abc:x,def:y}", "profile": "dev"}},
		{"inline cursor value", []string{"--config", "=", "abc", ":", "x"}, nil},
		{"separate cursor value", []string{"--config", "abc", ":", "x"}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := MakeCompletion(t.Context(), root, "bash", tt.words, nil)
			if !maps.Equal(got.FlagValues, tt.want) {
				t.Fatalf("FlagValues for %q = %#v, want %#v", tt.words, got.FlagValues, tt.want)
			}
		})
	}
}

func TestCompletionHandlerUsesFlagValues(t *testing.T) {
	root := &Command{Name: "sand", UseShortOptionHandling: true,
		Flags: []Flag{
			&StringFlag{Name: "profile", Aliases: []string{"p"}},
			&BoolFlag{Name: "verbose", Aliases: []string{"v"}},
			&BoolWithInverseFlag{Name: "color"},
		},
		Arguments: []Argument{&StringArgs{Name: "target", Max: -1,
			Completion: func(_ context.Context, completion *Completion) {
				values := completion.FlagValues
				completion.Suggest(values["profile"]+"/"+values["verbose"]+"/"+values["color"], "")
			},
		}},
	}
	got := MakeCompletion(t.Context(), root, "fish", []string{"-vp", "dev", "--no-color", ""}, nil)
	if !completionOutputMatches(got.Output, map[string]string{"dev/true/false": ""}) {
		t.Fatalf("completion handler received incorrect flag values: output = %v", got.Output)
	}
}

func TestCompletionSetsOptedInFlags(t *testing.T) {
	for _, tt := range []struct {
		name   string
		words  []string
		optIn  bool
		preset string
		want   string
		set    bool
	}{
		{"opted in", []string{"--profile", "dev", ""}, true, "", "dev", true},
		{"opted out", []string{"--profile", "dev", ""}, false, "", "default", false},
		{"inline alias", []string{"-p=dev", ""}, true, "", "dev", true},
		{"short group", []string{"-vp", "dev", ""}, true, "", "dev", true},
		{"repeated value", []string{"--profile=old", "-p", "new", ""}, true, "", "new", true},
		{"empty value", []string{"--profile=", ""}, true, "", "", true},
		{"missing value", []string{""}, true, "", "default", false},
		{"pending value", []string{"--profile", ""}, true, "", "default", false},
		{"cursor inline value", []string{"--profile=dev"}, true, "", "default", false},
		{"cursor separate value", []string{"--profile", "dev"}, true, "", "default", false},
		{"completed before cursor", []string{"--profile=old", "-p", "new"}, true, "", "old", true},
		{"overwrites prior value", []string{"--profile=dev", ""}, true, "existing", "dev", true},
		{"inherited alias", []string{"build", "-p", "dev", ""}, true, "", "dev", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			profile := "default"
			flag := &StringFlag{
				Name: "profile", Aliases: []string{"p"}, Value: "default", Destination: &profile,
				SetForComplete: tt.optIn,
				Action: func(context.Context, *Command, string) error {
					t.Error("flag action ran during completion")
					return nil
				},
			}
			if tt.preset != "" {
				if err := flag.Set("profile", tt.preset); err != nil {
					t.Fatal(err)
				}
			}
			root := &Command{
				Name: "sand", UseShortOptionHandling: true,
				Flags:    []Flag{flag, &BoolFlag{Name: "verbose", Aliases: []string{"v"}}},
				Commands: []*Command{{Name: "build"}},
			}
			MakeCompletion(t.Context(), root, "bash", tt.words, nil)
			if profile != tt.want || flag.Get() != tt.want || flag.IsSet() != tt.set {
				t.Fatalf("profile = %q, flag value = %v, set = %t; want %q, set = %t", profile, flag.Get(), flag.IsSet(), tt.want, tt.set)
			}
		})
	}
}

func TestCompletionSetsFlagsInTheirCommand(t *testing.T) {
	for _, tt := range []struct {
		name   string
		local  bool
		shadow bool
		words  []string
		want   string
	}{
		{"shadowed root option", false, true, []string{"--profile=root", "build", ""}, "root/child-default"},
		{"local root option", true, false, []string{"--profile=root", "build", ""}, "root/child-default"},
		{"separate values", false, true, []string{"--profile=root", "build", "--profile=child", ""}, "root/child"},
		{"child option", false, true, []string{"build", "--profile=child", ""}, "root-default/child"},
		{"repeated inherited option", false, false, []string{"--profile=old", "build", "--profile=new", ""}, "new/child-default"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rootProfile, childProfile := "root-default", "child-default"
			child := &Command{Name: "build", Arguments: []Argument{&StringArgs{
				Name: "target", Max: -1,
				Completion: func(_ context.Context, completion *Completion) {
					completion.Suggest(rootProfile+"/"+childProfile, "")
				},
			}}}
			if tt.shadow {
				child.Flags = []Flag{&StringFlag{
					Name: "profile", Value: childProfile, Destination: &childProfile,
					SetForComplete: true,
				}}
			}
			root := &Command{
				Name: "sand", Commands: []*Command{child},
				Flags: []Flag{&StringFlag{
					Name: "profile", Value: rootProfile, Destination: &rootProfile,
					Local: tt.local, SetForComplete: true,
				}},
			}
			got := MakeCompletion(t.Context(), root, "bash", tt.words, nil)
			if !completionOutputMatches(got.Output, map[string]string{tt.want: ""}) {
				t.Fatalf("completion = %v, want %q", got.Output, tt.want)
			}
		})
	}
}

func TestCompletionFlagSettingErrors(t *testing.T) {
	for _, tt := range []struct {
		value string
		want  int
		err   bool
	}{
		{"42", 42, false},
		{"invalid", 7, true},
	} {
		t.Run(tt.value, func(t *testing.T) {
			root := &Command{Name: "sand", Flags: []Flag{
				&IntFlag{Name: "count", Value: 7, SetForComplete: true},
				&StringFlag{Name: "profile", SetForComplete: true},
				&cli.IntFlag{Name: "native", Value: 9},
			}}
			root.Arguments = []Argument{&StringArgs{Name: "target", Max: -1,
				Completion: func(_ context.Context, completion *Completion) {
					completion.Suggest(fmt.Sprintf("%d/%s/%d", root.Int("count"), root.String("profile"), root.Int("native")), "")
				},
			}}
			var diagnostics bytes.Buffer
			words := []string{"--count=" + tt.value, "--profile=dev", "--native=99", ""}
			got := MakeCompletion(t.Context(), root, "bash", words, &diagnostics)
			want := fmt.Sprintf("%d/dev/9", tt.want)
			if !completionOutputMatches(got.Output, map[string]string{want: ""}) {
				t.Fatalf("completion = %v, want %q", got.Output, want)
			}
			if got.FlagValues["count"] != tt.value {
				t.Fatalf("raw count = %q, want %q", got.FlagValues["count"], tt.value)
			}
			if strings.Contains(diagnostics.String(), `cannot set flag="count"`) != tt.err {
				t.Fatalf("unexpected flag-setting diagnostics: %s", diagnostics.String())
			}
		})
	}
}

func TestCompletionSetsOptedInArguments(t *testing.T) {
	for _, tt := range []struct {
		name   string
		words  []string
		optIn  bool
		preset string
		want   string
	}{
		{"opted in", []string{"production", ""}, true, "", "production"},
		{"opted out", []string{"production", ""}, false, "", "default"},
		{"cursor value", []string{"production"}, true, "", "default"},
		{"missing value", []string{""}, true, "", "default"},
		{"empty value", []string{"", ""}, true, "", ""},
		{"overwrites prior value", []string{"production", ""}, true, "existing", "production"},
		{"flag before argument", []string{"--profile", "dev", "production", ""}, true, "", "production"},
		{"flag completion", []string{"production", "--profile", "de"}, true, "", "production"},
		{"inline flag completion", []string{"production", "--profile=de"}, true, "", "production"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			target := "default"
			complete := func(_ context.Context, completion *Completion) {
				completion.Suggest(target, "")
			}
			argument := &StringArg{
				Name: "target", Value: "default", Destination: &target,
				SetForComplete: tt.optIn, Completion: complete,
			}
			if tt.preset != "" {
				if _, err := argument.Parse([]string{tt.preset}); err != nil {
					t.Fatal(err)
				}
			}
			root := &Command{
				Name:  "sand",
				Flags: []Flag{&StringFlag{Name: "profile", Completion: complete}},
				Arguments: []Argument{
					argument,
					&StringArgs{Name: "rest", Max: -1, Completion: complete},
				},
			}
			got := MakeCompletion(t.Context(), root, "fish", tt.words, nil)
			if target != tt.want || argument.Get() != tt.want {
				t.Fatalf("target = %q, argument value = %v; want %q", target, argument.Get(), tt.want)
			}
			if !completionOutputMatches(got.Output, map[string]string{tt.want: ""}) {
				t.Fatalf("completion = %v, want %q", got.Output, tt.want)
			}
		})
	}
}

func TestCompletionArgumentSettingErrors(t *testing.T) {
	for _, tt := range []struct {
		value string
		want  int
		err   bool
	}{
		{"42", 42, false},
		{"invalid", 7, true},
	} {
		t.Run(tt.value, func(t *testing.T) {
			count, target := 7, "default"
			root := &Command{Name: "sand", Arguments: []Argument{
				&cli.IntArg{Name: "native", Value: 9},
				&IntArg{Name: "count", Value: 7, Destination: &count, SetForComplete: true},
				&StringArg{Name: "target", Destination: &target, SetForComplete: true},
			}}
			root.Arguments = append(root.Arguments, &StringArgs{
				Name: "rest", Max: -1,
				Completion: func(_ context.Context, completion *Completion) {
					completion.Suggest(fmt.Sprintf("%d/%d/%s", root.IntArg("native"), count, target), "")
				},
			})
			var diagnostics bytes.Buffer
			got := MakeCompletion(t.Context(), root, "fish", []string{"99", tt.value, "production", ""}, &diagnostics)
			want := fmt.Sprintf("9/%d/production", tt.want)
			if !completionOutputMatches(got.Output, map[string]string{want: ""}) {
				t.Fatalf("completion = %v, want %q", got.Output, want)
			}
			message := fmt.Sprintf("cannot set argument=%q", root.Arguments[1].Usage())
			if strings.Contains(diagnostics.String(), message) != tt.err {
				t.Fatalf("unexpected argument-setting diagnostics: %s", diagnostics.String())
			}
		})
	}
}

func TestCompletionSetsArgumentsInTheirCommand(t *testing.T) {
	rootTarget, childTarget := "root-default", "child-default"
	root := &Command{
		Name: "sand",
		Arguments: []Argument{&StringArg{
			Name: "target", Destination: &rootTarget, SetForComplete: true,
		}},
		Commands: []*Command{{Name: "build", Arguments: []Argument{
			&StringArg{Name: "target", Destination: &childTarget, SetForComplete: true},
			&StringArg{Name: "next", Completion: func(_ context.Context, completion *Completion) {
				completion.Suggest(rootTarget+"/"+childTarget, "")
			}},
		}}},
	}
	got := MakeCompletion(t.Context(), root, "fish", []string{"build", "production", ""}, nil)
	if !completionOutputMatches(got.Output, map[string]string{"root-default/production": ""}) {
		t.Fatalf("completion = %v, want root-default/production", got.Output)
	}
}

func TestCompletionReplyPreservesValues(t *testing.T) {
	root := &cli.Command{
		Name: "sand",
		Flags: []cli.Flag{&StringFlag{
			Name: "output", Aliases: []string{"o"},
			Suggestions: []Suggestion{{Text: "result", Note: "Output path"}},
		}},
	}
	wantResult := map[string]string{"result": "Output path"}
	for _, shell := range []string{"bash", "fish", "zsh"} {
		for _, tt := range []struct {
			name  string
			words []string
			want  string
		}{
			{"separate value", []string{"--output", "re"}, "result"},
			{"inline value", []string{"--output=re"}, "--output=result"},
			{"inline alias", []string{"-o=re"}, "-o=result"},
		} {
			t.Run(shell+"/"+tt.name, func(t *testing.T) {
				completion := MakeCompletion(t.Context(), root, shell, tt.words, nil)
				if !completionOutputMatches(completion.Output, wantResult) {
					t.Fatalf("completed values = %v, want %v", completion.Output, wantResult)
				}
				want := tt.want
				switch shell {
				case "fish":
					want += "\tOutput path"
				case "zsh":
					want += ":Output path"
				}
				want += "\n"
				for range 2 {
					var output strings.Builder
					if err := completion.Reply(&output); err != nil {
						t.Fatal(err)
					}
					if output.String() != want || !completionOutputMatches(completion.Output, wantResult) {
						t.Fatalf("Reply = %q, values = %v; want %q and %v", output.String(), completion.Output, want, wantResult)
					}
				}
			})
		}
	}
}

func TestCompletionReplyPreservesSuggestions(t *testing.T) {
	completion := &Completion{Shell: shellFish}
	completion.Suggest("zeta", "Last")
	completion.Suggest("alpha", "First")
	completion.Suggest("alpha", "Second")
	wantOutput := []Suggestion{
		{Text: "zeta", Note: "Last"},
		{Text: "alpha", Note: "First"},
		{Text: "alpha", Note: "Second"},
	}
	const wantReply = "zeta\tLast\nalpha\tFirst\nalpha\tSecond\n"
	for range 2 {
		var output strings.Builder
		if err := completion.Reply(&output); err != nil {
			t.Fatal(err)
		}
		if output.String() != wantReply || !slices.Equal(completion.Output, wantOutput) {
			t.Fatalf("Reply = %q, values = %v; want %q and %v", output.String(), completion.Output, wantReply, wantOutput)
		}
	}
}

func TestCompletionReplyEscapesBashMetacharacters(t *testing.T) {
	for _, tt := range []struct {
		name, value, addPrefix, cutPrefix, want string
	}{
		{name: "object", value: `{}`, want: `\{\}`},
		{name: "nested objects", value: `children:{api:{`, want: `children:\{api:\{`},
		{name: "nested closers", value: `children:{api:{enabled:true}}`, want: `children:\{api:\{enabled:true\}\}`},
		{name: "closer", value: `}`, want: `\}`},
		{name: "already escaped", value: `children:\{api:\{`, want: `children:\{api:\{`},
		{name: "already escaped closer", value: `\}`, want: `\}`},
		{name: "escaped backslash", value: `\\{`, want: `\\\{`},
		{name: "double quoted", value: `name:"{}"`, want: `name:"{}"`},
		{name: "single quoted", value: `name:'{}'`, want: `name:'{}'`},
		{name: "escaped quote", value: `name:"a\"{"`, want: `name:"a\"{"`},
		{name: "mixed quotes", value: `{name:'{'}`, want: `\{name:'{'\}`},
		{name: "redirections", value: `value<>file`, want: `value\<\>file`},
		{name: "process substitution", value: `<(input)>(output)`, want: `\<\(input\)\>\(output\)`},
		{name: "operators", value: `a&&b||c;d&e|f`, want: `a\&\&b\|\|c\;d\&e\|f`},
		{name: "substitutions", value: "$(id)`id`${name}", want: "\\$\\(id\\)\\`id\\`\\$\\{name\\}"},
		{name: "globs", value: `file*[ab]?.txt`, want: `file\*\[ab]\?.txt`},
		{name: "history", value: `!value`, want: `\!value`},
		{name: "comment", value: `#value`, want: `\#value`},
		{name: "tilde", value: `~/path`, want: `\~/path`},
		{name: "spaces", value: `two words`, want: `two\ words`},
		{name: "tabs", value: "two\twords", want: "two\\\twords"},
		{name: "escaped metacharacters", value: `a\<b\>c\&d\ e`, want: `a\<b\>c\&d\ e`},
		{name: "double quoted metacharacters", value: `name:"<a>&(b); [c]*?"`, want: `name:"<a>&(b); [c]*?"`},
		{name: "single quoted metacharacters", value: "name:'<$a>&`b`; [c]*?'", want: "name:'<$a>&`b`; [c]*?'"},
		{name: "unfinished quotes", value: `name:"<a>`, want: `name:"<a>`},
		{name: "after quotes", value: `"<a>"<b>`, want: `"<a>"\<b\>`},
		{name: "trailing escape", value: `value\`, want: `value\`},
		{name: "other punctuation", value: `]:,=+@%/-_`, want: `]:,=+@%/-_`},
		{name: "prefixes", value: `path/{`, addPrefix: "--output=", cutPrefix: "--output=path/", want: `\{`},
		{name: "metacharacter prefixes", value: `path/<file>`, addPrefix: "--output=", cutPrefix: "--output=path/", want: `\<file\>`},
		{name: "metacharacter added prefix", value: `file>`, addPrefix: "<", want: `\<file\>`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			original := []Suggestion{{Text: tt.value, Note: "Value"}}
			completion := &Completion{Shell: shellBash, AddPrefix: tt.addPrefix, CutPrefix: tt.cutPrefix, Output: slices.Clone(original)}
			for range 2 {
				var output strings.Builder
				if err := completion.Reply(&output); err != nil {
					t.Fatal(err)
				}
				if output.String() != tt.want+"\n" || !slices.Equal(completion.Output, original) {
					t.Fatalf("Reply = %q, values = %v; want %q and %v", output.String(), completion.Output, tt.want+"\n", original)
				}
			}
		})
	}
}

func TestCompletionReplyQuotingAcrossShells(t *testing.T) {
	for _, tt := range []struct{ shell, want string }{
		{"bash", "\\{host:\\<value\\>\\&\\(x\\)\\}\n"},
		{"fish", "{host:<value>&(x)}\tServer host\n"},
		{"zsh", "{host\\:<value>&(x)}:Server host\n"},
	} {
		t.Run(tt.shell, func(t *testing.T) {
			completion := &Completion{Shell: tt.shell}
			completion.Suggest("{host:<value>&(x)}", "Server host")
			var output strings.Builder
			if err := completion.Reply(&output); err != nil {
				t.Fatal(err)
			}
			if output.String() != tt.want || !slices.Equal(completion.Output, []Suggestion{{Text: "{host:<value>&(x)}", Note: "Server host"}}) {
				t.Fatalf("Reply = %q, values = %v; want %q and an unchanged candidate", output.String(), completion.Output, tt.want)
			}
		})
	}
}

func TestCompletionFormatReplyUnescapesPunctuation(t *testing.T) {
	for _, tt := range []struct {
		name, value, addPrefix, cutPrefix, want string
	}{
		{name: "object", value: `\{enabled:true\}`, want: `{enabled:true}`},
		{name: "nested objects", value: `children:\{api:\{enabled:true\}\}`, want: `children:{api:{enabled:true}}`},
		{name: "structural punctuation", value: `\{tags\:\[a\,b\]\}`, want: `{tags:[a,b]}`},
		{name: "unescaped punctuation", value: `{tags:[a,b]}`, want: `{tags:[a,b]}`},
		{name: "double quoted", value: `name:"\\{\\}"`, want: `name:"\\{\\}"`},
		{name: "single quoted", value: `name:'\{\}'`, want: `name:'\{\}'`},
		{name: "single quoted escaped quote", value: `\{name:'it\'s'\}`, want: `{name:'it\'s'}`},
		{name: "single quoted backslash", value: `\{name:'\\'\}`, want: `{name:'\\'}`},
		{name: "escaped quote", value: `\{name:"a\"\\}"\}`, want: `{name:"a\"\\}"}`},
		{name: "escaped backslash", value: `\\\{`, want: `\\{`},
		{name: "other escapes", value: `value\n\t\\`, want: `value\n\t\\`},
		{name: "trailing escape", value: `value\`, want: `value\`},
		{name: "prefixes", value: `\{enabled:true\}`, addPrefix: "--config=", cutPrefix: `--config=\{`, want: `enabled:true}`},
		{name: "added prefix", value: "enabled:true", addPrefix: `--config=\{`, want: `--config={enabled:true`},
	} {
		for _, shell := range []string{shellFish, shellZsh} {
			t.Run(shell+"/"+tt.name, func(t *testing.T) {
				completion := &Completion{Shell: shell, AddPrefix: tt.addPrefix, CutPrefix: tt.cutPrefix}
				for range 2 {
					if got, ok := completion.formatReply(tt.value); !ok || got != tt.want {
						t.Fatalf("formatReply(%q) = %q, %t; want %q, true", tt.value, got, ok, tt.want)
					}
				}
			})
		}
	}
}

func TestCompletionReplyPreservesUnknownShellEscapes(t *testing.T) {
	for _, shell := range []string{"", "unknown"} {
		t.Run(shell, func(t *testing.T) {
			completion := &Completion{Shell: shell}
			completion.Suggest(`\{value\:true\}`, "Value")
			var output strings.Builder
			if err := completion.Reply(&output); err != nil {
				t.Fatal(err)
			}
			if want := "\\{value\\:true\\}\n"; output.String() != want {
				t.Fatalf("Reply = %q, want %q", output.String(), want)
			}
		})
	}
}

func TestCompletionPreservesCurrentForBashAmbiguity(t *testing.T) {
	values := map[string]string{"a:x": "", "ab:x": ""}
	complete := func(_ context.Context, completion *Completion) {
		for value, usage := range values {
			completion.Suggest(value, usage)
		}
	}
	root := &cli.Command{
		Name: "sand",
		Flags: []cli.Flag{&StringFlag{
			Name: "output", Completion: complete,
		}},
		Arguments: []cli.Argument{&StringArg{
			Name: "value", Completion: complete,
		}},
	}
	for _, tt := range []struct {
		name      string
		shell     string
		words     []string
		addPrefix string
		cutPrefix string
		want      string
	}{
		{"positional", "bash", []string{"x"}, "", "", "a:x\nab:x\nx\n"},
		{"inline", "bash", []string{"--output=x"}, "--output=", "", "--output=a:x\n--output=ab:x\n--output=x\n"},
		{"word breaks", "bash", []string{"--output", "=", "x"}, "", "", "a:x\nab:x\nx\n"},
		{"fish", "fish", []string{"x"}, "", "", "a:x\t\nab:x\t\n"},
		{"zsh", "zsh", []string{"x"}, "", "", "a\\:x:\nab\\:x:\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			wantResult := map[string]string{"a:x": "", "ab:x": ""}
			if tt.shell == "bash" {
				wantResult["x"] = ""
			}
			completion := MakeCompletion(t.Context(), root, tt.shell, tt.words, nil)
			if !completionOutputMatches(completion.Output, wantResult) {
				t.Fatalf("completed values = %v, want %v", completion.Output, wantResult)
			}
			if completion.AddPrefix != tt.addPrefix || completion.CutPrefix != tt.cutPrefix {
				t.Fatalf("prefixes = (%q, %q), want (%q, %q)", completion.AddPrefix, completion.CutPrefix, tt.addPrefix, tt.cutPrefix)
			}
			for range 2 {
				var output strings.Builder
				if err := completion.Reply(&output); err != nil {
					t.Fatal(err)
				}
				if output.String() != tt.want || !completionOutputMatches(completion.Output, wantResult) {
					t.Fatalf("Reply = %q, values = %v; want %q and %v", output.String(), completion.Output, tt.want, wantResult)
				}
			}
		})
	}
}

func TestBashFixupAccountsForCutPrefix(t *testing.T) {
	completion := &Completion{
		Shell: "bash", Input: "path/x",
		AddPrefix: "--output=", CutPrefix: "--output=path/",
	}
	completion.Suggest("path/a:x", "")
	completion.Suggest("path/ab:x", "")
	completion.Suggest("other", "")
	completion.fixupOutput()
	wantResult := map[string]string{"path/a:x": "", "path/ab:x": "", "path/x": "", "other": ""}
	if !completionOutputMatches(completion.Output, wantResult) || completion.AddPrefix != "--output=" || completion.CutPrefix != "--output=path/" {
		t.Fatalf("Bash fixup = %#v, want completed values including Input and unchanged prefixes", completion)
	}
	for range 2 {
		var output strings.Builder
		if err := completion.Reply(&output); err != nil {
			t.Fatal(err)
		}
		if output.String() != "a:x\nab:x\nx\n" || !completionOutputMatches(completion.Output, wantResult) {
			t.Fatalf("Reply = %q, values = %v; want the current replacement and unchanged values", output.String(), completion.Output)
		}
	}
}

func TestBashFlagWordBreaks(t *testing.T) {
	root := &cli.Command{
		Name: "sand",
		Flags: []cli.Flag{&StringFlag{
			Name: "output", Aliases: []string{"o"},
			Suggestions: []Suggestion{{Text: "result"}},
		}},
	}
	for _, words := range [][]string{
		{"--output", "=", "re"}, {"--output", "="}, {"-o", "=", "re"},
		{"--output", "=", "previous", "--output", "=", "re"},
	} {
		t.Run(strings.Join(words, " "), func(t *testing.T) {
			original := append([]string(nil), words...)
			completion := MakeCompletion(t.Context(), root, "bash", words, nil)
			wantResult := map[string]string{"result": ""}
			if !completionOutputMatches(completion.Output, wantResult) {
				t.Fatalf("completed values = %v, want %v", completion.Output, wantResult)
			}
			if completion.AddPrefix != "" || completion.CutPrefix != "" {
				t.Fatalf("Bash prefixes: add %q, cut %q; want both empty after cancellation", completion.AddPrefix, completion.CutPrefix)
			}
			for range 2 {
				var output strings.Builder
				if err := completion.Reply(&output); err != nil {
					t.Fatal(err)
				}
				if output.String() != "result\n" || !reflect.DeepEqual(words, original) || !completionOutputMatches(completion.Output, wantResult) {
					t.Fatalf("completion = %q, words = %v, values = %v; want result and unchanged input and values", output.String(), words, completion.Output)
				}
			}
		})
	}
}

func TestValueCompletionPreservesFlagActions(t *testing.T) {
	for _, missing := range []bool{false, true} {
		name := "values"
		if missing {
			name = "required flag"
		}
		t.Run(name, func(t *testing.T) {
			var output string
			var enabled bool
			var items []string
			actions := 0
			completion := func(context.Context, *Completion) { t.Fatal("completion called during normal parsing") }
			flag := &StringFlag{
				Name: "output", Aliases: []string{"o"}, Required: true, Destination: &output,
				Action: func(context.Context, *cli.Command, string) error {
					actions++
					return nil
				},
				Completion: completion,
			}
			argument := &StringArgs{
				Name: "items", Min: 1, Max: 2, Destination: &items,
				Completion: completion,
			}
			root := &cli.Command{
				Name: "sand", Writer: io.Discard, ErrWriter: io.Discard,
				ExitErrHandler: func(context.Context, *cli.Command, error) {},
				Flags: []cli.Flag{
					flag,
					&BoolFlag{Name: "enabled", Destination: &enabled},
				},
				Commands: []*cli.Command{{
					Name: "configure", Arguments: []cli.Argument{argument},
					Action: func(_ context.Context, command *cli.Command) error {
						if command.String("output") != "result" || command.Count("output") != 1 || !command.Bool("enabled") {
							t.Fatalf("wrapped flag values: output %q, count %d, enabled %v", command.String("output"), command.Count("output"), command.Bool("enabled"))
						}
						return nil
					},
				}},
			}
			args := []string{"sand", "configure"}
			if !missing {
				args = append(args, "-o", "result", "--enabled", "one", "two")
			}
			err := root.Run(t.Context(), args)
			if missing {
				if err == nil || !strings.Contains(err.Error(), "output") {
					t.Fatalf("missing required flag: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if output != "result" || !enabled || actions != 1 || !flag.IsSet() || !slices.Equal(items, []string{"one", "two"}) {
				t.Fatalf("parsed values: output %q, enabled %v, actions %d, is set %v, items %v", output, enabled, actions, flag.IsSet(), items)
			}
			value, ok := argument.Get().([]string)
			if !ok || !slices.Equal(value, items) || !argument.HasName("items") || argument.Usage() == "" {
				t.Fatalf("wrapped argument metadata: name %v, usage %q, value %v", argument.HasName("items"), argument.Usage(), argument.Get())
			}
		})
	}
}

func TestValueCompletionPreservesParsing(t *testing.T) {
	var count int
	var tags, values []string
	completion := func(context.Context, *Completion) { t.Fatal("completion called during normal parsing") }
	command := Command{
		Name: "sand", SliceFlagSeparator: ";", Writer: io.Discard, ErrWriter: io.Discard,
		Flags: []Flag{
			&IntFlag{Name: "count", Destination: &count, Completion: completion},
			&StringSliceFlag{Name: "tag", Destination: &tags, Completion: completion},
		},
		Arguments: []Argument{&StringArgs{Name: "values", Max: 2, Destination: &values, Completion: completion}},
		Action:    func(context.Context, *Command) error { return nil },
	}
	if err := command.Run(t.Context(), []string{"sand", "--count", "7", "--tag", "first;second", "one", "two"}); err != nil {
		t.Fatal(err)
	}
	if count != 7 || !slices.Equal(tags, []string{"first", "second"}) || !slices.Equal(values, []string{"one", "two"}) {
		t.Fatalf("parsed values: count %d, tags %v, values %v", count, tags, values)
	}
}
