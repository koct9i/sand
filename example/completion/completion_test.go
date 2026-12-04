package completion_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"io"
	"reflect"
	"testing"

	"github.com/koct9i/sand/cli"
	"github.com/koct9i/sand/example/completion"
)

func TestCompletionExamples(t *testing.T) {
	for _, tt := range []struct {
		name  string
		shell string
		words []string
		want  map[string]string
	}{
		{"subcommand", "fish", []string{"arg"}, map[string]string{"arguments": "complete a string, an integer, and repeated service names"}},
		{"flag name", "fish", []string{"--fo"}, map[string]string{"--format": "Example format value"}},
		{"string", "fish", []string{"--format", "j"}, map[string]string{"json": "Structured JSON"}},
		{"alias", "fish", []string{"-f", "y"}, map[string]string{"yaml": "YAML document"}},
		{"inline", "fish", []string{"--format=j"}, map[string]string{"json": "Structured JSON"}},
		{"bash word break", "bash", []string{"--format", "=", "j"}, map[string]string{"json": "Structured JSON"}},
		{"integer", "fish", []string{"--port", "80"}, map[string]string{"8080": "Development HTTP", "8081": "Alternate HTTP"}},
		{"boolean partial value", "fish", []string{"--enabled=tr"}, map[string]string{"true": "Enabled", "false": "Disabled"}},
		{"boolean true", "fish", []string{"--enabled=true"}, map[string]string{"true": "Enabled"}},
		{"boolean false", "fish", []string{"--enabled=false"}, map[string]string{"false": "Disabled"}},
		{"inverse boolean", "fish", []string{"--no-col"}, map[string]string{"--no-color": "Boolean with a --no-color inverse"}},
		{"duration", "fish", []string{"--delay", "1"}, map[string]string{"100ms": "Quick", "1s": "Normal"}},
		{"size", "fish", []string{"--size", "2M"}, map[string]string{
			"2MB":  "Megabytes (1000^2 bytes); 2000000 bytes total",
			"2MiB": "Mebibytes (1024^2 bytes); 2097152 bytes total",
		}},
		{"float", "fish", []string{"--ratio", "0."}, map[string]string{"0.25": "Quarter", "0.5": "Half"}},
		{"slice", "fish", []string{"--tag", "blue,r"}, map[string]string{"blue,red": "Red tag"}},
		{"optional value", "fish", []string{"--fields=id,n"}, map[string]string{"id,name": "Display name"}},
		{"json flag field", "fish", []string{"--config", "{en"}, map[string]string{"{enabled": "", "{enabled:": "Enable the service /enabled"}},
		{"inherited json flag key choices", "bash", []string{"arguments", "--config", "\\{"}, map[string]string{
			"\\{children:": "Nested services /children", "\\{enabled:": "Enable the service /enabled", "\\{name:": "Service name /name",
			"\\{server:": "Server settings /server", "\\{tags:": "Service tags /tags", "\\{}": "close /",
			"\\{size:": "Service size in bytes /size", "\\{delay:": "Service delay /delay",
		}},
		{"inherited json flag matching key", "bash", []string{"arguments", "--config", "\\{c"}, map[string]string{
			"\\{children": "", "\\{children:": "Nested services /children",
		}},
		{"inherited json flag bare matching key", "fish", []string{"arguments", "--config", "c"}, map[string]string{
			"children": "", "children:": "Nested services /children",
		}},
		{"inherited json flag bare nested key", "bash", []string{"arguments", "--config", "server", ":", `\{po`}, map[string]string{
			`server:\{port`: "", `server:\{port:`: "Server port /server/port",
		}},
		{"inherited json flag unknown key", "bash", []string{"arguments", "--config", "\\{unknown"}, map[string]string{"\\{unknown": ""}},
		{"inherited json flag nested key pointers", "bash", []string{"arguments", "--config", `\{server`, ":", `\{po`}, map[string]string{
			`\{server:\{port`: "", `\{server:\{port:`: "Server port /server/port",
		}},
		{"inherited json flag object punctuation pointers", "bash", []string{"arguments", "--config", `\{server`, ":", `\{port`, ":", "0"}, map[string]string{
			`\{server:\{port:0`: "Server port /server/port", `\{server:\{port:0,`: "comma /server/", `\{server:\{port:0}`: "close /server/", `\{server:\{port:0}}`: "close /",
		}},
		{"inherited json flag array punctuation pointers", "bash", []string{"arguments", "--config", `\{tags`, ":", `\[a`}, map[string]string{
			`\{tags:\[a`: "Service tags /tags/0", `\{tags:\[a,`: "comma /tags/", `\{tags:\[a]`: "close /tags/", `\{tags:\[a]}`: "close /",
		}},
		{"inherited json flag boolean choices", "bash", []string{"arguments", "--config", "\\{enabled", ":"}, map[string]string{
			"\\{enabled:true": "Enable the service /enabled", "\\{enabled:false": "Enable the service /enabled",
		}},
		{"inherited json flag completed boolean", "bash", []string{"arguments", "--config", "\\{enabled", ":", "true"}, map[string]string{
			"\\{enabled:true": "Enable the service /enabled", "\\{enabled:true,": "comma /", "\\{enabled:true}": "close /",
		}},
		{"inherited json flag empty string value", "bash", []string{"arguments", "--config", "\\{name", ":"}, map[string]string{
			"\\{name:": "Service name /name", "\\{name:_str_": "Service name /name",
		}},
		{"inherited json flag empty number value", "bash", []string{"arguments", "--config", `\{server:\{port:`}, map[string]string{
			`\{server:\{port:`: "Server port /server/port", `\{server:\{port:0`: "Server port /server/port",
		}},
		{"inherited json flag empty number word breaks", "bash", []string{"arguments", "--config", `\{server`, ":", `\{port`, ":"}, map[string]string{
			`\{server:\{port:`: "Server port /server/port", `\{server:\{port:0`: "Server port /server/port",
		}},
		{"json flag value", "fish", []string{"--config={enabled:true"}, map[string]string{
			"{enabled:true": "Enable the service /enabled", "{enabled:true,": "comma /", "{enabled:true}": "close /",
		}},
		{"json flag next field", "fish", []string{"--config={enabled:true,na"}, map[string]string{
			"{enabled:true,name": "", "{enabled:true,name:": "Service name /name",
		}},
		{"bare optional flag", "fish", []string{"--fields", "arguments", "pr"}, map[string]string{"production": "Live environment"}},
		{"string argument", "fish", []string{"arguments", "st"}, map[string]string{"staging": "Pre-production"}},
		{"integer argument", "fish", []string{"arguments", "staging", "3"}, map[string]string{"3": "Three replicas"}},
		{"repeated argument", "fish", []string{"arguments", "staging", "3", "a"}, map[string]string{"api": "HTTP API"}},
		{"omit selected arguments", "fish", []string{"arguments", "staging", "3", "api", ""}, map[string]string{"web": "Web frontend", "worker": "Background jobs"}},
		{"json field", "fish", []string{"json", "ser"}, map[string]string{"server:": "Server settings /server"}},
		{"nested json field", "fish", []string{"json", "server:{", "ho"}, map[string]string{"host:": "Server host /server/host"}},
		{"omit used json field", "fish", []string{"json", "server:{host:localhost", ""}, map[string]string{"port:": "Server port /server/port", "}": "close /server/"}},
		{"json object", "fish", []string{"json", "server:"}, map[string]string{"server:{": "Server settings /server", "server:{}": "close /server/", "server:{host:": "Server host /server/host", "server:{port:": "Server port /server/port"}},
		{"bash json trailing colon", "bash", []string{"json", "server", ":"}, map[string]string{":{": "Server settings /server", ":{}": "close /server/", ":{host:": "Server host /server/host", ":{port:": "Server port /server/port"}},
		{"bash json object", "bash", []string{"json", "server", ":", ""}, map[string]string{"{": "Server settings /server", "{}": "close /server/", "{host:": "Server host /server/host", "{port:": "Server port /server/port"}},
		{"json boolean", "fish", []string{"json", "enabled:"}, map[string]string{"enabled:true": "Enable the service /enabled", "enabled:false": "Enable the service /enabled"}},
		{"json quantity", "fish", []string{"json", "size:2Mi"}, map[string]string{"size:2Mi": "Service size in bytes /size"}},
		{"json duration", "fish", []string{"json", "delay:250ms"}, map[string]string{"delay:250ms": "Service delay /delay"}},
		{"json slice", "fish", []string{"json", "tags:"}, map[string]string{"tags:[": "Service tags /tags", "tags:null": "Service tags /tags"}},
		{"finished json slice", "bash", []string{"json", "tags", ":", "[]"}, map[string]string{"[]": ""}},
		{"json string prefix", "fish", []string{"json", "server:{host:localhost"}, map[string]string{"server:{host:localhost": "Server host /server/host"}},
		{"recursive json dict", "fish", []string{"json", "children:"}, map[string]string{"children:{": "Nested services /children", "children:null": "Nested services /children"}},
		{"empty recursive json dict", "bash", []string{"json", "children", ":", "{"}, map[string]string{"{_key_:": "/children/_key_", "{}": "close /children/"}},
		{"recursive json dict key", "bash", []string{"json", "children", ":", "{api"}, map[string]string{"{api:": "/children/api"}},
		{"recursive json dict key colon", "bash", []string{"json", "children", ":", `\{a`, ""}, map[string]string{":": "/children/a"}},
		{"recursive json dict key colon fish", "fish", []string{"json", "children:", "{a", ""}, map[string]string{":": "/children/a"}},
		{"recursive json dict key colon zsh", "zsh", []string{"json", "children:", "{a", ""}, map[string]string{":": "/children/a"}},
		{"nested recursive json dict keys", "fish", []string{"json", "children:{api:{children:{"}, map[string]string{
			"children:{api:{children:{_key_:": "/children/api/children/_key_",
			"children:{api:{children:{}":      "close /children/api/children/",
			"children:{api:{children:{}}}":    "close /",
		}},
		{"recursive json dict field", "fish", []string{"json", "children:{api:{", "ch"}, map[string]string{"children:": "Nested services /children/api/children"}},
		{"recursive json field", "bash", []string{"json", "children:{api:{children:{worker:{", "en"}, map[string]string{"enabled:": "Enable the service /children/api/children/worker/enabled"}},
		{"escaped recursive json field", "bash", []string{"json", `children\:\{api\:\{children\:\{worker\:\{`, "en"}, map[string]string{"enabled:": "Enable the service /children/api/children/worker/enabled"}},
		{"escaped recursive word breaks", "bash", []string{"json", "children", ":", `\{api`, ":", `\{en`}, map[string]string{`\{enabled:`: "Enable the service /children/api/enabled"}},
		{"recursive json value", "fish", []string{"json", "children:{api:{children:{worker:{enabled:"}, map[string]string{
			"children:{api:{children:{worker:{enabled:true":  "Enable the service /children/api/children/worker/enabled",
			"children:{api:{children:{worker:{enabled:false": "Enable the service /children/api/children/worker/enabled",
		}},
		{"recursive json boolean prefix", "fish", []string{"json", "children:{api:{children:{worker:{enabled:t"}, map[string]string{
			"children:{api:{children:{worker:{enabled:true": "Enable the service /children/api/children/worker/enabled",
		}},
		{"recursive json closer at next word", "fish", []string{"json", "children:{api:{children:{worker:{enabled:true", ""}, map[string]string{
			"children:": "Nested services /children/api/children/worker/children", "name:": "Service name /children/api/children/worker/name", "server:": "Server settings /children/api/children/worker/server", "tags:": "Service tags /children/api/children/worker/tags", "}": "close /children/api/children/worker/", "}}}}": "close /",
			"size:": "Service size in bytes /children/api/children/worker/size", "delay:": "Service delay /children/api/children/worker/delay",
		}},
		{"recursive json close server", "bash", []string{"json", "children", ":", `\{a`, ":", `\{server`, ":", `\{host`, ":", "a", "port", ":", "0", ""}, map[string]string{
			"}": "close /children/a/server/", "}}}": "close /",
		}},
		{"recursive json after closing server", "bash", []string{"json", "children", ":", `\{a`, ":", `\{server`, ":", `\{host`, ":", "a", "port", ":", "0", "}", ""}, map[string]string{
			"children:": "Nested services /children/a/children", "enabled:": "Enable the service /children/a/enabled", "name:": "Service name /children/a/name", "tags:": "Service tags /children/a/tags", "}": "close /children/a/", "}}": "close /",
			"size:": "Service size in bytes /children/a/size", "delay:": "Service delay /children/a/delay",
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := &cli.Command{
				Name: "sand",
				Commands: []*cli.Command{{
					Name: "example", Commands: []*cli.Command{completion.NewCommand()},
				}},
			}
			words := append([]string{"example", "completion"}, tt.words...)
			got := cli.MakeCompletion(t.Context(), root, tt.shell, words, nil)
			values := make(map[string]string, len(got.Output))
			for _, value := range got.Output {
				values[value.Text] = value.Note
			}
			if len(got.Output) != len(tt.want) || !reflect.DeepEqual(values, tt.want) {
				t.Fatalf("completion of %q = %v, want %v", words, got.Output, tt.want)
			}
		})
	}
}

func TestBashJSONTrailingColonReply(t *testing.T) {
	root := &cli.Command{
		Name: "sand",
		Commands: []*cli.Command{{
			Name: "example", Commands: []*cli.Command{completion.NewCommand()},
		}},
	}
	words := []string{"example", "completion", "json", "server", ":"}
	got := cli.MakeCompletion(t.Context(), root, "bash", words, nil)
	var reply bytes.Buffer
	if err := got.Reply(&reply); err != nil {
		t.Fatal(err)
	}
	const want = "\\{        (Server settings /server)\n\\{host:   (Server host /server/host)\n\\{port:   (Server port /server/port)\n\\{\\}      (close /server/)\n"
	if reply.String() != want {
		t.Fatalf("Reply = %q, want %q", reply.String(), want)
	}
}

func TestExampleCommands(t *testing.T) {
	for _, tt := range []struct {
		name string
		args []string
		want map[string]any
	}{
		{
			name: "flags",
			args: []string{"--format", "yaml", "--port", "8081", "--enabled", "--no-color", "--delay", "5s", "--size", "2MiB", "--ratio", "0.5", "--tag", "blue,red", "--fields=id,status"},
			want: map[string]any{
				"format": "yaml", "port": float64(8081), "enabled": true, "color": false,
				"delay": "5s", "size": "2MiB", "ratio": 0.5, "tags": []any{"blue", "red"}, "fields": "id,status",
			},
		},
		{name: "optional value", args: []string{"--fields"}, want: map[string]any{"fields": "id,name"}},
		{
			name: "json flag", args: []string{"--config={name:demo,enabled:true,server:{port:8081}}"},
			want: map[string]any{"config": map[string]any{
				"name": "demo", "enabled": true, "server": map[string]any{"host": "", "port": float64(8081)}, "tags": []any{},
			}},
		},
		{
			name: "json flag without outer braces", args: []string{"--config=name:demo,enabled:true,server:{port:8081}"},
			want: map[string]any{"config": map[string]any{
				"name": "demo", "enabled": true, "server": map[string]any{"host": "", "port": float64(8081)}, "tags": []any{},
			}},
		},
		{
			name: "json flag quantity and duration", args: []string{"--config={size:2097152 delay:0.25s}"},
			want: map[string]any{"config": map[string]any{
				"name": "", "enabled": false, "size": "2MiB", "delay": "250ms",
				"server": map[string]any{"host": "", "port": float64(0)}, "tags": []any{},
			}},
		},
		{
			name: "implicit json flag quantity and duration", args: []string{"--config=size:1.5Mi delay:1m30s"},
			want: map[string]any{"config": map[string]any{
				"name": "", "enabled": false, "size": "1536KiB", "delay": "1m30s",
				"server": map[string]any{"host": "", "port": float64(0)}, "tags": []any{},
			}},
		},
		{
			name: "arguments", args: []string{"arguments", "staging", "3", "api", "worker"},
			want: map[string]any{"environment": "staging", "replicas": float64(3), "services": []any{"api", "worker"}},
		},
		{
			name: "arguments with inherited json flag", args: []string{"arguments", "--config", "size:1T"},
			want: map[string]any{
				"environment": "development", "replicas": float64(1), "services": []any{},
				"config": map[string]any{
					"name": "", "enabled": false, "size": "1TB",
					"server": map[string]any{"host": "", "port": float64(0)}, "tags": []any{},
				},
			},
		},
		{
			name: "json flag before arguments subcommand", args: []string{"--config=size:2Mi delay:250ms", "arguments", "staging", "3", "api"},
			want: map[string]any{
				"environment": "staging", "replicas": float64(3), "services": []any{"api"},
				"config": map[string]any{
					"name": "", "enabled": false, "size": "2MiB", "delay": "250ms",
					"server": map[string]any{"host": "", "port": float64(0)}, "tags": []any{},
				},
			},
		},
		{
			name: "json", args: []string{"json", "name:demo", "enabled:true", "server:{host:localhost port:8080}"},
			want: map[string]any{"name": "demo", "enabled": true, "server": map[string]any{"host": "localhost", "port": float64(8080)}},
		},
		{
			name: "json quantity and duration", args: []string{"json", "size:2Mi", "delay:250ms"},
			want: map[string]any{"size": "2MiB", "delay": "250ms"},
		},
		{
			name: "recursive json quantity and duration", args: []string{"json", "children:{worker:{size:1Gi delay:5s}}"},
			want: map[string]any{"children": map[string]any{
				"worker": map[string]any{
					"name": "", "enabled": false, "size": "1GiB", "delay": "5s",
					"server": map[string]any{"host": "", "port": float64(0)}, "tags": []any{},
				},
			}},
		},
		{
			name: "recursive json", args: []string{"json", "children:{api:{children:{worker:{enabled:true}}}}"},
			want: map[string]any{"children": map[string]any{
				"api": map[string]any{
					"name": "", "enabled": false, "server": map[string]any{"host": "", "port": float64(0)}, "tags": []any{},
					"children": map[string]any{
						"worker": map[string]any{
							"name": "", "enabled": true, "server": map[string]any{"host": "", "port": float64(0)}, "tags": []any{},
						},
					},
				},
			}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer
			root := &cli.Command{
				Name: "sand", Writer: &output, ErrWriter: io.Discard,
				ExitErrHandler: func(context.Context, *cli.Command, error) {},
				Commands:       []*cli.Command{completion.NewCommand()},
			}
			if err := root.Run(t.Context(), append([]string{"sand", "completion"}, tt.args...)); err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if err := json.Unmarshal(output.Bytes(), &got); err != nil {
				t.Fatalf("invalid JSON output %q: %v", output.String(), err)
			}
			for key, want := range tt.want {
				if !reflect.DeepEqual(got[key], want) {
					t.Errorf("%s = %v, want %v", key, got[key], want)
				}
			}
		})
	}
}

func TestExampleCommandsRejectInvalidUnits(t *testing.T) {
	for _, args := range [][]string{
		{"--config=size:100m"}, {"--config=delay:1d"},
		{"json", "size:-1Ki"}, {"json", "delay:123"},
	} {
		root := &cli.Command{
			Name: "sand", Writer: io.Discard, ErrWriter: io.Discard,
			ExitErrHandler: func(context.Context, *cli.Command, error) {},
			Commands:       []*cli.Command{completion.NewCommand()},
		}
		if err := root.Run(t.Context(), append([]string{"sand", "completion"}, args...)); err == nil {
			t.Errorf("accepted invalid quantity or duration in %q", args)
		}
	}
}
