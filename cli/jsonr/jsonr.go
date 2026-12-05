// Package jsonr encodes and decodes relaxed JSON using encoding/json/v2.
//
// In addition to standard JSON, decoding accepts // and /* */ comments,
// optional and trailing commas in objects and arrays, single- and backtick-quoted
// strings, and bare strings with punctuation and backslash escapes, such as
// a/b, hello\ world, 1.5s, and -1Mi. JSON numbers and the keywords true, false,
// and null require quotes or escapes when used as string values. Object names
// may use reserved words without quotes.
// Wrap('?') infers an object or array from the first scalar and following token.
// EscapeForShell(true) also accepts backslash-escaped syntax for shell input.
// Quoted strings use JSON escapes, allow escaping their matching delimiter,
// and support backslash line continuations.
// All other JSON syntax and the validation and Go value semantics of
// encoding/json/v2 are preserved.
//
// Encoding omits commas between elements and members, and omits quotes from
// strings accepted as bare strings when their encoded content is at most 256
// bytes. Compact output uses spaces as separators. Other strings, including
// strings containing escapes, remain double-quoted. Comments, quote styles, and
// trailing commas are not preserved through a round trip.
// Both encoding/json/v2 and encoding/json/jsontext options are accepted.
// Decoder error byte offsets refer to the relaxed source; positions inside
// rewritten strings may be approximate.
package jsonr

import (
	"bufio"
	"bytes"
	"io"

	"encoding/json/jsontext"
	"encoding/json/v2"
)

// Unmarshal decodes exactly one relaxed JSON value into out, which must be a
// non-nil pointer. Surrounding whitespace and comments are allowed.
func Unmarshal(in []byte, out any, opts ...json.Options) error {
	src := NewRelaxedReader(bytes.NewReader(in))
	return src.SourceError(json.UnmarshalRead(src, out, opts...))
}

// Marshal encodes in as relaxed JSON without commas or a terminating newline.
func Marshal(in any, opts ...json.Options) ([]byte, error) {
	b, err := json.Marshal(in, opts...)
	if err != nil {
		return nil, err
	}
	var w RelaxedWriter
	return w.appendRelaxed(b[:0], b), nil
}

func NewDecoder(r io.Reader, opts ...json.Options) *Decoder {
	return &Decoder{d: jsontext.NewDecoder(NewRelaxedReader(r), opts...)}
}

func NewEncoder(w io.Writer, opts ...json.Options) *Encoder {
	return &Encoder{e: jsontext.NewEncoder(NewRelaxedWriter(w), opts...)}
}

type Decoder struct {
	d *jsontext.Decoder
}

func (d *Decoder) Decode(v any) error {
	return json.UnmarshalDecode(d.d, v)
}

type Encoder struct {
	e *jsontext.Encoder
}

func (e *Encoder) Encode(v any) error {
	return json.MarshalEncode(e.e, v)
}

const maxUnquotedStringBytes = 256

// RelaxedWriter converts valid JSON to relaxed JSON, omitting commas and
// unquoting strings that need no escapes and have at most 256 bytes of content.
// It does not validate syntax. Short strings may be buffered across writes;
// complete JSON values need no additional flush.
type RelaxedWriter struct {
	out      io.Writer
	buf      []byte
	str      []byte // Encoded content and surrounding quotes.
	inString bool
	escaped  bool
	quoted   bool
	comma    bool
	err      error
}

// NewRelaxedWriter writes relaxed JSON to out.
func NewRelaxedWriter(out io.Writer) *RelaxedWriter {
	return &RelaxedWriter{out: out}
}

// Write converts p to relaxed JSON. The returned count is the number of input
// bytes consumed. An output error is retained and returned by subsequent writes.
func (w *RelaxedWriter) Write(p []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	if len(p) == 0 {
		return 0, nil
	}
	w.buf = w.appendRelaxed(w.buf[:0], p)
	if len(w.buf) > 0 {
		var n int
		n, w.err = w.out.Write(w.buf)
		if n < len(w.buf) && w.err == nil {
			w.err = io.ErrShortWrite
		}
	}
	return len(p), w.err
}

// appendString consumes the current string and returns the remaining input.
func (w *RelaxedWriter) appendString(out, p []byte) ([]byte, []byte) {
	for i, c := range p {
		if w.escaped {
			w.escaped = false
		} else if c == '\\' {
			w.escaped = true
		} else if c == '"' {
			w.inString = false
			if w.quoted {
				out = append(out, '"')
			} else {
				w.str = append(w.str, '"')
				content := w.str[1 : len(w.str)-1]
				if isBareString(content) {
					out = append(out, content...)
				} else {
					out = append(out, w.str...)
				}
			}
			return out, p[i+1:]
		}
		if !w.quoted && len(w.str) == maxUnquotedStringBytes+1 {
			out = append(out, w.str...)
			w.quoted = true
		}
		if w.quoted {
			out = append(out, c)
		} else {
			w.str = append(w.str, c)
		}
	}
	return out, nil
}

// appendRelaxed can convert a complete JSON value in place with out = p[:0].
func (w *RelaxedWriter) appendRelaxed(out, p []byte) []byte {
	if w.inString {
		out, p = w.appendString(out, p)
	}
	for len(p) > 0 {
		c := p[0]
		p = p[1:]
		if w.comma {
			if !isSpace(c) {
				out = append(out, ' ')
			}
			w.comma = false
		}
		switch c {
		case ',':
			w.comma = true
		case '"':
			w.inString = true
			w.quoted = false
			w.str = append(w.str[:0], '"')
			out, p = w.appendString(out, p)
		default:
			out = append(out, c)
		}
	}
	return out
}

// RelaxedReader transforms JSON tokens without syntax validation.
// With Wrap('?'), a root scalar followed by another token starts an implicit
// object for ':', or an array otherwise. A lone scalar remains unwrapped.
// Whitespace and comments between tokens are discarded.
type RelaxedReader struct {
	in   *bufio.Reader
	buf  []byte
	last byte
	err  error
	// Wrap input with "[]" or "{}"; '?' enables container autodetection.
	wrap         byte
	openWrap     bool // Leave an implicit container open at EOF for completion.
	shellEscapes bool // Accept backslash-escaped syntax for shell input.
	// Shift from input to output at the start of last token.
	lastShift int64
	lastStart int64 // Source byte offset at the start of the last token.
	triviaEnd int64 // Source byte offset after the last whitespace or comment.
	inOffset  int64
	outOffset int64
	inComment bool
	// Completion captures the current token's source spelling, including quotes.
	capture bool
	source  []byte
}

func NewRelaxedReader(in io.Reader) *RelaxedReader {
	return &RelaxedReader{in: bufio.NewReader(in)}
}

func (r *RelaxedReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for len(r.buf) == 0 && r.err == nil {
		r.err = r.fill()
		if r.err != nil && r.wrap == '?' {
			r.wrap = 0
		}
		if r.err == io.EOF {
			if r.outOffset == 0 && r.wrap != 0 {
				r.emit(r.wrap)
			}
			if !r.openWrap {
				switch r.wrap {
				case '[':
					r.emit(']')
				case '{':
					r.emit('}')
				}
			}
		}
	}
	n := copy(p, r.buf)
	r.buf = r.buf[n:]
	if len(r.buf) == 0 {
		return n, r.err
	}
	return n, nil
}

func (r *RelaxedReader) SourceError(err error) error {
	switch e := err.(type) {
	case *jsontext.SyntacticError:
		copy := *e
		copy.ByteOffset = r.sourceOffset(copy.ByteOffset)
		return &copy
	case *json.SemanticError:
		copy := *e
		copy.ByteOffset = r.sourceOffset(copy.ByteOffset)
		copy.Err = r.SourceError(e.Err)
		return &copy
	default:
		return err
	}
}

func (r *RelaxedReader) sourceOffset(offset int64) int64 {
	if offset == r.outOffset {
		return r.inOffset // Include any discarded trailing trivia.
	}
	// Rewrites within a string can make positions inside that token approximate.
	return offset - r.lastShift
}

// Wrap encloses the input in an array ('[') or object ('{'), or detects an
// implicit object or array from the first scalar and following token ('?').
// A following ':' selects an object; another token selects an array. A lone
// scalar, initial container, or initial punctuation remains unwrapped.
// Explicit array and object wrapping always add an outer container.
// Call it before reading; zero disables wrapping and autodetection.
// Wrap returns r so it can be chained with NewRelaxedReader.
func (r *RelaxedReader) Wrap(wrap byte) *RelaxedReader {
	r.wrap = wrap
	return r
}

// EscapeForShell enables or disables shell escapes in the input.
// It unescapes backslashes before {}[]:, single and double quotes, and backslashes.
// One shell escape layer is removed before parsing relaxed JSON, including
// inside strings and comments, in the same streaming pass.
// Call it before reading; shell escapes are disabled by default.
// EscapeForShell returns r so it can be chained with NewRelaxedReader and Wrap.
func (r *RelaxedReader) EscapeForShell(enabled bool) *RelaxedReader {
	r.shellEscapes = enabled
	return r
}

func (r *RelaxedReader) emit(b ...byte) {
	r.buf = append(r.buf, b...)
	r.outOffset += int64(len(b))
}

// peek treats escaped punctuation as syntax when shell escapes are enabled.
func (r *RelaxedReader) peek() (byte, error) {
	b, err := r.in.Peek(1)
	if err != nil {
		return 0, err
	}
	c := b[0]
	if c == '\\' && r.shellEscapes {
		if pair, err := r.in.Peek(2); err == nil && isShellSyntax(pair[1]) {
			return pair[1], nil
		}
	}
	return c, nil
}

func isShellSyntax(c byte) bool {
	switch c {
	case '{', '}', '[', ']', ':', ',', '"', '\'', '\\':
		return true
	}
	return false
}

// readByte consumes the same shell escape layer recognized by peek.
func (r *RelaxedReader) readByte() (byte, error) {
	c, err := r.readRawByte()
	if err == nil && c == '\\' && r.shellEscapes {
		if b, err := r.in.Peek(1); err == nil && isShellSyntax(b[0]) {
			return r.readRawByte()
		}
	}
	return c, err
}

func (r *RelaxedReader) readRawByte() (byte, error) {
	b, err := r.in.ReadByte()
	if err == nil {
		r.inOffset++
		if r.capture {
			r.source = append(r.source, b)
		}
	}
	return b, err
}

func (r *RelaxedReader) fill() error {
	if ok, err := r.trivia(); ok || err != nil {
		return err
	}
	if r.outOffset == 0 && (r.wrap == '[' || r.wrap == '{') {
		r.emit(r.wrap)
		r.last = r.wrap
		return nil
	}
	c, err := r.peek()
	if err != nil {
		return err
	}
	if r.needsComma(c) {
		r.lastShift = r.outOffset - r.inOffset
		r.emit(',')
		r.last = ','
		return nil
	}
	startShift := r.outOffset - r.inOffset
	maybeWrap := r.outOffset == 0 && r.wrap == '?'
	if maybeWrap {
		r.wrap = 0 // Record only the container actually inferred below.
	}
	scalar := false
	r.lastStart = r.inOffset
	if r.capture {
		r.source = r.source[:0]
	}
	_, err = r.readByte()
	if err != nil {
		return err
	}
	r.lastShift = startShift
	switch c {
	case '{', '[', '}', ']', ':':
		r.emit(c)
	case ',':
		err = r.comma()
	case '"', '\'', '`':
		scalar = true
		err = r.string(c)
	default:
		scalar = true
		err = r.bare(c)
	}
	r.last = c
	if maybeWrap && scalar && err == nil {
		err = r.detectWrap()
	}
	return err
}

// detectWrap chooses an object for a following colon, or an array otherwise.
func (r *RelaxedReader) detectWrap() error {
	next, err := r.peekAfterTrivia()
	if err != nil {
		return err
	}
	r.wrap = '['
	if next == ':' {
		r.wrap = '{'
	}
	r.buf = append(r.buf, 0)
	copy(r.buf[1:], r.buf)
	r.buf[0] = r.wrap
	r.outOffset++
	r.lastShift++
	return nil
}

// peekAfterTrivia discards whitespace and comments before peeking at the next token.
func (r *RelaxedReader) peekAfterTrivia() (byte, error) {
	for {
		ok, err := r.trivia()
		if err != nil {
			return 0, err
		}
		if !ok {
			break
		}
	}
	return r.peek()
}

func (r *RelaxedReader) needsComma(next byte) bool {
	// Adjacent values, including object names, need a separator.
	switch r.last {
	case 0, '{', '[', ':', ',':
		return false
	}
	return next != ',' && next != ':' && next != '}' && next != ']'
}

func (r *RelaxedReader) comma() error {
	// Keep the comma's width. The preceding token
	// keeps empty or repeated commas from disappearing during normalization.
	r.emit(',')
	for {
		ok, err := r.trivia()
		if err != nil && err != io.EOF {
			return err
		}
		if !ok || err == io.EOF {
			break
		}
	}
	next, err := r.peek()
	if err != nil && err != io.EOF {
		return err
	}
	switch r.last {
	case 0, '{', '[', ':', ',':
	default:
		if next == '}' || next == ']' || err == io.EOF && (r.wrap == '[' || r.wrap == '{') {
			r.buf[0] = ' '
		}
	}
	return err
}

func (r *RelaxedReader) string(quote byte) error {
	r.emit('"')
	for {
		c, err := r.readByte()
		if err != nil {
			return err
		}
		switch {
		case c == quote:
			r.emit('"')
			return nil
		case c == '\\':
			next, err := r.readByte()
			if err != nil {
				r.emit('\\')
				return err
			}
			if next == '\n' || next == '\r' {
				// A backslash continues the string across a physical line ending.
				if next == '\r' {
					if c, err := r.peek(); err == nil && c == '\n' {
						r.readByte() // Treat CRLF as one line ending.
					}
				}
				continue
			}
			if quote != '"' && next == quote {
				r.emit(next)
			} else {
				r.emit('\\', next)
			}
		case c == '"': // An unescaped double quote inside another quote style.
			r.emit('\\')
			r.emit('"')
		default:
			r.emit(c)
		}
	}
}

// bare buffers a token until its type is known. Escapes and a following colon
// force string type, so keywords and numbers can be escaped values or bare names.
func (r *RelaxedReader) bare(c byte) error {
	// Leave room for an implicit object opener and the opening quote.
	r.buf = append(r.buf, 0, 0)
	escaped, unfinished := false, false
	var err error
	for {
		if c == '\\' {
			escaped = true
			if err = r.bareEscape(); err != nil {
				unfinished = true
				break
			}
		} else {
			r.buf = append(r.buf, c)
		}
		c, err = r.peek()
		if err != nil || isDelimiter(c) {
			break
		}
		if c == '/' {
			if pair, peekErr := r.in.Peek(2); peekErr == nil && (pair[1] == '/' || pair[1] == '*') {
				break
			}
		}
		if c, err = r.readByte(); err != nil {
			break
		}
	}
	end := len(r.buf)
	b := r.buf[2:end]
	stringToken := escaped || isBareString(b)
	if !stringToken && err == nil {
		// A colon makes even a reserved word a name. Keep its source spelling,
		// and preserve the token's offset while consuming any trailing trivia.
		shift := r.lastShift
		c, err = r.peekAfterTrivia()
		r.lastShift = shift
		stringToken = err == nil && c == ':'
	}
	// Trivia may have buffered an unfinished block comment after the token.
	b, tail := r.buf[2:end], r.buf[end:]
	r.buf = r.buf[:0]
	if stringToken {
		r.emit('"')
		r.emit(b...)
		if !unfinished {
			r.emit('"')
		}
	} else {
		r.emit(b...)
	}
	r.buf = append(r.buf, tail...)
	return err
}

// bareEscape quotes the next source character literally, except for Unicode
// escapes. Preserve those for jsontext to validate, including surrogate pairs.
func (r *RelaxedReader) bareEscape() error {
	c, err := r.readByte()
	if err != nil {
		r.buf = append(r.buf, '\\')
		return err
	}
	switch {
	case c == 'u':
		r.buf = append(r.buf, '\\', 'u')
		for range 4 {
			c, err := r.readByte()
			if err != nil {
				return err
			}
			r.buf = append(r.buf, c)
		}
	case c == '"' || c == '\\':
		r.buf = append(r.buf, '\\', c)
	case c < 0x20:
		const hex = "0123456789abcdef"
		r.buf = append(r.buf, '\\', 'u', '0', '0', hex[c>>4], hex[c&15])
	default:
		r.buf = append(r.buf, c)
	}
	return nil
}

// trivia discards one whitespace byte or comment. needsComma keeps adjacent
// values separate, including when a comment separates them, e.g. 1/*c*/2.
func (r *RelaxedReader) trivia() (bool, error) {
	c, err := r.peek()
	if err != nil {
		return false, err
	}
	switch {
	case isSpace(c):
		r.readByte()
	case c == '/':
		prefix, peekErr := r.in.Peek(2)
		if peekErr != nil {
			if peekErr == io.EOF {
				return false, nil // A lone slash is a bare string.
			}
			return false, peekErr
		}
		switch prefix[1] {
		case '/':
			r.in.Discard(2)
			r.inOffset += 2 // already peeked
			err = r.lineComment()
		case '*':
			r.in.Discard(2)
			r.inOffset += 2 // already peeked
			r.inComment = true
			start := len(r.buf)
			r.buf = append(r.buf, '/', '*')
			var prev byte
			for {
				c, err := r.readByte()
				if err != nil {
					// Leave an unfinished comment for jsontext to reject.
					if err == io.EOF {
						b := r.buf[start:]
						r.buf = r.buf[:start]
						r.emit(b...)
					} else {
						r.buf = r.buf[:start]
					}
					return true, err
				}
				r.buf = append(r.buf, c)
				if prev == '*' && c == '/' {
					r.inComment = false
					r.buf = r.buf[:start]
					break
				}
				prev = c
			}
		default:
			return false, nil
		}
	default:
		return false, nil
	}
	if r.last == 0 {
		r.lastShift = r.outOffset - r.inOffset
	}
	r.triviaEnd = r.inOffset
	return true, err
}

func (r *RelaxedReader) lineComment() error {
	r.inComment = true
	for {
		c, err := r.readByte()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if c == '\n' || c == '\r' {
			r.inComment = false
			return nil
		}
	}
}

func isDelimiter(c byte) bool {
	return isSpace(c) || c == '{' || c == '}' || c == '[' || c == ']' ||
		c == ',' || c == ':' || c == '"' || c == '\'' || c == '`'
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n'
}

// isBareString reports whether b is a simple-value needing no quotes or escapes.
func isBareString(b []byte) bool {
	switch string(b) {
	case "true", "false", "null":
		return false
	}
	if len(b) == 0 || isNumber(b) {
		return false
	}
	for i, c := range b {
		if c < 0x20 || isDelimiter(c) || c == '\\' ||
			c == '/' && i+1 < len(b) && (b[i+1] == '/' || b[i+1] == '*') {
			return false
		}
	}
	return true
}

// isNumber matches the specification's complete parsable-number grammar:
// [+-]?[0-9]*\.?[0-9]+([Ee][+-]?[0-9]+)?.
// This detects reserved words; jsontext still validates JSON number syntax.
func isNumber(b []byte) bool {
	i := 0
	if len(b) > 0 && (b[0] == '+' || b[0] == '-') {
		i++
	}
	start := i
	for i < len(b) && b[i] >= '0' && b[i] <= '9' {
		i++
	}
	if i < len(b) && b[i] == '.' {
		i++
		start = i
		for i < len(b) && b[i] >= '0' && b[i] <= '9' {
			i++
		}
	}
	if i == start {
		return false
	}
	if i < len(b) && (b[i] == 'e' || b[i] == 'E') {
		i++
		if i < len(b) && (b[i] == '+' || b[i] == '-') {
			i++
		}
		start = i
		for i < len(b) && b[i] >= '0' && b[i] <= '9' {
			i++
		}
		if i == start {
			return false
		}
	}
	return i == len(b)
}
