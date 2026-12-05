package cli

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/urfave/cli/v3"

	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/koct9i/sand/cli/jsonr"
	"github.com/koct9i/sand/cli/duration"
	"github.com/koct9i/sand/cli/size"

)

var (
	UnitsMarshalers = json.JoinMarshalers(
		size.SizeMarshalFunc[int](),
		size.SizeMarshalFunc[uint](),
		size.SizeMarshalFunc[int64](),
		size.SizeMarshalFunc[uint64](),
		duration.DurationMarshalFunc(),
	)

	UnitsUnmarshalers = json.JoinUnmarshalers(
		size.SizeUnmarshalFunc[int](),
		size.SizeUnmarshalFunc[uint](),
		size.SizeUnmarshalFunc[int64](),
		size.SizeUnmarshalFunc[uint64](),
		duration.DurationUnmarshalFunc(),
	)

	JSONOptions = json.JoinOptions(
		json.WithMarshalers(UnitsMarshalers),
		json.WithUnmarshalers(UnitsUnmarshalers),
		json.Deterministic(true),
		json.RejectUnknownMembers(true),
		jsontext.WithIndent("  "),
	)
)

// JSONConfig supplies encoding, decoding, and completion options for a JSONFlag.
type JSONConfig struct {
	Options json.Options `json:"-"`
}

// JSONFlag decodes one relaxed JSON document into T. Each occurrence
// replaces the previous value. Completion uses T's schema for key names and
// valid closers, adding colons and commas when a choice is unambiguous.
// Struct and map values accept object members without outer braces.
type JSONFlag[T any] struct {
	cli.FlagBase[T, JSONConfig, JSONValue[T]]
}

var (
	_ Flag                                   = (*JSONFlag[struct{}])(nil)
	_ Completor                              = (*JSONFlag[struct{}])(nil)
	_ cli.ValueCreator[struct{}, JSONConfig] = JSONValue[struct{}]{}
	_ cli.Value                              = (*JSONValue[struct{}])(nil)
)

// TakesValue reports true even for a JSON boolean, which needs an explicit value.
func (*JSONFlag[T]) TakesValue() bool { return true }

// IsMultiValueFlag reports false: arrays and maps are part of one JSON document.
func (*JSONFlag[T]) IsMultiValueFlag() bool { return false }

// TypeName identifies the complete JSON document expected by the flag in help.
func (*JSONFlag[T]) TypeName() string { return "json" }

func (f *JSONFlag[T]) String() string { return cli.FlagStringer(f) }

// GetValue formats the default using the flag's configured JSON options.
func (f *JSONFlag[T]) GetValue() string {
	return (JSONValue[T]{options: f.Config.Options}).ToString(f.Value)
}

func (f *JSONFlag[T]) Complete(_ context.Context, c *Completion) {
	completeJSON[T](c, c.Input, f.Config.Options, true)
}

// bashWordBreaks identifies punctuation that belongs to this flag's value.
func (*JSONFlag[T]) bashWordBreaks() string { return ":" }

type JSONValue[T any] struct {
	val     *T
	options json.Options
}

func (JSONValue[T]) Create(value T, dst *T, config JSONConfig) cli.Value {
	if dst == nil {
		dst = new(T)
	}
	*dst = value
	return &JSONValue[T]{val: dst, options: config.Options}
}

func (v JSONValue[T]) ToString(value T) string {
	options := v.options
	if options == nil {
		options = JSONOptions
	}
	encoded, err := jsonr.Marshal(value, json.Deterministic(true), options)
	if err != nil {
		return fmt.Sprintf("<invalid JSON: %v>", err)
	}
	return string(encoded)
}

func (v *JSONValue[T]) Set(input string) error {
	var value T
	options := v.options
	if options == nil {
		options = JSONOptions
	}
	reader := jsonr.NewRelaxedReader(strings.NewReader(input)).Wrap('?')
	if err := reader.SourceError(json.UnmarshalRead(reader, &value, options)); err != nil {
		return fmt.Errorf("invalid relaxed JSON: %w", err)
	}
	*v.val = value
	return nil
}

func (v *JSONValue[T]) String() string {
	var value T
	if v == nil {
		return (JSONValue[T]{}).ToString(value)
	}
	if v.val != nil {
		value = *v.val
	}
	return v.ToString(value)
}

func (v *JSONValue[T]) Get() any {
	if v == nil || v.val == nil {
		var zero T
		return zero
	}
	return *v.val
}

// JSONArguments parses successive arguments as lines of one relaxed JSON object.
// Outer braces are optional. T describes the object; JSON field names and help
// tags supply completion candidates and descriptions, including nested fields.
// Value completion suggests literals and container openers using their Go types.
type JSONArguments[T any] struct {
	Name        string       `json:"name"`
	Value       T            `json:"value"`
	Destination *T           `json:"-"`
	UsageText   string       `json:"usageText"`
	Options     json.Options `json:"-"`
	// SuggestComma offers continuous JSON completion with commas and closers.
	SuggestComma bool `json:"suggest_comma,omitempty"`

	value *T
}

var (
	_ Argument  = (*JSONArguments[struct{}])(nil)
	_ Completor = (*JSONArguments[struct{}])(nil)
)

func (a *JSONArguments[T]) HasName(name string) bool {
	return name == a.Name
}

// MaxArgs reports that the JSON document consumes all remaining arguments.
func (a *JSONArguments[T]) MaxArgs() int {
	return -1
}

func (a *JSONArguments[T]) Usage() string {
	return (&StringArgs{Name: a.Name, UsageText: a.UsageText, Min: 1, Max: -1}).Usage()
}

func (a *JSONArguments[T]) Get() any {
	if a.value != nil {
		return *a.value
	}
	return a.Value
}

func (a *JSONArguments[T]) Parse(args []string) ([]string, error) {
	count := len(args)
	options := a.Options
	if options == nil {
		options = JSONOptions
	}
	// FIXME: Decode into an isolated copy of Value. This shallow copy shares maps,
	// slices, and pointers with defaults and possibly Destination, so a failed
	// decode can mutate them and Parse(nil) cannot restore the original defaults.
	value := a.Value
	if count > 0 {
		input := strings.Join(args[:count], "\n")
		reader := jsonr.NewRelaxedReader(strings.NewReader(input)).Wrap('?')
		if err := reader.SourceError(json.UnmarshalRead(reader, &value, options)); err != nil {
			return args, fmt.Errorf("invalid relaxed JSON for argument %s: %w", a.Name, err)
		}
	}
	a.value = &value
	if a.Destination != nil {
		*a.Destination = value
	}
	return args[count:], nil
}

// Complete replaces the current shell argument using the preceding JSON words as
// context. It omits keys already present in the current object and accepts
// incomplete input without decoding it into Destination.
func (a *JSONArguments[T]) Complete(_ context.Context, c *Completion) {
	args := c.Arguments
	if len(args) == 0 {
		args = []string{c.Input}
	}
	completeJSON[T](c, strings.Join(args, "\n"), a.Options, a.SuggestComma)
}

func completeJSON[T any](c *Completion, input string, options json.Options, suggestComma bool) {
	if options == nil {
		options = JSONOptions
	}
	word := c.Input
	reader := jsonr.NewRelaxedReader(strings.NewReader(input)).Wrap('?').EscapeForShell(true)
	comp := jsonr.MakeCompletion(reader, options)
	comp.SuggestComma = suggestComma
	c.Debug("completion: JSON token=%q pointer=%q start=%d value=%t closer=%q\n", comp.Token, comp.Pointer, comp.Start, comp.Value, comp.Closer)
	if comp.Start < 0 {
		c.Debug("completion: skip JSON completion inside a comment\n")
		return // The cursor is inside a comment.
	}
	// Translate the token's byte offset from the full input to the current word.
	// For "name:demo\nserver:{ho": wordStart=10, comp.Start=18, tokenOffset=8.
	wordStart := len(input) - len(word)
	tokenOffset := comp.Start - wordStart
	if tokenOffset < 0 {
		c.Debug("completion: skip JSON token starting in an earlier word\n")
		return // The token starts in an earlier shell word.
	}
	prefix := word[:tokenOffset]
	completions := map[string]string{}
	comp.Complete(reflect.TypeFor[T](), completions)
	for replacement, help := range completions {
		c.Suggest(prefix+replacement, help)
	}
}
