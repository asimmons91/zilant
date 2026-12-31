package rbsparser

import (
	"context"
	"strings"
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

func isWordStart(r rune) bool {
	if r >= 0x80 {
		return true
	}
	return r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}
func isWordPart(r rune) bool {
	if r >= 0x80 {
		return true
	}
	return r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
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
	ctx            context.Context
	src            []byte
	opts           lexOptions
	pos            int
	tokens         []rbssyntax.Token
	diags          []rawDiagnostic
	limit          bool
	diagLimitAdded bool
	diagLimitHit   bool
	steps          int
	lastSigKind    rbssyntax.TokenKind
	lastSigEnd     int
	lastSigLexeme  string
	aliasContext   bool
}

func (l *rbsLexer) canceled() bool { return l.ctx.Err() != nil }

func (l *rbsLexer) tick() bool {
	l.steps++
	return l.steps&1023 == 0 && l.canceled()
}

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

func (l *rbsLexer) ensureLimitDiag(span rbssyntax.Span, msg string) {
	if l.diagLimitAdded {
		l.diagLimitHit = true
		return
	}
	l.diagLimitAdded = true
	l.diagLimitHit = true
	if msg == "" {
		msg = "RBS diagnostic/error limit exceeded"
	}
	d := rawDiagnostic{Code: "rbs/limit-exceeded", Severity: "error", Span: span, Message: msg}
	if l.opts.maxDiagnostics > 0 && len(l.diags) >= l.opts.maxDiagnostics {
		l.diags[l.opts.maxDiagnostics-1] = d
		return
	}
	l.diags = append(l.diags, d)
}

func (l *rbsLexer) diag(code string, span rbssyntax.Span, msg string) {
	if code == "rbs/limit-exceeded" {
		l.ensureLimitDiag(span, msg)
		return
	}
	if l.diagLimitHit {
		return
	}
	if len(l.diags) >= l.opts.maxDiagnostics-1 {
		l.ensureLimitDiag(span, "RBS diagnostic/error limit exceeded")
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
		case c == '\r' && !(l.pos+1 < len(l.src) && l.src[l.pos+1] == '\n'):
			// Standalone CR is whitespace trivia (one column), not a line break.
			l.pos++
			l.add(rbssyntax.TokenWhitespace, st, l.pos, rbssyntax.TokenFlagTrivia, "", "")
		case c == '\r' || c == '\n':
			if c == '\r' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '\n' {
				l.pos += 2
			} else {
				l.pos++
			}
			l.add(rbssyntax.TokenNewline, st, l.pos, rbssyntax.TokenFlagTrivia, "", "")
			l.aliasContext = false
		case c == '#':
			l.pos++
			for l.pos < len(l.src) {
				if l.tick() {
					return lexResult{Tokens: l.tokens, Diagnostics: l.diags, Canceled: l.ctx.Err()}
				}
				if l.src[l.pos] == '\n' {
					break
				}
				if l.src[l.pos] == '\r' && l.pos+1 < len(l.src) && l.src[l.pos+1] == '\n' {
					break
				}
				l.pos++
			}
			l.add(rbssyntax.TokenComment, st, l.pos, rbssyntax.TokenFlagTrivia|rbssyntax.TokenFlagComment, "line", "")
		case c == '%' && l.pos+2 < len(l.src) && l.src[l.pos+1] == 'a' && strings.ContainsRune("{([|<", rune(l.src[l.pos+2])):
			l.lexAnnotation()
		case c == '"' || c == '\'':
			l.lexString()
		case c >= '0' && c <= '9':
			l.lexNumber()
		case (c == '+' || c == '-') && l.pos+1 < len(l.src) && l.src[l.pos+1] >= '0' && l.src[l.pos+1] <= '9':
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
			globalOK := false
			if l.pos < len(l.src) {
				c2 := l.src[l.pos]
				switch {
				case c2 >= '0' && c2 <= '9':
					for l.pos < len(l.src) && l.src[l.pos] >= '0' && l.src[l.pos] <= '9' {
						l.pos++
					}
					globalOK = true
				case c2 == '-':
					l.pos++
					if l.pos < len(l.src) {
						if r, _ := utf8.DecodeRune(l.src[l.pos:]); isWordPart(r) {
							l.consumeWord()
							globalOK = true
						}
					}
				case isWordStart(func() rune { r, _ := utf8.DecodeRune(l.src[l.pos:]); return r }()):
					l.consumeWord()
					globalOK = true
				case strings.ContainsRune("~*?!@/;,=:<>\"&'`+$.\\", rune(c2)):
					l.pos++
					globalOK = true
				}
			}
			if globalOK {
				l.add(rbssyntax.TokenGVar, st, l.pos, 0, "", "")
			} else {
				l.add(rbssyntax.TokenError, st, l.pos, rbssyntax.TokenFlagError, "", "invalid global variable name")
			}
		case c == '`':
			l.lexQuotedMethod()
		case c == ':' && l.pos+1 < len(l.src) && l.src[l.pos+1] == ':':
			l.pos += 2
			l.add(rbssyntax.TokenOperator, st, l.pos, 0, "", "")
		case c == ':':
			l.lexSymbol()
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
	return lexResult{Tokens: l.tokens, Diagnostics: l.diags, LimitExceeded: l.limit || l.diagLimitHit}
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
		if word == "alias" {
			l.aliasContext = true
		}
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
	if l.pos < len(l.src) && (l.src[l.pos] == '+' || l.src[l.pos] == '-') {
		l.pos++
	}
	frac := false
	exp := false
	digits := func() int {
		n := 0
		for l.pos < len(l.src) {
			c := l.src[l.pos]
			if c >= '0' && c <= '9' {
				l.pos++
				n++
				continue
			}
			if c == '_' && n > 0 && l.pos+1 < len(l.src) && l.src[l.pos+1] >= '0' && l.src[l.pos+1] <= '9' {
				l.pos++
				continue
			}
			break
		}
		return n
	}
	if digits() == 0 {
		l.add(rbssyntax.TokenInvalidLiteral, st, l.pos, rbssyntax.TokenFlagError, "", "invalid RBS numeric literal")
		l.diag("rbs/invalid-literal", rbssyntax.Span{Start: st, End: l.pos}, "invalid RBS numeric literal")
		return
	}
	if l.pos+1 < len(l.src) && l.src[l.pos] == '.' && l.src[l.pos+1] >= '0' && l.src[l.pos+1] <= '9' {
		frac = true
		l.pos++
		if digits() == 0 {
			l.add(rbssyntax.TokenInvalidLiteral, st, l.pos, rbssyntax.TokenFlagError, "", "invalid RBS numeric literal")
			l.diag("rbs/invalid-literal", rbssyntax.Span{Start: st, End: l.pos}, "invalid RBS numeric literal")
			return
		}
	}
	if l.pos < len(l.src) && (l.src[l.pos] == 'e' || l.src[l.pos] == 'E') {
		exp = true
		l.pos++
		if l.pos < len(l.src) && (l.src[l.pos] == '+' || l.src[l.pos] == '-') {
			l.pos++
		}
		if digits() == 0 {
			l.add(rbssyntax.TokenInvalidLiteral, st, l.pos, rbssyntax.TokenFlagError, "", "invalid RBS numeric literal")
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
			l.add(rbssyntax.TokenInvalidLiteral, st, l.pos, rbssyntax.TokenFlagError, "", "invalid RBS numeric literal")
			l.diag("rbs/invalid-literal", rbssyntax.Span{Start: st, End: l.pos}, "invalid RBS numeric literal")
			return
		}
	}
	kind := rbssyntax.TokenInteger
	if frac || exp {
		kind = rbssyntax.TokenFloat
	}
	l.add(kind, st, l.pos, 0, "", "")
}
func (l *rbsLexer) lexString() {
	st := l.pos
	quote := l.src[l.pos]
	l.pos++
	invalidSpan := rbssyntax.Span{}
	for l.pos < len(l.src) {
		if l.tick() {
			return
		}
		c := l.src[l.pos]
		if c == 0 {
			if invalidSpan.End == invalidSpan.Start {
				invalidSpan = rbssyntax.Span{Start: l.pos, End: l.pos + 1}
			}
			l.pos++
			continue
		}
		if c == '\\' {
			if quote == '\'' {
				l.pos++
				if l.pos < len(l.src) {
					if l.src[l.pos] == 0 {
						if invalidSpan.End == invalidSpan.Start {
							invalidSpan = rbssyntax.Span{Start: l.pos - 1, End: l.pos + 1}
						}
						l.pos++
						continue
					}
					_, size := utf8.DecodeRune(l.src[l.pos:])
					if size <= 0 {
						size = 1
					}
					l.pos += size
				}
				continue
			}
			escStart := l.pos
			l.pos++
			if l.pos >= len(l.src) {
				break
			}
			e := l.src[l.pos]
			switch {
			case e == 0:
				if invalidSpan.End == invalidSpan.Start {
					invalidSpan = rbssyntax.Span{Start: escStart, End: l.pos + 1}
				}
				l.pos++
			case e == 'u':
				l.pos++
				ok := true
				val := 0
				for i := 0; i < 4; i++ {
					if l.pos >= len(l.src) || !isHex(l.src[l.pos]) {
						ok = false
						break
					}
					val = val*16 + hexVal(l.src[l.pos])
					l.pos++
				}
				if ok && (val == 0 || (val >= 0xD800 && val <= 0xDFFF)) {
					ok = false
				}
				if !ok {
					invalidSpan = rbssyntax.Span{Start: escStart, End: l.pos}
				}
			case e == 'x':
				l.pos++
				n := 0
				val := 0
				for n < 2 && l.pos < len(l.src) && isHex(l.src[l.pos]) {
					val = val*16 + hexVal(l.src[l.pos])
					l.pos++
					n++
				}
				if n == 0 || val == 0 {
					invalidSpan = rbssyntax.Span{Start: escStart, End: l.pos}
				}
			case e >= '0' && e <= '7':
				val := 0
				n := 0
				for n < 3 && l.pos < len(l.src) && l.src[l.pos] >= '0' && l.src[l.pos] <= '7' {
					val = val*8 + int(l.src[l.pos]-'0')
					l.pos++
					n++
				}
				if val == 0 {
					invalidSpan = rbssyntax.Span{Start: escStart, End: l.pos}
				}
			default:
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
			if invalidSpan.End > invalidSpan.Start {
				l.diag("rbs/invalid-literal", invalidSpan, "invalid RBS string escape")
			}
			return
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

func isHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}
func hexVal(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	default:
		return int(c-'A') + 10
	}
}
func (l *rbsLexer) lexQuotedMethod() {
	st := l.pos
	// Pinned RBS lexer: a bare backtick is tOPERATOR, while tQIDENT is
	// "`" [^ :\x00] [^`\x00]* "`". Match that shape on a single line.
	if st+1 >= len(l.src) {
		l.pos++
		l.add(rbssyntax.TokenOperator, st, l.pos, 0, "", "")
		return
	}
	c1 := l.src[st+1]
	if c1 == ' ' || c1 == ':' || c1 == 0 {
		l.pos++
		l.add(rbssyntax.TokenOperator, st, l.pos, 0, "", "")
		return
	}
	close := -1
	for i := st + 2; i < len(l.src); i++ {
		if l.src[i] == 0 || l.src[i] == '\n' || l.src[i] == '\r' {
			break
		}
		if l.src[i] == '`' {
			close = i
			break
		}
	}
	if close < 0 {
		l.pos++
		l.add(rbssyntax.TokenOperator, st, l.pos, 0, "", "")
		return
	}
	// A trailing `# comment` must stay a comment; a quoted method name
	// containing `#` is accepted when followed by method syntax (`:`/`(`)
	// after optional whitespace (including a newline before `:`).
	hasHash := false
	for i := st + 1; i < close; i++ {
		if l.src[i] == '#' {
			hasHash = true
			break
		}
	}
	if hasHash {
		j := close + 1
		for j < len(l.src) {
			switch l.src[j] {
			case ' ', '\t', '\n', '\r':
				j++
				continue
			}
			break
		}
		followsMethod := j < len(l.src) && (l.src[j] == ':' || l.src[j] == '(' || l.src[j] == ')')
		contentLooksLikeType := false
		for i := st + 1; i < close; i++ {
			if l.src[i] == ':' || l.src[i] == '>' {
				contentLooksLikeType = true
				break
			}
		}
		aliasContext := l.aliasContext || l.lastSigLexeme == "alias" || l.lastSigLexeme == "."
		if !followsMethod && contentLooksLikeType && !aliasContext {
			// An invalid backtick-prefixed construct containing `#` and
			// method-type punctuation must not fall back to an operator token
			// that could form a different valid parse (e.g. alias ` a).
			l.pos++
			l.add(rbssyntax.TokenError, st, l.pos, rbssyntax.TokenFlagError, "", "invalid quoted method name")
			return
		}
	}
	l.pos = close + 1
	l.add(rbssyntax.TokenQuotedMethod, st, l.pos, 0, "", "")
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
		if l.tick() {
			return
		}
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
		invalidSpan := rbssyntax.Span{}
		for l.pos < len(l.src) {
			if l.tick() {
				return
			}
			if l.src[l.pos] == 0 {
				if invalidSpan.End == invalidSpan.Start {
					invalidSpan = rbssyntax.Span{Start: l.pos, End: l.pos + 1}
				}
				l.pos++
				continue
			}
			if l.src[l.pos] == '\\' {
				if quote == '\'' {
					l.pos++
					if l.pos < len(l.src) {
						if l.src[l.pos] == 0 {
							if invalidSpan.End == invalidSpan.Start {
								invalidSpan = rbssyntax.Span{Start: l.pos - 1, End: l.pos + 1}
							}
							l.pos++
							continue
						}
						_, size := utf8.DecodeRune(l.src[l.pos:])
						if size <= 0 {
							size = 1
						}
						l.pos += size
					}
					continue
				}
				escStart := l.pos
				l.pos++
				if l.pos >= len(l.src) {
					break
				}
				e := l.src[l.pos]
				if e == 0 {
					if invalidSpan.End == invalidSpan.Start {
						invalidSpan = rbssyntax.Span{Start: escStart, End: l.pos + 1}
					}
					l.pos++
				} else if e == 'u' {
					l.pos++
					ok := true
					val := 0
					for i := 0; i < 4; i++ {
						if l.pos >= len(l.src) || !isHex(l.src[l.pos]) {
							ok = false
							break
						}
						val = val*16 + hexVal(l.src[l.pos])
						l.pos++
					}
					if ok && (val == 0 || (val >= 0xD800 && val <= 0xDFFF)) {
						ok = false
					}
					if !ok {
						invalidSpan = rbssyntax.Span{Start: escStart, End: l.pos}
					}
				} else if e == 'x' {
					l.pos++
					n := 0
					val := 0
					for n < 2 && l.pos < len(l.src) && isHex(l.src[l.pos]) {
						val = val*16 + hexVal(l.src[l.pos])
						l.pos++
						n++
					}
					if n == 0 || val == 0 {
						invalidSpan = rbssyntax.Span{Start: escStart, End: l.pos}
					}
				} else if e >= '0' && e <= '7' {
					val := 0
					n := 0
					for n < 3 && l.pos < len(l.src) && l.src[l.pos] >= '0' && l.src[l.pos] <= '7' {
						val = val*8 + int(l.src[l.pos]-'0')
						l.pos++
						n++
					}
					if val == 0 {
						invalidSpan = rbssyntax.Span{Start: escStart, End: l.pos}
					}
				} else {
					_, size := utf8.DecodeRune(l.src[l.pos:])
					if size <= 0 {
						size = 1
					}
					l.pos += size
				}
				continue
			}
			if l.src[l.pos] == quote {
				l.pos++
				l.add(rbssyntax.TokenSymbol, st, l.pos, 0, "", "")
				if invalidSpan.End > invalidSpan.Start {
					l.diag("rbs/invalid-literal", invalidSpan, "invalid RBS symbol escape")
				}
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
	if c == '$' {
		l.pos++
		if l.consumeSymbolGlobal() {
			l.add(rbssyntax.TokenSymbol, st, l.pos, 0, "", "")
			return
		}
		l.pos = st
	}
	if c == '@' {
		l.pos++
		if l.pos < len(l.src) && l.src[l.pos] == '@' {
			l.pos++
		}
		if l.pos < len(l.src) {
			if rr, _ := utf8.DecodeRune(l.src[l.pos:]); isWordStart(rr) {
				l.consumeWord()
				if l.pos < len(l.src) && strings.ContainsRune("?!=", rune(l.src[l.pos])) {
					l.pos++
				}
				l.add(rbssyntax.TokenSymbol, st, l.pos, 0, "", "")
				return
			}
		}
		l.pos = st
	}
	if c == '`' {
		l.pos++
		for l.pos < len(l.src) {
			if l.src[l.pos] == '`' {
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
	if strings.ContainsRune("+-*/%&|^~!<>=[]", rune(c)) {
		for _, op := range []string{"[]=", "[]", "<=>", "===", "=~", "!==", "==", "!=", "!~", "<<", ">>", "<=", ">=", "**", "+@", "-@", "+", "-", "*", "/", "%", "&", "|", "^", "~", "!", "<", ">"} {
			if l.pos+len(op) <= len(l.src) && string(l.src[l.pos:l.pos+len(op)]) == op {
				l.pos += len(op)
				l.add(rbssyntax.TokenSymbol, st, l.pos, 0, "", "")
				return
			}
		}
	}
	l.pos = st
	l.pos++
	l.add(rbssyntax.TokenOperator, st, l.pos, 0, "", "")
}

func (l *rbsLexer) consumeSymbolGlobal() bool {
	if l.pos >= len(l.src) {
		return false
	}
	c := l.src[l.pos]
	switch {
	case c >= '0' && c <= '9':
		for l.pos < len(l.src) && l.src[l.pos] >= '0' && l.src[l.pos] <= '9' {
			l.pos++
		}
		return true
	case c == '-':
		if l.pos+1 < len(l.src) {
			if r, _ := utf8.DecodeRune(l.src[l.pos+1:]); isWordPart(r) {
				l.pos++
				l.consumeWord()
				return true
			}
		}
		return false
	case isWordStart(func() rune { r, _ := utf8.DecodeRune(l.src[l.pos:]); return r }()):
		l.consumeWord()
		return true
	case strings.ContainsRune("~*?!@/;,=:<>\"&'`+$.\\", rune(c)):
		l.pos++
		return true
	}
	return false
}

var rbsOperators = []string{
	"...", "<=>", "===", "=>", "->", "::", "=~", "!==", "!~", "**", "<=", ">=", "==", "!=", "&&", "||", "<<", ">>", "..",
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
