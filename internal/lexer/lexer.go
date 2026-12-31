// Package lexer implements Zilant's pure-Go Ruby/mRuby lexer and source text
// encoding/trivia contract for the F08/F09 language profile.
package lexer

import (
	"bytes"
	"context"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	zencoding "github.com/asimmons91/zilant/internal/encoding"
	"github.com/asimmons91/zilant/internal/syntax"
)

const (
	MaxInputBytesDefault  = 16 << 20
	MaxTokensDefault      = 1000000
	MaxDiagnosticsDefault = 100
)

type Diagnostic struct {
	Code     string
	Severity string
	Span     syntax.Span
	Message  string
}

type Options struct {
	Context        context.Context
	MaxInputBytes  int
	MaxTokens      int
	MaxDiagnostics int
}

type Result struct {
	Tokens        []syntax.Token
	Diagnostics   []Diagnostic
	MagicEncoding string
	LimitExceeded bool
	Err           error
}

var keywords = map[string]bool{
	"BEGIN": true, "END": true, "alias": true, "and": true, "begin": true, "break": true,
	"case": true, "class": true, "def": true, "defined?": true, "do": true, "else": true,
	"elsif": true, "end": true, "ensure": true, "false": true, "for": true, "if": true,
	"in": true, "module": true, "next": true, "nil": true, "not": true, "or": true,
	"redo": true, "rescue": true, "retry": true, "return": true, "self": true, "super": true,
	"then": true, "true": true, "undef": true, "unless": true, "until": true, "when": true,
	"while": true, "yield": true, "__FILE__": true, "__LINE__": true, "__ENCODING__": true,
}

var operators = []string{
	"<=>", "**=", "===", "...", "<<=", ">>=", "&&=", "||=", "&.", "=~", "!~",
	"==", "!=", "<=", ">=", "=>", "->", "::", "..", "**", "&&", "||", "<<", ">>",
	"+=", "-=", "*=", "/=", "%=", "&=", "|=", "^=", "!=", "=~",
	"+", "-", "*", "/", "%", "=", "<", ">", "!", "&", "|", "^", "~", "?", ":",
	",", ";", ".", "(", ")", "[", "]", "{", "}",
}

func isIdentStart(r rune) bool { return r == '_' || unicode.IsLetter(r) }
func isIdentPart(r rune) bool  { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

func validate(src []byte) *Diagnostic {
	_, _, off, ok := zencoding.FirstInvalidUTF8(src)
	if ok {
		return nil
	}
	end := off + 1
	if end > len(src) {
		end = len(src)
	}
	return &Diagnostic{
		Code: "syntax/invalid-utf8", Severity: "error",
		Span:    syntax.Span{Start: off, End: end},
		Message: "invalid UTF-8 source encoding",
	}
}

func invalidUTF8Result(src []byte) Result {
	d := validate(src)
	tok := syntax.Token{Kind: syntax.TokenError, Lexeme: string(src), Span: syntax.Span{Start: 0, End: len(src)}, Flags: syntax.TokenFlagError, Message: "invalid UTF-8 source encoding"}
	r := Result{Tokens: []syntax.Token{tok}}
	if d != nil {
		r.Diagnostics = append(r.Diagnostics, *d)
	}
	return r
}

// Lex tokenizes src into a complete lossless token/trivia stream.
func Lex(src []byte, profile syntax.Profile, opts Options) Result {
	return LexContext(context.Background(), src, profile, opts)
}

// LexContext is Lex with cooperative cancellation and bounded loops.
func LexContext(ctx context.Context, src []byte, _ syntax.Profile, opts Options) Result {
	if ctx == nil {
		ctx = context.Background()
	}
	opts.Context = ctx
	if opts.MaxInputBytes <= 0 {
		opts.MaxInputBytes = MaxInputBytesDefault
	}
	if opts.MaxTokens <= 0 {
		opts.MaxTokens = MaxTokensDefault
	}
	if opts.MaxDiagnostics <= 0 {
		opts.MaxDiagnostics = MaxDiagnosticsDefault
	}
	if err := ctx.Err(); err != nil {
		return Result{Err: err}
	}
	if len(src) > opts.MaxInputBytes {
		tok := syntax.Token{Kind: syntax.TokenError, Lexeme: string(src), Span: syntax.Span{Start: 0, End: len(src)}, Flags: syntax.TokenFlagError, Message: "source exceeds maximum input size"}
		return Result{Tokens: []syntax.Token{tok}, Diagnostics: []Diagnostic{{Code: "syntax/limit-exceeded", Severity: "error", Span: syntax.Span{Start: 0, End: 0}, Message: "source exceeds maximum input size"}}, LimitExceeded: true}
	}
	if validate(src) != nil {
		return invalidUTF8Result(src)
	}
	l := &lexer{src: src, opts: opts, line: 1, lineStart: true, exprStart: true}
	return l.run()
}

func containsCode(ds []Diagnostic, code string) bool {
	for _, d := range ds {
		if d.Code == code {
			return true
		}
	}
	return false
}

type pendingHeredoc struct {
	term        string
	allowIndent bool
	quoted      bool
}

type lexer struct {
	src           []byte
	pos           int
	line          int
	lineStart     bool
	tokens        []syntax.Token
	diags         []Diagnostic
	opts          Options
	limit         bool
	limitPoint    int
	canceled      error
	pending       []pendingHeredoc
	magicEncoding string
	exprStart     bool
	prevSig       string
	lastSigKind   syntax.TokenKind
	steps         int
}

func (l *lexer) add(kind syntax.TokenKind, start, end int, flags syntax.TokenFlags, comment, msg string) {
	if end < start {
		end = start
	}
	if end > len(l.src) {
		end = len(l.src)
	}
	if l.limit {
		return
	}
	if len(l.tokens) >= l.opts.MaxTokens && kind != syntax.TokenEOF {
		// Token cap: preserve losslessness by wrapping the unconsumed
		// remainder (including this token) in one raw error token.
		rawStart := start
		if rawStart < 0 {
			rawStart = 0
		}
		raw := syntax.Token{Kind: syntax.TokenError, Lexeme: string(l.src[rawStart:]), Span: syntax.Span{Start: rawStart, End: len(l.src)}, Flags: syntax.TokenFlagError | syntax.TokenFlagTrivia, Message: "token limit exceeded"}
		l.tokens = append(l.tokens, raw)
		l.limit = true
		l.limitPoint = rawStart
		l.diag("syntax/limit-exceeded", "error", syntax.Span{Start: rawStart, End: rawStart}, "token limit exceeded")
		l.pos = len(l.src)
		return
	}
	tok := syntax.Token{Kind: kind, Lexeme: string(l.src[start:end]), Span: syntax.Span{Start: start, End: end}, Flags: flags, Comment: comment, Message: msg}
	l.tokens = append(l.tokens, tok)
	if flags&syntax.TokenFlagTrivia == 0 && kind != syntax.TokenEOF {
		l.prevSig = tok.Lexeme
		l.lastSigKind = kind
		l.exprStart = expressionCanStartAfter(kind, tok.Lexeme)
	}
}

func (l *lexer) diag(code, sev string, span syntax.Span, msg string) {
	if len(l.diags) >= l.opts.MaxDiagnostics {
		return
	}
	l.diags = append(l.diags, Diagnostic{Code: code, Severity: sev, Span: span, Message: msg})
}

func expressionCanStartAfter(kind syntax.TokenKind, text string) bool {
	switch kind {
	case syntax.TokenIdentifier, syntax.TokenConstant, syntax.TokenIVar, syntax.TokenCVar, syntax.TokenGVar,
		syntax.TokenInteger, syntax.TokenFloat, syntax.TokenString, syntax.TokenCharacter, syntax.TokenSymbol,
		syntax.TokenRegexp, syntax.TokenPercentLiteral, syntax.TokenHeredoc:
		return false
	case syntax.TokenKeyword:
		switch text {
		case "self", "true", "false", "nil", "__FILE__", "__LINE__", "__ENCODING__", "super", "end":
			return false
		}
		return true
	case syntax.TokenOperator:
		switch text {
		case ")", "]", "}", ".", "&.", "::":
			return false
		}
		return true
	}
	return true
}

func (l *lexer) run() Result {
	// BOM
	if bytes.HasPrefix(l.src, []byte{0xEF, 0xBB, 0xBF}) {
		l.add(syntax.TokenBOM, 0, 3, syntax.TokenFlagTrivia|syntax.TokenFlagBOM, "", "")
		l.pos = 3
		l.lineStart = true
	}
	l.limitPoint = -1
	for l.pos < len(l.src) {
		if l.limit {
			break
		}
		l.steps++
		if l.steps%128 == 0 {
			if err := l.opts.Context.Err(); err != nil {
				l.canceled = err
				return l.finish()
			}
		}
		start := l.pos
		b := l.src[l.pos]
		switch {
		case b == ' ' || b == '\t' || b == '\v' || b == '\f':
			l.pos++
			for l.pos < len(l.src) && (l.src[l.pos] == ' ' || l.src[l.pos] == '\t' || l.src[l.pos] == '\v' || l.src[l.pos] == '\f') {
				l.pos++
			}
			l.add(syntax.TokenWhitespace, start, l.pos, syntax.TokenFlagTrivia, "", "")
			continue
		case b == '\\' && l.pos+1 < len(l.src) && (l.src[l.pos+1] == '\n' || (l.src[l.pos+1] == '\r' && l.pos+2 < len(l.src) && l.src[l.pos+2] == '\n')):
			l.pos++
			if l.src[l.pos] == '\r' {
				l.pos++
			}
			if l.pos < len(l.src) && l.src[l.pos] == '\n' {
				l.pos++
				l.line++
			}
			l.add(syntax.TokenLineContinuation, start, l.pos, syntax.TokenFlagTrivia, "", "")
			l.lineStart = false
			continue
		case b == '\r' && !(l.pos+1 < len(l.src) && l.src[l.pos+1] == '\n'):
			// Standalone CR is whitespace trivia counted as one column (F09-Q4).
			l.pos++
			l.add(syntax.TokenWhitespace, start, l.pos, syntax.TokenFlagTrivia, "", "")
			l.lineStart = false
			continue
		case b == '\r' || b == '\n':
			if b == '\r' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '\n' {
				l.pos += 2
			} else {
				l.pos++
			}
			l.add(syntax.TokenNewline, start, l.pos, syntax.TokenFlagTrivia, "", "")
			l.line++
			l.lineStart = true
			l.exprStart = true
			l.scanPendingHeredocs()
			continue
		case b == '#':
			l.scanComment(start, false)
			continue
		case b == '=' && l.lineStart && l.matchWordAt(l.pos, "=begin"):
			l.scanEmbDoc(start)
			continue
		case b == '_' && l.lineStart && l.matchWordAt(l.pos, "__END__") && l.endMarkerLine(l.pos):
			l.scanEndMarker(start)
			continue
		case b == '"':
			l.scanQuoted(start, '"', syntax.TokenString)
			continue
		case b == '\'':
			l.scanQuoted(start, '\'', syntax.TokenString)
			continue
		case b == '`':
			l.scanQuoted(start, '`', syntax.TokenString)
			continue
		case b >= '0' && b <= '9':
			l.scanNumber(start)
			continue
		case b == '@':
			l.scanVariable(start, '@')
			continue
		case b == '$':
			l.scanVariable(start, '$')
			continue
		case b == '?':
			if l.pos+1 < len(l.src) && l.src[l.pos+1] != ' ' && l.src[l.pos+1] != '\t' && l.src[l.pos+1] != '\n' && l.src[l.pos+1] != '\r' &&
				(l.exprStart || isCharLiteralTerminator(l.src, l.pos+2)) {
				l.scanCharLiteral(start)
				continue
			}
			l.scanOperator(start)
			continue
		case b == ':' && l.pos+1 < len(l.src) && l.src[l.pos+1] != ':':
			if l.scanSymbol(start) {
				continue
			}
			l.scanOperator(start)
			continue
		case b == '/':
			if l.exprStart && !(l.pos+1 < len(l.src) && (l.src[l.pos+1] == '/' || l.src[l.pos+1] == '=')) {
				l.scanRegex(start)
				continue
			}
			l.scanOperator(start)
			continue
		case b == '%':
			if l.pos+1 < len(l.src) && l.tryPercentLiteral(start) {
				continue
			}
			l.scanOperator(start)
			continue
		case b == '<' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '<':
			if l.tryHeredocStart(start) {
				continue
			}
			l.scanOperator(start)
			continue
		case isIdentStart(rune(b)) || b >= 0x80:
			r, size := utf8.DecodeRune(l.src[l.pos:])
			if r == utf8.RuneError || !(isIdentStart(r)) {
				l.scanErrorByte(start)
				continue
			}
			l.scanIdentifier(start, size)
			continue
		default:
			l.scanOperator(start)
		}
	}
	// Unterminated pending heredocs.
	for _, h := range l.pending {
		span := syntax.Span{Start: l.pos, End: l.pos}
		l.add(syntax.TokenError, l.pos, l.pos, syntax.TokenFlagError, "", "unterminated heredoc "+h.term)
		l.diag("syntax/unterminated-construct", "error", span, "unterminated heredoc "+h.term)
	}
	l.pending = nil
	return l.finish()
}

func (l *lexer) finish() Result {
	if l.canceled != nil {
		return Result{Tokens: l.tokens, Err: l.canceled}
	}
	if !l.limit {
		eofPos := l.pos
		if eofPos > len(l.src) {
			eofPos = len(l.src)
		}
		l.add(syntax.TokenEOF, eofPos, eofPos, 0, "", "")
	} else if len(l.tokens) == 0 || l.tokens[len(l.tokens)-1].Span.End < len(l.src) {
		// Defensive lossless remainder wrap.
		start := 0
		if len(l.tokens) > 0 {
			start = l.tokens[len(l.tokens)-1].Span.End
		}
		l.appendRaw(syntax.Token{Kind: syntax.TokenError, Lexeme: string(l.src[start:]), Span: syntax.Span{Start: start, End: len(l.src)}, Flags: syntax.TokenFlagError | syntax.TokenFlagTrivia, Message: "limit exceeded"})
	}
	sort.SliceStable(l.diags, func(i, j int) bool {
		a, b := l.diags[i], l.diags[j]
		if a.Span.Start != b.Span.Start {
			return a.Span.Start < b.Span.Start
		}
		if a.Span.End != b.Span.End {
			return a.Span.End < b.Span.End
		}
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		return a.Message < b.Message
	})
	var dedup []Diagnostic
	for _, d := range l.diags {
		if len(dedup) > 0 && dedup[len(dedup)-1] == d {
			continue
		}
		dedup = append(dedup, d)
	}
	if len(dedup) > l.opts.MaxDiagnostics {
		dedup = dedup[:l.opts.MaxDiagnostics]
		if !containsCode(dedup, "syntax/limit-exceeded") {
			dedup = append(dedup, Diagnostic{Code: "syntax/limit-exceeded", Severity: "error", Span: syntax.Span{Start: 0, End: 0}, Message: "diagnostic limit exceeded"})
		}
		l.limit = true
	}
	return Result{Tokens: l.tokens, Diagnostics: dedup, MagicEncoding: l.magicEncoding, LimitExceeded: l.limit}
}

func (l *lexer) appendRaw(tok syntax.Token) {
	l.tokens = append(l.tokens, tok)
}

func (l *lexer) endMarkerLine(pos int) bool {
	i := pos + len("__END__")
	for i < len(l.src) && l.src[i] != '\n' && l.src[i] != '\r' {
		if l.src[i] != ' ' && l.src[i] != '\t' {
			return false
		}
		i++
	}
	return true
}

func (l *lexer) scanEndMarker(start int) {
	i := len(l.src)
	l.pos = i
	l.add(syntax.TokenComment, start, i, syntax.TokenFlagTrivia|syntax.TokenFlagComment, "data", "")
	l.lineStart = false
}

func hasPrefixAt(src []byte, pos int, s string) bool {
	if pos < 0 || pos+len(s) > len(src) {
		return false
	}
	for i := 0; i < len(s); i++ {
		if src[pos+i] != s[i] {
			return false
		}
	}
	return true
}

func (l *lexer) matchWordAt(pos int, word string) bool {
	if !hasPrefixAt(l.src, pos, word) {
		return false
	}
	if pos+len(word) < len(l.src) {
		r, _ := utf8.DecodeRune(l.src[pos+len(word):])
		if isIdentPart(r) {
			return false
		}
	}
	return true
}

func (l *lexer) scanComment(start int, _ bool) {
	i := start
	for i < len(l.src) && l.src[i] != '\n' && l.src[i] != '\r' {
		i++
	}
	l.pos = i
	text := l.src[start:i]
	flags := syntax.TokenFlagTrivia | syntax.TokenFlagComment
	kind := "line"
	if (start == 0 || (start == 3 && bytes.HasPrefix(l.src, []byte{0xEF, 0xBB, 0xBF}))) && len(text) >= 2 && text[0] == '#' && text[1] == '!' {
		flags |= syntax.TokenFlagShebang
		kind = "shebang"
	} else if l.line <= 2 && l.onlyWhitespaceSinceLineStart(start) {
		if val, ok := parseMagicEncoding(string(text)); ok {
			flags |= syntax.TokenFlagMagicEncoding
			kind = "magic"
			l.magicEncoding = val
			if !isUTF8Name(val) {
				l.diag("syntax/non-utf8-encoding-declaration", "warning", syntax.Span{Start: start, End: i}, "non-UTF-8 encoding declaration: "+val)
			}
		}
	}
	l.add(syntax.TokenComment, start, i, flags, kind, "")
	if l.lineStart {
		// comment consumed rest of line but lineStart becomes false until newline
		l.lineStart = false
	}
}

func (l *lexer) onlyWhitespaceSinceLineStart(pos int) bool {
	start := pos
	for start > 0 && l.src[start-1] != '\n' && l.src[start-1] != '\r' {
		start--
	}
	// A leading UTF-8 BOM is trivia and excluded from line-1 columns but is
	// still before a first-line magic comment; allow it for line 1 only.
	if l.line == 1 && bytes.HasPrefix(l.src, []byte{0xEF, 0xBB, 0xBF}) && start == 0 && pos >= 3 {
		start = 3
	}
	for i := start; i < pos; i++ {
		if l.src[i] != ' ' && l.src[i] != '\t' {
			return false
		}
	}
	return true
}

func parseMagicEncoding(comment string) (string, bool) {
	s := strings.TrimSpace(comment)
	if !strings.HasPrefix(s, "#") {
		return "", false
	}
	body := strings.TrimSpace(strings.TrimPrefix(s, "#"))
	lower := strings.ToLower(body)
	for _, prefix := range []string{"encoding:", "coding:"} {
		if strings.HasPrefix(lower, prefix) {
			val := strings.TrimSpace(body[len(prefix):])
			if i := strings.IndexAny(val, " \t"); i >= 0 {
				val = val[:i]
			}
			return val, val != ""
		}
	}
	// Emacs -*- coding: name -*-
	if strings.HasPrefix(body, "-*-") && strings.HasSuffix(body, "-*-") {
		inner := strings.TrimSuffix(strings.TrimPrefix(body, "-*-"), "-*-")
		for _, part := range strings.Split(inner, ";") {
			part = strings.TrimSpace(part)
			if strings.HasPrefix(strings.ToLower(part), "coding:") {
				val := strings.TrimSpace(part[len("coding:"):])
				if i := strings.IndexAny(val, " \t"); i >= 0 {
					val = val[:i]
				}
				return val, val != ""
			}
		}
	}
	return "", false
}

func isUTF8Name(v string) bool {
	n := strings.ToLower(strings.TrimSpace(v))
	n = strings.Trim(n, "\"'")
	n = strings.ReplaceAll(n, "_", "-")
	return n == "utf-8" || n == "utf8"
}

func (l *lexer) scanEmbDoc(start int) {
	i := start
	// consume =begin line
	for i < len(l.src) && l.src[i] != '\n' {
		i++
	}
	if i < len(l.src) && l.src[i] == '\n' {
		i++
		l.line++
	}
	found := false
	for i < len(l.src) {
		lineStart := i
		j := i
		for j < len(l.src) && l.src[j] != '\n' {
			j++
		}
		line := strings.TrimSuffix(string(l.src[lineStart:j]), "\r")
		if strings.HasPrefix(line, "=end") && (len(line) == 4 || line[4] == ' ' || line[4] == '\t' || line[4] == '\r') {
			i = j
			found = true
			break
		}
		i = j
		if i < len(l.src) && l.src[i] == '\n' {
			i++
			l.line++
		}
	}
	if !found {
		i = len(l.src)
		l.diag("syntax/unterminated-construct", "error", syntax.Span{Start: start, End: i}, "unterminated block comment (=begin without =end)")
		l.add(syntax.TokenEmbDocComment, start, i, syntax.TokenFlagTrivia|syntax.TokenFlagComment|syntax.TokenFlagError, "embdoc", "unterminated block comment")
		l.pos = i
		l.lineStart = false
		return
	}
	l.add(syntax.TokenEmbDocComment, start, i, syntax.TokenFlagTrivia|syntax.TokenFlagComment, "embdoc", "")
	l.pos = i
	l.lineStart = false
}

func (l *lexer) scanIdentifier(start, firstSize int) {
	i := start + firstSize
	for i < len(l.src) {
		r, size := utf8.DecodeRune(l.src[i:])
		if r == utf8.RuneError && size == 1 {
			break
		}
		if !isIdentPart(r) {
			break
		}
		i += size
	}
	if i < len(l.src) && (l.src[i] == '?' || l.src[i] == '!') {
		// method suffix; do not consume if next is '=' forming != or ?: ternary
		if l.src[i] == '!' && i+1 < len(l.src) && l.src[i+1] == '=' {
			// leave != as operator
		} else if l.src[i] == '?' && i+1 < len(l.src) && l.src[i+1] == ':' {
			// ternary condition? leave '?' operator? Ruby `cond?x:`; leave
		} else {
			i++
		}
	}
	l.pos = i
	text := string(l.src[start:i])
	kind := syntax.TokenIdentifier
	if keywords[text] {
		kind = syntax.TokenKeyword
	} else {
		r, _ := utf8.DecodeRuneInString(text)
		if unicode.IsUpper(r) {
			kind = syntax.TokenConstant
		}
	}
	l.add(kind, start, i, 0, "", "")
	l.lineStart = false
}

func (l *lexer) scanVariable(start int, kind byte) {
	i := start + 1
	if kind == '@' && i < len(l.src) && l.src[i] == '@' {
		i++
	}
	identStart := i
	for i < len(l.src) {
		r, size := utf8.DecodeRune(l.src[i:])
		if r == utf8.RuneError && size == 1 {
			break
		}
		if !isIdentPart(r) {
			break
		}
		i += size
	}
	// Ruby has special global variables like $!, $~, $1, $&, $', $`.
	if kind == '$' && i == identStart && i < len(l.src) && strings.ContainsRune("!@~&`'+?$*<>\"\\;,._=-:", rune(l.src[i])) {
		i++
	}
	if i == identStart {
		if kind == '@' {
			// Unary operator method name suffix (e.g. def +@) or lone '@'
			// punctuation: emit '@' as an operator; the parser reports it as an
			// unexpected token unless used as a method name.
			l.pos = start + 1
			l.add(syntax.TokenOperator, start, start+1, 0, "", "")
			l.lineStart = false
			return
		}
		l.pos = start + 1
		l.add(syntax.TokenError, start, start+1, syntax.TokenFlagError, "", "invalid variable name")
		l.diag("syntax/unexpected-token", "error", syntax.Span{Start: start, End: start + 1}, "invalid variable name")
		return
	}
	l.pos = i
	tk := syntax.TokenIVar
	switch kind {
	case '$':
		tk = syntax.TokenGVar
	case '@':
		if i >= 2 && l.src[start+1] == '@' {
			tk = syntax.TokenCVar
		}
	}
	l.add(tk, start, i, 0, "", "")
	l.lineStart = false
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }
func isHex(b byte) bool   { return isDigit(b) || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F') }
func isOct(b byte) bool   { return b >= '0' && b <= '7' }
func isBin(b byte) bool   { return b == '0' || b == '1' }

func isWordByte(b byte) bool {
	return isDigit(b) || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_' || b >= 0x80
}

func (l *lexer) consumeInvalidNumberEnd(i int) int {
	for i < len(l.src) && isWordByte(l.src[i]) {
		i++
	}
	if i == 0 {
		i = 1
	}
	return i
}

func (l *lexer) scanNumber(start int) {
	i := start
	kind := syntax.TokenInteger
	if l.src[i] == '0' && i+1 < len(l.src) {
		switch l.src[i+1] {
		case 'x', 'X':
			i += 2
			sawDigit := false
			for i < len(l.src) && (isHex(l.src[i]) || l.src[i] == '_') {
				if isHex(l.src[i]) {
					sawDigit = true
				}
				i++
			}
			if !sawDigit || (i < len(l.src) && isWordByte(l.src[i])) {
				l.invalidLiteral(start, l.consumeInvalidNumberEnd(i), "invalid hexadecimal literal")
				return
			}
			l.pos = i
			l.add(syntax.TokenInteger, start, i, 0, "", "")
			l.lineStart = false
			return
		case 'b', 'B':
			i += 2
			sawDigit := false
			for i < len(l.src) && (isBin(l.src[i]) || l.src[i] == '_') {
				if isBin(l.src[i]) {
					sawDigit = true
				}
				i++
			}
			if !sawDigit || (i < len(l.src) && isWordByte(l.src[i])) {
				l.invalidLiteral(start, l.consumeInvalidNumberEnd(i), "invalid binary literal")
				return
			}
			l.pos = i
			l.add(syntax.TokenInteger, start, i, 0, "", "")
			l.lineStart = false
			return
		case 'o', 'O':
			i += 2
			sawDigit := false
			for i < len(l.src) && (isOct(l.src[i]) || l.src[i] == '_') {
				if isOct(l.src[i]) {
					sawDigit = true
				}
				i++
			}
			if !sawDigit || (i < len(l.src) && isWordByte(l.src[i])) {
				l.invalidLiteral(start, l.consumeInvalidNumberEnd(i), "invalid octal literal")
				return
			}
			l.pos = i
			l.add(syntax.TokenInteger, start, i, 0, "", "")
			l.lineStart = false
			return
		default:
			if isDigit(l.src[i+1]) {
				// Legacy leading-zero octal form: reject invalid octal digits.
				j := i + 1
				invalid := false
				for j < len(l.src) && (isDigit(l.src[j]) || l.src[j] == '_') {
					if l.src[j] == '8' || l.src[j] == '9' {
						invalid = true
					}
					j++
				}
				if invalid || (j < len(l.src) && isWordByte(l.src[j])) {
					l.invalidLiteral(start, l.consumeInvalidNumberEnd(j), "invalid octal literal")
					return
				}
				if j < len(l.src) && l.src[j] == '.' && j+1 < len(l.src) && isDigit(l.src[j+1]) {
					// fall through to normal float scanning below starting at start
				} else {
					l.pos = j
					l.add(syntax.TokenInteger, start, j, 0, "", "")
					l.lineStart = false
					return
				}
			}
		}
	}
	for i < len(l.src) && (isDigit(l.src[i]) || l.src[i] == '_') {
		i++
	}
	if i < len(l.src) && l.src[i] == '.' && i+1 < len(l.src) && isDigit(l.src[i+1]) {
		kind = syntax.TokenFloat
		i++
		for i < len(l.src) && (isDigit(l.src[i]) || l.src[i] == '_') {
			i++
		}
	}
	if i < len(l.src) && (l.src[i] == 'e' || l.src[i] == 'E') {
		j := i + 1
		if j < len(l.src) && (l.src[j] == '+' || l.src[j] == '-') {
			j++
		}
		k := j
		for j < len(l.src) && (isDigit(l.src[j]) || l.src[j] == '_') {
			j++
		}
		if j == k {
			l.invalidLiteral(start, j, "invalid exponent in numeric literal")
			return
		}
		kind = syntax.TokenFloat
		i = j
	}
	l.pos = i
	l.add(kind, start, i, 0, "", "")
	l.lineStart = false
}

func (l *lexer) invalidLiteral(start, end int, msg string) {
	if end < start {
		end = start
	}
	if end == start && start < len(l.src) {
		end = start + 1
	}
	l.pos = end
	l.add(syntax.TokenInvalidLiteral, start, end, syntax.TokenFlagError, "", msg)
	l.diag("syntax/invalid-literal", "error", syntax.Span{Start: start, End: end}, msg)
	l.lineStart = false
}

func (l *lexer) scanQuoted(start int, quote byte, tk syntax.TokenKind) {
	i := start + 1
	for i < len(l.src) {
		b := l.src[i]
		if b == '\\' {
			if i+1 < len(l.src) {
				if l.src[i+1] == '\n' {
					l.line++
				} else if l.src[i+1] == '\r' && i+2 < len(l.src) && l.src[i+2] == '\n' {
					l.line++
				}
			}
			i += 2
			continue
		}
		if b == quote {
			i++
			l.pos = i
			l.add(tk, start, i, 0, "", "")
			l.lineStart = false
			return
		}
		if (quote == '"' || quote == '`') && b == '#' && i+1 < len(l.src) && l.src[i+1] == '{' {
			j, ok := skipInterpolation(l.src, i+2)
			if !ok {
				l.unterminated(start, "unterminated string interpolation")
				return
			}
			l.line += bytes.Count(l.src[i:j], []byte{'\n'})
			i = j
			continue
		}
		if b == '\n' {
			l.line++
			l.lineStart = true
		}
		i++
	}
	l.unterminated(start, "unterminated string literal")
}

func skipInterpolation(src []byte, i int) (int, bool) {
	depth := 1
	for i < len(src) {
		switch src[i] {
		case '\\':
			i += 2
			continue
		case '"', '\'', '`':
			q := src[i]
			i++
			for i < len(src) {
				if src[i] == '\\' {
					i += 2
					continue
				}
				if src[i] == q {
					i++
					break
				}
				i++
			}
			continue
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i + 1, true
			}
		}
		i++
	}
	return i, false
}

func (l *lexer) unterminated(start int, msg string) {
	i := len(l.src)
	l.pos = i
	l.add(syntax.TokenError, start, i, syntax.TokenFlagError, "", msg)
	l.diag("syntax/unterminated-construct", "error", syntax.Span{Start: start, End: i}, msg)
	l.lineStart = false
}

func isCharLiteralTerminator(src []byte, pos int) bool {
	if pos >= len(src) {
		return true
	}
	switch src[pos] {
	case ' ', '\t', '\n', '\r', ',', ')', ']', '}', ';':
		return true
	}
	return false
}

func (l *lexer) scanCharLiteral(start int) {
	i := start + 1
	if i < len(l.src) {
		if l.src[i] == '\\' && i+1 < len(l.src) {
			i += 2
		} else {
			_, size := utf8.DecodeRune(l.src[i:])
			i += size
		}
	}
	l.pos = i
	l.add(syntax.TokenCharacter, start, i, 0, "", "")
	l.lineStart = false
}

func (l *lexer) scanSymbol(start int) bool {
	i := start + 1
	if i >= len(l.src) {
		return false
	}
	if l.src[i] == '"' || l.src[i] == '\'' {
		// scan quoted symbol as single token
		q := l.src[i]
		j := i + 1
		for j < len(l.src) {
			if l.src[j] == '\\' {
				j += 2
				continue
			}
			if l.src[j] == q {
				j++
				l.pos = j
				l.add(syntax.TokenSymbol, start, j, 0, "", "")
				l.lineStart = false
				return true
			}
			if l.src[j] == '\n' {
				l.line++
			}
			j++
		}
		l.unterminated(start, "unterminated quoted symbol")
		return true
	}
	r, size := utf8.DecodeRune(l.src[i:])
	if r == utf8.RuneError || !(isIdentStart(r) || strings.ContainsRune("+-*/%<>=!~^&|[]@", r)) {
		return false
	}
	j := i + size
	if isIdentStart(r) {
		for j < len(l.src) {
			r2, s2 := utf8.DecodeRune(l.src[j:])
			if r2 == utf8.RuneError || !isIdentPart(r2) {
				break
			}
			j += s2
		}
		if j < len(l.src) && (l.src[j] == '?' || l.src[j] == '!' || l.src[j] == '=') {
			j++
		}
	} else {
		// Operator method symbols: :[], :[]=, :<=>, :==, :+@, :-@, etc.
		best := ""
		for _, op := range []string{"[]=", "[]", "<=>", "===", "==", "=~", "!~", "!=", "<=", ">=", "<<", ">>", "**", "+@", "-@", "+", "-", "*", "/", "%", "<", ">", "=", "!", "~", "^", "&", "|", "@"} {
			if len(op) > len(best) && hasPrefixAt(l.src, i, op) {
				best = op
			}
		}
		if best == "" {
			return false
		}
		j = i + len(best)
	}
	l.pos = j
	l.add(syntax.TokenSymbol, start, j, 0, "", "")
	l.lineStart = false
	return true
}

func (l *lexer) scanRegex(start int) {
	i := start + 1
	inClass := false
	for i < len(l.src) {
		b := l.src[i]
		if b == '\\' {
			i += 2
			continue
		}
		if b == '[' {
			inClass = true
			i++
			continue
		}
		if b == ']' {
			inClass = false
			i++
			continue
		}
		if b == '#' && i+1 < len(l.src) && l.src[i+1] == '{' {
			j, ok := skipInterpolation(l.src, i+2)
			if !ok {
				l.unterminated(start, "unterminated regular expression interpolation")
				return
			}
			l.line += bytes.Count(l.src[i:j], []byte{'\n'})
			i = j
			continue
		}
		if b == '\n' {
			l.line++
		}
		if b == '/' && !inClass {
			i++
			for i < len(l.src) && ((l.src[i] >= 'a' && l.src[i] <= 'z') || (l.src[i] >= 'A' && l.src[i] <= 'Z')) {
				i++
			}
			l.pos = i
			l.add(syntax.TokenRegexp, start, i, 0, "", "")
			l.lineStart = false
			return
		}
		i++
	}
	l.unterminated(start, "unterminated regular expression literal")
}

func (l *lexer) tryPercentLiteral(start int) bool {
	i := start + 1
	if i >= len(l.src) {
		return false
	}
	typeChar := byte(0)
	if strings.ContainsRune("qQwWiIsrx", rune(l.src[i])) {
		typeChar = l.src[i]
		i++
	}
	if i >= len(l.src) {
		return false
	}
	open := l.src[i]
	if !strings.ContainsRune("([{<|/!~^", rune(open)) {
		return false
	}
	var close byte
	switch open {
	case '(':
		close = ')'
	case '[':
		close = ']'
	case '{':
		close = '}'
	case '<':
		close = '>'
	default:
		close = open
	}
	_ = typeChar
	depth := 1
	j := i + 1
	for j < len(l.src) {
		b := l.src[j]
		if b == '\\' {
			j += 2
			continue
		}
		if b == '#' && j+1 < len(l.src) && l.src[j+1] == '{' && (typeChar == 0 || strings.ContainsRune("QWIrx", rune(typeChar))) {
			end, ok := skipInterpolation(l.src, j+2)
			if !ok {
				l.unterminated(start, "unterminated percent literal interpolation")
				return true
			}
			l.line += bytes.Count(l.src[j:end], []byte{'\n'})
			j = end
			continue
		}
		if b == '\n' {
			l.line++
		}
		if open != close && b == open {
			depth++
			j++
			continue
		}
		if b == close {
			depth--
			if depth == 0 {
				j++
				// regex flags
				if typeChar == 'r' {
					for j < len(l.src) && ((l.src[j] >= 'a' && l.src[j] <= 'z') || (l.src[j] >= 'A' && l.src[j] <= 'Z')) {
						j++
					}
				}
				l.pos = j
				l.add(syntax.TokenPercentLiteral, start, j, 0, "", "")
				l.lineStart = false
				return true
			}
		}
		j++
	}
	l.unterminated(start, "unterminated percent literal")
	return true
}

func (l *lexer) scanOperator(start int) {
	best := ""
	for _, op := range operators {
		if len(op) > len(best) && hasPrefixAt(l.src, start, op) {
			best = op
		}
	}
	if best == "" {
		l.scanErrorByte(start)
		return
	}
	l.pos = start + len(best)
	l.add(syntax.TokenOperator, start, l.pos, 0, "", "")
	l.lineStart = false
}

func (l *lexer) scanErrorByte(start int) {
	_, size := utf8.DecodeRune(l.src[start:])
	if size <= 0 {
		size = 1
	}
	l.pos = start + size
	l.add(syntax.TokenError, start, l.pos, syntax.TokenFlagError, "", "unexpected character")
	l.diag("syntax/unexpected-token", "error", syntax.Span{Start: start, End: l.pos}, "unexpected character")
	l.lineStart = false
}

func (l *lexer) tryHeredocStart(start int) bool {
	i := start + 2
	allowIndent := false
	if i < len(l.src) && (l.src[i] == '-' || l.src[i] == '~') {
		allowIndent = true
		i++
	}
	if i >= len(l.src) {
		return false
	}
	var term string
	quoted := false
	if l.src[i] == '\'' || l.src[i] == '"' || l.src[i] == '`' {
		q := l.src[i]
		j := i + 1
		for j < len(l.src) && l.src[j] != q && l.src[j] != '\n' && l.src[j] != '\r' {
			j++
		}
		if j >= len(l.src) || l.src[j] != q || j == i+1 {
			return false
		}
		term = string(l.src[i+1 : j])
		quoted = true
		i = j + 1
	} else {
		r, size := utf8.DecodeRune(l.src[i:])
		if r == utf8.RuneError || !(isIdentStart(r) || r == '_') {
			return false
		}
		if !allowIndent && !unicode.IsUpper(r) && r != '_' {
			return false
		}
		j := i + size
		for j < len(l.src) {
			r2, s2 := utf8.DecodeRune(l.src[j:])
			if r2 == utf8.RuneError || !isIdentPart(r2) {
				break
			}
			j += s2
		}
		term = string(l.src[i:j])
		i = j
	}
	l.pos = i
	l.pending = append(l.pending, pendingHeredoc{term: term, allowIndent: allowIndent, quoted: quoted})
	l.add(syntax.TokenHeredoc, start, i, 0, "", "")
	l.lineStart = false
	return true
}

func (l *lexer) scanPendingHeredocs() {
	for len(l.pending) > 0 {
		h := l.pending[0]
		l.pending = l.pending[1:]
		start := l.pos
		i := l.pos
		found := false
		for i <= len(l.src) {
			lineStart := i
			j := i
			for j < len(l.src) && l.src[j] != '\n' {
				j++
			}
			line := strings.TrimSuffix(string(l.src[lineStart:j]), "\r")
			cmp := line
			if h.allowIndent {
				cmp = strings.TrimLeft(cmp, " \t")
			}
			if cmp == h.term {
				i = j
				found = true
				break
			}
			i = j
			if i < len(l.src) && l.src[i] == '\n' {
				i++
				l.line++
			} else if i >= len(l.src) {
				break
			}
		}
		if found {
			l.pos = i
			l.add(syntax.TokenHeredocBody, start, i, syntax.TokenFlagTrivia|syntax.TokenFlagHeredocBody, "heredoc", "")
		} else {
			l.pos = len(l.src)
			l.add(syntax.TokenHeredocBody, start, len(l.src), syntax.TokenFlagTrivia|syntax.TokenFlagHeredocBody|syntax.TokenFlagError, "heredoc", "unterminated heredoc")
			l.diag("syntax/unterminated-construct", "error", syntax.Span{Start: start, End: len(l.src)}, "unterminated heredoc "+h.term)
		}
	}
}
