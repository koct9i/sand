package cli

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"reflect"
	"strings"

	"github.com/koct9i/sand/jsonr"
	"github.com/urfave/cli/v3"
)

// RelaxedJSONConfig supplies encoding, decoding, and completion options for a RelaxedJSONFlag.
type RelaxedJSONConfig struct {
	Options []json.Options `json:"-"`
}

// RelaxedJSONFlag decodes one relaxed JSON document into T. Each occurrence
// replaces the previous value. Completion uses T's schema for key names and
// valid closers, adding colons and commas when a choice is unambiguous.
// Struct and map values accept object members without outer braces.
type RelaxedJSONFlag[T any] struct {
	cli.FlagBase[T, RelaxedJSONConfig, relaxedJSONValue[T]]
}

var (
	_ Flag                                          = (*RelaxedJSONFlag[struct{}])(nil)
	_ Completor                                     = (*RelaxedJSONFlag[struct{}])(nil)
	_ cli.ValueCreator[struct{}, RelaxedJSONConfig] = relaxedJSONValue[struct{}]{}
	_ cli.Value                                     = (*relaxedJSONValue[struct{}])(nil)
)

// TakesValue reports true even for a JSON boolean, which needs an explicit value.
func (*RelaxedJSONFlag[T]) TakesValue() bool { return true }

// IsMultiValueFlag reports false: arrays and maps are part of one JSON document.
func (*RelaxedJSONFlag[T]) IsMultiValueFlag() bool { return false }

// TypeName identifies the complete JSON document expected by the flag in help.
func (*RelaxedJSONFlag[T]) TypeName() string { return "json" }

func (f *RelaxedJSONFlag[T]) String() string { return cli.FlagStringer(f) }

// GetValue formats the default using the flag's configured JSON options.
func (f *RelaxedJSONFlag[T]) GetValue() string {
	return (relaxedJSONValue[T]{options: f.Config.Options}).ToString(f.Value)
}

func (f *RelaxedJSONFlag[T]) Complete(_ context.Context, c *Completion) {
	completeRelaxedJSON[T](c, c.Input, f.Config.Options, true)
}

// bashWordBreaks identifies punctuation that belongs to this flag's value.
func (*RelaxedJSONFlag[T]) bashWordBreaks() string { return ":" }

type relaxedJSONValue[T any] struct {
	val     *T
	options []json.Options
}

func (relaxedJSONValue[T]) Create(value T, dst *T, config RelaxedJSONConfig) cli.Value {
	if dst == nil {
		dst = new(T)
	}
	*dst = value
	return &relaxedJSONValue[T]{val: dst, options: config.Options}
}

func (v relaxedJSONValue[T]) ToString(value T) string {
	encoded, err := jsonr.Marshal(value, json.Deterministic(true), json.JoinOptions(v.options...))
	if err != nil {
		return fmt.Sprintf("<invalid JSON: %v>", err)
	}
	return string(encoded)
}

func (v *relaxedJSONValue[T]) Set(input string) error {
	var value T
	reader := jsonr.NewRelaxedReader(strings.NewReader(input)).Wrap('?')
	if err := reader.SourceError(json.UnmarshalRead(reader, &value, v.options...)); err != nil {
		return fmt.Errorf("invalid relaxed JSON: %w", err)
	}
	*v.val = value
	return nil
}

func (v *relaxedJSONValue[T]) String() string {
	var value T
	if v == nil {
		return (relaxedJSONValue[T]{}).ToString(value)
	}
	if v.val != nil {
		value = *v.val
	}
	return v.ToString(value)
}

func (v *relaxedJSONValue[T]) Get() any {
	if v == nil || v.val == nil {
		var zero T
		return zero
	}
	return *v.val
}

// RelaxedJSONArguments parses successive arguments as lines of one relaxed JSON object.
// Outer braces are optional. T describes the object; JSON field names and help
// tags supply completion candidates and descriptions, including nested fields.
// Value completion suggests literals and container openers using their Go types.
type RelaxedJSONArguments[T any] struct {
	Name        string         `json:"name"`
	Value       T              `json:"value"`
	Destination *T             `json:"-"`
	UsageText   string         `json:"usageText"`
	Options     []json.Options `json:"-"`
	// SuggestComma offers continuous JSON completion with commas and closers.
	SuggestComma bool `json:"suggest_comma,omitempty"`

	value *T
}

var (
	_ Argument  = (*RelaxedJSONArguments[struct{}])(nil)
	_ Completor = (*RelaxedJSONArguments[struct{}])(nil)
)

func (a *RelaxedJSONArguments[T]) HasName(name string) bool {
	return name == a.Name
}

// MaxArgs reports that the JSON document consumes all remaining arguments.
func (a *RelaxedJSONArguments[T]) MaxArgs() int {
	return -1
}

func (a *RelaxedJSONArguments[T]) Usage() string {
	return (&StringArgs{Name: a.Name, UsageText: a.UsageText, Min: 1, Max: -1}).Usage()
}

func (a *RelaxedJSONArguments[T]) Get() any {
	if a.value != nil {
		return *a.value
	}
	return a.Value
}

func (a *RelaxedJSONArguments[T]) Parse(args []string) ([]string, error) {
	count := len(args)

	// FIXME: Decode into an isolated copy of Value. This shallow copy shares maps,
	// slices, and pointers with defaults and possibly Destination, so a failed
	// decode can mutate them and Parse(nil) cannot restore the original defaults.
	value := a.Value
	if count > 0 {
		input := strings.Join(args[:count], "\n")
		reader := jsonr.NewRelaxedReader(strings.NewReader(input)).Wrap('?')
		if err := reader.SourceError(json.UnmarshalRead(reader, &value, a.Options...)); err != nil {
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
func (a *RelaxedJSONArguments[T]) Complete(_ context.Context, c *Completion) {
	args := c.Arguments
	if len(args) == 0 {
		args = []string{c.Input}
	}
	completeRelaxedJSON[T](c, strings.Join(args, "\n"), a.Options, a.SuggestComma)
}

func completeRelaxedJSON[T any](c *Completion, input string, options []json.Options, suggestComma bool) {
	word := c.Input
	reader := jsonr.NewRelaxedReader(strings.NewReader(input)).Wrap('?').EscapeForShell(true)
	comp := jsonr.MakeCompletion(reader, options...)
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
