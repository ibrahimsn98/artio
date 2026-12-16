package tomledit

import (
	"errors"
	"fmt"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// kind classifies a statement.
type kind uint8

const (
	blankLine   kind = iota // empty, or spaces and tabs only
	commentLine             // a comment on a line of its own
	tableHeader             // [a.b]
	arrayHeader             // [[a.b]]
	keyValue                // a.b = value; the value may span several lines
)

// stmt is one statement of a document: a single line, or several for a
// key/value pair whose value is a multi-line string, array or inline table.
type stmt struct {
	kind       kind
	start, end int      // the statement's whole lines; end is just past the line break
	key        []string // decoded header path or dotted key
	valStart   int      // value of a key/value pair, without the space
	valEnd     int      // and comment that may follow it
}

// scanner splits a valid TOML document into statements. It knows just
// enough of the syntax to find where each statement ends; go-toml has
// already checked the document, so it only needs to find, not to validate.
type scanner struct {
	src string
	pos int
}

// scan returns the statements of src, in order, covering all of it.
func scan(src string) ([]stmt, error) {
	s := scanner{src: src}
	var stmts []stmt
	for s.pos < len(src) {
		st, err := s.statement()
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", strings.Count(src[:s.pos], "\n")+1, err)
		}
		stmts = append(stmts, st)
	}
	return stmts, nil
}

func (s *scanner) statement() (stmt, error) {
	st := stmt{start: s.pos}
	s.skipSpace()
	var err error
	switch {
	case s.atLineEnd():
		st.kind = blankLine
	case s.peek() == '#':
		st.kind = commentLine
	case s.peek() == '[':
		err = s.header(&st)
	default:
		err = s.keyValue(&st)
	}
	if err == nil {
		err = s.lineEnd()
	}
	st.end = s.pos
	return st, err
}

func (s *scanner) peek() byte {
	if s.pos < len(s.src) {
		return s.src[s.pos]
	}
	return 0
}

func (s *scanner) skipSpace() {
	for s.peek() == ' ' || s.peek() == '\t' {
		s.pos++
	}
}

func (s *scanner) atLineEnd() bool {
	return s.pos >= len(s.src) || s.src[s.pos] == '\n' || strings.HasPrefix(s.src[s.pos:], "\r\n")
}

// skipComment moves to the line break ending a comment.
func (s *scanner) skipComment() {
	i := strings.IndexByte(s.src[s.pos:], '\n')
	if i < 0 {
		s.pos = len(s.src)
		return
	}
	s.pos += i
	if s.src[s.pos-1] == '\r' {
		s.pos--
	}
}

// lineEnd consumes optional space, an optional comment and the line break.
func (s *scanner) lineEnd() error {
	s.skipSpace()
	if s.peek() == '#' {
		s.skipComment()
	}
	switch {
	case s.pos >= len(s.src):
	case s.src[s.pos] == '\n':
		s.pos++
	case strings.HasPrefix(s.src[s.pos:], "\r\n"):
		s.pos += 2
	default:
		return fmt.Errorf("unexpected %q", s.src[s.pos])
	}
	return nil
}

// header scans [a.b] or [[a.b]].
func (s *scanner) header(st *stmt) error {
	s.pos++
	st.kind = tableHeader
	closing := "]"
	if s.peek() == '[' {
		s.pos++
		st.kind, closing = arrayHeader, "]]"
	}
	key, err := s.key()
	if err != nil {
		return err
	}
	if !strings.HasPrefix(s.src[s.pos:], closing) {
		return fmt.Errorf("expected %q after the table name", closing)
	}
	s.pos += len(closing)
	st.key = key
	return nil
}

func (s *scanner) keyValue(st *stmt) error {
	key, err := s.key()
	if err != nil {
		return err
	}
	if s.peek() != '=' {
		return errors.New("expected '=' after the key")
	}
	s.pos++
	s.skipSpace()
	st.kind, st.key, st.valStart = keyValue, key, s.pos
	if err := s.value(); err != nil {
		return err
	}
	st.valEnd = s.pos
	return nil
}

// key scans a dotted key and the space after it.
func (s *scanner) key() ([]string, error) {
	var parts []string
	for {
		s.skipSpace()
		part, err := s.keyPart()
		if err != nil {
			return nil, err
		}
		parts = append(parts, part)
		s.skipSpace()
		if s.peek() != '.' {
			return parts, nil
		}
		s.pos++
	}
}

// keyPart scans one bare, basic-quoted or literal-quoted key and decodes it.
func (s *scanner) keyPart() (string, error) {
	start := s.pos
	switch s.peek() {
	case '"', '\'':
		if err := s.str(); err != nil {
			return "", err
		}
		return decodeQuoted(s.src[start:s.pos])
	}
	for s.pos < len(s.src) && isBareByte(s.src[s.pos]) {
		s.pos++
	}
	if s.pos == start {
		return "", errors.New("expected a key")
	}
	return s.src[start:s.pos], nil
}

// decodeQuoted decodes a quoted key. Escapes go through go-toml, so keys
// decode exactly as go-toml reads them.
func decodeQuoted(raw string) (string, error) {
	if raw[0] == '\'' || !strings.Contains(raw, `\`) {
		return raw[1 : len(raw)-1], nil
	}
	var m map[string]string
	if err := toml.Unmarshal([]byte("k = "+raw), &m); err != nil {
		return "", err
	}
	return m["k"], nil
}

// value scans a value, leaving the position just past its last byte.
func (s *scanner) value() error {
	switch s.peek() {
	case '"', '\'':
		return s.str()
	case '[', '{':
		return s.bracketed()
	}
	return s.scalar()
}

// scalar scans a number, boolean or date-time. A local date-time may hold
// a space, so the value runs to the comment or line break, less trailing
// space.
func (s *scanner) scalar() error {
	start, end := s.pos, s.pos
	for end < len(s.src) && !strings.ContainsRune("#\r\n", rune(s.src[end])) {
		end++
	}
	for end > start && (s.src[end-1] == ' ' || s.src[end-1] == '\t') {
		end--
	}
	if end == start {
		return errors.New("expected a value")
	}
	s.pos = end
	return nil
}

// str scans a basic, literal, multi-line basic or multi-line literal string.
func (s *scanner) str() error {
	q := s.src[s.pos]
	if delim := strings.Repeat(string(q), 3); strings.HasPrefix(s.src[s.pos:], delim) {
		return s.multilineStr(q, delim)
	}
	for s.pos++; s.pos < len(s.src); s.pos++ {
		switch c := s.src[s.pos]; {
		case c == '\\' && q == '"':
			s.pos++
		case c == q:
			s.pos++
			return nil
		case c == '\n':
			return errors.New("unterminated string")
		}
	}
	return errors.New("unterminated string")
}

func (s *scanner) multilineStr(q byte, delim string) error {
	for s.pos += 3; s.pos < len(s.src); s.pos++ {
		switch {
		case s.src[s.pos] == '\\' && q == '"':
			s.pos++
		case strings.HasPrefix(s.src[s.pos:], delim):
			// Up to two quotes may precede the closing delimiter.
			n := 3
			for n < 5 && s.pos+n < len(s.src) && s.src[s.pos+n] == q {
				n++
			}
			s.pos += n
			return nil
		}
	}
	return errors.New("unterminated multi-line string")
}

// bracketed scans an array or inline table, which may nest, span lines and
// hold strings and comments.
func (s *scanner) bracketed() error {
	depth := 0
	for s.pos < len(s.src) {
		switch s.src[s.pos] {
		case '"', '\'':
			if err := s.str(); err != nil {
				return err
			}
			continue
		case '#':
			s.skipComment()
			continue
		case '[', '{':
			depth++
		case ']', '}':
			depth--
			if depth == 0 {
				s.pos++
				return nil
			}
		}
		s.pos++
	}
	return errors.New("unterminated array or inline table")
}

func isBareByte(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-'
}
