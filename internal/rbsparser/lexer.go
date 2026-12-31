package rbsparser

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/asimmons91/zilant/internal/rbssyntax"
)

// rawDiagnostic is an internal span-based diagnostic before range mapping.
type rawDiagnostic struct {
	Code     string
	Severity string
	Span     rbssyntax.Span
	Message  string
}

type lexOptions struct {
	maxInputBytes  int
	maxTokens      int
	maxDiagnostics int
}

type lexResult struct {
	Tokens        []rbssyntax.Token
	Diagnostics   []rawDiagnostic
	LimitExceeded bool
	Canceled      error
}

var rbsKeywords = map[string]bool{
	"alias": true, "attr_accessor": true, "attr_reader": true, "attr_writer": true,
	"bool": true, "bot": true, "class": true, "class-alias": true, "def": true,
	"end": true, "extend": true, "false": true, "in": true, "include": true,
	"instance": true, "interface": true, "module": true, "module-alias": true,
	"module-self": true, "nil": true, "out": true, "prepend": true, "private": true,
	"public": true, "self": true, "singleton": true, "top": true, "true": true,
	"type": true, "unchecked": true, "untyped": true, "void": true, "use": true,
	"as": true, "__todo__": true, "@rbs": true, "skip": true, "return": true,
}

func isWordStart(r rune) bool { return r == '_' || unicode.IsLetter(r) }
func isWordPart(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}
func isASCIIUpper(b byte) bool { return b >= 'A' && b <= 'Z' }

func lexRBS(ctx context.Context, src []byte, opts lexOptions) lexResult {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return lexResult{Canceled: err}
	}
	l := &rbsLexer{ctx: ctx, src: src, opts: opts, lastSigKind: rbssyntax.TokenEOF, lastSigEnd: -1}
	return l.run()
}

type rbsLexer struct {
	ctx           context.Context
	src           []byte
	opts          lexOptions
	pos           int
	tokens        []rbssyntax.Token
	diags         []rawDiagnostic
	limit         bool
	lastSigKind   rbssyntax.TokenKind
	lastSigEnd    int
	lastSigLexeme string
}

func (l *rbsLexer) canceled() bool { return l.ctx.Err() != nil }

func (l *rbsLexer) add(kind rbssyntax.TokenKind, start, end int, flags rbssyntax.TokenFlags, comment, msg string) {
	if end < start {
		end = start
	}
	if end > len(l.src) {
		end = len(l.src)
	}
	if l.limit {
		return
	}
	if len(l.tokens) >= l.opts.maxTokens && kind != rbssyntax.TokenEOF {
		raw := rbssyntax.Token{Kind: rbssyntax.TokenError, Lexeme: string(l.src[start:]), Span: rbssyntax.Span{Start: start, End: len(l.src)}, Flags: rbssyntax.TokenFlagError | rbssyntax.TokenFlagTrivia, Message: "token limit exceeded"}
		l.tokens = append(l.tokens, raw)
		l.limit = true
		l.diag("rbs/limit-exceeded", rbssyntax.Span{Start: start, End: start}, "RBS token limit exceeded")
		l.pos = len(l.src)
		return
	}
	tok := rbssyntax.Token{Kind: kind, Lexeme: string(l.src[start:end]), Span: rbssyntax.Span{Start: start, End: end}, Flags: flags, Comment: comment, Message: msg}
	l.tokens = append(l.tokens, tok)
	if flags&rbssyntax.TokenFlagTrivia == 0 {
		l.lastSigKind = kind
		l.lastSigEnd = end
		l.lastSigLexeme = tok.Lexeme
	}
}

func (l *rbsLexer) diag(code string, span rbssyntax.Span, msg string) {
	if len(l.diags) >= l.opts.maxDiagnostics {
		return
	}
	l.diags = append(l.diags, rawDiagnostic{Code: code, Severity: "error", Span: span, Message: msg})
}

func (l *rbsLexer) run() lexResult {
	if len(l.src) > l.opts.maxInputBytes {
		l.diag("rbs/limit-exceeded", rbssyntax.Span{Start: 0, End: 0}, "RBS source exceeds maximum input size")
		raw := rbssyntax.Token{Kind: rbssyntax.TokenError, Lexeme: string(l.src), Span: rbssyntax.Span{Start: 0, End: len(l.src)}, Flags: rbssyntax.TokenFlagError | rbssyntax.TokenFlagTrivia, Message: "RBS source exceeds maximum input size"}
		return lexResult{Tokens: []rbssyntax.Token{raw}, Diagnostics: l.diags, LimitExceeded: true}
	}
	if len(l.src) >= 3 && l.src[0] == 0xEF && l.src[1] == 0xBB && l.src[2] == 0xBF {
		l.add(rbssyntax.TokenBOM, 0, 3, rbssyntax.TokenFlagTrivia|rbssyntax.TokenFlagBOM, "bom", "")
		l.pos = 3
	}
	for l.pos < len(l.src) {
		if l.canceled() {
			return lexResult{Tokens: l.tokens, Diagnostics: l.diags, Canceled: l.ctx.Err()}
		}
		st := l.pos
		c := l.src[l.pos]
		switch {
		case c == ' ' || c == '\t' || c == '\f' || c == '\v':
			l.pos++
			for l.pos < len(l.src) && (l.src[l.pos] == ' ' || l.src[l.pos] == '\t' || l.src[l.pos] == '\f' || l.src[l.pos] == '\v') {
				l.pos++
			}
			l.add(rbssyntax.TokenWhitespace, st, l.pos, rbssyntax.TokenFlagTrivia, "", "")
		case c == '\r' || c == '\n':
			if c == '\r' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '\n' {
				l.pos += 2
			} else {
				l.pos++
			}
			l.add(rbssyntax.TokenNewline, st, l.pos, rbssyntax.TokenFlagTrivia, "", "")
		case c == '#':
			l.pos++
			for l.pos < len(l.src) && l.src[l.pos] != '\n' && l.src[l.pos] != '\r' {
				l.pos++
			}
			l.add(rbssyntax.TokenComment, st, l.pos, rbssyntax.TokenFlagTrivia|rbssyntax.TokenFlagComment, "line", "")
		case c == '%' && l.pos+2 < len(l.src) && l.src[l.pos+1] == 'a' && strings.ContainsRune("{([|<", rune(l.src[l.pos+2])):
			l.lexAnnotation()
		case c == '"' || c == '\'':
			l.lexString()
		case c >= '0' && c <= '9':
			l.lexNumber()
		case c == '@':
			if l.hasLiteralPrefix(l.pos, "@rbs") {
				l.pos += len("@rbs")
				l.add(rbssyntax.TokenKeyword, st, l.pos, 0, "", "")
				continue
			}
			if l.pos+1 < len(l.src) && l.src[l.pos+1] == '@' {
				l.pos += 2
				if l.pos < len(l.src) {
					if r, _ := utf8.DecodeRune(l.src[l.pos:]); isWordStart(r) {
						l.consumeWord()
						l.add(rbssyntax.TokenCVar, st, l.pos, 0, "", "")
						continue
					}
				}
				l.pos = st + 2
				l.add(rbssyntax.TokenOperator, st, l.pos, 0, "", "")
			} else {
				l.pos++
				if l.pos < len(l.src) {
					if r, _ := utf8.DecodeRune(l.src[l.pos:]); isWordStart(r) {
						l.consumeWord()
						l.add(rbssyntax.TokenIVar, st, l.pos, 0, "", "")
						continue
					}
				}
				l.add(rbssyntax.TokenOperator, st, l.pos, 0, "", "")
			}
		case c == '$':
			l.pos++
			l.consumeWord()
			l.add(rbssyntax.TokenGVar, st, l.pos, 0, "", "")
		case c == '`':
			l.lexQuotedMethod()
		case c == ':' && l.pos+1 < len(l.src) && l.src[l.pos+1] == ':':
			l.pos += 2
			l.add(rbssyntax.TokenOperator, st, l.pos, 0, "", "")
		case c == ':':
			if l.colonIsToken() {
				l.pos++
				l.add(rbssyntax.TokenOperator, st, l.pos, 0, "", "")
			} else {
				l.lexSymbol()
			}
		case l.isWordByteStart():
			l.lexWord()
		default:
			if op := l.matchOperator(); op != "" {
				l.pos += len(op)
				l.add(rbssyntax.TokenOperator, st, l.pos, 0, "", "")
			} else {
				_, size := utf8.DecodeRune(l.src[l.pos:])
				if size <= 0 {
					size = 1
				}
				l.pos += size
				l.add(rbssyntax.TokenError, st, l.pos, rbssyntax.TokenFlagError, "", "unexpected RBS character")
			}
		}
	}
	if !l.limit {
		l.add(rbssyntax.TokenEOF, len(l.src), len(l.src), 0, "", "")
	}
	return lexResult{Tokens: l.tokens, Diagnostics: l.diags, LimitExceeded: l.limit}
}

func (l *rbsLexer) hasLiteralPrefix(off int, s string) bool {
	if off+len(s) > len(l.src) || string(l.src[off:off+len(s)]) != s {
		return false
	}
	end := off + len(s)
	if end < len(l.src) {
		r, _ := utf8.DecodeRune(l.src[end:])
		if isWordPart(r) {
			return false
		}
	}
	return true
}

func (l *rbsLexer) isWordByteStart() bool {
	r, _ := utf8.DecodeRune(l.src[l.pos:])
	return isWordStart(r)
}

func (l *rbsLexer) consumeWord() string {
	start := l.pos
	for l.pos < len(l.src) {
		r, size := utf8.DecodeRune(l.src[l.pos:])
		if !isWordPart(r) {
			break
		}
		l.pos += size
	}
	return string(l.src[start:l.pos])
}

func (l *rbsLexer) lexWord() {
	st := l.pos
	for _, kw := range []string{"class-alias", "module-alias", "module-self"} {
		if l.hasLiteralPrefix(st, kw) {
			l.pos += len(kw)
			l.add(rbssyntax.TokenKeyword, st, l.pos, 0, "", "")
			return
		}
	}
	word := l.consumeWord()
	if rbsKeywords[word] {
		l.add(rbssyntax.TokenKeyword, st, l.pos, 0, "", "")
		return
	}
	first := word[0]
	kind := rbssyntax.TokenIdentifier
	if isASCIIUpper(first) {
		kind = rbssyntax.TokenConstant
	} else if first == '_' && len(word) > 1 && isASCIIUpper(word[1]) {
		kind = rbssyntax.TokenInterface
	}
	l.add(kind, st, l.pos, 0, "", "")
}

func (l *rbsLexer) lexNumber() {
	st := l.pos
	for l.pos < len(l.src) && l.src[l.pos] >= '0' && l.src[l.pos] <= '9' {
		l.pos++
	}
	kind := rbssyntax.TokenInteger
	if l.pos+1 < len(l.src) && l.src[l.pos] == '.' && l.src[l.pos+1] >= '0' && l.src[l.pos+1] <= '9' {
		kind = rbssyntax.TokenFloat
		l.pos++
		for l.pos < len(l.src) && l.src[l.pos] >= '0' && l.src[l.pos] <= '9' {
			l.pos++
		}
	}
	if l.pos < len(l.src) && (l.src[l.pos] == 'e' || l.src[l.pos] == 'E') {
		kind = rbssyntax.TokenFloat
		l.pos++
		if l.pos < len(l.src) && (l.src[l.pos] == '+' || l.src[l.pos] == '-') {
			l.pos++
		}
		d := l.pos
		for l.pos < len(l.src) && l.src[l.pos] >= '0' && l.src[l.pos] <= '9' {
			l.pos++
		}
		if l.pos == d {
			l.add(rbssyntax.TokenInvalidLiteral, st, l.pos, 0, "", "invalid RBS numeric literal")
			l.diag("rbs/invalid-literal", rbssyntax.Span{Start: st, End: l.pos}, "invalid RBS numeric literal")
			return
		}
	}
	if l.pos < len(l.src) {
		r, _ := utf8.DecodeRune(l.src[l.pos:])
		if isWordPart(r) || l.src[l.pos] == '.' {
			for l.pos < len(l.src) {
				r, size := utf8.DecodeRune(l.src[l.pos:])
				if !isWordPart(r) && l.src[l.pos] != '.' {
					break
				}
				l.pos += size
			}
			l.add(rbssyntax.TokenInvalidLiteral, st, l.pos, 0, "", "invalid RBS numeric literal")
			l.diag("rbs/invalid-literal", rbssyntax.Span{Start: st, End: l.pos}, "invalid RBS numeric literal")
			return
		}
	}
	l.add(kind, st, l.pos, 0, "", "")
}

func (l *rbsLexer) lexString() {
	st := l.pos
	quote := l.src[l.pos]
	l.pos++
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		if c == '\\' {
			l.pos++
			if l.pos < len(l.src) {
				_, size := utf8.DecodeRune(l.src[l.pos:])
				if size <= 0 {
					size = 1
				}
				l.pos += size
			}
			continue
		}
		if c == quote {
			l.pos++
			l.add(rbssyntax.TokenString, st, l.pos, 0, "", "")
			return
		}
		if c == '\n' || c == '\r' {
			break
		}
		_, size := utf8.DecodeRune(l.src[l.pos:])
		if size <= 0 {
			size = 1
		}
		l.pos += size
	}
	l.add(rbssyntax.TokenError, st, l.pos, rbssyntax.TokenFlagError|rbssyntax.TokenFlagUnterminated, "", "unterminated RBS string")
	l.diag("rbs/unterminated-construct", rbssyntax.Span{Start: st, End: l.pos}, "unterminated RBS string")
}

func (l *rbsLexer) lexQuotedMethod() {
	st := l.pos
	l.pos++
	for l.pos < len(l.src) {
		if l.src[l.pos] == '`' {
			l.pos++
			l.add(rbssyntax.TokenQuotedMethod, st, l.pos, 0, "", "")
			return
		}
		_, size := utf8.DecodeRune(l.src[l.pos:])
		if size <= 0 {
			size = 1
		}
		l.pos += size
	}
	l.add(rbssyntax.TokenError, st, l.pos, rbssyntax.TokenFlagError|rbssyntax.TokenFlagUnterminated, "", "unterminated quoted method name")
	l.diag("rbs/unterminated-construct", rbssyntax.Span{Start: st, End: l.pos}, "unterminated quoted method name")
}

func (l *rbsLexer) lexAnnotation() {
	st := l.pos
	open := l.src[l.pos+2]
	close := byte('}')
	switch open {
	case '(':
		close = ')'
	case '[':
		close = ']'
	case '|':
		close = '|'
	case '<':
		close = '>'
	}
	l.pos += 3
	for l.pos < len(l.src) && l.src[l.pos] != close {
		_, size := utf8.DecodeRune(l.src[l.pos:])
		if size <= 0 {
			size = 1
		}
		l.pos += size
	}
	if l.pos >= len(l.src) {
		l.add(rbssyntax.TokenError, st, l.pos, rbssyntax.TokenFlagError|rbssyntax.TokenFlagUnterminated, "", "unterminated RBS annotation")
		l.diag("rbs/unterminated-construct", rbssyntax.Span{Start: st, End: l.pos}, "unterminated RBS annotation")
		return
	}
	l.pos++
	l.add(rbssyntax.TokenAnnotation, st, l.pos, 0, "", "")
}

func (l *rbsLexer) colonIsToken() bool {
	if l.lastSigEnd != l.pos {
		return false
	}
	switch l.lastSigKind {
	case rbssyntax.TokenIdentifier, rbssyntax.TokenConstant, rbssyntax.TokenInterface,
		rbssyntax.TokenKeyword, rbssyntax.TokenIVar, rbssyntax.TokenCVar, rbssyntax.TokenGVar,
		rbssyntax.TokenString, rbssyntax.TokenQuotedMethod, rbssyntax.TokenInteger:
		return true
	}
	return false
}

func (l *rbsLexer) lexSymbol() {
	st := l.pos
	l.pos++ // ':'
	if l.pos >= len(l.src) {
		l.add(rbssyntax.TokenOperator, st, l.pos, 0, "", "")
		return
	}
	c := l.src[l.pos]
	if c == '"' || c == '\'' {
		quote := c
		l.pos++
		for l.pos < len(l.src) {
			if l.src[l.pos] == '\\' {
				l.pos += 2
				continue
			}
			if l.src[l.pos] == quote {
				l.pos++
				l.add(rbssyntax.TokenSymbol, st, l.pos, 0, "", "")
				return
			}
			_, size := utf8.DecodeRune(l.src[l.pos:])
			if size <= 0 {
				size = 1
			}
			l.pos += size
		}
		l.add(rbssyntax.TokenError, st, l.pos, rbssyntax.TokenFlagError|rbssyntax.TokenFlagUnterminated, "", "unterminated RBS symbol")
		l.diag("rbs/unterminated-construct", rbssyntax.Span{Start: st, End: l.pos}, "unterminated RBS symbol")
		return
	}
	r, _ := utf8.DecodeRune(l.src[l.pos:])
	if isWordStart(r) {
		l.consumeWord()
		if l.pos < len(l.src) && strings.ContainsRune("?!=", rune(l.src[l.pos])) {
			l.pos++
		}
		l.add(rbssyntax.TokenSymbol, st, l.pos, 0, "", "")
		return
	}
	for _, op := range []string{"[]=", "[]", "<=>", "===", "=~", "!==", "==", "!=", "!~", "<<", ">>", "<=", ">=", "**", "+@", "-@", "+", "-", "*", "/", "%", "&", "|", "^", "~", "!", "<", ">"} {
		if l.pos+len(op) <= len(l.src) && string(l.src[l.pos:l.pos+len(op)]) == op {
			l.pos += len(op)
			l.add(rbssyntax.TokenSymbol, st, l.pos, 0, "", "")
			return
		}
	}
	l.add(rbssyntax.TokenOperator, st, st+1, 0, "", "")
}

var rbsOperators = []string{
	"...", "->", "::", "**", "<=", ">=", "==", "!=", "&&", "||", "<<", ">>", "..",
	"+", "-", "*", "/", "%", "=", "<", ">", "|", "&", "^", "?", "!", "~", ":", ".", ",", ";", "(", ")", "[", "]", "{", "}",
}

func (l *rbsLexer) matchOperator() string {
	for _, op := range rbsOperators {
		if l.pos+len(op) <= len(l.src) && string(l.src[l.pos:l.pos+len(op)]) == op {
			return op
		}
	}
	return ""
}
