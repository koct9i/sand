package jsonr

import (
	"bytes"
	"encoding"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// Completion holds the token and parser state at the end of relaxed JSON input.
type Completion struct {
	// Token is the active token's text, unquoted for strings. Separators and
	// trailing trivia clear it; unfinished escapes retain their encoded text.
	Token string
	// Pointer is the JSON Pointer to the value being completed. While completing
	// an object name, its final component is empty until a colon is entered.
	Pointer string
	// Closer contains the remaining closing quote and containers, innermost first,
	// excluding the implicit Wrap. It can be nonempty even when closing is invalid.
	Closer string
	// Start is the token's source byte offset, including its opening quote.
	// With no active token, it is the source bytes read; -1 means inside a comment.
	Start int
	// Value selects value suggestions rather than object names or a finished document.
	Value bool
	// Keys contains unquoted names already read in the current object, excluding
	// the active name being completed. It is nil outside an object.
	Keys []string
	// Wrap is the inferred or configured implicit container ('{' or '['), or zero.
	Wrap byte
	// SuggestComma offers key names and closing containers, adding colons or
	// commas for an unambiguous choice. With no matches it preserves the input.
	// It is disabled by default.
	SuggestComma bool
	// canClose reports whether the cursor is at a token boundary that permits Closer.
	canClose bool
	// canComma reports whether a token boundary follows a value without a comma.
	canComma bool
	// input is the source spelling replaced at Start; it is empty at a token boundary.
	input string
	// scalar is the kind of a complete scalar value at the cursor, or zero.
	scalar jsontext.Kind
	// finished marks a completed object or array at the cursor so the shell can finish the word.
	finished bool
	// colonPointer identifies a completed object name awaiting its colon after trivia.
	colonPointer string
	// rootName is the pointer for a root string that may name an unwrapped member;
	// "/" also marks an empty root when wrapping is automatic.
	rootName string
}

// MakeCompletion reads input and returns the token at the end of relaxed JSON input,
// its completion position as a JSON Pointer, the closing quotes and containers
// still open, and the token's byte offset in the original input, including any
// opening quote. Value reports whether the cursor is completing a value rather
// than an object name or an already completed document.
// Keys contains the unquoted names already read in the current object, excluding
// the active name being completed. It is nil outside an object.
// A *RelaxedReader input is used directly, preserving its configuration.
// Wrap reports its inferred or configured implicit container, or zero for none.
// Implicit containers stay open at EOF and are excluded from Closer.
// When there is no active token, the offset is the number of source bytes read.
// An offset of -1 means input ends inside a comment.
// String tokens are unquoted. A separator or trailing whitespace clears token;
// arrays then point to the next element, and object names use an empty final
// pointer component until a colon is entered. Incomplete strings with unfinished
// escapes retain their encoded content. Parsing stops at the first syntax error.
// Call EscapeForShell(true) on the reader to accept shell-escaped syntax.
func MakeCompletion(in *RelaxedReader, opts ...jsontext.Options) Completion {
	var c Completion
	autoWrap := in.wrap == '?'
	in.openWrap = true
	in.capture = true
	defer func() {
		in.capture = false
		in.source = nil
	}()
	d := jsontext.NewDecoder(in, append([]jsontext.Options{jsontext.AllowDuplicateNames(true)}, opts...)...)
	var last jsontext.Kind
	var text string
	var err error
	var keyStack [][]string
	for {
		var t jsontext.Token
		t, err = d.ReadToken()
		if err != nil {
			break
		}
		depth := d.StackDepth()
		switch t.Kind() {
		case '{', '[':
			keyStack = append(keyStack, nil)
		case '}', ']':
			keyStack = keyStack[:depth]
		case '"':
			if kind, count := d.StackIndex(depth); kind == '{' && count%2 == 1 {
				keyStack[depth-1] = append(keyStack[depth-1], t.String())
			}
		}
		last, text = t.Kind(), t.String()
	}

	c.Wrap = in.wrap
	c.Start = int(in.inOffset)
	tail := d.UnreadBuffer()
	atToken := in.inOffset > in.triviaEnd
	active := false
	switch last {
	case '"', '0', 'n', 't', 'f':
		active = len(tail) == 0 && atToken
		if active {
			c.Token = text
			c.Start = int(in.lastStart)
		}
	}
	rest := bytes.TrimLeft(tail, " \t\r\n")
	colon := len(rest) > 0 && rest[0] == ':'
	if len(rest) > 0 && (rest[0] == ':' || rest[0] == ',') {
		rest = bytes.TrimLeft(rest[1:], " \t\r\n")
	}
	if atToken && errors.Is(err, io.ErrUnexpectedEOF) && len(rest) > 0 {
		switch {
		case rest[0] == '"':
			c.Start = int(in.lastStart)
			c.Token = string(rest[1:])
			if decoded, err := jsontext.AppendUnquote(nil, string(rest)+`"`); err == nil {
				c.Token = string(decoded)
			}
			if in.last == '"' || in.last == '\'' || in.last == '`' {
				c.Closer = string(in.last)
			}
		case rest[0] == '-' || rest[0] >= '0' && rest[0] <= '9':
			c.Start = int(in.lastStart)
			c.Token = string(rest)
		}
	}

	depth := d.StackDepth()
	path := d.StackPointer()
	kind, count := d.StackIndex(depth)
	if kind == '{' && count%2 == 1 && !active && len(tail) == 0 &&
		errors.Is(in.err, io.EOF) && !in.inComment && errors.Is(err, io.ErrUnexpectedEOF) {
		c.colonPointer = string(path)
	}
	// Only offer closers at a token boundary, so a value prefix such as "t"
	// completes to "true" without competing with "t}". Objects need paired
	// names and values before closing.
	c.canClose = c.Start == int(in.inOffset) && len(rest) == 0 && (kind != '{' || count%2 == 0)
	c.canClose = c.canClose && errors.Is(in.err, io.EOF) && !in.inComment &&
		(errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF))
	if c.Wrap != 0 && depth > 0 {
		outer, _ := d.StackIndex(1)
		c.canClose = c.canClose && outer == jsontext.Kind(c.Wrap)
	}
	c.canComma = c.canClose && count > 0 && in.last != ',' && (kind == '[' || kind == '{')
	base := path
	if count > 0 {
		base = path.Parent()
	}
	switch kind {
	case '{':
		c.Keys = keyStack[depth-1]
		if active && count%2 == 1 {
			c.Keys = c.Keys[:len(c.Keys)-1]
		}
		c.Value = count%2 == 1 && colon || count%2 == 0 && active
		if c.Value {
			c.Pointer = string(path)
		} else {
			c.Pointer = string(base.AppendToken(""))
		}
	case '[':
		c.Value = true
		if active {
			count--
		}
		c.Pointer = string(base.AppendToken(strconv.FormatInt(count, 10)))
	default:
		c.Value = count == 0 || active
		if autoWrap && last == '"' && errors.Is(err, io.EOF) {
			c.rootName = string(jsontext.Pointer("").AppendToken(text))
		} else if autoWrap && errors.Is(err, io.ErrUnexpectedEOF) && len(rest) > 0 && rest[0] == '"' {
			c.rootName = string(jsontext.Pointer("").AppendToken(c.Token))
		}
	}
	if active && c.Value && errors.Is(in.err, io.EOF) &&
		(errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)) {
		c.scalar = last
	}
	if c.Start == int(in.lastStart) {
		c.input = string(in.source)
	}
	if autoWrap && depth == 0 && count == 0 && errors.Is(err, io.EOF) {
		c.rootName = "/" // No scalar has selected a container yet.
	}
	closing := make([]byte, 0, len(c.Closer)+depth)
	closing = append(closing, c.Closer...)
	for i := depth; i > 0; i-- {
		kind, _ := d.StackIndex(i)
		if kind == '{' {
			closing = append(closing, '}')
		} else {
			closing = append(closing, ']')
		}
	}
	c.Closer = string(closing)
	switch c.Wrap {
	case '{':
		c.Closer = strings.TrimSuffix(c.Closer, "}")
	case '[':
		c.Closer = strings.TrimSuffix(c.Closer, "]")
	}
	if in.inComment {
		c.Start = -1
	}
	c.finished = errors.Is(in.err, io.EOF) && atToken && len(tail) == 0 && (last == '}' || last == ']')
	return c
}

// Complete adds matching relaxed JSON replacements and descriptions to completions.
// s may be a value, a pointer to one (including nil), or its reflect.Type.
// Value selects between value suggestions and object names.
// Field names respect JSON tags and embedded structs, exclude Keys, and include
// a following colon. String-keyed maps suggest key placeholders or the entered
// name followed by a colon. Key and value suggestions combine the field help,
// when present, and their JSON Pointer.
// With Wrap('?'), root string prefixes complete member names for object schemas.
// An empty automatic root also offers an opening brace with note "open /".
// A completed object or array returns an empty replacement
// so shells can finish the current word, alongside container closers.
// After a completed object name and trailing trivia, only its missing colon is suggested.
// Closing suggestions close the innermost container with "close" followed by its
// JSON Pointer with a trailing slash. When multiple containers remain open, a
// separate suggestion closes all of them with the note "close /". By default,
// they appear only at a token boundary or after a completed container. MakeCompletion records
// closing state during its initial parse; Complete does not parse the input again.
// Comments produce no suggestions.
// With SuggestComma enabled, keys omit colons while multiple choices remain;
// a single key match also offers its colon. Complete values offer commas and
// container closers. The original input is
// used as a fallback when nothing matches. Commas are offered only inside objects
// and arrays, never after an existing comma.
func (c Completion) Complete(s any, completions map[string]string) {
	if completions == nil || c.Start < 0 {
		return
	}
	if c.colonPointer != "" {
		completions[":"] = c.colonPointer
		return
	}
	root := completionRoot(s)
	if c.rootName != "" && !c.Value && completionObject(root) {
		completions[":"] = c.rootName
		return
	}

	switch {
	case c.finished:
		if !c.SuggestComma {
			completions[""] = ""
		}
	case c.Value:
		c.completeValue(root, completions)
		if c.SuggestComma && c.scalar != 0 && completionAcceptsScalar(completionAt(root, jsontext.Pointer(c.Pointer)), c.scalar) {
			c.completeValueEnd(c.input, completions)
		}
	case c.Pointer != "":
		c.completeFields(root, completions)
	}

	if c.canClose {
		if c.Wrap == 0 && c.rootName == "/" && completionObject(root) {
			completions["{"] = "open /"
		}
		c.completeClosers("", completions)
	}

	if c.SuggestComma {
		if c.canComma {
			completions[","] = c.punctuationNote("comma")
		}
		if len(completions) == 0 {
			completions[c.input] = ""
		}
	}
}

func (c Completion) completeValueEnd(value string, completions map[string]string) {
	if c.Pointer != "" {
		completions[value+","] = c.punctuationNote("comma")
	}
	c.completeClosers(value, completions)
}

func (c Completion) completeClosers(value string, completions map[string]string) {
	// A replacement value includes or replaces any quote that was left open.
	if closer := strings.TrimLeft(c.Closer, "\"'`"); closer != "" {
		completions[value+closer[:1]] = c.punctuationNote("close")
		if len(closer) > 1 {
			completions[value+closer] = "close /"
		}
	}
}

func (c Completion) punctuationNote(kind string) string {
	container := jsontext.Pointer(c.Pointer).Parent().AppendToken("")
	return kind + " " + string(container)
}

// completionAcceptsScalar checks the schema's JSON kind without invoking custom unmarshaling.
func completionAcceptsScalar(t reflect.Type, kind jsontext.Kind) bool {
	if t == nil {
		return false
	}
	if kind == 'n' {
		switch t.Kind() {
		case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Interface:
			return true
		default:
			return false
		}
	}
	t = completionType(t)
	if reflect.PointerTo(t).Implements(reflect.TypeFor[encoding.TextUnmarshaler]()) {
		return kind == '"'
	}
	switch t.Kind() {
	case reflect.Interface:
		return t.NumMethod() == 0
	case reflect.Bool:
		return kind == 't' || kind == 'f'
	case reflect.String:
		return kind == '"'
	case reflect.Array, reflect.Slice:
		return t.Elem().Kind() == reflect.Uint8 && kind == '"'
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64:
		return kind == '0'
	default:
		return false
	}
}

func (c Completion) completeFields(root reflect.Type, completions map[string]string) {
	p := jsontext.Pointer(c.Pointer)
	if c.Pointer != "" {
		if !p.IsValid() || !strings.HasSuffix(c.Pointer, "/") {
			return
		}
		p = p.Parent()
	}
	t := completionType(completionAt(root, p))
	if t == nil {
		return
	}
	var last string
	suggest := func(name, note string) {
		if !strings.HasPrefix(name, c.Token) || slices.Contains(c.Keys, name) {
			return
		}
		if encoded, err := Marshal(name); err == nil {
			last = string(encoded)
			completions[string(encoded)+":"] = note
		}
	}
	switch t.Kind() {
	case reflect.Struct:
		for name, field := range completionFields(t) {
			if !field.ambiguous {
				note := strings.TrimSpace(field.help + " " + string(p.AppendToken(name)))
				suggest(name, note)
			}
		}
	case reflect.Map:
		if t.Key().Kind() != reflect.String {
			return
		}
		keys := []string{c.Token}
		if c.Token == "" {
			keys = []string{"_key_"}
		}
		for _, name := range keys {
			suggest(name, string(p.AppendToken(name)))
		}
	}
	if c.SuggestComma && len(completions) == 1 {
		completions[last] = ""
	}
}

func (c Completion) completeValue(root reflect.Type, completions map[string]string) {
	field := completionFieldAt(root, jsontext.Pointer(c.Pointer))
	t := field.typ
	if t == nil {
		return
	}
	note := strings.TrimSpace(field.help + " " + c.Pointer)
	values := completions
	if c.SuggestComma {
		values = map[string]string{}
	}
	valueType := t
	nullable := t.Kind() == reflect.Pointer
	t = completionType(t)
	nullable = nullable || t.Kind() == reflect.Map || t.Kind() == reflect.Slice || t.Kind() == reflect.Interface
	var candidates []string
	stringValues := false
	switch {
	case c.rootName != "" && completionObject(t):
		// A root string can be an unfinished member name of an implicit object.
		fields := c
		fields.Pointer = "/"
		fields.completeFields(root, values)
	case reflect.PointerTo(t).Implements(reflect.TypeFor[encoding.TextUnmarshaler]()):
		candidates = []string{`"`}
	default:
		switch t.Kind() {
		case reflect.Struct:
			candidates = []string{"{"}
			// The empty object's closer is another choice alongside its fields.
			fields := map[string]string{"}": "close " + string(jsontext.Pointer(c.Pointer).AppendToken(""))}
			Completion{
				Pointer:      string(jsontext.Pointer(c.Pointer).AppendToken("")),
				SuggestComma: c.SuggestComma,
			}.completeFields(root, fields)
			for name, help := range fields {
				candidate := "{" + name
				if strings.HasPrefix(candidate, c.Token) {
					values[candidate] = help
				}
			}
		case reflect.Map:
			candidates = []string{"{"}
		case reflect.Array, reflect.Slice:
			if t.Elem().Kind() == reflect.Uint8 {
				if t.Kind() == reflect.Array && t.Len() != 0 {
					candidates = []string{`"`}
				} else {
					candidates = []string{`""`}
				}
			} else {
				candidates = []string{"["}
			}
		case reflect.Bool:
			candidates = []string{jsontext.True.String(), jsontext.False.String()}
		case reflect.String:
			stringValues = true
			if c.Token == "" {
				candidates = []string{"", "_str_"}
			} else {
				candidates = []string{c.Token}
			}
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
			reflect.Float32, reflect.Float64:
			if c.Token == "" {
				candidates = []string{"", "0"}
			} else {
				candidates = []string{c.Token}
			}
		case reflect.Interface:
			if t.NumMethod() == 0 {
				candidates = []string{"{", "[", jsontext.True.String(), jsontext.False.String(), `""`, "0"}
			}
		default:
			return
		}
	}
	if nullable {
		candidates = append(candidates, jsontext.Null.String())
	}
	for _, candidate := range candidates {
		if strings.HasPrefix(candidate, c.Token) {
			if c.SuggestComma && stringValues && c.Token == "" && c.scalar == 0 && (candidate == "" || candidate == "_str_") {
				values[candidate] = note
				continue // Offer an empty string prefix and a placeholder before completing a value.
			}
			if c.SuggestComma && c.scalar != 0 && candidate == c.Token && completionAcceptsScalar(valueType, c.scalar) {
				candidate = c.input
			} else if c.SuggestComma && stringValues && !(nullable && candidate == "null") {
				encoded, err := Marshal(candidate)
				if err != nil {
					continue
				}
				candidate = string(encoded)
			}
			values[candidate] = note
		}
	}
	if !c.SuggestComma {
		return
	}
	maps.Copy(completions, values)
	if len(values) == 1 && len(completions) == 1 {
		for value := range values {
			if jsontext.Value(value).IsValid() || stringValues && isBareString([]byte(value)) {
				c.completeValueEnd(value, completions)
			}
		}
	}
}

func completionObject(t reflect.Type) bool {
	t = completionType(t)
	if t == nil || t.Kind() != reflect.Struct && t.Kind() != reflect.Map {
		return false
	}
	ptr := reflect.PointerTo(t)
	return !ptr.Implements(reflect.TypeFor[encoding.TextUnmarshaler]()) &&
		!ptr.Implements(reflect.TypeFor[json.Unmarshaler]()) &&
		!ptr.Implements(reflect.TypeFor[json.UnmarshalerFrom]())
}

func completionRoot(s any) reflect.Type {
	if t, ok := s.(reflect.Type); ok {
		return t
	}
	return reflect.TypeOf(s)
}

func completionAt(t reflect.Type, pointer jsontext.Pointer) reflect.Type {
	return completionFieldAt(t, pointer).typ
}

// completionFieldAt retains field help through map keys and array indices.
func completionFieldAt(t reflect.Type, pointer jsontext.Pointer) completionField {
	if !pointer.IsValid() {
		return completionField{}
	}
	field := completionField{typ: t}
	for name := range pointer.Tokens() {
		t = completionType(field.typ)
		if t == nil {
			return completionField{}
		}
		switch t.Kind() {
		case reflect.Struct:
			next, ok := completionFields(t)[name]
			if !ok || next.ambiguous {
				return completionField{}
			}
			field = next
		case reflect.Array, reflect.Slice:
			i, err := strconv.ParseUint(name, 10, 64)
			if err != nil || strconv.FormatUint(i, 10) != name || t.Kind() == reflect.Array && i >= uint64(t.Len()) {
				return completionField{}
			}
			field.typ = t.Elem()
		case reflect.Map:
			field.typ = t.Elem()
		default:
			return completionField{}
		}
	}
	return field
}

func completionType(t reflect.Type) reflect.Type {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}

type completionField struct {
	typ       reflect.Type
	help      string
	depth     int
	tagged    bool
	ambiguous bool
}

func completionFields(t reflect.Type) map[string]completionField {
	fields := make(map[string]completionField)
	visiting := make(map[reflect.Type]bool)
	var visit func(reflect.Type, int)
	visit = func(t reflect.Type, depth int) {
		if visiting[t] {
			return
		}
		visiting[t] = true
		defer delete(visiting, t)
		for i := range t.NumField() {
			f := t.Field(i)
			if !f.IsExported() || f.Tag.Get("json") == "-" {
				continue
			}
			name, tagged, embedded, ok := completionFieldName(f)
			if !ok {
				continue
			}
			if embedded {
				if ft := completionType(f.Type); ft.Kind() == reflect.Struct {
					visit(ft, depth+1)
				}
				continue
			}
			field := completionField{typ: f.Type, help: f.Tag.Get("help"), depth: depth, tagged: tagged}
			old, exists := fields[name]
			switch {
			case !exists || depth < old.depth || depth == old.depth && tagged && !old.tagged:
				fields[name] = field
			case depth == old.depth && tagged == old.tagged:
				old.ambiguous = true
				fields[name] = old
			}
		}
	}
	visit(t, 0)
	return fields
}

func completionFieldName(f reflect.StructField) (name string, tagged, embedded, ok bool) {
	tag := f.Tag.Get("json")
	options := ""
	if strings.HasPrefix(tag, "'") {
		end := 1
		for end < len(tag) {
			c := tag[end]
			end++
			if c == '\\' {
				end++
			} else if c == '\'' {
				break
			}
		}
		if end > len(tag) || Unmarshal([]byte(tag[:end]), &name) != nil {
			return "", false, false, false
		}
		options = strings.TrimPrefix(tag[end:], ",")
		tagged = true
	} else {
		name, options, _ = strings.Cut(tag, ",")
		tagged = name != ""
		if !tagged {
			name = f.Name
		}
	}
	embedded = f.Anonymous && !tagged
	for option := range strings.SplitSeq(options, ",") {
		if option == "embed" {
			embedded = true
		}
	}
	return name, tagged, embedded, true
}
