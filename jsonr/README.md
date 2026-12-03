# jsonr

A relaxed JSON encoder and decoder built on Go 1.27's `encoding/json/v2` and
`encoding/json/jsontext`. No external dependencies or experiment flags are needed.
It accepts standard JSON and most of the
[Relaxed JSON specification](https://www.relaxedjson.org/specification).

## Example

```go
package main

import (
    "fmt"

    "github.com/koct9i/sand/jsonr"
)

func main() {
    var config struct {
        Name  string `json:"name"`
        Ports []int  `json:"ports"`
    }
    err := jsonr.Unmarshal([]byte(`{
        // Local service
        name: 'example',
        ports: [8080, 8081,],
    }`), &config)
    if err != nil {
        panic(err)
    }
    b, err := jsonr.Marshal(config)
    if err != nil {
        panic(err)
    }
    fmt.Println(string(b))
    // {name:example ports:[8080 8081]}
}
```

`Unmarshal` requires exactly one value and accepts surrounding comments and
whitespace. `Marshal` produces one value without a final newline.

## Decoding syntax

- `//` line comments and `/* ... */` block comments between tokens.
- Optional commas between array elements and object members, including trailing
  commas. Colons between names and values remain required.
- Matching single, double, or backtick quotes, with backslash line continuations.
- Bare keys and string values containing Unicode and punctuation, such as
  `a/b`, `user@example`, `retry-after`, `1.5s`, and `#tag`.
- Reserved words as bare keys: `{true:false 01:null}` decodes like
  `{"true":false,"01":null}`. A colon, optionally after whitespace or comments,
  identifies a key; its original spelling is preserved.

Bare strings cannot contain unescaped whitespace, structural punctuation
(`{}`, `[]`, `:`, and `,`), quotes, or the comment starters `//` and `/*`.
The `#` character is ordinary string content.
In value positions, `true`, `false`, `null`, and parsable numbers retain their
JSON types. Quote or escape them when a string is intended.

### Escapes and multiline strings

In bare strings, a backslash escapes the next character literally:
`hello\ world` becomes `"hello world"`, `a\:b` becomes `"a:b"`, and `\n` becomes
`"n"`. Any escape forces string type, so `\true` and `\123` are strings.
Unicode escapes such as `\u0061` use JSON decoding, including surrogate pairs.

Quoted strings use JSON escapes and also allow escaping their matching quote.
For example, `'it\'s'` decodes to `"it's"`. Unknown escapes such as `"\q"` are
rejected, as is `\'` inside double quotes.

A backslash followed by LF, CRLF, or CR continues a quoted string on the next
line. The backslash and line ending are discarded; spaces and indentation are
preserved. This works in all three quote styles, in both keys and values:

```text
"one \
two"
```

The result is `"one two"`. Unescaped line endings inside quoted strings are
rejected.

### Compatibility limits

Number recognition reserves tokens matching
`[+-]?[0-9]*\.?[0-9]+([Ee][+-]?[0-9]+)?`, but number decoding requires standard
JSON syntax. Relaxed forms such as `+1`, `.5`, and `01` are rejected as values;
they are accepted as bare keys. Use quotes or escapes to read them as string
values. Tokens such as `1e3` are numbers; `1e`, `1.`, and `1+2` are bare strings.

Only JSON whitespace (space, tab, CR, and LF) separates tokens. Other Unicode
whitespace is retained in bare strings; unescaped control bytes below `0x20` are
rejected. Quoted escape handling follows the JSON rules described above.

## Encoding

Encoding omits commas and unquotes strings that are valid bare values without
escapes and contain at most 256 encoded bytes. The same rule applies to keys,
so reserved words used as keys remain quoted. Longer strings and strings with
escapes, including Unicode escapes, remain double-quoted. This preserves
`jsontext.EscapeForHTML` and `jsontext.EscapeForJS` options.

Compact output uses spaces as separators. Indented output keeps its whitespace.
Comments, quote styles, line continuations, and original formatting are discarded
through a round trip.

## Byte sizes

`SizeMarshalFunc[T]()` and `SizeUnmarshalFunc[T]()` provide opt-in JSON
handlers for signed and unsigned integer types, including named types:

```go
type Size int64

marshal := json.WithMarshalers(jsonr.SizeMarshalFunc[Size]())
unmarshal := json.WithUnmarshalers(jsonr.SizeUnmarshalFunc[Size]())
```

Pass these options to `jsonr.Marshal` and `jsonr.Unmarshal`, or the standard JSON
v2 functions. Only the selected type uses size formatting, so a named type
can distinguish byte counts from ordinary integer fields.

It accepts JSON integers and byte size strings such as `1Ki`, `1.5Mi`, `1G`,
and `2 MiB`. Byte suffixes are case-insensitive, except that bare lowercase `m`
(milli) is unsupported. Optional `B` suffixes, spaces before units, and underscores
in the numeric part are accepted.

Integer byte strings are parsed exactly. Scaling and fractional values use
`float64`, so large sizes (more 8PiB) may lose precision. Fractional bytes are
truncated after scaling.  Signs are supported, with negative values rejected for
unsigned types and overflow checked before assigning the destination.

`SizeMarshalFunc` emits shortest form as number or string with suffix.

| Bytes | Standard JSON output |
| --- | --- |
| 0 | `0` |
| 1000 | `"1kB"` |
| 1024 | `"1KiB"` |
| 1536 | `1536` |
| 1048576 | `"1MiB"` |
| 1500000 | `"1500kB"` |

`jsonr.Marshal` removes quotes around size strings such as `1MiB`.

## Durations

`DurationMarshalFunc()` and `DurationUnmarshalFunc()` provide opt-in handlers for
`time.Duration`:

```go
marshal := json.WithMarshalers(jsonr.DurationMarshalFunc())
unmarshal := json.WithUnmarshalers(jsonr.DurationUnmarshalFunc())
```

Pass these options to the relaxed or standard JSON v2 functions. Durations are
formatted with `time.Duration.String()` and parsed with `time.ParseDuration`,
accepting values such as `1h30m`, `250ms`, and `-5s`. In relaxed JSON, these values
can be bare strings: `{timeout:1.5s}`. JSON `null` becomes zero; numeric input,
invalid duration strings, and overflow are rejected without changing the value.

## Streaming and outer containers

`NewRelaxedReader(reader)` converts relaxed JSON to standard JSON as an
`io.Reader`. Whitespace and comments between tokens are discarded; `jsontext`
validates the converted syntax. Decode it with `json.UnmarshalRead`.

Call `Wrap` before reading to configure an optional outer container:

| Mode | Behavior |
| --- | --- |
| `Wrap('?')` | After the first scalar, a second token selects an object for `:` or an array otherwise. Lone values, initial containers, and punctuation pass through. |
| `Wrap('{')` | Always enclose the input in outer braces; the input must contain object members. |
| `Wrap('[')` | Always enclose the input in an outer array. |
| `Wrap(0)` | Disable wrapping and detection; this is the default. |

For example, `name:example ports:[8080 8081]` becomes an object with `Wrap('?')`,
while `1 2 3,` becomes `[1,2,3]`. With no second token, `bare`, `42`, `true`, and
`null` retain their own types. Inputs starting with `{` or `[` keep their existing
outer container. Explicit wrapping turns empty input into an empty container;
`Wrap('?')` leaves empty input empty.
Explicit wrapping also applies to input that already starts with a container:
`[1]` becomes `[[1]]` with `Wrap('[')`, and `{a:1}` becomes `{{a:1}}` with
`Wrap('{')`. Use `Wrap('?')` when outer object braces are optional.
`Wrap` returns the reader, allowing `NewRelaxedReader(reader).Wrap('?')`.

`NewRelaxedWriter(writer)` converts standard JSON to relaxed JSON as an
`io.Writer`. Pass it to `json.MarshalWrite`, or write valid JSON directly.
It handles tokens split across writes, buffers short strings before deciding
whether to unquote them, and needs no flush after complete values. Output errors
are retained for subsequent writes. The writer does not validate syntax.

## Shell input

Call `EscapeForShell(true)` before reading to remove one shell escape layer
before relaxed JSON parsing. It unescapes backslashes before `{}`, `[]`, `:`,
`,`, single and double quotes, and backslashes, including inside strings and
comments. Both conversions happen in one streaming pass.

For example, `\{name\:\"two words\"\}` decodes like `{"name":"two words"}`.
JSON escapes are processed after shell escapes: `\"it\\\"s\"` decodes to the
string `it"s`.

This option is disabled by default; `EscapeForShell(false)` disables it again.
The method returns the reader and can be chained with `Wrap`. CLI completion
enables it explicitly; `MakeCompletion` preserves the reader's setting.

## Completion

`MakeCompletion(reader, opts...)` consumes incomplete input and returns:

- `Token`: the active token, unquoted for strings.
- `Pointer`: the completion position as a JSON Pointer.
- `Start`: the token's byte offset in the original input, including its opening
  quote or escape. Between tokens it is the number of source bytes read; inside
  a comment it is `-1`.
- `Closer`: closing quotes and containers, innermost first.
- `Value`: whether the cursor is completing a value.
- `Keys`: names already read in the current object, excluding the active name.
- `Wrap`: the reader's active implicit container, excluded from `Closer`.

For example, `{a:1 b` produces token `b`, pointer `/`, and keys `[]string{"a"}`.
Trailing whitespace clears the token and advances an array's element pointer.
Parsing stops at the first syntax error. Duplicate names are allowed by default
for completion; optional `jsontext.Options` arguments configure validation.

Call `completion.Complete(schema, results)` to add replacements and descriptions
to a `map[string]string`. The schema can be a Go value or `reflect.Type`.
It follows structs, maps, pointers, arrays, and slices; uses `json` and `help`
tags; and omits ignored fields and keys already present.

Field suggestions include a colon: a field tagged
`json:"name" help:"Service name"` produces `"name:": "Service name /name"`.
String-keyed maps offer `_key_:` or the entered key followed by `:`.
After a key and trailing whitespace or a completed comment, completion offers
its missing colon. With `Wrap('?')`, a root string prefix can complete object
members without an opening brace. At an empty object position, automatic wrapping
also offers `{` with note `open /`. Forced `Wrap('{')` accepts member suggestions
without offering another opening brace. Reserved keys can be quoted while completing
an unfinished name; decoding bare reserved keys requires the following colon.

At value positions, suggestions follow the Go type: objects and their fields,
arrays, booleans, numeric or string placeholders, and `null` for nullable types.
Empty strings and numbers offer an empty replacement alongside `_str_` or `0`.
Byte slices use `""` for base64 content; text-unmarshaled types offer an opening
quote. Notes combine field help with the JSON Pointer.

At a valid token boundary, completion offers container closers with notes such
as `close /server/`. A completed object or array also offers an empty replacement
so the shell can finish the current word. Comments produce no suggestions.

Set `completion.SuggestComma = true` for continuous completion. At key positions,
matching names can also be offered without colons. Complete scalar values offer
commas and closers: `{enabled:true` can offer `true`, `true,`, and `true}`.
Comma and closer notes identify the containing object or array. Complete quoted
values retain their source spelling; placeholders and incomplete numbers do not
receive punctuation variants. With no matches, the current input is preserved.
This mode is disabled by default.

## Options and errors

`Marshal` and `Unmarshal` accept options from both `encoding/json/v2` and
`encoding/json/jsontext`, including indentation, deterministic ordering, unknown
member rejection, and duplicate-name handling. Go struct tags and custom
marshalers/unmarshalers retain their v2 behavior; custom methods see standard JSON.
Duplicate names and invalid UTF-8 are rejected by default.

`Unmarshal` translates error offsets to the relaxed source automatically. When
using `json.UnmarshalRead` directly, pass its error to `reader.SourceError` for
that translation. Offsets inside rewritten strings can be approximate.

Run `go test ./jsonr ./cli` from the repository root to check the package,
examples, and CLI integration. Fuzz targets cover strict JSON compatibility,
optional commas, completion, and relaxed round trips.
