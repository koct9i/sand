# Completion examples

With `sand` on your `PATH`, load Bash completion with:

```bash
source <(sand completion bash)
```

Use `sand completion --debug --install bash` to install completion that prints
diagnostics to stderr on every request. This also works for Fish and Zsh, or with
`source <(sand completion --debug bash)` for the current Bash session. Add `--debug`
to a direct `completion --complete` request to inspect its parser state, selected
handler, candidates, and shell replacements. Completion callbacks can add their
own diagnostics with `Completion.Debug`.

Bash suggestions escape unquoted shell metacharacters, including `<`, `>`, spaces,
and braces (`\{`, `\}`), so values remain single arguments and nested JSON remains
completable with the default word breaks. Existing escapes and quoted text
are preserved. Fish and Zsh replies remove escapes from structural punctuation
outside strings, including escapes copied from the current token. Both shells quote
their inserted candidates automatically.
Manually typed, unescaped nested braces can still prevent Bash from invoking
the handler. String-keyed dictionaries suggest `_key_:`, or the key
you have started followed by `:`, alongside their closing braces.

After `sand example completion json `, completion offers an optional `{` alongside
field names. You can also type a field directly, such as `server:`, and continue
completion without outer braces.

Enable `SuggestComma` on a JSON argument for key names and closing containers.
A single matching key also offers its colon; a single complete value offers
commas and closing containers:

```go
&cli.JSONArguments[Config]{Name: "config", SuggestComma: true}
```

For a schema with string field `abc` and boolean field `def`, the choices include:

| Input | Completion choices |
| --- | --- |
| `{` | `{abc`, `{def`, `{}` |
| `{a` | `{abc`, `{abc:` |
| `{abc:` | `{abc:`, `{abc:_str_` |
| `{abc:x` | `{abc:x`, `{abc:x,`, `{abc:x}` |
| `{abc:x,` | `{abc:x,def`, `{abc:x,}` |
| `{def:` | `{def:false`, `{def:true` |
| `{def:true` | `{def:true`, `{def:true,`, `{def:true}` |
| `{unknown` | `{unknown` |

Key and value notes include the field help and full JSON Pointer, such as
`Enable the service /enabled`. Multiple value alternatives have no comma or
closer variants until a single value is selected or completed.
Comma and closer notes identify the containing object or array with a trailing
slash: `port:0` inside `server` uses `comma /server/` and `close /server/`, while
an element of `tags` uses `comma /tags/` and `close /tags/`.
Closing suggestions offer both the innermost container and all open containers.
For example, after `children: {a: {server: {host: a port: 0 `, `}` closes only
`server` with note `close /children/a/server/`, while `}}}` closes all open
containers with note `close /`.

The original input is suggested only when nothing matches. This mode is disabled
by default. To suppress Bash's automatic trailing spaces
throughout completion, run `compopt -o nospace sand` after loading the script;
this applies to all `sand` completions.

`JSONFlag[T]` accepts a complete relaxed JSON document as one flag value
and always enables continuous completion with commas:

```go
&cli.JSONFlag[Config]{
    Name:        "config",
    Destination: &config,
}
```

It supports objects, arrays, and scalar values. Each occurrence replaces the
previous document; failed decoding leaves the previous value intact. Struct and
map values also accept object members without outer braces. Set
`Config: cli.JSONConfig{Options: opts}` to pass encoding, decoding, and completion
options. `opts` is one `json.Options` value; combine settings with
`json.JoinOptions`. A `nil` value uses `jsonr.DefaultOptions`. Explicit options
replace the defaults; for example,
`json.JoinOptions(jsonr.DefaultOptions, json.RejectUnknownMembers(false))`
retains the default handlers while accepting unknown fields.
`JSONArguments[T].Options` follows the same rules. Standard flag fields such as
`Value`, `Aliases`, `Sources`, `Required`, and `Action` are available.

For example, `sand example completion arguments --config c` offers `children`
and `children:`. Starting with `\{c` offers the same field inside explicit braces.

Explore `sand example completion --help`, then press Tab after flag names or values.
The command prints the selected values as JSON:

```bash
sand example completion --format json --port 8081 --delay 5s --size 2MiB --ratio 0.5
sand example completion --enabled=true --color=false --tag blue,red --fields=id,name
sand example completion --config='{name:demo,enabled:true,size:2Mi,delay:250ms}'
sand example completion arguments staging 3 api worker
sand example completion arguments --config size:1T
sand example completion json name:demo size:2Mi delay:250ms 'server:{host:localhost port:8080}'
sand example completion json 'children:{api:{children:{worker:{enabled:true}}}}'
```

- String, integer, boolean, duration, and floating-point flags suggest values.
- `--size` suggests size suffixes with byte totals and prints a compact size such as `2MiB` as `size`.
- `--color` also has a `--no-color` inverse.
- `--tag` and `--fields` complete comma-separated lists and omit selected entries.
- `--fields` accepts a bare flag, which selects the default `id,name` fields.
- `--config` parses a relaxed JSON flag and completes it continuously with commas.
- `arguments` completes a string, an integer, and any number of service names.
  When `--config` is set, it also prints the inherited value under `config`.
- `json` completes field names and nested fields across multiple shell arguments.
  Keys already present in the current object are omitted.
  Its `children` dictionary maps names to service configurations, each of which
  can contain another `children` dictionary.

Both JSON input forms accept `size` as an integer byte count or a size string,
and `delay` as a Go duration. The same fields work in nested `children`.
Parsing and JSON output use `jsonr.DefaultOptions` from
`github.com/koct9i/sand/cli/jsonr`: size handlers for `int`, `uint`, `int64`, and
`uint64`, duration handlers for `time.Duration`, rejection of unknown members,
and two-space indentation. The handler factories live in the sibling `cli/size`
and `cli/duration` packages.

```bash
sand example completion --config='size:1.5Mi delay:1m30s'
sand example completion json 'children:{worker:{size:1Gi delay:5s}}'
```

For example, `size:2097152 delay:0.25s` is printed as `"size": "2MiB"` and
`"delay": "250ms"`. Zero-valued service sizes and delays are omitted. Size
formatting applies to all registered integer types, including ports and replica
counts.

`sand example completion arguments --config size:1T` prints `"size": "1TB"`
inside `config`, alongside the positional argument values. The inherited flag
can appear before or after `arguments`.

To inspect suggestions directly without installing a shell script:

```bash
go run . completion --complete bash -- example completion --format ""
go run . completion --complete fish -- example completion --size "2M"
go run . completion --complete bash -- example completion --fields = "id,n"
go run . completion --complete bash -- example completion --config = '\{enabled' : true
go run . completion --complete bash -- example completion arguments staging 3 ""
go run . completion --complete bash -- example completion json "server:{" "ho"
go run . completion --complete bash -- example completion json "children:{api:{children:{worker:{" "en"
```

Use `ValueCompletion.Suggestions`, available as `Suggestions` on flags and arguments,
for fixed values such as `[]cli.Suggestion{{Text: "json", Note: "Structured JSON"}}`.
Completion filters these values by the current input prefix.

Callbacks handle comma-separated values, repeated arguments, and relaxed JSON.
They read `Completion.Input` and pass completed values and notes to `Completion.Suggest`.
Repeated arguments can inspect `Completion.Arguments` to omit earlier selections.
`MakeCompletion` sorts `Completion.Output` alphabetically while preserving the order
of suggestions with the same text. `Reply` applies `AddPrefix` and then `CutPrefix`
for inline `--flag=value` syntax and the shell's replacement span.

When Bash needs to prevent automatic replacement, its fixup includes the current
value to preserve the entered text. `Reply` applies the same prefix rules to every
entry. Candidate values and both prefixes are preserved.
