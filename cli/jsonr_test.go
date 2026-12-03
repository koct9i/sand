package cli_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/koct9i/sand/cli"
	"github.com/koct9i/sand/jsonr"
)

type jsonrServer struct {
	Host  string `json:"host" help:"Server host"`
	Ports []int  `json:"ports" help:"Listening ports"`
}

type jsonrConfig struct {
	Name    string                 `json:"name" help:"Service name"`
	Enabled bool                   `json:"enabled" help:"Enable service"`
	Server  jsonrServer            `json:"server" help:"Server settings"`
	Servers []jsonrServer          `json:"servers"`
	ByName  map[string]jsonrServer `json:"byName"`
	Spaced  string                 `json:"two words" help:"Quoted field"`
	Hidden  string                 `json:"-"`
}

func TestJSONRArgsParse(t *testing.T) {
	want := jsonrConfig{Name: "example", Enabled: true, Server: jsonrServer{Host: "localhost", Ports: []int{8080, 8081}}}
	for _, args := range [][]string{
		{"name:example", "enabled:true", "server:{", "host:localhost", "ports:[8080", "8081]", "}"},
		{"name:example\nenabled:true\nserver:{host:localhost ports:[8080 8081]}"},
		{"{name:example enabled:true server:{host:localhost ports:[8080,8081,]}}"},
		{"// configuration\n{", "name:example // service name", "enabled:true", "server:{host:localhost ports:[8080 8081]}", "}"},
		{"name:'example' // service name", "enabled:true", "server:{host:'localhost' ports:[8080 8081]}"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var got jsonrConfig
			a := cli.RelaxedJSONArguments[jsonrConfig]{Name: "config", Destination: &got}
			cmd := cli.Command{
				Name:      "configure",
				Writer:    io.Discard,
				ErrWriter: io.Discard,
				Arguments: []cli.Argument{&a},
			}
			if err := cmd.Run(t.Context(), append([]string{"configure"}, args...)); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(a.Get(), want) {
				t.Fatalf("Destination = %#v, Get = %#v, want %#v", got, a.Get(), want)
			}
		})
	}
}

func TestJSONRArgsDefaults(t *testing.T) {
	initial := jsonrConfig{Name: "default", Enabled: true}
	var got jsonrConfig
	a := cli.RelaxedJSONArguments[jsonrConfig]{Name: "config", Value: initial, Destination: &got}
	if !a.HasName("config") || a.HasName("other") || a.Usage() != "config [config ...]" || !reflect.DeepEqual(a.Get(), initial) {
		t.Fatalf("unexpected argument metadata: usage %q, value %#v", a.Usage(), a.Get())
	}
	if rest, err := a.Parse(nil); err != nil || len(rest) != 0 || !reflect.DeepEqual(got, initial) {
		t.Fatalf("empty input: rest %v, error %v, value %#v", rest, err, got)
	}
	if rest, err := a.Parse([]string{"name:custom", "enabled:false"}); err != nil || len(rest) != 0 || got.Name != "custom" || got.Enabled {
		t.Fatalf("variadic input: rest %v, error %v, value %#v", rest, err, got)
	}
	if _, err := a.Parse(nil); err != nil || !reflect.DeepEqual(got, initial) {
		t.Fatalf("repeated parse retained previous input: value %#v, error %v", got, err)
	}
	a.UsageText = "JSON configuration"
	if a.Usage() != a.UsageText {
		t.Fatalf("Usage = %q, want %q", a.Usage(), a.UsageText)
	}
}

func TestJSONRArgsRejectInvalidInput(t *testing.T) {
	for _, tt := range []struct {
		name    string
		args    []string
		options []json.Options
	}{
		{name: "syntax", args: []string{"server:{"}},
		{name: "type", args: []string{"enabled:hello"}},
		{name: "duplicate", args: []string{"name:first name:second"}},
		{name: "unknown", args: []string{"missing:1"}, options: []json.Options{json.RejectUnknownMembers(true)}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := jsonrConfig{Name: "unchanged"}
			a := cli.RelaxedJSONArguments[jsonrConfig]{Name: "config", Destination: &got, Options: tt.options}
			rest, err := a.Parse(tt.args)
			if err == nil || !strings.Contains(err.Error(), "config") {
				t.Fatalf("Parse error = %v, want an error naming config", err)
			}
			if !reflect.DeepEqual(rest, tt.args) || got.Name != "unchanged" {
				t.Fatalf("invalid input consumed arguments or changed destination: rest %v, value %#v", rest, got)
			}
		})
	}
}

func TestJSONRArgsCompletion(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want map[string]string
	}{
		{[]string{""}, map[string]string{
			"{":              "open /",
			"name:":          "Service name /name",
			"enabled:":       "Enable service /enabled",
			"server:":        "Server settings /server",
			"servers:":       "/servers",
			"byName:":        "/byName",
			"\"two words\":": "Quoted field /two words",
		}},
		{[]string{"na"}, map[string]string{"name:": "Service name /name"}},
		{[]string{"name"}, map[string]string{"name:": "Service name /name"}},
		{[]string{"name:demo", "na"}, map[string]string{}},
		{[]string{"name:demo", "name"}, map[string]string{}},
		{[]string{`"name":demo`, "na"}, map[string]string{}},
		{[]string{`"\u006eame":demo`, "na"}, map[string]string{}},
		{[]string{"'two words':demo", "'two w"}, map[string]string{}},
		{[]string{"name:demo /* enabled:true */", "en"}, map[string]string{"enabled:": "Enable service /enabled"}},
		{[]string{"server:{}", "ser"}, map[string]string{"servers:": "/servers"}},
		{[]string{"server:{host:a}"}, map[string]string{"server:{host:a}": ""}},
		{[]string{"server:", "{host:a}"}, map[string]string{"{host:a}": ""}},
		{[]string{"server", ":", "{host", ":", "a}"}, map[string]string{"a}": ""}},
		{[]string{"server:", "{host:a}", "na"}, map[string]string{"name:": "Service name /name"}},
		{[]string{"servers:[]"}, map[string]string{"servers:[]": ""}},
		{[]string{"servers:", "[]"}, map[string]string{"[]": ""}},
		{[]string{"servers", ":", "[]"}, map[string]string{"[]": ""}},
		{[]string{"servers:", "[]", "na"}, map[string]string{"name:": "Service name /name"}},
		{[]string{"server:{ports:[1 2]"}, map[string]string{"server:{ports:[1 2]": "", "server:{ports:[1 2]}": "close /server/"}},
		{[]string{"{na"}, map[string]string{"{name:": "Service name /name"}},
		{[]string{"byName:"}, map[string]string{"byName:{": "/byName", "byName:null": "/byName"}},
		{[]string{"byName:", ""}, map[string]string{"{": "/byName", "null": "/byName"}},
		{[]string{"{byName:"}, map[string]string{"{byName:{": "/byName", "{byName:null": "/byName"}},
		{[]string{"byName: /* done */"}, map[string]string{"byName: /* done */{": "/byName", "byName: /* done */null": "/byName"}},
		{[]string{"byName:n"}, map[string]string{"byName:null": "/byName"}},
		{[]string{"byName:{primary:"}, map[string]string{"byName:{primary:{": "/byName/primary", "byName:{primary:{}": "close /byName/primary/", "byName:{primary:{host:": "Server host /byName/primary/host", "byName:{primary:{ports:": "Listening ports /byName/primary/ports"}},
		{[]string{"byName:{'':"}, map[string]string{"byName:{'':{": "/byName/", "byName:{'':{}": "close /byName//", "byName:{'':{host:": "Server host /byName//host", "byName:{'':{ports:": "Listening ports /byName//ports"}},
		{[]string{"byName:{"}, map[string]string{"byName:{_key_:": "/byName/_key_", "byName:{}": "close /byName/"}},
		{[]string{"byName:{primary"}, map[string]string{"byName:{primary:": "/byName/primary"}},
		{[]string{"byName:", `\{a`, ""}, map[string]string{":": "/byName/a"}},
		{[]string{"byName", ":", `\{a`, ""}, map[string]string{":": "/byName/a"}},
		{[]string{"byName:{'two words'", ""}, map[string]string{":": "/byName/two words"}},
		{[]string{"byName:{a "}, map[string]string{"byName:{a :": "/byName/a"}},
		{[]string{"server:"}, map[string]string{"server:{": "Server settings /server", "server:{}": "close /server/", "server:{host:": "Server host /server/host", "server:{ports:": "Listening ports /server/ports"}},
		{[]string{"server:", ""}, map[string]string{"{": "Server settings /server", "{}": "close /server/", "{host:": "Server host /server/host", "{ports:": "Listening ports /server/ports"}},
		{[]string{"servers:"}, map[string]string{"servers:[": "/servers", "servers:null": "/servers"}},
		{[]string{"servers:["}, map[string]string{"servers:[{": "/servers/0", "servers:[{}": "close /servers/0/", "servers:[{host:": "Server host /servers/0/host", "servers:[{ports:": "Listening ports /servers/0/ports", "servers:[]": "close /servers/"}},
		{[]string{"server:{ports:"}, map[string]string{"server:{ports:[": "Listening ports /server/ports", "server:{ports:null": "Listening ports /server/ports"}},
		{[]string{"server:{ports:["}, map[string]string{"server:{ports:[": "Listening ports /server/ports/0", "server:{ports:[0": "Listening ports /server/ports/0", "server:{ports:[]": "close /server/ports/", "server:{ports:[]}": "close /"}},
		{[]string{"enabled:"}, map[string]string{"enabled:true": "Enable service /enabled", "enabled:false": "Enable service /enabled"}},
		{[]string{"enabled:t"}, map[string]string{"enabled:true": "Enable service /enabled"}},
		{[]string{"enabled:f"}, map[string]string{"enabled:false": "Enable service /enabled"}},
		{[]string{"name:"}, map[string]string{"name:": "Service name /name", "name:_str_": "Service name /name"}},
		{[]string{"name:hello"}, map[string]string{"name:hello": "Service name /name"}},
		{[]string{"name:", "hello"}, map[string]string{"hello": "Service name /name"}},
		{[]string{"name:example en"}, map[string]string{"name:example enabled:": "Enable service /enabled"}},
		{[]string{`name:"x"en`}, map[string]string{`name:"x"enabled:`: "Enable service /enabled"}},
		{[]string{`name:'x'en`}, map[string]string{`name:'x'enabled:`: "Enable service /enabled"}},
		{[]string{`name:'x'/* done */en`}, map[string]string{`name:'x'/* done */enabled:`: "Enable service /enabled"}},
		{[]string{"server:{ho"}, map[string]string{"server:{host:": "Server host /server/host"}},
		{[]string{`server\:\{ho`}, map[string]string{`server\:\{host:`: "Server host /server/host"}},
		{[]string{"server", ":", `\{ho`}, map[string]string{`\{host:`: "Server host /server/host"}},
		{[]string{`enabled\:`}, map[string]string{`enabled\:true`: "Enable service /enabled", `enabled\:false`: "Enable service /enabled"}},
		{[]string{`server\:\{host\:a`}, map[string]string{`server\:\{host\:a`: "Server host /server/host"}},
		{[]string{`servers\:\[\]`}, map[string]string{`servers\:\[\]`: ""}},
		{[]string{"server:{", "ho"}, map[string]string{"host:": "Server host /server/host"}},
		{[]string{"server:{host:localhost", "ho"}, map[string]string{}},
		{[]string{"server:{host:localhost", ""}, map[string]string{"ports:": "Listening ports /server/ports", "}": "close /server/"}},
		{[]string{"/* { */ {server:{host:localhost", ""}, map[string]string{"ports:": "Listening ports /server/ports", "}": "close /server/", "}}": "close /"}},
		{[]string{"/* { */ server:{host:localhost", ""}, map[string]string{"ports:": "Listening ports /server/ports", "}": "close /server/"}},
		{[]string{"server:{host:ports", "po"}, map[string]string{"ports:": "Listening ports /server/ports"}},
		{[]string{"server:{host:localhost ports:[]", ""}, map[string]string{"}": "close /server/"}},
		{[]string{"server:{host:first}", "server:{ho"}, map[string]string{"server:{host:": "Server host /server/host"}},
		{[]string{"servers:[{", "ho"}, map[string]string{"host:": "Server host /servers/0/host"}},
		{[]string{"servers:[{host:first", "ho"}, map[string]string{}},
		{[]string{"servers:[{host:first}", "{ho"}, map[string]string{"{host:": "Server host /servers/1/host"}},
		{[]string{"servers:[{host:first}]", "ser"}, map[string]string{"server:": "Server settings /server"}},
		{[]string{"byName:{primary:{ho"}, map[string]string{"byName:{primary:{host:": "Server host /byName/primary/host"}},
		{[]string{"server:{\"\\u0068o"}, map[string]string{"server:{host:": "Server host /server/host"}},
		{[]string{"'two w"}, map[string]string{"\"two words\":": "Quoted field /two words"}},
		{[]string{"/* comment */ na"}, map[string]string{"/* comment */ name:": "Service name /name"}},
		{[]string{"name:example // comment", "en"}, map[string]string{"enabled:": "Enable service /enabled"}},
		{[]string{"server:{host:localhost"}, map[string]string{"server:{host:localhost": "Server host /server/host"}},
		{[]string{"name:'hel"}, map[string]string{"name:hel": "Service name /name"}},
		{[]string{`name\:\"hel`}, map[string]string{`name\:hel`: "Service name /name"}},
		{[]string{`name\:\'it\\\'s`}, map[string]string{`name\:it's`: "Service name /name"}},
		{[]string{"name:#tag"}, map[string]string{"name:#tag": "Service name /name"}},
		{[]string{"name:example#tag"}, map[string]string{"name:example#tag": "Service name /name"}},
		{[]string{"// comment"}, map[string]string{}},
		{[]string{"name:example // comment"}, map[string]string{}},
		{[]string{"name:example /* unfinished"}, map[string]string{}},
		{[]string{"/* unfinished"}, map[string]string{}},
		{[]string{"{name:example}"}, map[string]string{"{name:example}": ""}},
	} {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			destination := jsonrConfig{Name: "unchanged"}
			a := cli.RelaxedJSONArguments[jsonrConfig]{Name: "config", Destination: &destination}
			c := &cli.Completion{
				Arguments: tt.args, Input: tt.args[len(tt.args)-1],
			}
			a.Complete(t.Context(), c)
			got := make(map[string]string, len(c.Output))
			for _, value := range c.Output {
				got[value.Text] = value.Note
			}
			if len(c.Output) != len(tt.want) || !reflect.DeepEqual(got, tt.want) || destination.Name != "unchanged" {
				t.Fatalf("Complete = %v, want %v; destination %#v", c.Output, tt.want, destination)
			}
		})
	}
}

func TestJSONRBoolCompletionBoundary(t *testing.T) {
	type config struct {
		Value bool `json:"value"`
	}
	root := &cli.Command{
		Name:      "configure",
		Arguments: []cli.Argument{&cli.RelaxedJSONArguments[config]{Name: "config"}},
	}
	for _, shell := range []string{"bash", "fish", "zsh"} {
		for _, tt := range []struct {
			words []string
			want  map[string]string
		}{
			{[]string{"{value:t"}, map[string]string{"{value:true": "/value"}},
			{[]string{"{value:true"}, map[string]string{"{value:true": "/value"}},
			{[]string{"{value:true", ""}, map[string]string{"}": "close /"}},
		} {
			t.Run(shell+"/"+strings.Join(tt.words, " "), func(t *testing.T) {
				completion := cli.MakeCompletion(t.Context(), root, shell, tt.words, nil)
				got := make(map[string]string, len(completion.Output))
				for _, value := range completion.Output {
					got[value.Text] = value.Note
				}
				if len(completion.Output) != len(tt.want) || !reflect.DeepEqual(got, tt.want) {
					t.Fatalf("Complete = %v, want %v", completion.Output, tt.want)
				}
			})
		}
	}
}

func TestJSONRArgsSuggestComma(t *testing.T) {
	type config struct {
		ABC string `json:"abc"`
		Def bool   `json:"def"`
	}
	for _, enabled := range []bool{false, true} {
		root := &cli.Command{
			Name: "configure",
			Arguments: []cli.Argument{&cli.RelaxedJSONArguments[config]{
				Name: "config", SuggestComma: enabled,
			}},
		}
		for _, shell := range []string{"bash", "fish", "zsh"} {
			for _, tt := range []struct {
				words      []string
				base       []string
				continuous []string
			}{
				{[]string{""}, []string{"{", "abc:", "def:"}, []string{"{", "abc:", "def:"}},
				{[]string{"ab"}, []string{"abc:"}, []string{"abc", "abc:"}},
				{[]string{"abc:"}, []string{"abc:", "abc:_str_"}, []string{"abc:", "abc:_str_"}},
				{[]string{"abc:x"}, []string{"abc:x"}, []string{"abc:x", "abc:x,"}},
				{[]string{"abc:x", "de"}, []string{"def:"}, []string{"def", "def:"}},
				{[]string{"{"}, []string{"{abc:", "{def:", "{}"}, []string{"{abc:", "{def:", "{}"}},
				{[]string{"{a"}, []string{"{abc:"}, []string{"{abc", "{abc:"}},
				{[]string{"{abc"}, []string{"{abc:"}, []string{"{abc", "{abc:"}},
				{[]string{"{abc:"}, []string{"{abc:", "{abc:_str_"}, []string{"{abc:", "{abc:_str_"}},
				{[]string{"{abc:x"}, []string{"{abc:x"}, []string{"{abc:x", "{abc:x,", "{abc:x}"}},
				{[]string{"{abc:x,"}, []string{"{abc:x,def:", "{abc:x,}"}, []string{"{abc:x,def", "{abc:x,def:", "{abc:x,}"}},
				{[]string{"{abc:x,", "de"}, []string{"def:"}, []string{"def", "def:"}},
				{[]string{"{abc:x,", "ab"}, nil, []string{"ab"}},
				{[]string{"{abc:x // comment"}, nil, nil},
				{[]string{"{missing"}, nil, []string{"{missing"}},
			} {
				name := fmt.Sprintf("enabled=%t/%s/%s", enabled, shell, strings.Join(tt.words, " "))
				t.Run(name, func(t *testing.T) {
					completion := cli.MakeCompletion(t.Context(), root, shell, tt.words, nil)
					got := make([]string, 0, len(completion.Output))
					for _, suggestion := range completion.Output {
						got = append(got, suggestion.Text)
					}
					want := slices.Clone(tt.base)
					if enabled {
						want = slices.Clone(tt.continuous)
					}
					slices.Sort(want)
					if !slices.Equal(got, want) {
						t.Fatalf("completions = %q, want %q", got, want)
					}
				})
			}
		}
	}
}

func TestJSONRArgsShellCompletion(t *testing.T) {
	var output bytes.Buffer
	destination := jsonrConfig{Name: "unchanged"}
	a := cli.RelaxedJSONArguments[jsonrConfig]{Name: "config", Destination: &destination}
	root := cli.Command{
		Name:           "sand",
		Writer:         &output,
		ErrWriter:      io.Discard,
		ExitErrHandler: func(context.Context, *cli.Command, error) {},
		Commands: []*cli.Command{
			cli.CompletionCommand(),
			{
				Name:      "configure",
				Arguments: []cli.Argument{&a},
			},
		},
	}
	for _, shell := range []string{"bash", "fish", "zsh"} {
		for _, args := range [][]string{{""}, {"server:{", "ho"}, {"na"}} {
			output.Reset()
			command := append([]string{"sand", "completion", "--complete", shell, "--", "configure"}, args...)
			err := root.Run(t.Context(), command)
			if err != nil {
				t.Fatal(err)
			}
			want, help := "name:", "Service name /name"
			if len(args) > 1 {
				want, help = "host:", "Server host /server/host"
			}
			switch shell {
			case "fish":
				want += "\t" + help
			case "zsh":
				want = strings.ReplaceAll(want, ":", "\\:") + ":" + help
			}
			want += "\n"
			if args[0] == "" {
				switch shell {
				case "bash":
					want = "\"two words\":   (Quoted field /two words)\nbyName:        (/byName)\nenabled:       (Enable service /enabled)\nname:          (Service name /name)\nserver:        (Server settings /server)\nservers:       (/servers)\n\\{             (open /)\n"
				case "fish":
					want = "\"two words\":\tQuoted field /two words\nbyName:\t/byName\nenabled:\tEnable service /enabled\nname:\tService name /name\nserver:\tServer settings /server\nservers:\t/servers\n{\topen /\n"
				case "zsh":
					want = "\"two words\"\\::Quoted field /two words\nbyName\\::/byName\nenabled\\::Enable service /enabled\nname\\::Service name /name\nserver\\::Server settings /server\nservers\\::/servers\n{:open /\n"
				}
			}
			if output.String() != want || destination.Name != "unchanged" {
				t.Fatalf("%s completion of %v: output %q, destination %#v", shell, args, output.String(), destination)
			}
		}
	}
}

func TestJSONRArgsValueShellCompletion(t *testing.T) {
	root := &cli.Command{
		Name:      "configure",
		Arguments: []cli.Argument{&cli.RelaxedJSONArguments[jsonrConfig]{Name: "config"}},
	}
	for _, tt := range []struct {
		shell, input, want string
	}{
		{"bash", "byName:", "byName:null   (/byName)\nbyName:\\{     (/byName)\n"},
		{"fish", "byName:", "byName:null\t/byName\nbyName:{\t/byName\n"},
		{"fish", `byName:\{primary:\{ho`, "byName:{primary:{host:\tServer host /byName/primary/host\n"},
		{"zsh", "byName:", "byName\\:null:/byName\nbyName\\:{:/byName\n"},
		{"zsh", `byName:\{primary:\{ho`, "byName\\:{primary\\:{host\\::Server host /byName/primary/host\n"},
		{"bash", "enabled:", "enabled:false   (Enable service /enabled)\nenabled:true    (Enable service /enabled)\n"},
		{"fish", "enabled:", "enabled:false\tEnable service /enabled\nenabled:true\tEnable service /enabled\n"},
		{"zsh", "enabled:", "enabled\\:false:Enable service /enabled\nenabled\\:true:Enable service /enabled\n"},
	} {
		t.Run(tt.shell+"/"+tt.input, func(t *testing.T) {
			c := cli.MakeCompletion(t.Context(), root, tt.shell, []string{tt.input}, nil)
			var output bytes.Buffer
			if err := c.Reply(&output); err != nil {
				t.Fatal(err)
			}
			if output.String() != tt.want {
				t.Fatalf("Reply = %q, want %q", output.String(), tt.want)
			}
		})
	}
}

func ExampleRelaxedJSONArguments() {
	type Config struct {
		Name string `json:"name" help:"Service name"`
		Port int    `json:"port" help:"Listening port"`
	}
	var config Config
	arg := cli.RelaxedJSONArguments[Config]{Name: "config", Destination: &config}
	if _, err := arg.Parse([]string{"name:example", "port:8080"}); err != nil {
		panic(err)
	}
	fmt.Println(config.Name, config.Port)
	// Output: example 8080
}

func TestRelaxedJSONFlagParse(t *testing.T) {
	want := jsonrConfig{Name: "demo", Enabled: true, Server: jsonrServer{Host: "localhost", Ports: []int{80, 443}}}
	for _, args := range [][]string{
		{"--config", "{name:demo,enabled:true,server:{host:localhost,ports:[80,443]}}"},
		{"--config={name:'demo' enabled:true server:{host:'localhost' ports:[80 443,]}}"},
		{"-c", "{/* config */ name:demo enabled:true server:{host:localhost ports:[80 443]}}"},
		{"--config", "name:demo,enabled:true,server:{host:localhost,ports:[80,443]}"},
		{"--config=name:'demo' enabled:true server:{host:'localhost' ports:[80 443,]}"},
		{"-c", "/* config */ name:demo enabled:true server:{host:localhost ports:[80 443]}"},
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
	t.Run("implicit map", func(t *testing.T) { testRelaxedJSONFlagValue(t, "abc:1 def:2", map[string]int{"abc": 1, "def": 2}) })
	t.Run("implicit quoted map key", func(t *testing.T) { testRelaxedJSONFlagValue(t, `"null":1`, map[string]int{"null": 1}) })
	t.Run("implicit null prefix key", func(t *testing.T) { testRelaxedJSONFlagValue(t, "n:1", map[string]int{"n": 1}) })
	t.Run("implicit reserved key", func(t *testing.T) { testRelaxedJSONFlagValue(t, "true:1", map[string]int{"true": 1}) })
	t.Run("implicit multiline key", func(t *testing.T) { testRelaxedJSONFlagValue(t, "'a\\\nb':1", map[string]int{"ab": 1}) })
	t.Run("null", func(t *testing.T) { testRelaxedJSONFlagValue(t, "null", (*jsonrConfig)(nil)) })
	t.Run("null with comments", func(t *testing.T) { testRelaxedJSONFlagValue(t, "/* config */ null /* end */", (*jsonrConfig)(nil)) })
	t.Run("null map", func(t *testing.T) { testRelaxedJSONFlagValue(t, "null", map[string]int(nil)) })
	t.Run("text value", func(t *testing.T) {
		testRelaxedJSONFlagValue(t, `"2026-11-30T00:00:00Z"`, time.Date(2026, time.November, 30, 0, 0, 0, 0, time.UTC))
	})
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

func TestRelaxedJSONFlagNullableCompletion(t *testing.T) {
	for _, tt := range []struct {
		input string
		flag  cli.Flag
		want  []string
	}{
		{"n", &cli.RelaxedJSONFlag[*jsonrConfig]{Name: "config"}, []string{"name", "name:", "null"}},
		{"/* config */ nu", &cli.RelaxedJSONFlag[*jsonrConfig]{Name: "config"}, []string{"/* config */ null"}},
		{"null", &cli.RelaxedJSONFlag[*jsonrConfig]{Name: "config"}, []string{"null"}},
		{"nu", &cli.RelaxedJSONFlag[map[string]int]{Name: "config"}, []string{"nu", "nu:", "null"}},
		{"key", &cli.RelaxedJSONFlag[map[string]int]{Name: "config"}, []string{"key", "key:"}},
	} {
		t.Run(tt.input, func(t *testing.T) {
			root := &cli.Command{Name: "sand", Flags: []cli.Flag{tt.flag}}
			completion := cli.MakeCompletion(t.Context(), root, "fish", []string{"--config", tt.input}, nil)
			var got []string
			for _, suggestion := range completion.Output {
				got = append(got, suggestion.Text)
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("completion = %q, want %q", got, tt.want)
			}
		})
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

func TestRelaxedJSONFlagMarshalOptions(t *testing.T) {
	type config struct {
		Size  uint64        `json:"size"`
		Delay time.Duration `json:"delay"`
	}
	flag := &cli.RelaxedJSONFlag[config]{
		Name: "config", Value: config{Size: 1024, Delay: time.Second},
		Config: cli.RelaxedJSONConfig{Options: []json.Options{
			json.WithMarshalers(json.JoinMarshalers(jsonr.SizeMarshalFunc[uint64](), jsonr.DurationMarshalFunc())),
			json.WithUnmarshalers(json.JoinUnmarshalers(jsonr.SizeUnmarshalFunc[uint64](), jsonr.DurationUnmarshalFunc())),
		}},
	}
	const wantDefault = `{size:1KiB delay:1s}`
	if got := flag.GetValue(); got != wantDefault {
		t.Fatalf("default = %q, want %q", got, wantDefault)
	}
	if help := flag.String(); !strings.Contains(help, wantDefault) {
		t.Fatalf("help = %q, want formatted default %q", help, wantDefault)
	}
	root := &cli.Command{Name: "sand", Writer: io.Discard, ErrWriter: io.Discard, Flags: []cli.Flag{flag}}
	if err := root.Run(t.Context(), []string{"sand", "--config", "size:2Mi delay:250ms"}); err != nil {
		t.Fatal(err)
	}
	if got := flag.Get(); got != (config{Size: 2 << 20, Delay: 250 * time.Millisecond}) {
		t.Fatalf("parsed value = %+v", got)
	}
	if got := flag.GetValue(); got != wantDefault {
		t.Fatalf("default after parsing = %q, want %q", got, wantDefault)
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
		"name:first name:second", "unknown:true", "byName:{main:{host:changed}},enabled:hello",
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
			{[]string{"--config", ""}, []string{"{", "abc:", "def:"}},
			{[]string{"--config", "a"}, []string{"abc", "abc:"}},
			{[]string{"--config", "'a"}, []string{"abc", "abc:"}},
			{[]string{"--config=abc:"}, []string{"abc:", "abc:_str_"}},
			{[]string{"-c", "abc:x"}, []string{"abc:x", "abc:x,"}},
			{[]string{"--config=abc:x,de"}, []string{"abc:x,def", "abc:x,def:"}},
			{[]string{"--config", "def:"}, []string{"def:false", "def:true"}},
			{[]string{"--config", "def:t"}, []string{"def:true", "def:true,"}},
			{[]string{"--config", "unknown"}, []string{"unknown"}},
			{[]string{"--config", "abc:x", "--n"}, []string{"--next"}},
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
		{[]string{"--config", "abc", ":"}, "abc:", "abc:", "        (/abc)\n_str_   (/abc)\n"},
		{[]string{"--config", "def", ":", "t"}, "def:t", "def:", "true    (/def)\ntrue,   (comma /)\n"},
		{[]string{"--config", "=", "def", ":", "t"}, "def:t", "--config=def:", "true    (/def)\ntrue,   (comma /)\n"},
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
