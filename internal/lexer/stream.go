package lexer

import (
	"context"

	"github.com/asimmons91/zilant/internal/syntax"
)

// Mode names a lexer context state surfaced to parser/consumer code. All
// context-sensitive decisions (regex vs division, percent/string/heredoc and
// interpolation states) are owned by the lexer; pairs of tokens carry the
// resulting lexical classifications unambiguously.
type Mode string

const (
	ModeNormal        Mode = "normal"
	ModeExprBeg       Mode = "expr-beg"
	ModeExprEnd       Mode = "expr-end"
	ModeRegex         Mode = "regex"
	ModeString        Mode = "string"
	ModePercent       Mode = "percent"
	ModeHeredoc       Mode = "heredoc"
	ModeInterpolation Mode = "interpolation"
)

// ModeCallbacks lets a consumer observe mode transitions while streaming.
type ModeCallbacks struct {
	OnMode func(from, to Mode)
}

// Scanner is a stateful, pushback-capable token iterator over an immutable
// source snapshot. It supports parser-style lookahead/pushback and explicit
// mode-context control without exposing mutable global state or lexer internals.
type Scanner struct {
	tokens      []syntax.Token
	pos         int
	pushed      []syntax.Token
	mode        Mode
	callbacks   ModeCallbacks
	diagnostics []Diagnostic
	magic       string
	limit       bool
}

// NewScanner lexes src once and returns a deterministic scanner over the
// ordered lossless token/trivia stream.
func NewScanner(ctx context.Context, src []byte, profile syntax.Profile, opts Options, callbacks ModeCallbacks) (*Scanner, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	res := LexContext(ctx, src, profile, opts)
	if res.Err != nil {
		return nil, res.Err
	}
	return &Scanner{
		tokens: res.Tokens, mode: ModeExprBeg, callbacks: callbacks,
		diagnostics: append([]Diagnostic(nil), res.Diagnostics...), magic: res.MagicEncoding, limit: res.LimitExceeded,
	}, nil
}

// Next returns the next token in source order (including trivia). ok is false
// once the EOF token has been returned.
func (s *Scanner) Next() (tok syntax.Token, ok bool) {
	if len(s.pushed) > 0 {
		tok = s.pushed[len(s.pushed)-1]
		s.pushed = s.pushed[:len(s.pushed)-1]
		return tok, true
	}
	if s.pos >= len(s.tokens) {
		return syntax.Token{}, false
	}
	tok = s.tokens[s.pos]
	s.pos++
	if tok.Kind == syntax.TokenEOF {
		return tok, true
	}
	if tok.Flags&syntax.TokenFlagTrivia == 0 {
		next := ModeExprEnd
		if modeAllowsExpressionStart(tok) {
			next = ModeExprBeg
		}
		s.setMode(next)
	}
	return tok, true
}

// Peek returns the next token without consuming it.
func (s *Scanner) Peek() (syntax.Token, bool) {
	if len(s.pushed) > 0 {
		return s.pushed[len(s.pushed)-1], true
	}
	if s.pos >= len(s.tokens) {
		return syntax.Token{}, false
	}
	return s.tokens[s.pos], true
}

// Pushback returns a token to the front of the stream (LIFO order).
func (s *Scanner) Pushback(tok syntax.Token) {
	s.pushed = append(s.pushed, tok)
}

// SetMode explicitly controls the lexical context mode for parser-driven
// handoff (e.g. requesting ModeRegex before scanning a regex literal in a
// consumer) and notifies callbacks on change.
func (s *Scanner) SetMode(mode Mode) {
	switch mode {
	case ModeNormal, ModeExprBeg, ModeExprEnd, ModeRegex, ModeString, ModePercent, ModeHeredoc, ModeInterpolation:
		s.setMode(mode)
	}
}

func (s *Scanner) setMode(mode Mode) {
	if s.mode == mode {
		return
	}
	from := s.mode
	s.mode = mode
	if s.callbacks.OnMode != nil {
		s.callbacks.OnMode(from, mode)
	}
}

// Mode returns the current lexical context mode.
func (s *Scanner) Mode() Mode { return s.mode }

// Diagnostics returns a copy of lexical diagnostics from the snapshot.
func (s *Scanner) Diagnostics() []Diagnostic { return append([]Diagnostic(nil), s.diagnostics...) }

// MagicEncoding returns the detected first-two-line magic encoding, if any.
func (s *Scanner) MagicEncoding() string { return s.magic }

// LimitExceeded reports whether lexing stopped at a configured resource limit.
func (s *Scanner) LimitExceeded() bool { return s.limit }

func modeAllowsExpressionStart(t syntax.Token) bool {
	switch t.Kind {
	case syntax.TokenOperator:
		switch t.Lexeme {
		case ")", "]", "}", ".", "&.", "::":
			return false
		}
		return true
	case syntax.TokenKeyword:
		switch t.Lexeme {
		case "self", "true", "false", "nil", "end", "super", "__FILE__", "__LINE__", "__ENCODING__":
			return false
		}
		return true
	case syntax.TokenEOF:
		return false
	}
	return false
}
