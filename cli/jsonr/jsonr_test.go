package jsonr

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"
)

func TestUnmarshalRelaxed(t *testing.T) {
	tests := []struct {
		name, input, strict string
	}{
		{"standard", `{"a":[true,false,null,-1.25e+3],"b":{}}`, `{"a":[true,false,null,-1250],"b":{}}`},
		{"comments", "// config\n{/* block */ a: 1, // line\n b: 2 // line\r}", `{"a":1,"b":2}`},
		{"trailing commas", `{a:[1,2,/*done*/],b:{c:3,},}`, `{"a":[1,2],"b":{"c":3}}`},
		{"optional array commas", `[1 2,true false null bare 'x'"y" [] {} [3 4]]`, `[1,2,true,false,null,"bare","x","y",[],{},[3,4]]`},
		{"optional object commas", `{a:1 b:[true false] c:{x:bare y:'text'} d:[] e:{} f:null}`, `{"a":1,"b":[true,false],"c":{"x":"bare","y":"text"},"d":[],"e":{},"f":null}`},
		{"adjacent containers", `[{}[]{a:1}{b:2}[1][2]]`, `[{},[],{"a":1},{"b":2},[1],[2]]`},
		{"escaped punctuation", `[a\,b a\:b \{ \} \[ \] \: \,]`, `["a,b","a:b","{","}","[","]",":",","]`},
		{"escapes inside strings", `["\\:" '\\{' "\\}" '\\[' "\\]"]`, `["\\:","\\{","\\}","\\[","\\]"]`},
		{"comments replacing commas", "[1/*comment*/2 //line\n3 //line\n4]", `[1,2,3,4]`},
		{"comments split bare tokens", `[tr/*comment*/ue 1/*comment*/e2]`, `["tr","ue",1,"e2"]`},
		{"mixed separators", `{a:[1,2 3,] b:4,c:5}`, `{"a":[1,2,3],"b":4,"c":5}`},
		{"quotes", `{'a':'it\'s "fine"', b:'\\\n\t\b\f\r\/\u0041',}`, `{"a":"it's \"fine\"","b":"\\\n\t\b\f\r/A"}`},
		{"backtick quotes", "{`a b`:`it's \"quoted\"`}", `{"a b":"it's \"quoted\""}`},
		{"escaped backtick", "`a\\`b`", "\"a`b\""},
		{"adjacent quote styles", "['a'`b`\"c\"]", `["a","b","c"]`},
		{"multiline double quotes", "\"one\\\ntwo\"", `"onetwo"`},
		{"multiline single quotes", "'one\\\ntwo'", `"onetwo"`},
		{"multiline backtick quotes", "`one\\\ntwo`", `"onetwo"`},
		{"multiline CR", "'one\\\rtwo'", `"onetwo"`},
		{"multiline CRLF", "\"one\\\r\ntwo\"", `"onetwo"`},
		{"multiline whitespace", "\"one \\\n  two\"", `"one   two"`},
		{"consecutive line continuations", "\"one\\\n\\\r\n\\\rtwo\"", `"onetwo"`},
		{"multiline quoted content", "'it\\'s\\\n \"fine\"'", `"it's \"fine\""`},
		{"multiline key and value", "{'a\\\nb':\"c\\\nd\"}", `{"ab":"cd"}`},
		{"backslash before continuation", "\"a" + strings.Repeat("\\", 3) + "\nb\"", `"a\\b"`},
		{"identifiers", `{_a:1,$b2:2,'true':3,'null':4,'false':5}`, `{"_a":1,"$b2":2,"true":3,"null":4,"false":5}`},
		{"bare values", `{mode:fast,nested:[on,off,true,false,null,-12,3.5e2],}`, `{"mode":"fast","nested":["on","off",true,false,null,-12,350]}`},
		{"digit-prefixed strings", `{timeout:1s size:1Mi values:[10ms 1h30m 0x10] 1Mi:unit}`, `{"timeout":"1s","size":"1Mi","values":["10ms","1h30m","0x10"],"1Mi":"unit"}`},
		{"bare dots and hyphens", `{a-b:foo.bar timeout:1.5s size:-1.5Mi positive:+1Mi small:.5s exponent:1e-3s}`, `{"a-b":"foo.bar","timeout":"1.5s","size":"-1.5Mi","positive":"+1Mi","small":".5s","exponent":"1e-3s"}`},
		{"bare punctuation", `[a/b / /a a/ a+b user@example ! ? @ & * = > < ^ ~ | % ; a(b) 1/2]`, `["a/b","/","/a","a/","a+b","user@example","!","?","@","&","*","=",">","<","^","~","|","%",";","a(b)","1/2"]`},
		{"bare hashes", `[# #tag a#b 1#tag true#tag null#tag]`, `["#","#tag","a#b","1#tag","true#tag","null#tag"]`},
		{"hashes do not start comments", "[1 # comment\n2]", `[1,"#","comment",2]`},
		{"hashes in keys", `{#:1 #tag:2 a#b:3}`, `{"#":1,"#tag":2,"a#b":3}`},
		{"punctuation in keys", `{a/b:foo+bar user@example:! ?:* +name:value -name:other .name:last}`, `{"a/b":"foo+bar","user@example":"!","?":"*","+name":"value","-name":"other",".name":"last"}`},
		{"escaped spaces and keys", `{a\ b:hello\ world a\:b:c\,d}`, `{"a b":"hello world","a:b":"c,d"}`},
		{"escaped quotes", "[a\\\"b a\\'b a\\`b]", "[\"a\\\"b\",\"a'b\",\"a`b\"]"},
		{"escaped backslashes", `[a\\b \\]`, `["a\\b","\\"]`},
		{"escapes force string type", `[\true fa\lse \null \123 1\2 1\e3 \+1 \.5]`, `["true","false","null","123","12","1e3","+1",".5"]`},
		{"bare escapes are literal", `[\q \n \t \r \b \f \x41]`, `["q","n","t","r","b","f","x41"]`},
		{"bare unicode escapes", `[\u0061 a\u0062 \u0031 \u0074rue \uD834\uDD1E \uD83D\uDE00 \u005c \u0022 \u002f\u002f]`, `["a","ab","1","true","\uD834\uDD1E","\uD83D\uDE00","\\","\"","//"]`},
		{"bare unicode", "{\u00e9:\u65e5\u672c\u8a9e}", `{"\u00e9":"\u65e5\u672c\u8a9e"}`},
		{"escaped controls", "[a\\\tb a\\\nb a\\\rb a\\\x00b]", `["a\tb","a\nb","a\rb","a\u0000b"]`},
		{"escaped comment starters", `[a\/b a\//b a/\/b a/\*b \#tag]`, `["a/b","a//b","a//b","a/*b","#tag"]`},
		{"slashes beside comments", "[a/b/* note */c/d a/ // note\n /b]", `["a/b","c/d","a/","/b"]`},
		{"escaped reserved keys", `{\true:1 \null:2 \123:3 a\u0062:4}`, `{"true":1,"null":2,"123":3,"ab":4}`},
		{"reserved keyword keys", `{true:false false:true null:null}`, `{"true":false,"false":true,"null":null}`},
		{"numeric keys preserve spelling", `{123:0 -0:1 1.50:2 1e+3:3}`, `{"123":0,"-0":1,"1.50":2,"1e+3":3}`},
		{"relaxed numeric keys", `{+1:0 .5:1 01:2 -.5:3 +.5:4 .5e-2:5 +01.5e+2:6 00e1:7}`, `{"+1":0,".5":1,"01":2,"-.5":3,"+.5":4,".5e-2":5,"+01.5e+2":6,"00e1":7}`},
		{"reserved keys with trivia", "{true /* key */ :false 123 // key\n :[null 1]}", `{"true":false,"123":[null,1]}`},
		{"nested reserved keys", `{true:{false:[{null:true 123:false}]} 0:[]}`, `{"true":{"false":[{"null":true,"123":false}]},"0":[]}`},
		{"reserved values with trivia", `[true /* value */ false null 123 1.5 1e3]`, `[true,false,null,123,1.5,1000]`},
		{"root duration string", `1s`, `"1s"`},
		{"root size string", `1Mi`, `"1Mi"`},
		{"numeric tokens", `[0 12 -12 1.5 1e3 1E3 1e+3 1e-3]`, `[0,12,-12,1.5,1000,1000,1000,0.001]`},
		{"non-number simple-values", `[+ - . +. -. 1. -1. 1e 1E 1e+ 1e- 1ee2 1+2 1-2 1..2 --1 ++1 1.2.3 .e1 +e1 1.e2 1e.2]`, `["+","-",".","+.","-.","1.","-1.","1e","1E","1e+","1e-","1ee2","1+2","1-2","1..2","--1","++1","1.2.3",".e1","+e1","1.e2","1e.2"]`},
		{"non-number simple-keys", `{1e:1 1+2:2 -:3 1.:4}`, `{"1e":1,"1+2":2,"-":3,"1.":4}`},
		{"root bare string", `hello`, `"hello"`},
		{"bare identifiers", `[bare,undefined,NaN,Infinity,truefalse]`, `["bare","undefined","NaN","Infinity","truefalse"]`},
		{"quoted names", `{'':0,'123':1,'a-b':2,'日本語':3}`, `{"":0,"123":1,"a-b":2,"日本語":3}`},
		{"comment text in strings", `{url:'https://example/#hash', text:"/*literal*/ // #", q:'\"'}`, `{"url":"https://example/#hash","text":"/*literal*/ // #","q":"\""}`},
		{"between tokens", `{a/*one*/:/*two*/[/*three*/1/*four*/,/*five*/2/*six*/]/*seven*/}`, `{"a":[1,2]}`},
		{"nested empties", `{a:[{},[],{b:[],},],}`, `{"a":[{},[],{"b":[]}]}`},
		{"root string", `'hello' // done`, `"hello"`},
		{"root hash string", `#tag`, `"#tag"`},
		{"root number", `123/*done*/`, `123`},
		{"root bool", `true//done`, `true`},
		{"root null", `null//done`, `null`},
		{"empty containers", `/* start */ {a:[/* nothing */],b:{// nothing
}} // end`, `{"a":[],"b":{}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var want any
			if err := json.Unmarshal([]byte(tt.strict), &want); err != nil {
				t.Fatal(err)
			}
			var got any
			if err := Unmarshal([]byte(tt.input), &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %#v, want %#v", got, want)
			}
		})
	}
}

func TestUnmarshalRejectsMalformedInput(t *testing.T) {
	for _, input := range []string{
		``, `// comment only`, `/* unfinished`, `/*/`,
		`{a:1`, `'unfinished`, `'unfinished\`, `[1,/*unfinished]`,
		`[,]`, `{,}`, `[1,,]`, `{a:1,,}`, `{a:,}`, `{a 1}`, `{a::1}`,
		`+1`, `.5`, `01`, `-.5`, `+.5`, `.5e-2`, `+01.5e+2`, `00e1`,
		`{true}`, `{true false}`, `[true:1]`, `{a:true:1}`,
		`{true:1 "true":2}`, `{01:1 '01':2}`,
		`1/* unfinished`, `{true/* unfinished`,
		`'\x41'`, `'\q'`, `"\'"`, "'line\nbreak'", "\"line\nbreak\"", "'line\rbreak'", "\"line\r\nbreak\"",
		"'line\\\n", "'line\\\r", "\"line\\\r\n", "'line\\\nnext\nline'", "\"line\\\n\\q\"",
		"\"line" + strings.Repeat("\\", 2) + "\nnext\"",
		"`unfinished", "`bad\\q`", "`line\nbreak`", "\"\\`\"",
		`\`, `bare\`, `[bare\`, `\\{}`, `"\:"`, `'\{'`,
		`\u`, `\u1`, `\u12`, `\u123`, `\u12xz`, `\u006\1`,
		`\uD800`, `\uDC00`, `\uD800\u0041`, `\uD800\uD800`,
		"a\x00b", "a\x01b", "a\xffb", "a\\\xffb",
		"a\\ b\\ c\x01", "a\\ b\\ c\xff", `a\ b\ c\u12xz`,
		"a\\\"b\x01", "a\\\\b\x01", "a\\\tb\x01", "a\\\x00b\xff",
		`{} {}`, `1 2`, `true false`, `[] garbage`, `{} /* unfinished`, `{} ,`,
		`{} # comment`, `'hello' #done`, `{a:1 # comment
b:2}`,
		`a:`, `a:,`, `a:1,,`, `a:{b:1`, `a:1}`, `a:1 b`, `true:1`, `1:2`,
		`a:1`, `'root name' /* key */ : bare`,
	} {
		t.Run(input, func(t *testing.T) {
			var got any
			if err := Unmarshal([]byte(input), &got); err == nil {
				t.Fatalf("accepted malformed input as %#v", got)
			}
		})
	}
}

func TestMarshal(t *testing.T) {
	limit := strings.Repeat("a", 256)
	long := limit + "a"
	unicodeName := "\u65e5\u672c\u8a9e"
	for _, tt := range []struct {
		name, input, want string
		indent            string
	}{
		{"bare names", `{"a":1,"_b":2,"$c3":{"nested":[{"d":4}]}}`, `{a:1 _b:2 $c3:{nested:[{d:4}]}}`, ""},
		{"quoted names", `{"":0,"123":1,"a+b":2,"` + unicodeName + `":3,"a\"b":4,"a\\b":5}`, `{"":0 "123":1 a+b:2 ` + unicodeName + `:3 "a\"b":4 "a\\b":5}`, ""},
		{"reserved names", `{"true":true,"false":false,"null":null,"truefalse":"true"}`, `{"true":true "false":false "null":null truefalse:"true"}`, ""},
		{"escaped names", `{"\u0061":1,"\u0024b":2,"tr\u0075e":3}`, `{a:1 $b:2 "true":3}`, ""},
		{"string values", `{"bare":"bare","quote":"a\"b","slash":"a\\b","syntax":": , // # /* */"}`, `{bare:bare quote:"a\"b" slash:"a\\b" syntax:": , // # /* */"}`, ""},
		{"digit-prefixed strings", `{"1Mi":["1s","1Mi","123","1e3","1e"]}`, `{1Mi:[1s 1Mi "123" "1e3" 1e]}`, ""},
		{"non-number simple-values", `["+","-",".","1e","1e+","1e-","1+2","1.","1..2","--1","1.2.3"]`, `[+ - . 1e 1e+ 1e- 1+2 1. 1..2 --1 1.2.3]`, ""},
		{"non-number simple-keys", `{"1e":"1+2","-":"1."}`, `{1e:1+2 -:1.}`, ""},
		{"parsable numbers stay quoted", `["0","-0","+1",".5","-.5","+.5",".5e-2","01","00e1","1e3","+01.5e+2"]`, `["0" "-0" "+1" ".5" "-.5" "+.5" ".5e-2" "01" "00e1" "1e3" "+01.5e+2"]`, ""},
		{"numbers beyond machine range stay quoted", `["1234567890123456789012345678901234567890","1e9999999999999999999999"]`, `["1234567890123456789012345678901234567890" "1e9999999999999999999999"]`, ""},
		{"bare dots and hyphens", `{"a-b":["foo.bar","1.5s","-1.5Mi",".5s","1e-3s","-1.5","1e-3",".5"]}`, `{a-b:[foo.bar 1.5s -1.5Mi .5s 1e-3s "-1.5" "1e-3" ".5"]}`, ""},
		{"bare punctuation", `{"a/b":["a+b","user@example","!","/","*/","1/2"]}`, `{a/b:[a+b user@example ! / */ 1/2]}`, ""},
		{"comment starters stay quoted", `["//","/*","a//b","a/*b"]`, `["//" "/*" "a//b" "a/*b"]`, ""},
		{"bare hashes", `{"#":["#","#tag","a#b","1#tag","null#tag"]}`, `{#:[# #tag a#b 1#tag null#tag]}`, ""},
		{"delimiters stay quoted", "[\"a b\",\"a\\tb\",\"a\\u0000b\",\"a:b\",\"a{b\",\"a}b\",\"a[b\",\"a]b\",\"a'b\",\"a`b\"]", "[\"a b\" \"a\\tb\" \"a\\u0000b\" \"a:b\" \"a{b\" \"a}b\" \"a[b\" \"a]b\" \"a'b\" \"a`b\"]", ""},
		{"strings at limit", `{"` + limit + `":"` + limit + `"}`, `{` + limit + `:` + limit + `}`, ""},
		{"long strings", `{"` + long + `":"` + long + `"}`, `{"` + long + `":"` + long + `"}`, ""},
		{"root string", `"a,b"`, `"a,b"`, ""},
		{"numbers", `{"n":1e+100,"zero":-0}`, `{n:1e+100 zero:-0}`, ""},
		{"array values", `[true,false,null,1,2,-3,1.5,1e2,"a,b",{},[]]`, `[true false null 1 2 -3 1.5 1e2 "a,b" {} []]`, ""},
		{"nested containers", `[{"a":[]},{"b":[1,2]},[{},[]]]`, `[{a:[]} {b:[1 2]} [{} []]]`, ""},
		{"indentation", `{"a":[1,2],"b":true}`, "{\n  a: [\n    1\n    2\n  ]\n  b: true\n}", "  "},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var opts []json.Options
			if tt.indent != "" {
				opts = append(opts, jsontext.WithIndent(tt.indent))
			}
			got, err := Marshal(jsontext.Value(tt.input), opts...)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Fatalf("Marshal = %s, want %s", got, tt.want)
			}
			var decoded, want any
			if err := json.Unmarshal([]byte(tt.input), &want); err != nil {
				t.Fatal(err)
			}
			if err := Unmarshal(got, &decoded); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(decoded, want) {
				t.Fatalf("round trip = %#v, want %#v", decoded, want)
			}
		})
	}
}

func TestMarshalEscaping(t *testing.T) {
	for _, tt := range []struct {
		name, input, want string
		options           []json.Options
	}{
		{"HTML", "</script>&", `"\u003c/script\u003e\u0026"`, []json.Options{jsontext.EscapeForHTML(true)}},
		{"JavaScript", "a\u2028b\u2029", `"a\u2028b\u2029"`, []json.Options{jsontext.EscapeForJS(true)}},
		{"both", "<\u2028&\u2029>", `"\u003c\u2028\u0026\u2029\u003e"`, []json.Options{jsontext.EscapeForHTML(true), jsontext.EscapeForJS(true)}},
		{"HTML disabled", "a<b&c>", `a<b&c>`, []json.Options{jsontext.EscapeForHTML(false)}},
		{"JavaScript disabled", "a\u2028b", "a\u2028b", []json.Options{jsontext.EscapeForJS(false)}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, object := range []bool{false, true} {
				var input any = tt.input
				want := tt.want
				if object {
					input = map[string]string{tt.input: tt.input}
					want = "{" + want + ":" + want + "}"
				}
				got, err := Marshal(input, tt.options...)
				if err != nil || string(got) != want {
					t.Fatalf("Marshal(%#v) = %q, %v; want %q, nil", input, got, err, want)
				}
			}
		})
	}
}

func TestRelaxedWriter(t *testing.T) {
	limit := strings.Repeat("a", 256)
	long := limit + "a"
	escapedLong := strings.Repeat("a", 251) + `\u0062`
	escapedQuote := strings.Repeat("a", 255) + `\",b`
	for _, tt := range []struct{ name, input, want string }{
		{"nested", `{"a":[true,false,null,1,-2,{}],"b":{"c":[]},"d":3}`, `{a:[true false null 1 -2 {}] b:{c:[]} d:3}`},
		{"bare values", `["bare","$x_2","true","false","null","123","","\u0061"]`, `[bare $x_2 "true" "false" "null" "123" "" "\u0061"]`},
		{"digit-prefixed strings", `["1s","1Mi","123","1e3","1e"]`, `[1s 1Mi "123" "1e3" 1e]`},
		{"whole-token number detection", `["+","-",".","1e","1+2","1.","--1","1e+2","01",".5","+1"]`, `[+ - . 1e 1+2 1. --1 "1e+2" "01" ".5" "+1"]`},
		{"strings", `["a,b","a\"b\\c",{"true":"null","a-b":"x,y","a\"b":1}]`, `["a,b" "a\"b\\c" {"true":"null" a-b:"x,y" "a\"b":1}]`},
		{"bare dots and hyphens", `["foo.bar","1.5s","-1.5Mi",".5s","1e-3s","-1.5","1e-3",".5"]`, `[foo.bar 1.5s -1.5Mi .5s 1e-3s "-1.5" "1e-3" ".5"]`},
		{"bare punctuation", `["a/b","/","a+b","!","1/2"]`, `[a/b / a+b ! 1/2]`},
		{"escaped punctuation", `["a\u002fb","a\u002bb","a\u003ab","a\\b","a\u002f\u002fb","\u0023"]`, `["a\u002fb" "a\u002bb" "a\u003ab" "a\\b" "a\u002f\u002fb" "\u0023"]`},
		{"HTML and JavaScript escapes", `["\u003c/script\u003e","\u0026","\u2028","\u2029","\u003C","\u003E","\u0061\u003c"]`, `["\u003c/script\u003e" "\u0026" "\u2028" "\u2029" "\u003C" "\u003E" "\u0061\u003c"]`},
		{"Unicode escapes stay quoted", `["\u0061<b","a\u0062","\uD834\uDD1E"]`, `["\u0061<b" "a\u0062" "\uD834\uDD1E"]`},
		{"escaped slashes stay quoted", `["a\/b","\\u0061"]`, `["a\/b" "\\u0061"]`},
		{"strings at limit", `{"` + limit + `":"` + limit + `"}`, `{` + limit + `:` + limit + `}`},
		{"long strings", `{"` + long + `":"` + long + `","next":"short"}`, `{"` + long + `":"` + long + `" next:short}`},
		{"escape at limit", `"` + strings.Repeat("a", 250) + `\u0062"`, `"` + strings.Repeat("a", 250) + `\u0062"`},
		{"escape over limit", `"` + escapedLong + `"`, `"` + escapedLong + `"`},
		{"escape crossing limit", `"` + escapedQuote + `"`, `"` + escapedQuote + `"`},
		{"escaped names", `{"\u0061":1,"\u0024b":2,"tr\u0075e":3}`, `{"\u0061":1 "\u0024b":2 "tr\u0075e":3}`},
		{"whitespace", "{\n  \"a\" : [1, 2],\n  \"b\": {\"c\": 3}\n}", "{\n  a : [1 2]\n  b: {c: 3}\n}"},
		{"root string", `"a\"b,c"`, `"a\"b,c"`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, size := range []int{1, 7, len(tt.input)} {
				var out bytes.Buffer
				w := NewRelaxedWriter(&out)
				input := []byte(tt.input)
				for i := 0; i < len(input); i += size {
					p := input[i:min(i+size, len(input))]
					if n, err := w.Write(p); n != len(p) || err != nil {
						t.Fatalf("Write = %d, %v; want %d, nil", n, err, len(p))
					}
				}
				if out.String() != tt.want {
					t.Fatalf("chunk size %d: got %q, want %q", size, &out, tt.want)
				}
				if string(input) != tt.input {
					t.Fatal("Write modified the input")
				}
			}
		})
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestRelaxedWriterErrors(t *testing.T) {
	for _, outputErr := range []error{errors.New("output failed"), nil} {
		wantErr := outputErr
		if wantErr == nil {
			wantErr = io.ErrShortWrite
		}
		calls := 0
		w := NewRelaxedWriter(writerFunc(func(p []byte) (int, error) {
			calls++
			return 0, outputErr
		}))
		if _, err := w.Write([]byte(`{"a":1}`)); !errors.Is(err, wantErr) {
			t.Fatalf("Write error = %v, want %v", err, wantErr)
		}
		if n, err := w.Write([]byte(`[]`)); n != 0 || !errors.Is(err, wantErr) || calls != 1 {
			t.Fatalf("Write after error = %d, %v; output calls = %d", n, err, calls)
		}
	}
}

func TestRelaxedReaderWrap(t *testing.T) {
	for _, tt := range []struct {
		name, input, want string
		wrap              byte
	}{
		{"empty array", ``, `[]`, '['},
		{"empty object", ``, `{}`, '{'},
		{"object whitespace", " \t\r\n", `{}`, '{'},
		{"whitespace", " \t\r\n", `[]`, '['},
		{"comment only", `// empty`, `{}`, '{'},
		{"comments only", "/* empty */ // empty\n", `[]`, '['},
		{"object comments only", "/* empty */ // empty\n", `{}`, '{'},
		{"explicit empty object", `{}`, `{}`, '?'},
		{"escaped braces in key", `\{a\:1\}:value`, `{"{a:1}":"value"}`, '{'},
		{"escaped implicit object", `a\:1:b\:\{c\:true\}`, `{"a:1":"b:{c:true}"}`, '{'},
		{"explicit object", `{a:1 b:[2 3]}`, `{"a":1,"b":[2,3]}`, '?'},
		{"explicit object after whitespace", " \t\r\n{a:1}", `{"a":1}`, '?'},
		{"explicit object after comments", "// config\n/* leading */ // note\n{a:1,} // done", `{"a":1}`, '?'},
		{"brace inside leading comment", "/* { */ // {\na:1", `{"a":1}`, '{'},
		{"array wrapping stays unconditional", `[1 2]`, `[[1,2]]`, '['},
		{"escaped array wrapping", `\[1 2\]`, `["[1","2]"]`, '['},
		{"number at EOF", `42`, `[42]`, '['},
		{"bare string at EOF", `bare`, `["bare"]`, '['},
		{"hash strings", `#tag # next`, `["#tag","#","next"]`, '['},
		{"digit-prefixed array values", `1s 1Mi`, `["1s","1Mi"]`, '['},
		{"non-number array values", `1e 1+2 - 1.`, `["1e","1+2","-","1."]`, '['},
		{"literal at EOF", `true`, `[true]`, '['},
		{"quoted string at EOF", `'text'`, `["text"]`, '['},
		{"escaped backtick at EOF", "`a\\`b`", "[\"a`b\"]", '['},
		{"array values", `1 true null bare 'text' [2 3] {a:4}`, `[1,true,null,"bare","text",[2,3],{"a":4}]`, '['},
		{"adjacent containers", `{}[]{a:1}[2]`, `[{},[],{"a":1},[2]]`, '['},
		{"mixed separators", `1,2 3,`, `[1,2,3]`, '['},
		{"trailing whitespace", "1 2 \n", `[1,2]`, '['},
		{"trailing block comment", `1 2 /* done */`, `[1,2]`, '['},
		{"trailing line comment", `1 2 // done`, `[1,2]`, '['},
		{"trailing comma and comment", `1,2, // done`, `[1,2]`, '['},
		{"object number at EOF", `a:1`, `{"a":1}`, '{'},
		{"object bare string at EOF", `a:bare`, `{"a":"bare"}`, '{'},
		{"digit-prefixed object value", `size:1Mi`, `{"size":"1Mi"}`, '{'},
		{"object members", `a:1 b:[2 3] 'c-d':{e:'text',}`, `{"a":1,"b":[2,3],"c-d":{"e":"text"}}`, '{'},
		{"object trailing comma", `a:1,b:2,`, `{"a":1,"b":2}`, '{'},
		{"object comments", "// config\na/* key */:bare // next\nb:true, /* done */", `{"a":"bare","b":true}`, '{'},
		{"reserved object keys", `true:false 123:null`, `{"true":false,"123":null}`, '{'},
		{"detected object", `a:1 b:{c:true}`, `{"a":1,"b":{"c":true}}`, '?'},
		{"detected object with comments", "// config\na/* key */:bare // done", `{"a":"bare"}`, '?'},
		{"detected hash key", `#tag:#value`, `{"#tag":"#value"}`, '?'},
		{"detected hash string", `#tag`, `"#tag"`, '?'},
		{"detected quoted key", `'a/b~c' : [1 2]`, `{"a/b~c":[1,2]}`, '?'},
		{"detected empty key", `"":1`, `{"":1}`, '?'},
		{"multiline key and value", "'a\\\r\nb':\"one\\\ntwo\"", `{"ab":"onetwo"}`, '?'},
		{"multiline root string", "'one\\\rtwo'", `"onetwo"`, '?'},
		{"multiline array string", "`one\\\ntwo`", `["onetwo"]`, '['},
		{"detected reserved key", `'null':1`, `{"null":1}`, '?'},
		{"detected reserved keyword key", `null:true false:0`, `{"null":true,"false":0}`, '?'},
		{"detected reserved numeric key", `01:null +1:false`, `{"01":null,"+1":false}`, '?'},
		{"detected reserved key with comments", "true /* key */ // key\n :false", `{"true":false}`, '?'},
		{"detected key after long trivia", `123` + strings.Repeat(" /* key */ ", 1024) + `:true`, `{"123":true}`, '?'},
		{"detected long numeric key", strings.Repeat("1", 8192) + `:true`, `{"` + strings.Repeat("1", 8192) + `":true}`, '?'},
		{"escaped root string", `a\:\[1\,2\,\]`, `"a:[1,2,]"`, '?'},
		{"detected escaped key", `a\:b:hello\ world`, `{"a:b":"hello world"}`, '?'},
		{"escaped keyword key", `\true:\123`, `{"true":"123"}`, '?'},
		{"escaped Unicode key", `\u0061\u003ab:1`, `{"a:b":1}`, '?'},
		{"punctuation at EOF", `/`, `"/"`, '?'},
		{"long bare key", strings.Repeat("a", 4095) + `\ b:1`, `{"` + strings.Repeat("a", 4095) + ` b":1}`, '?'},
		{"detected bare root string", `bare`, `"bare"`, '?'},
		{"detected digit-prefixed root string", `1s`, `"1s"`, '?'},
		{"detected digit-prefixed key", `1Mi:1s`, `{"1Mi":"1s"}`, '?'},
		{"detected non-number key", `1e:1+2`, `{"1e":"1+2"}`, '?'},
		{"detected key with hyphen", `retry-after:1.5s`, `{"retry-after":"1.5s"}`, '?'},
		{"backtick key and value", "`retry-after`:`1.5s`", `{"retry-after":"1.5s"}`, '?'},
		{"detected quoted root string", `'text' /* done */`, `"text"`, '?'},
		{"detected null", `/* config */ null /* done */`, `null`, '?'},
		{"detected array", `[1 true bare]`, `[1,true,"bare"]`, '?'},
		{"detected scalar list", `1 true null bare 'text' [2 3] {a:4}`, `[1,true,null,"bare","text",[2,3],{"a":4}]`, '?'},
		{"detected scalar list with comments", "1 /* next */ 2 // end\n", `[1,2]`, '?'},
		{"detected array from comma", `1,`, `[1]`, '?'},
		{"detected multiline scalar list", "'one\\\ntwo' three", `["onetwo","three"]`, '?'},
		{"detected explicit object", `{a:1}`, `{"a":1}`, '?'},
		{"detected number", `42`, `42`, '?'},
		{"lone number with comments", "42 /* done */ // end\n", `42`, '?'},
		{"lone string with whitespace", "bare \t\n", `"bare"`, '?'},
		{"detected boolean", `true`, `true`, '?'},
		{"detected long key", `'` + strings.Repeat("a", 8192) + `':1`, `{"` + strings.Repeat("a", 8192) + `":1}`, '?'},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := NewRelaxedReader(strings.NewReader(tt.input))
			r.Wrap(tt.wrap)
			var got, want any
			if err := json.Unmarshal([]byte(tt.want), &want); err != nil {
				t.Fatal(err)
			}
			if err := json.UnmarshalRead(r, &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %#v, want %#v", got, want)
			}
			if n, err := r.Read(make([]byte, 1)); n != 0 || err != io.EOF {
				t.Fatalf("Read after EOF = %d, %v", n, err)
			}
			// Exercise both input and output boundaries while detecting the first token.
			r = NewRelaxedReader(iotest.OneByteReader(strings.NewReader(tt.input)))
			r.Wrap(tt.wrap)
			output, err := io.ReadAll(iotest.OneByteReader(r))
			if err != nil {
				t.Fatal(err)
			}
			got = nil
			if err := json.Unmarshal(output, &got); err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("one byte reads: output %q, value %#v, error %v; want %#v", output, got, err, want)
			}
		})
	}
}

func TestRelaxedReaderEscapeForShell(t *testing.T) {
	for _, tt := range []struct {
		name, input, want string
		wrap              byte
	}{
		{"structural punctuation", `\{a\:\[1\,2\,\]\}`, `{"a":[1,2]}`, 0},
		{"double quotes", `\"hello\"`, `"hello"`, 0},
		{"single quotes", `\'hello\'`, `"hello"`, 0},
		{"literal double quote", `\"a\\\"b\"`, `"a\"b"`, 0},
		{"literal single quote", `\'it\\\'s\'`, `"it's"`, 0},
		{"literal backslash", `\"a\\\\b\"`, `"a\\b"`, 0},
		{"escapes inside ordinary quotes", `"a\\\"b"`, `"a\"b"`, 0},
		{"escaped punctuation inside quotes", `"a\{b\}"`, `"a{b}"`, 0},
		{"JSON escapes after shell escapes", `\"line\\n\\u0061\"`, `"line\na"`, 0},
		{"continuation after shell escapes", `\"one\\` + "\r\n" + `two\"`, `"onetwo"`, 0},
		{"array inference after shell escapes", `\"one\" \'two\'`, `["one","two"]`, '?'},
		{"bare string escapes after shell escapes", `\\true`, `"true"`, 0},
		{"bare string backslash", `a\\\\b`, `"a\\b"`, 0},
		{"escaped object detection", `\"a\"\:\'b\'`, `{"a":"b"}`, '?'},
		{"reserved keys after shell escapes", `\{true\:\[false\] 01\:1\}`, `{"true":[false],"01":1}`, 0},
		{"wrapping", `\'one\' \"two\"`, `["one","two"]`, '['},
		{"comments", "/* \\\" \\{ */ \\{a:1\\} // \\'", `{"a":1}`, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, chunked := range []bool{false, true} {
				var input io.Reader = strings.NewReader(tt.input)
				if chunked {
					input = iotest.OneByteReader(input)
				}
				reader := NewRelaxedReader(input).Wrap(tt.wrap).EscapeForShell(true)
				output, err := io.ReadAll(iotest.OneByteReader(reader))
				var got, want any
				if err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal([]byte(tt.want), &want); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(output, &got); err != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("chunked=%t: output %q, value %#v, error %v; want %#v", chunked, output, got, err, want)
				}
			}
		})
	}
}

func TestRelaxedReaderEscapeForShellDisabled(t *testing.T) {
	for _, modes := range [][]bool{nil, {false}, {true, false}} {
		reader := NewRelaxedReader(strings.NewReader(`\{a\:1\}`))
		for _, mode := range modes {
			if reader.EscapeForShell(mode) != reader {
				t.Fatal("EscapeForShell returned a different reader")
			}
		}
		var value string
		if err := json.UnmarshalRead(reader, &value); err != nil || value != "{a:1}" {
			t.Fatalf("modes %v: decoded %q, %v; want literal escaped punctuation", modes, value, err)
		}
	}
}

func TestRelaxedReaderAutoWrapDisabled(t *testing.T) {
	for _, tt := range []struct {
		name  string
		modes []byte
	}{
		{"default", nil},
		{"zero", []byte{0}},
		{"reset", []byte{'?', 0}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			reader := NewRelaxedReader(strings.NewReader("a:1"))
			for _, mode := range tt.modes {
				reader.Wrap(mode)
			}
			if err := json.UnmarshalRead(reader, new(any)); err == nil {
				t.Fatal("accepted an implicit object without opting in")
			}
		})
	}
}

func TestRelaxedReaderAutoWrapEmpty(t *testing.T) {
	for _, input := range []string{"", " \t\n", "/* empty */", "// empty"} {
		t.Run(input, func(t *testing.T) {
			reader := NewRelaxedReader(strings.NewReader(input))
			reader.Wrap('?')
			output, err := io.ReadAll(reader)
			if err != nil || len(output) != 0 {
				t.Fatalf("ReadAll = %q, %v; want empty output", output, err)
			}
		})
	}
}

func TestRelaxedReaderTrivia(t *testing.T) {
	for _, tt := range []struct {
		name, input, want string
		wrap              byte
	}{
		{"unwrapped", " \t\r\n/* note */ // note\n{a:1} \n", `{"a":1}`, 0},
		{"hashes are tokens", "[# #tag a#b 1#tag # comment\n2]", `["#","#tag","a#b","1#tag","#","comment",2]`, 0},
		{"reserved key with trivia", "{123 /* key */ // key\n :true}", `{"123":true}`, 0},
		{"reserved value before unfinished comment", `[1/* unfinished`, `[1/* unfinished`, 0},
		{"between numbers", `[1/*xx*/2]`, `[1,2]`, 0},
		{"numbers beyond machine range", `[1234567890123456789012345678901234567890 1e9999999999999999999999]`, `[1234567890123456789012345678901234567890,1e9999999999999999999999]`, 0},
		{"escaped punctuation", `[a\:\[1\,2\] b\:\{\}]`, `["a:[1,2]","b:{}"]`, 0},
		{"escaped adjacent containers", `\[1\{a\:2\}\[3\]\]`, `"[1{a:2}[3]]"`, 0},
		{"escaped implicit object", `a\:true:1`, `{"a:true":1}`, '{'},
		{"escaped trailing comma", `[a\,/* done */]`, `["a,"]`, 0},
		{"escaped trailing comma at EOF", `a:1\,`, `{"a":"1,"}`, '{'},
		{"escaped punctuation in strings", `["\\:" '\\{' "\\}" '\\[' "\\]"]`, `["\\:","\\{","\\}","\\[","\\]"]`, 0},
		{"escaped punctuation in comments", `/* \{ \: */\{a\:1\}`, `"{a:1}"`, 0},
		{"bare slash beside comment", `[a/b a/* note */b /]`, `["a/b","a","b","/"]`, 0},
		{"bare escapes", `[hello\ world a\"b a\\b \true]`, `["hello world","a\"b","a\\b","true"]`, 0},
		{"bare Unicode escapes", `[\u0061 \uD834\uDD1E \u005c]`, `["\u0061","\uD834\uDD1E","\u005c"]`, 0},
		{"between bare tokens", `[tr/*xx*/ue]`, `["tr","ue"]`, 0},
		{"object separators", `{ /* note */ a /* note */ : [ 1 /* note */ 2 ] b : ' x y ' }`, `{"a":[1,2],"b":" x y "}`, 0},
		{"implicit object", " // note\n a:1", `{"a":1}`, '{'},
		{"explicit object wrapping", " \t/* note */{a:1}", `{{"a":1}}`, '{'},
		{"explicit empty object wrapping", `{}`, `{{}}`, '{'},
		{"number in forced object", `1`, `{1}`, '{'},
		{"array in forced object", `[1]`, `{[1]}`, '{'},
		{"inference leaves object unwrapped", `{a:1}`, `{"a":1}`, '?'},
		{"inference leaves array unwrapped", `[1]`, `[1]`, '?'},
		{"inference leaves punctuation unwrapped", `:`, `:`, '?'},
		{"quoted brace", " \t'{':1", `{"{":1}`, '{'},
		{"number", " \t/* note */1", `[1]`, '['},
		{"literal", " \ttrue", `[true]`, '['},
		{"string content", " \t/* note */' x'", `[" x"]`, '['},
		{"comments only", " // note\n/* note */", ``, 0},
		{"empty object", " // note\n/* note */", `{}`, '{'},
		{"empty array", " \t\r\n", `[]`, '['},
		{"long prefix", strings.Repeat(" \t\n", 4096) + "/* note */{a:1}", `{{"a":1}}`, '{'},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := NewRelaxedReader(iotest.OneByteReader(strings.NewReader(tt.input)))
			r.Wrap(tt.wrap)
			output, err := io.ReadAll(r)
			if err != nil || string(output) != tt.want {
				t.Fatalf("ReadAll = %q, %v; want %q, nil", output, err, tt.want)
			}
		})
	}
}

func TestRelaxedReaderWrapRejectsMalformedInput(t *testing.T) {
	for _, tt := range []struct {
		wrap  byte
		input string
	}{
		{'[', `,`}, {'[', `,1`}, {'[', `1,,`}, {'[', `'unfinished`},
		{'[', `1 /* unfinished`}, {'[', `[1`}, {'[', `]`},
		{'{', `,`}, {'{', `a`}, {'{', `a:`}, {'{', `a:,`},
		{'{', `a 1`}, {'{', `a:1,,`}, {'{', `a:{b:1`}, {'{', `true:`},
		{'{', `{a:1`}, {'{', `/* leading */ {a:1`}, {'{', `{} {}`},
		{'{', `{}`}, {'{', `{a:1}`}, {'{', ` /* leading */ {a:1}`},
		{'{', `{},`}, {'{', `{a:1} garbage`}, {'{', `/* unfinished`},
		{'?', `[1] 2`}, {'?', `{a:1} 2`}, {'?', `:`}, {'?', `,`}, {'?', `+1 2`},
	} {
		t.Run(string(tt.wrap)+tt.input, func(t *testing.T) {
			r := NewRelaxedReader(strings.NewReader(tt.input))
			r.Wrap(tt.wrap)
			if err := json.UnmarshalRead(r, new(any)); err == nil {
				t.Fatal("accepted malformed input")
			}
		})
	}
}

func TestSourceErrorOffsets(t *testing.T) {
	t.Run("forced object", func(t *testing.T) {
		for _, prefix := range []string{`a:hello\ world bad:`, `01 /* key */ :1 bad:`, `/* leading */ 'a/b':true bad:`} {
			reader := NewRelaxedReader(strings.NewReader(prefix + "\x01")).Wrap('{')
			err := reader.SourceError(json.UnmarshalRead(reader, new(any)))
			var syntax *jsontext.SyntacticError
			if !errors.As(err, &syntax) || syntax.ByteOffset != int64(len(prefix)) {
				t.Fatalf("got %v, want syntax error at source byte %d", err, len(prefix))
			}
		}
	})
	t.Run("shell escapes", func(t *testing.T) {
		input := "\\{name\\:\\\"x\\\" bad\\:\x01\\}"
		reader := NewRelaxedReader(strings.NewReader(input)).EscapeForShell(true)
		err := reader.SourceError(json.UnmarshalRead(reader, new(any)))
		var syntax *jsontext.SyntacticError
		want := int64(strings.IndexByte(input, '\x01'))
		if !errors.As(err, &syntax) || syntax.ByteOffset != want {
			t.Fatalf("got %v, want syntax error at source byte %d", err, want)
		}
	})
	for _, input := range []string{"a:\x01", "/* config */ 'a/b~c' /* key */ :\x01", "{a\\:b:\x01}", "true /* key */ :\x01", "{01 /* key */ :\x01}", "\"a\\\nb\":\x01", "{a:\"one\\\ntwo\" bad:\x01}", "1 true \x01", "one two \x01"} {
		t.Run(input, func(t *testing.T) {
			reader := NewRelaxedReader(strings.NewReader(input))
			reader.Wrap('?')
			err := reader.SourceError(json.UnmarshalRead(reader, new(any)))
			var syntax *jsontext.SyntacticError
			want := int64(strings.IndexByte(input, '\x01'))
			if !errors.As(err, &syntax) || syntax.ByteOffset != want {
				t.Fatalf("got %v, want syntax error at source byte %d", err, want)
			}
		})
	}
	for _, prefix := range []string{
		`/* leading 日本 */`, "// leading\n",
		" \t\n", " \t/* leading 日本 */",
		`{a:'a"b\'c',/* comment */bad:`,
		`/* comment */{a:[1 2] b:{c:3 d:4} bad:`,
		`{a\:1:1 b:{c:true} bad:`,
		`{a:hello\ world bad:`, "{a:hello\\\tworld bad:",
	} {
		t.Run(prefix, func(t *testing.T) {
			for _, wrap := range []byte{0, '?', '['} {
				r := NewRelaxedReader(strings.NewReader(prefix + "\x01}"))
				r.Wrap(wrap)
				err := r.SourceError(json.UnmarshalRead(r, new(any)))
				var syntax *jsontext.SyntacticError
				if !errors.As(err, &syntax) || syntax.ByteOffset != int64(len(prefix)) {
					t.Fatalf("wrap %q: got %v, want syntax error at source byte %d", wrap, err, len(prefix))
				}
			}
		})
	}
	for _, input := range []string{
		`[1 `, `[1 /* done */`, "{a: \n/* done */",
		`{a\:b:{b:1`,
		`[hello\ world`, "[hello\\\tworld /* done */",
	} {
		t.Run(input, func(t *testing.T) {
			err := Unmarshal([]byte(input), new(any))
			var syntax *jsontext.SyntacticError
			if !errors.As(err, &syntax) || syntax.ByteOffset != int64(len(input)) {
				t.Fatalf("got %v, want syntax error at source byte %d", err, len(input))
			}
		})
	}
	for _, input := range []string{`hello\ world {}`, "hello\\\tworld {}"} {
		err := Unmarshal([]byte(input), new(any))
		var syntax *jsontext.SyntacticError
		want := int64(strings.IndexByte(input, '{'))
		if !errors.As(err, &syntax) || syntax.ByteOffset != want {
			t.Errorf("input %q: got %v; want syntax error at source byte %d", input, err, want)
		}
	}
}

func FuzzStrictCompatibility(f *testing.F) {
	for _, seed := range []string{
		`null`, `1e+100`, `-0`, `"\\\""`, `{"a":[1,"text",{},[]]}`,
		`{"\u0061":"\uD834\uDD1E"}`, `{"0":true,"":false}`, `{"a":1,"a":2}`,
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, input string) {
		var want, got any
		if err := json.Unmarshal([]byte(input), &want); err != nil {
			return
		}
		if err := Unmarshal([]byte(input), &got); err != nil {
			t.Fatalf("rejected valid JSON %q: %v", input, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("input %q: got %#v, want %#v", input, got, want)
		}
	})
}

func FuzzRelaxedRoundTrip(f *testing.F) {
	for _, seed := range []string{
		`{a:'hello', b:[1,2,],}`, `// comment
{a:'it\'s fine',}`, `"text"`, `123`, `[{nested:{a:1,},},]`,
		`{a:[1 2] b:[{}[]{x:bare y:true}]}`, "[1/*comment*/2 //line\n3]",
		`#tag`, `[# #tag a#b 1#tag null#tag]`, `{#tag:#value}`,
		`{true:false false:true null:null 01:1 +1:2 1e3:3}`, "{123 // key\n :[true false null]}",
		"{'a\\\nb':\"one\\\r\ntwo\"}", "`one\\\rtwo`",
		`{"` + strings.Repeat("a", 256) + `":"` + strings.Repeat("b", 257) + `"}`,
		`\{a\:\[1\,2\]\}`, `\[1\{a\:2\}\[3\]\]`,
		"{`retry-after`:1.5s size:-1.5Mi mode:foo.bar}", "`a\\`b`",
		`{a/b:foo+bar user@example:hello\ world}`, `[\true \123 a\,b a\"b \\]`,
		`[a\//b a/\*b \#tag \uD834\uDD1E \u005c]`, `[/ a/ /* comment */ /b]`,
		`[1e 1e+ 1e- 1+2 1. --1 + .]`, `{1e:1+2 1.:.e1}`,
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, input string) {
		var want any
		if err := Unmarshal([]byte(input), &want); err != nil {
			return
		}
		b, err := Marshal(want, json.Deterministic(true))
		if err != nil {
			t.Fatal(err)
		}
		strict, err := json.Marshal(want, json.Deterministic(true))
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		w := NewRelaxedWriter(&out)
		for i := range strict {
			if _, err := w.Write(strict[i : i+1]); err != nil {
				t.Fatal(err)
			}
		}
		if !bytes.Equal(out.Bytes(), b) {
			t.Fatalf("chunked writer = %q, want %q", &out, b)
		}
		var got any
		if err := Unmarshal(b, &got); err != nil {
			t.Fatalf("cannot decode encoded value %q: %v", b, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("input %q: round trip got %#v, want %#v", input, got, want)
		}
	})
}

func FuzzOptionalCommas(f *testing.F) {
	for _, seed := range []string{`[1,2,3]`, `{"a":[1,{},2],"b":true}`, `["a,b","a\\\"b",null,false,-1e2]`} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, input string) {
		var want, got any
		if err := json.Unmarshal([]byte(input), &want); err != nil {
			return
		}
		relaxed := []byte(input)
		for i := 0; i < len(relaxed); i++ {
			switch relaxed[i] {
			case '"':
				i++
				for i < len(relaxed) && relaxed[i] != '"' {
					if relaxed[i] == '\\' {
						i++
					}
					i++
				}
			case ',':
				relaxed[i] = ' '
			}
		}
		if err := Unmarshal(relaxed, &got); err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("omitting commas from %q: decoded %#v, %v; want %#v", input, got, err, want)
		}
	})
}
