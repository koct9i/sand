package jsonr

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestMakeCompletion(t *testing.T) {
	for _, tt := range []struct{ input, token, pointer, closer string }{
		{``, ``, ``, ``},
		{` `, ``, ``, ``},
		{`{`, ``, "/", "}"},
		{`{a`, "a", "/", "}"},
		{`{a:`, ``, "/a", "}"},
		{`{a:[ `, ``, "/a/0", "]}"},
		{`{a:[0`, "0", "/a/0", "]}"},
		{`{a:[0 `, ``, "/a/1", "]}"},
		{`{a:[0,`, ``, "/a/1", "]}"},
		{`{a:[0 bare`, "bare", "/a/1", "]}"},
		{`{a:[0 bare `, ``, "/a/2", "]}"},
		{`{a:[0 {b`, "b", "/a/1/", "}]}"},
		{`{a:[0 {b:`, ``, "/a/1/b", "}]}"},
		{`{a:[0 {b:true`, `true`, "/a/1/b", "}]}"},
		{`{a:[0 {b:true `, ``, "/a/1/", "}]}"},
		{`{a:[0 {b:true}`, ``, "/a/2", "]}"},
		{`{a:[0 {b:true}]`, ``, "/", "}"},
		{`{a:[0 {b:true}]}`, ``, ``, ``},
		{`{a:1 b`, "b", "/", "}"},
		{`{a:1 a`, "a", "/", "}"},
		{`{a:1 b:`, ``, "/b", "}"},
		{`{a:1,`, ``, "/", "}"},
		{`{'a/b~c':[1 `, ``, "/a~1b~0c/1", "]}"},
		{`{'':`, ``, "/", "}"},
		{`{a:bare`, "bare", "/a", "}"},
		{`{a:0`, "0", "/a", "}"},
		{`{a:'text'`, "text", "/a", "}"},
		{`{a:''`, ``, "/a", "}"},
		{`[''`, ``, "/0", "]"},
		{`{a:'unfinished`, "unfinished", "/a", "'}"},
		{"{a:'one\\\ntwo", "onetwo", "/a", "'}"},
		{"{a:\"one\\\r\ntwo", "onetwo", "/a", `"}`},
		{"{a:`one\\\rtwo", "onetwo", "/a", "`}"},
		{"{a:`unfinished", "unfinished", "/a", "`}"},
		{`{a:'it\'s`, "it's", "/a", "'}"},
		{`{'na`, "na", "/", "'}"},
		{`{a:"it\"s`, `it"s`, "/a", `"}`},
		{`{a:"x\`, `x\`, "/a", `"}`},
		{`{a:"\u12`, `\u12`, "/a", `"}`},
		{`[1e`, "1e", "/0", "]"},
		{`[1e `, ``, "/1", "]"},
		{`[1e/* done */`, ``, "/1", "]"},
		{`[1 -`, "-", "/1", "]"},
		{`[1 - /* done */`, ``, "/2", "]"},
		{`[1 ?`, `?`, "/1", "]"},
		{`{a/b:hello\ world`, "hello world", "/a~1b", "}"},
		{`{a:\true`, "true", "/a", "}"},
		{`{a:bare\`, `bare\`, "/a", "}"},
		{`{a:\u12`, `\u12`, "/a", "}"},
		{`'root`, "root", ``, "'"},
		{`hello`, `hello`, ``, ``},
		{`#tag`, `#tag`, ``, ``},
		{`[#tag`, `#tag`, "/0", "]"},
		{`{a:#tag`, `#tag`, "/a", "}"},
		{`{#tag`, `#tag`, "/", "}"},
		{`{a#b:1`, `1`, "/a#b", "}"},
		{`42`, `42`, ``, ``},
		{`42 `, ``, ``, ``},
		{`true`, `true`, ``, ``},
		{`null`, `null`, ``, ``},
		{`// comment only`, ``, ``, ``},
		{`{a:/* comment */`, ``, "/a", "}"},
		{`[1/* comment */`, ``, "/1", "]"},
		{"[1 // comment\n", ``, "/1", "]"},
		{`[1 2 3 4 5 6 7 8 9 10 `, ``, "/10", "]"},
		{`{a:` + strings.Repeat("x", 8192), strings.Repeat("x", 8192), "/a", "}"},
		{`{a:'` + strings.Repeat("x", 8192), strings.Repeat("x", 8192), "/a", "'}"},
		{`[1` + strings.Repeat(` `, 8192), ``, "/1", "]"},
	} {
		t.Run(tt.input, func(t *testing.T) {
			got := MakeCompletion(NewRelaxedReader(strings.NewReader(tt.input)), nil)
			if got.Token != tt.token || got.Pointer != tt.pointer || got.Closer != tt.closer {
				t.Fatalf("got (%q, %q, %q), want (%q, %q, %q)", got.Token, got.Pointer, got.Closer, tt.token, tt.pointer, tt.closer)
			}
		})
	}
}

func TestMakeCompletionEscapeForShell(t *testing.T) {
	for _, tt := range []struct{ input, token, pointer, closer, source string }{
		{`\{a\:`, ``, "/a", "}", ``},
		{`\{a\:\[0`, "0", "/a/0", "]}", `0`},
		{`\{a\:\{b`, "b", "/a/", "}}", `b`},
		{`\{name\:he`, "he", "/name", "}", `he`},
		{`\{name\:\'it\\\'s`, "it's", "/name", "'}", `\'it\\\'s`},
		{`\{name\:\"a\\\"b`, `a"b`, "/name", `"}`, `\"a\\\"b`},
		{`\{\"na`, `na`, "/", `"}`, `\"na`},
		{`\{name\:\"hello\"`, `hello`, "/name", "}", `\"hello\"`},
		{`\{name\:"a\{b`, `a{b`, "/name", `"}`, `"a\{b`},
	} {
		t.Run(tt.input, func(t *testing.T) {
			reader := NewRelaxedReader(strings.NewReader(tt.input)).EscapeForShell(true)
			got := MakeCompletion(reader, nil)
			start := len(tt.input) - len(tt.source)
			if got.Token != tt.token || got.Pointer != tt.pointer || got.Closer != tt.closer || got.Start != start {
				t.Fatalf("got (%q, %q, %q, %d), want (%q, %q, %q, %d)", got.Token, got.Pointer, got.Closer, got.Start, tt.token, tt.pointer, tt.closer, start)
			}
		})
	}
	reader := NewRelaxedReader(strings.NewReader(`\{a\:1`))
	got := MakeCompletion(reader, nil)
	if got.Token != "{a:1" || got.Pointer != "" || got.Closer != "" {
		t.Fatalf("completion enabled shell escapes without opting in: %#v", got)
	}
}

func TestMakeCompletionValuePosition(t *testing.T) {
	for _, tt := range []struct {
		input string
		value bool
	}{
		{``, true}, {`hello`, true}, {`42`, true}, {`42 `, false},
		{`{`, false}, {`{name`, false}, {`{name `, false},
		{`{name:`, true}, {`{name: /* done */`, true}, {`{name:'partial`, true},
		{`{name:null`, true}, {`{name:null `, false}, {`{name:{}`, false},
		{`{'':`, true}, {`{'':{`, false}, {`{map:{'':`, true},
		{`[`, true}, {`[1`, true}, {`[1 `, true}, {`[1,`, true},
		{`[1 {} `, true}, {`[1 {}]`, false}, {`{name:1}`, false},
	} {
		t.Run(tt.input, func(t *testing.T) {
			got := MakeCompletion(NewRelaxedReader(strings.NewReader(tt.input)), nil)
			if got.Value != tt.value {
				t.Fatalf("value position = %t, want %t", got.Value, tt.value)
			}
		})
	}
}

func TestMakeCompletionStart(t *testing.T) {
	for _, tt := range []struct{ input, source string }{
		{``, ``},
		{" \t\r\n", ``},
		{`{`, ``},
		{`{na`, "na"},
		{`{#tag`, "#tag"},
		{`{name:#tag`, "#tag"},
		{`[#tag`, "#tag"},
		{`{name:`, ``},
		{`{name:""`, `""`},
		{`{name:'it\'s`, `'it\'s`},
		{"{name:'one\\\r\ntwo", "'one\\\r\ntwo"},
		{`{name:"\u0068o`, `"\u0068o`},
		{`{name:"\u0068o"`, `"\u0068o"`},
		{`{name:"x\`, `"x\`},
		{`{'two w`, `'two w`},
		{`{name:"x"en`, "en"},
		{`{name:'x'en`, "en"},
		{`{name:'x'/* done */en`, "en"},
		{`/* 日本語 */{na`, "na"},
		{`{a:[0`, "0"},
		{`{a:[0 `, ``},
		{`{a:[0/* done */`, ``},
		{`[1e `, ``},
		{`[1e/* done */`, ``},
		{`{a:[0,`, ``},
		{`[1 -`, "-"},
		{`[1/* done */2e-`, "2e-"},
		{`{a:/* done */`, ``},
		{"{a:1 // done\n", ``},
		{"{a:1 // done\r", ``},
		{`["# /* //"`, `"# /* //"`},
		{`{name:'x'}`, ``},
		{`{name:'` + strings.Repeat("x", 8192), `'` + strings.Repeat("x", 8192)},
	} {
		t.Run(tt.input, func(t *testing.T) {
			got := MakeCompletion(NewRelaxedReader(strings.NewReader(tt.input)), nil)
			want := len(tt.input) - len(tt.source)
			if got.Start != want {
				t.Fatalf("token offset = %d, want %d for source spelling %q", got.Start, want, tt.source)
			}
		})
	}
	for _, input := range []string{
		`// comment`, `/* unfinished`, `/*/`,
		`{a:1 // comment`, `{a:1 /* unfinished`,
		`{a:1, // comment`, `{a:1, /* unfinished`,
	} {
		t.Run(input, func(t *testing.T) {
			got := MakeCompletion(NewRelaxedReader(strings.NewReader(input)), nil)
			if got.Start != -1 {
				t.Fatalf("token offset inside a comment = %d, want -1", got.Start)
			}
		})
	}
}

func TestMakeCompletionKeys(t *testing.T) {
	for _, tt := range []struct {
		input string
		keys  []string
	}{
		{``, nil},
		{`{`, nil},
		{`{a`, nil},
		{`{"a"`, nil},
		{`{a:`, []string{"a"}},
		{`{a:1`, []string{"a"}},
		{`{a:1 a`, []string{"a"}},
		{`{a:1 b`, []string{"a"}},
		{`{a:1 b:`, []string{"a", "b"}},
		{`{a:1 b:{`, nil},
		{`{a:1 b:{c:2 `, []string{"c"}},
		{`{a:1 b:{c:2} `, []string{"a", "b"}},
		{`{a:1 b:[2 `, nil},
		{`{a:1 b:[{c:2 `, []string{"c"}},
		{`{a:1 b:[{c:2} {d:3 `, []string{"d"}},
		{`{a:1 b:[] `, []string{"a", "b"}},
		{`{"\u0061":1 'two words':2 n`, []string{"a", "two words"}},
		{`{'':1 n`, []string{``}},
		{`{a:1 /* b:2 */ n`, []string{"a"}},
		{"{a:1 // b:2\nn", []string{"a"}},
		{`{a:{x:1} a:{y`, nil},
		{`{a:{x:1} a:{y:2 `, []string{"y"}},
		{`{a:1}`, nil},
		{`[{} `, nil},
		{`[1 {b:2 `, []string{"b"}},
		{`{a:"unfinished`, []string{"a"}},
		{`{'unfinished`, nil},
	} {
		t.Run(tt.input, func(t *testing.T) {
			got := MakeCompletion(NewRelaxedReader(strings.NewReader(tt.input)), nil)
			if !slices.Equal(got.Keys, tt.keys) {
				t.Fatalf("keys = %q, want %q", got.Keys, tt.keys)
			}
		})
	}
}

func TestMakeCompletionWrap(t *testing.T) {
	for _, tt := range []struct {
		name, input string
		wrap        byte
		want        Completion
	}{
		{"unwrapped", `{a:1 b`, 0, Completion{Token: "b", Pointer: "/", Closer: "}", Start: 5, Keys: []string{"a"}}},
		{"empty object", ``, '{', Completion{Pointer: "/", Wrap: '{'}},
		{"detected empty input", ``, '?', Completion{Value: true}},
		{"detected root string", `hello`, '?', Completion{Token: "hello", Value: true}},
		{"detected array values", `1 2`, '?', Completion{Token: "2", Pointer: "/1", Start: 2, Value: true, Wrap: '['}},
		{"explicit array stays unwrapped", `[1`, '?', Completion{Token: "1", Pointer: "/0", Closer: "]", Start: 1, Value: true}},
		{"detected explicit object", `{a:1 b`, '?', Completion{Token: "b", Pointer: "/", Closer: "}", Start: 5, Keys: []string{"a"}}},
		{"detected object value", `a:1`, '?', Completion{Token: "1", Pointer: "/a", Start: 2, Value: true, Keys: []string{"a"}, Wrap: '{'}},
		{"detected nested object", `a:{b:1 `, '?', Completion{Pointer: "/a/", Closer: "}", Start: 7, Keys: []string{"b"}, Wrap: '{'}},
		{"detected escaped object", `a\:1`, '?', Completion{Token: "1", Pointer: "/a", Start: 3, Value: true, Keys: []string{"a"}, Wrap: '{'}},
		{"object prefix", `na`, '{', Completion{Token: `na`, Pointer: "/", Wrap: '{'}},
		{"object value", `a:1`, '{', Completion{Token: "1", Pointer: "/a", Start: 2, Value: true, Keys: []string{"a"}, Wrap: '{'}},
		{"nested object", `a:{b:1 `, '{', Completion{Pointer: "/a/", Closer: "}", Start: 7, Keys: []string{"b"}, Wrap: '{'}},
		{"object wrapping stays unconditional", `{a:1 b`, '{', Completion{Pointer: "/", Start: 1, Wrap: '{'}},
		{"escaped explicit object", `\{a\:1 b`, '?', Completion{Token: "b", Pointer: "/", Closer: "}", Start: 7, Keys: []string{"a"}}},
		{"escaped object value", `a\:1`, '{', Completion{Token: "1", Pointer: "/a", Start: 3, Value: true, Keys: []string{"a"}, Wrap: '{'}},
		{"comment before explicit object", `/* { */ {a:1 b`, '?', Completion{Token: "b", Pointer: "/", Closer: "}", Start: 13, Keys: []string{"a"}}},
		{"comment before implicit object", `/* { */ a:1 b`, '{', Completion{Token: "b", Pointer: "/", Start: 12, Keys: []string{"a"}, Wrap: '{'}},
		{"comment only", `/* done */`, '{', Completion{Pointer: "/", Start: 10, Wrap: '{'}},
		{"active comment", `// note`, '{', Completion{Pointer: "/", Start: -1, Wrap: '{'}},
		{"hash key", `#tag`, '{', Completion{Token: "#tag", Pointer: "/", Wrap: '{'}},
		{"unfinished key", `'na`, '{', Completion{Token: `na`, Pointer: "/", Closer: "'", Wrap: '{'}},
		{"completed object", `{}`, '?', Completion{Start: 2}},
		{"empty array", ``, '[', Completion{Pointer: "/0", Value: true, Wrap: '['}},
		{"array values", `1 2`, '[', Completion{Token: "2", Pointer: "/1", Start: 2, Value: true, Wrap: '['}},
		{"nested array", `[1`, '[', Completion{Token: "1", Pointer: "/0/0", Closer: "]", Start: 1, Value: true, Wrap: '['}},
		{"array wrapping stays unconditional", `[1]`, '[', Completion{Pointer: "/1", Start: 3, Value: true, Wrap: '['}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			reader := NewRelaxedReader(strings.NewReader(tt.input))
			reader.Wrap(tt.wrap).EscapeForShell(true)
			got := MakeCompletion(reader, nil)
			got.canClose = false // Compare the public parser state.
			got.canComma = false
			got.input = ``
			got.scalar = 0
			got.finished = false
			got.rootName = ""
			if len(got.Keys) == 0 {
				got.Keys = nil
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("MakeCompletion = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestCompletionFieldsTags(t *testing.T) {
	type Embedded struct {
		Promoted int `json:"promoted" help:"Embedded field"`
	}
	type Extra struct {
		Enabled bool `json:"enabled" help:"Enable the service"`
	}
	type config struct {
		Embedded
		Extra    Extra  `json:",embed"`
		Override int    `json:"promoted" help:"Direct field"`
		Name     string `json:"name,omitempty" help:"Service name"`
		Count    int    `json:",omitzero"`
		Spaced   string `json:"two words" help:"Quoted name"`
		Reserved string `json:"true" help:"Reserved name"`
		Comma    string `json:"'a,b',omitempty" help:"Comma in name"`
		Ignored  string `json:"-" help:"Hidden"`
		private  string
	}
	want := map[string]string{
		"promoted:":    "Direct field /promoted",
		"enabled:":     "Enable the service /enabled",
		"name:":        "Service name /name",
		"Count:":       "/Count",
		`"two words":`: "Quoted name /two words",
		`"true":`:      "Reserved name /true",
		`"a,b":`:       "Comma in name /a,b",
	}
	for _, s := range []any{config{}, (*config)(nil), reflect.TypeFor[config]()} {
		got := map[string]string{}
		Completion{Pointer: "/"}.Complete(s, got)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%T: got %v, want %v", s, got, want)
		}
		got = map[string]string{"existing": "Keep this entry"}
		Completion{Pointer: "/", Token: "na"}.Complete(s, got)
		if want := map[string]string{"existing": "Keep this entry", "name:": "Service name /name"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("prefix completion = %v, want %v", got, want)
		}
	}
}

func TestCompletionFieldsPointers(t *testing.T) {
	type server struct {
		Host string `json:"host" help:"Server host"`
	}
	type node struct {
		Label string `json:"label" help:"Node label"`
		Next  *node  `json:"next"`
	}
	type config struct {
		Server  *server            `json:"server"`
		Servers []server           `json:"servers"`
		Fixed   [1]server          `json:"fixed"`
		ByName  map[string]*server `json:"byName"`
		Escaped server             `json:"a/b~c"`
		Node    *node              `json:"node"`
	}
	for _, tt := range []struct{ pointer, prefix, completion, description string }{
		{"/server/", "ho", "host", "Server host"},
		{"/servers/3/", "ho", "host", "Server host"},
		{"/fixed/0/", "ho", "host", "Server host"},
		{"/byName/primary/", "ho", "host", "Server host"},
		{"/a~1b~0c/", "ho", "host", "Server host"},
		{"/node/next/next/", "la", "label", "Node label"},
		{"/server/", "missing", "", ""},
		{"/missing/", "", "", ""},
		{"/server", "", "", ""},
		{"/servers/no/", "", "", ""},
		{"/fixed/1/", "", "", ""},
		{"invalid", "", "", ""},
	} {
		t.Run(tt.pointer+tt.prefix, func(t *testing.T) {
			got, want := map[string]string{}, map[string]string{}
			Completion{Pointer: tt.pointer, Token: tt.prefix}.Complete((*config)(nil), got)
			if tt.completion != "" {
				want[tt.completion+":"] = tt.description + " " + tt.pointer + tt.completion
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %v, want %v", got, want)
			}
		})
	}
	for _, s := range []any{nil, 42, []string{}} {
		got := map[string]string{}
		Completion{Pointer: "/"}.Complete(s, got)
		if len(got) != 0 {
			t.Fatalf("non-struct %T completed to %v", s, got)
		}
	}
	Completion{Pointer: "/"}.Complete((*config)(nil), nil)
}

func TestCompletionMapKeys(t *testing.T) {
	type node struct {
		Children map[string]node `json:"children"`
	}
	for _, tt := range []struct {
		input string
		want  map[string]string
	}{
		{`children:{`, map[string]string{"_key_:": "/children/_key_", "}": "close /children/"}},
		{`children:{api`, map[string]string{"api:": "/children/api"}},
		{`children:{api `, map[string]string{":": "/children/api"}},
		{"children:\n\\{a\n", map[string]string{":": "/children/a"}},
		{`children:{'two words' `, map[string]string{":": "/children/two words"}},
		{`children:{'a/b~c' /* done */`, map[string]string{":": "/children/a~1b~0c"}},
		{`children:{'' `, map[string]string{":": "/children/"}},
		{`children:{#tag`, map[string]string{"#tag:": "/children/#tag"}},
		{`children:{api#tag`, map[string]string{"api#tag:": "/children/api#tag"}},
		{`children:{api // unfinished`, map[string]string{}},
		{`children:{api /* unfinished`, map[string]string{}},
		{`children:{'two words`, map[string]string{`"two words":`: "/children/two words"}},
		{`children:{'a/b~c`, map[string]string{`a/b~c:`: "/children/a~1b~0c"}},
		{`children:{_key_:{} `, map[string]string{"}": "close /children/"}},
		{`children:{api:{} api`, map[string]string{}},
		{`children:{api:{children:{`, map[string]string{"_key_:": "/children/api/children/_key_", "}": "close /children/api/children/", "}}}": "close /"}},
	} {
		t.Run(tt.input, func(t *testing.T) {
			reader := NewRelaxedReader(strings.NewReader(tt.input))
			reader.Wrap('{').EscapeForShell(true)
			completion := MakeCompletion(reader, nil)
			got := map[string]string{}
			completion.Complete(node{}, got)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Complete = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCompletionValues(t *testing.T) {
	type config struct {
		Map     map[string]map[string]int `json:"map"`
		Pointer *bool                     `json:"pointer"`
		Servers [1]map[string]string      `json:"servers"`
		Slice   []bool                    `json:"slice"`
		Escaped bool                      `json:"a/b~c"`
		Empty   int                       `json:"''"`
	}
	for _, tt := range []struct {
		name, pointer, prefix string
		root                  any
		want                  []string
	}{
		{name: "map field", root: config{}, pointer: "/map", want: []string{"{", "null"}},
		{name: "nested map", root: (*config)(nil), pointer: "/map/primary", want: []string{"{", "null"}},
		{name: "empty map key", root: reflect.TypeFor[config](), pointer: "/map/", want: []string{"{", "null"}},
		{name: "pointer", root: config{}, pointer: "/pointer", want: []string{"true", "false", "null"}},
		{name: "array", root: config{}, pointer: "/servers", want: []string{"["}},
		{name: "array element", root: config{}, pointer: "/servers/0", want: []string{"{", "null"}},
		{name: "slice", root: config{}, pointer: "/slice", want: []string{"[", "null"}},
		{name: "slice element", root: config{}, pointer: "/slice/3", want: []string{"true", "false"}},
		{name: "escaped name", root: config{}, pointer: "/a~1b~0c", want: []string{"true", "false"}},
		{name: "empty field name", root: config{}, pointer: "/", want: []string{"", "0"}},
		{name: "empty struct", root: struct{}{}, want: []string{"{", "{}"}},
		{name: "root map", root: map[int]string{}, want: []string{"{", "null"}},
		{name: "boolean prefix", root: true, prefix: "t", want: []string{"true"}},
		{name: "null prefix", root: config{}, pointer: "/map", prefix: "nu", want: []string{"null"}},
		{name: "string", root: "", want: []string{"", "_str_"}},
		{name: "string prefix", root: "", prefix: "hello", want: []string{"hello"}},
		{name: "string pointer", root: (*string)(nil), want: []string{"", "_str_", "null"}},
		{name: "integer", root: 0, want: []string{"", "0"}},
		{name: "unsigned", root: uint64(0), want: []string{"", "0"}},
		{name: "float", root: float32(0), want: []string{"", "0"}},
		{name: "bytes", root: []byte{}, want: []string{`""`, "null"}},
		{name: "byte array", root: [4]byte{}, want: []string{`"`}},
		{name: "empty byte array", root: [0]byte{}, want: []string{`""`}},
		{name: "text value", root: time.Time{}, want: []string{`"`}},
		{name: "text pointer", root: (*time.Time)(nil), want: []string{`"`, "null"}},
		{name: "any", root: reflect.TypeFor[any](), want: []string{"{", "[", "true", "false", `""`, "0", "null"}},
		{name: "unsupported", root: make(chan int)},
		{name: "nil"},
		{name: "unknown field", root: config{}, pointer: "/missing"},
		{name: "array bounds", root: config{}, pointer: "/servers/1"},
		{name: "noncanonical index", root: config{}, pointer: "/slice/01"},
		{name: "invalid pointer", root: config{}, pointer: "invalid"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, want := map[string]string{"existing": "Keep this entry"}, map[string]string{"existing": "Keep this entry"}
			for _, value := range tt.want {
				want[value] = tt.pointer
				if value == "{}" {
					want[value] = "close " + tt.pointer + "/"
				}
			}
			completion := Completion{Pointer: tt.pointer, Token: tt.prefix, Value: true}
			completion.Complete(tt.root, got)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("Complete = %v, want %v", got, want)
			}
			completion.Complete(tt.root, nil)
		})
	}
}

func TestCompletionValuesStruct(t *testing.T) {
	type server struct {
		Host   string `json:"host" help:"Server host"`
		True   string `json:"true"`
		Hidden string `json:"-"`
	}
	type config struct {
		Server  *server           `json:"server"`
		Servers []server          `json:"servers"`
		ByName  map[string]server `json:"by_name"`
	}
	for _, tt := range []struct {
		name, pointer, prefix string
		root                  any
		nullable              bool
	}{
		{name: "root", root: server{}},
		{name: "root pointer", root: (*server)(nil), nullable: true},
		{name: "nested pointer", root: reflect.TypeFor[config](), pointer: "/server", nullable: true},
		{name: "slice element", root: config{}, pointer: "/servers/0"},
		{name: "map value", root: config{}, pointer: "/by_name/primary"},
		{name: "field prefix", root: server{}, prefix: "{ho"},
		{name: "null prefix", root: (*server)(nil), prefix: "nu", nullable: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			want := map[string]string{"{": tt.pointer, "{}": "close " + tt.pointer + "/", "{host:": "Server host " + tt.pointer + "/host", `{"true":`: tt.pointer + "/true"}
			if tt.nullable {
				want["null"] = tt.pointer
			}
			for candidate := range want {
				if !strings.HasPrefix(candidate, tt.prefix) {
					delete(want, candidate)
				}
			}
			got := map[string]string{}
			Completion{Pointer: tt.pointer, Token: tt.prefix, Value: true}.Complete(tt.root, got)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("Complete = %v, want %v", got, want)
			}
		})
	}
}

func TestCompletionComplete(t *testing.T) {
	type config struct {
		Enabled bool `json:"enabled" help:"Enable service"`
	}
	for _, tt := range []struct {
		input string
		want  map[string]string
	}{
		{"", map[string]string{"{": "open /", "enabled:": "Enable service /enabled"}},
		{"en", map[string]string{"enabled:": "Enable service /enabled"}},
		{"enabled ", map[string]string{":": "/enabled"}},
		{"enabled:", map[string]string{"true": "Enable service /enabled", "false": "Enable service /enabled"}},
		{"{", map[string]string{"enabled:": "Enable service /enabled", "}": "close /"}},
		{"{enabled:", map[string]string{"true": "Enable service /enabled", "false": "Enable service /enabled"}},
		{"{enabled:t", map[string]string{"true": "Enable service /enabled"}},
		{"{enabled:true", map[string]string{"true": "Enable service /enabled"}},
		{"{enabled:true ", map[string]string{"}": "close /"}},
		{"{enabled:true}", map[string]string{"": ""}},
		{"{/* unfinished", map[string]string{}},
	} {
		t.Run(tt.input, func(t *testing.T) {
			reader := NewRelaxedReader(strings.NewReader(tt.input))
			reader.Wrap('?')
			completion := MakeCompletion(reader, nil)
			got := map[string]string{}
			completion.Complete(config{}, got)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Complete = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCompletionObjectPrefixRequiresAutoWrap(t *testing.T) {
	type config struct {
		Child bool `json:"child"`
	}
	for _, tt := range []struct {
		name string
		wrap byte
		want map[string]string
	}{
		{"default", 0, map[string]string{}},
		{"auto", '?', map[string]string{"child:": "/child"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			reader := NewRelaxedReader(strings.NewReader("ch"))
			reader.Wrap(tt.wrap)
			completion := MakeCompletion(reader, nil)
			got := map[string]string{}
			completion.Complete(config{}, got)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Complete = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCompletionFinishAndClosers(t *testing.T) {
	type server struct {
		Host  string `json:"host"`
		Ports []int  `json:"ports"`
	}
	type config struct {
		Name    string   `json:"name"`
		Enabled bool     `json:"enabled"`
		Ports   []int    `json:"ports"`
		Server  server   `json:"server"`
		Servers []server `json:"servers"`
	}
	for _, tt := range []struct {
		name, input string
		wrap        byte
		root        any
		opts        []json.Options
		want        map[string]string
	}{
		{name: "finished object", input: "server:{host:a}", wrap: '{', want: map[string]string{"": ""}},
		{name: "finished array", input: "ports:[]", wrap: '{', want: map[string]string{"": ""}},
		{name: "finished document", input: "{}", want: map[string]string{"": ""}},
		{name: "finished nested object", input: "servers:[{}", wrap: '{', want: map[string]string{"": "", "]": "close /servers/"}},
		{name: "finished nested array", input: "server:{ports:[]", wrap: '{', want: map[string]string{"": "", "}": "close /server/"}},
		{name: "string prefix", input: "name:'hel", wrap: '{', want: map[string]string{"hel": "/name"}},
		{name: "escaped string prefix", input: "name:'\\u0061", wrap: '{', want: map[string]string{"a": "/name"}},
		{name: "nested value prefix", input: "server:{host:a", wrap: '{', want: map[string]string{"a": "/server/host"}},
		{name: "after trivia", input: "ports:[1 /* done */", wrap: '{', want: map[string]string{"": "/ports/1", "0": "/ports/1", "]": "close /ports/"}},
		{name: "wrong value prefix", input: "{enabled:hello", want: map[string]string{}},
		{name: "unfinished number prefix", input: "{ports:[-", want: map[string]string{"-": "/ports/0"}},
		{name: "missing value", input: "{enabled:", want: map[string]string{"true": "/enabled", "false": "/enabled"}},
		{name: "unfinished key", input: "{name", want: map[string]string{"name:": "/name"}},
		{name: "key missing colon", input: "{name ", want: map[string]string{":": "/name"}},
		{name: "wrapped key missing colon", input: "name\n", wrap: '{', want: map[string]string{":": "/name"}},
		{name: "unknown value prefix", input: "{unknown:1", want: map[string]string{}},
		{name: "semantic options do not restrict closers", input: "{unknown:1 ", root: struct{}{}, opts: []json.Options{json.RejectUnknownMembers(true)}, want: map[string]string{"}": "close /"}},
		{name: "duplicates allowed by default", input: "{name:a name:b", want: map[string]string{"b": "/name"}},
		{name: "duplicates allowed", input: "{name:a name:b", opts: []json.Options{jsontext.AllowDuplicateNames(true)}, want: map[string]string{"b": "/name"}},
		{name: "array wrapping", input: "[1", wrap: '[', root: reflect.TypeFor[[][]int](), want: map[string]string{"1": "/0/0"}},
		{name: "pointer root", input: "name:'hel", wrap: '{', root: (*config)(nil), want: map[string]string{"hel": "/name"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			reader := NewRelaxedReader(strings.NewReader(tt.input))
			reader.Wrap(tt.wrap)
			completion := MakeCompletion(reader, json.JoinOptions(tt.opts...))
			root := tt.root
			if root == nil {
				root = config{}
			}
			got := map[string]string{}
			completion.Complete(root, got)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Complete = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCompletionValueNotes(t *testing.T) {
	type service struct {
		Enabled bool `json:"enabled" help:"Enable the service"`
	}
	type config struct {
		Nested   service            `json:"nested"`
		Children map[string]service `json:"children" help:"Named services"`
		Ports    []int              `json:"ports" help:"Listening ports"`
	}
	for _, tt := range []struct{ pointer, candidate, note string }{
		{"/nested/enabled", "true", "Enable the service /nested/enabled"},
		{"/children/api", "{", "Named services /children/api"},
		{"/children/api", "{}", "close /children/api/"},
		{"/children/api/enabled", "false", "Enable the service /children/api/enabled"},
		{"/ports/0", "0", "Listening ports /ports/0"},
	} {
		t.Run(tt.pointer, func(t *testing.T) {
			completion := Completion{Pointer: tt.pointer, Value: true}
			results := map[string]string{}
			completion.Complete(config{}, results)
			if note, found := results[tt.candidate]; !found || note != tt.note {
				t.Fatalf("candidate %q: note %q, found %t; want %q", tt.candidate, note, found, tt.note)
			}
		})
	}
}

func TestCompletionSuggestComma(t *testing.T) {
	type config struct {
		ABC string `json:"abc"`
		Def bool   `json:"def"`
	}
	type values struct {
		Numbers []float64      `json:"numbers"`
		Bytes   []byte         `json:"bytes"`
		When    time.Time      `json:"when"`
		Pointer *string        `json:"pointer"`
		Any     any            `json:"any"`
		Server  config         `json:"server"`
		Named   map[string]int `json:"named"`
	}
	type names struct {
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
	}
	for _, tt := range []struct {
		input string
		wrap  byte
		root  any
		want  []string
	}{
		{input: "{", want: []string{"{abc:", "{def:", "{}"}},
		{input: "a", wrap: '?', want: []string{"abc", "abc:"}},
		{input: "'a", wrap: '?', want: []string{"abc", "abc:"}},
		{input: "abc ", wrap: '?', want: []string{"abc :"}},
		{input: "abc:x", wrap: '?', want: []string{"abc:x", "abc:x,"}},
		{input: "def:t", wrap: '?', want: []string{"def:true", "def:true,"}},
		{input: "", wrap: '?', want: []string{"{", "abc:", "def:"}},
		{input: "", wrap: '{', want: []string{"abc:", "def:"}},
		{input: " /* ready */ ", wrap: '{', want: []string{" /* ready */ abc:", " /* ready */ def:"}},
		{input: "{na", root: names{}, want: []string{"{name:", "{namespace:"}},
		{input: "{a", want: []string{"{abc", "{abc:"}},
		{input: "{'a", want: []string{"{abc", "{abc:"}},
		{input: "{abc", want: []string{"{abc", "{abc:"}},
		{input: "{unknown", want: []string{"{unknown"}},
		{input: "{abc:", want: []string{"{abc:", "{abc:_str_"}},
		{input: "{abc:x", want: []string{"{abc:x", "{abc:x,", "{abc:x}"}},
		{input: "{abc:x,", want: []string{"{abc:x,def", "{abc:x,def:", "{abc:x,}"}},
		{input: "{abc ", want: []string{"{abc :"}},
		{input: "{def:", want: []string{"{def:false", "{def:true"}},
		{input: "{def:t", want: []string{"{def:true", "{def:true,", "{def:true}"}},
		{input: "{def:true", want: []string{"{def:true", "{def:true,", "{def:true}"}},
		{input: "{abc:x}", want: []string{"{abc:x}"}},
		{input: "abc:x", wrap: '{', want: []string{"abc:x", "abc:x,"}},
		{input: "{abc:'two words'", want: []string{"{abc:'two words'", "{abc:'two words',", "{abc:'two words'}"}},
		{input: "{abc:'two w", want: []string{`{abc:"two w"`, `{abc:"two w",`, `{abc:"two w"}`}},
		{input: "{abc:`two w", want: []string{`{abc:"two w"`, `{abc:"two w",`, `{abc:"two w"}`}},
		{input: `{abc:"\u0078"`, want: []string{`{abc:"\u0078"`, `{abc:"\u0078",`, `{abc:"\u0078"}`}},
		{input: `\{abc\:x`, want: []string{`\{abc\:x`, `\{abc\:x,`, `\{abc\:x}`}},
		{input: `\{abc\:\"a\\\"b\"`, want: []string{`\{abc\:\"a\\\"b\"`, `\{abc\:\"a\\\"b\",`, `\{abc\:\"a\\\"b\"}`}},
		{input: `\{abc\:\'it\\\'s\'`, want: []string{`\{abc\:\'it\\\'s\'`, `\{abc\:\'it\\\'s\',`, `\{abc\:\'it\\\'s\'}`}},
		{input: "", root: 0, want: []string{"", "0"}},
		{input: "", root: uint(0), want: []string{"", "0"}},
		{input: "", root: 0.0, want: []string{"", "0"}},
		{input: "{numbers:[", root: values{}, want: []string{"{numbers:[", "{numbers:[0", "{numbers:[]", "{numbers:[]}"}},
		{input: "{numbers:[1.00e+02", root: values{}, want: []string{"{numbers:[1.00e+02", "{numbers:[1.00e+02,", "{numbers:[1.00e+02]", "{numbers:[1.00e+02]}"}},
		{input: "{numbers:[1e", root: values{}, want: []string{"{numbers:[1e"}},
		{input: "{numbers:[1,", root: values{}, want: []string{"{numbers:[1,", "{numbers:[1,0", "{numbers:[1,]", "{numbers:[1,]}"}},
		{input: "{bytes:", root: values{}, want: []string{`{bytes:""`, "{bytes:null"}},
		{input: "{bytes:null", root: values{}, want: []string{"{bytes:null", "{bytes:null,", "{bytes:null}"}},
		{input: `{bytes:""`, root: values{}, want: []string{`{bytes:""`, `{bytes:"",`, `{bytes:""}`, "{bytes:null"}},
		{input: `{when:"2026-11-29T00:00:00Z"`, root: values{}, want: []string{`{when:"2026-11-29T00:00:00Z",`, `{when:"2026-11-29T00:00:00Z"}`}},
		{input: "{pointer:null", root: values{}, want: []string{"{pointer:null", "{pointer:null,", "{pointer:null}"}},
		{input: "{any:x", root: values{}, want: []string{"{any:x,", "{any:x}"}},
		{input: "{server:{abc:x}", root: values{}, want: []string{"{server:{abc:x},", "{server:{abc:x}}"}},
		{input: "{named:{", root: values{}, want: []string{"{named:{_key_", "{named:{_key_:", "{named:{}", "{named:{}}"}},
		{input: "{named:{entry", root: values{}, want: []string{"{named:{entry", "{named:{entry:"}},
		{input: "1", root: 0, want: []string{"1"}},
		{input: "1", wrap: '{', root: 0, want: []string{"1"}},
		{input: "1", wrap: '[', root: []int{}, want: []string{"1", "1,"}},
	} {
		t.Run(tt.input, func(t *testing.T) {
			reader := NewRelaxedReader(strings.NewReader(tt.input))
			reader.Wrap(tt.wrap).EscapeForShell(true)
			completion := MakeCompletion(reader, nil)
			completion.SuggestComma = true
			root := tt.root
			if root == nil {
				root = config{}
			}
			completions := map[string]string{}
			completion.Complete(root, completions)
			var got []string
			for replacement, note := range completions {
				input := tt.input[:completion.Start] + replacement
				got = append(got, input)
				kind, _, _ := strings.Cut(note, " ")
				if kind == "comma" || kind == "close" {
					closer := strings.TrimLeft(completion.Closer, "\"'`")
					if kind == "comma" {
						input += closer
					} else if !strings.HasSuffix(replacement, closer) {
						input += closer[1:] // Finish the parents after closing just the innermost container.
					}
					reader := NewRelaxedReader(strings.NewReader(input))
					reader.Wrap(tt.wrap)
					reader.EscapeForShell(true)
					var value any
					if err := json.UnmarshalRead(reader, &value); err != nil {
						t.Errorf("%s produces invalid JSON %q: %v", note, input, err)
					}
				}
			}
			slices.Sort(got)
			want := slices.Sorted(slices.Values(tt.want))
			if !slices.Equal(got, want) {
				t.Fatalf("completions = %q, want %q", got, want)
			}
		})
	}
}

func TestCompletionPunctuationNotes(t *testing.T) {
	type node struct {
		Enabled bool     `json:"enabled"`
		Items   []bool   `json:"items"`
		Tags    []string `json:"tags"`
		Server  struct {
			Port int `json:"port"`
		} `json:"server"`
		Children map[string]node `json:"children"`
	}
	for _, tt := range []struct {
		input string
		wrap  byte
		want  map[string]string
	}{
		{"{", 0, map[string]string{"}": "close /"}},
		{"{enabled:true", 0, map[string]string{"true,": "comma /", "true}": "close /"}},
		{"{enabled:true,", 0, map[string]string{"}": "close /"}},
		{"{server:{port:0", 0, map[string]string{"0,": "comma /server/", "0}": "close /server/", "0}}": "close /"}},
		{"{tags:[a", 0, map[string]string{"a,": "comma /tags/", "a]": "close /tags/", "a]}": "close /"}},
		{"{items:[true", 0, map[string]string{"true,": "comma /items/", "true]": "close /items/", "true]}": "close /"}},
		{"{items:[true,", 0, map[string]string{"]": "close /items/", "]}": "close /"}},
		{"{children:{'a/b~c':{enabled:true", 0, map[string]string{
			"true,": "comma /children/a~1b~0c/", "true}": "close /children/a~1b~0c/", "true}}}": "close /",
		}},
		{"{tags:['two words", 0, map[string]string{`"two words",`: "comma /tags/", `"two words"]`: "close /tags/", `"two words"]}`: "close /"}},
		{"enabled:true", '{', map[string]string{"true,": "comma /"}},
		{"items:[true", '{', map[string]string{"true,": "comma /items/", "true]": "close /items/"}},
	} {
		t.Run(tt.input, func(t *testing.T) {
			reader := NewRelaxedReader(strings.NewReader(tt.input))
			reader.Wrap(tt.wrap)
			completion := MakeCompletion(reader, nil)
			completion.SuggestComma = true
			results := map[string]string{}
			completion.Complete(node{}, results)
			got := map[string]string{}
			for text, note := range results {
				kind, _, _ := strings.Cut(note, " ")
				if kind == "comma" || kind == "close" {
					got[text] = note
				}
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("punctuation notes = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCompletionCloserBoundaries(t *testing.T) {
	for _, tt := range []struct {
		input string
		wrap  byte
		opts  []jsontext.Options
		want  string
	}{
		{input: `{`, want: `}`},
		{input: `[`, want: `]`},
		{input: `{a:1 `, want: `}`},
		{input: `{a   `},
		{input: `{a:`},
		{input: `{a: /* done */`},
		{input: `[1 `, want: `]`},
		{input: `[   `, want: `]`},
		{input: `[1e `, want: `]`},
		{input: `[1e/* done */`, want: `]`},
		{input: `[1,`, want: `]`},
		{input: `{a:1,`, want: `}`},
		{input: `[,`},
		{input: `{,`},
		{input: `[1,,`},
		{input: `{a:1,,`},
		{input: `[1:`},
		{input: `[?`},
		{input: `{a:[{`, want: `}]}`},
		{input: `{a:[{b:1 `, want: `}]}`},
		{input: `{a:[{b   `},
		{input: `{a:[{b:`},
		{input: `{a:[{} `, want: `]}`},
		{input: `{a:[{}]`, want: `}`},
		{input: `'`},
		{input: `"root`},
		{input: `{a:'`},
		{input: `{a:['x`},
		{input: `{a:['\u0061`},
		{input: `{a:"\u0061"`},
		{input: `{a:'it\'s'`},
		{input: `{a:'a"b`},
		{input: `{a:1.00e+02`},
		{input: `{a:t`},
		{input: `{a:true`},
		{input: `{a:"}"`},
		{input: `{a:"\u0061" `, want: `}`},
		{input: `{a:true `, want: `}`},
		{input: "{a:true\n", want: `}`},
		{input: "{a:true\t", want: `}`},
		{input: `{a:[true `, want: `]}`},
		{input: `{a:[true]`, want: `}`},
		{input: `{a:[{}`, want: `]}`},
		{input: `{a:['\u12`},
		{input: `{a:['x\`},
		{input: `{a:['x\'`},
		{input: `{'name`},
		{input: `[1 /* unfinished`},
		{input: `[1 // comment`},
		{input: "[1 // comment\n", want: `]`},
		{input: `a:1`, wrap: '{'},
		{input: `[   `, wrap: '{'},
		{input: `a:[{b:1 `, wrap: '{', want: `}]`},
		{input: `{a:1 a:2 `, want: `}`},
		{input: `{a:1 a:2 `, opts: []jsontext.Options{jsontext.AllowDuplicateNames(false)}},
	} {
		t.Run(tt.input, func(t *testing.T) {
			reader := NewRelaxedReader(strings.NewReader(tt.input))
			reader.Wrap(tt.wrap)
			completion := MakeCompletion(reader, json.JoinOptions(tt.opts...))
			completions := map[string]string{}
			completion.Complete(reflect.TypeFor[any](), completions)
			var got []string
			for replacement, note := range completions {
				kind, _, _ := strings.Cut(note, " ")
				if kind == "close" {
					got = append(got, replacement)
				}
			}
			var want []string
			if tt.want != "" {
				want = []string{tt.want[:1]}
				if len(tt.want) > 1 {
					want = append(want, tt.want)
				}
			}
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Fatalf("closers = %q, want %q", got, want)
			}
		})
	}
}

func FuzzMakeCompletion(f *testing.F) {
	for _, seed := range []string{
		``, "0", `{a:[0 `, `{'a/b~c': ['partial`, `{"a":"\u12`, `[1 2e-`, `{a:1 a`, `[1 ?`,
		`{name:"x"en`, `{name:'x'/* done */en`, `{a:1 // comment`, `{a:1, /* unfinished`,
		`#tag`, `[#tag`, `{#tag:#value`,
		`{a:1 `, `{a   `, `[1e `, `[   `, `{a:[{b:1 `, `{a:['x\'`, `{a:1 a:2 `,
		`\{a\:1`, `a\:\{b\:true`, `\[1\,\{a\:2`, `\{a\:\[\]`,
		`\{name\:\"a\\\"b`, `\{name\:\'it\\\'s`, `\{name\:\"hello\"`,
		"{a:`unfinished", "{a:`two words`",
		"{a:'one\\\ntwo", "{a:\"one\\\r\ntwo\"",
		`{a/b:hello\ world`, `{a:\true`, `{a:bare\`, `{a:\u12`,
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, input []byte) {
		original := bytes.Clone(input)
		for _, wrap := range []byte{0, '?', '{', '['} {
			reader := NewRelaxedReader(bytes.NewReader(input))
			reader.Wrap(wrap).EscapeForShell(true)
			got := MakeCompletion(reader, nil)
			if !jsontext.Pointer(got.Pointer).IsValid() {
				t.Fatalf("wrap %q: invalid completion pointer %q for %q", wrap, got.Pointer, input)
			}
			if got.Start < -1 || got.Start > len(input) {
				t.Fatalf("wrap %q: invalid token offset %d for %q", wrap, got.Start, input)
			}
			for _, suggestComma := range []bool{false, true} {
				got.SuggestComma = suggestComma
				completions := map[string]string{}
				got.Complete(reflect.TypeFor[any](), completions)
				if suggestComma && got.Start >= 0 && reader.inOffset == int64(len(input)) {
					if len(completions) == 0 {
						t.Fatalf("wrap %q: completion has no matches or input fallback for %q", wrap, input)
					}
				}
				for replacement, note := range completions {
					kind, _, _ := strings.Cut(note, " ")
					if kind != "close" && kind != "comma" {
						continue
					}
					if !suggestComma && (got.Start != len(input) || got.Closer == "" || replacement != got.Closer && replacement != got.Closer[:1]) {
						t.Fatalf("wrap %q: closer %q replaces active token at %d in %q", wrap, replacement, got.Start, input)
					}
					completed := append(bytes.Clone(input[:got.Start]), replacement...)
					closer := strings.TrimLeft(got.Closer, "\"'`")
					if kind == "comma" {
						completed = append(completed, closer...)
					} else if !strings.HasSuffix(replacement, closer) {
						completed = append(completed, closer[1:]...)
					}
					reader := NewRelaxedReader(bytes.NewReader(completed))
					reader.Wrap(got.Wrap)
					reader.EscapeForShell(true)
					if err := json.UnmarshalRead(reader, new(jsontext.Value), jsontext.AllowDuplicateNames(true)); err != nil {
						t.Fatalf("wrap %q: %s %q for %q is invalid: %v", wrap, note, replacement, input, err)
					}
				}
			}
		}
		if !bytes.Equal(input, original) {
			t.Fatal("MakeCompletion modified the input")
		}
	})
}
