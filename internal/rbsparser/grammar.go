package rbsparser

import (
	"bytes"
	"context"
	"strings"

	"github.com/asimmons91/zilant/internal/rbssyntax"
)

type parser struct {
	ctx                  context.Context
	src                  []byte
	opts                 Options
	allTokens            []rbssyntax.Token
	sig                  []int
	pos                  int
	res                  Result
	diags                []rawDiagnostic
	lexDiags             []rawDiagnostic
	errNodes             []*rbssyntax.Node // local spans
	limit                bool
	depthExceeded        bool
	limitExceeded        bool
	limitDiagAdded       bool
	canceled             error
	depth                int
	typeCtx              typeContext
	nextTypeArgsOverride *typeContext
}

// typeContext tracks pinned RBS contextual base-type restrictions.
type typeContext struct {
	voidAllowed     bool
	selfAllowed     bool
	classishAllowed bool
}

func (p *parser) saveTypeContext(next typeContext) typeContext {
	old := p.typeCtx
	p.typeCtx = next
	return old
}

func (p *parser) buildSignificant() {
	p.sig = p.sig[:0]
	for i, t := range p.allTokens {
		if t.Flags&rbssyntax.TokenFlagTrivia != 0 || t.Kind == rbssyntax.TokenComment {
			continue
		}
		p.sig = append(p.sig, i)
	}
}

func (p *parser) tokAt(i int) rbssyntax.Token {
	if i < 0 || i >= len(p.sig) {
		return rbssyntax.Token{Kind: rbssyntax.TokenEOF, Span: rbssyntax.Span{Start: len(p.src), End: len(p.src)}}
	}
	return p.allTokens[p.sig[i]]
}

func (p *parser) cur() rbssyntax.Token              { return p.tokAt(p.pos) }
func (p *parser) peek(n int) rbssyntax.Token        { return p.tokAt(p.pos + n) }
func (p *parser) atEOF() bool                       { return p.cur().Kind == rbssyntax.TokenEOF || p.pos >= len(p.sig) }
func (p *parser) atKind(k rbssyntax.TokenKind) bool { return p.cur().Kind == k }
func (p *parser) atKw(kw string) bool {
	return p.cur().Kind == rbssyntax.TokenKeyword && p.cur().Lexeme == kw
}
func (p *parser) atOp(op string) bool {
	return p.cur().Kind == rbssyntax.TokenOperator && p.cur().Lexeme == op
}
func (p *parser) advance() rbssyntax.Token {
	t := p.cur()
	if p.pos < len(p.sig) {
		p.pos++
	}
	return t
}
func (p *parser) matchKw(kw string) bool {
	if p.atKw(kw) {
		p.advance()
		return true
	}
	return false
}
func (p *parser) matchOp(op string) bool {
	if p.atOp(op) {
		p.advance()
		return true
	}
	return false
}
func (p *parser) checkCanceled() bool {
	if err := p.ctx.Err(); err != nil {
		p.canceled = err
		return true
	}
	return false
}

func (p *parser) outSpan(s rbssyntax.Span) rbssyntax.Span {
	return rbssyntax.Span{Start: s.Start + p.opts.BaseOffset, End: s.End + p.opts.BaseOffset}
}

func (p *parser) localSpan(s rbssyntax.Span) rbssyntax.Span {
	return rbssyntax.Span{Start: s.Start - p.opts.BaseOffset, End: s.End - p.opts.BaseOffset}
}

func (p *parser) spanFrom(start int) rbssyntax.Span {
	end := p.cur().Span.Start
	if p.pos > 0 {
		prev := p.tokAt(p.pos - 1)
		if prev.Span.End > end {
			end = prev.Span.End
		}
	}
	if end < start {
		end = start
	}
	return rbssyntax.Span{Start: start, End: end}
}

func (p *parser) pointSpan() rbssyntax.Span {
	t := p.cur()
	return rbssyntax.Span{Start: t.Span.Start, End: t.Span.Start}
}

func (p *parser) ensureLimitDiag(span rbssyntax.Span, msg string) {
	if p.limitDiagAdded {
		p.limitExceeded = true
		p.limit = true
		return
	}
	p.limitDiagAdded = true
	p.limitExceeded = true
	p.limit = true
	if msg == "" {
		msg = "RBS diagnostic/error limit exceeded"
	}
	d := rawDiagnostic{Code: "rbs/limit-exceeded", Severity: "error", Span: span, Message: msg}
	if p.opts.MaxDiagnostics > 0 && len(p.diags) >= p.opts.MaxDiagnostics {
		p.diags[p.opts.MaxDiagnostics-1] = d
		return
	}
	p.diags = append(p.diags, d)
}

func (p *parser) addDiag(code string, span rbssyntax.Span, msg string) {
	if code == "rbs/limit-exceeded" {
		p.ensureLimitDiag(span, msg)
		return
	}
	if p.limitDiagAdded {
		return
	}
	if len(p.diags) >= p.opts.MaxDiagnostics-1 || len(p.diags) >= p.opts.MaxErrors-1 {
		p.ensureLimitDiag(span, "RBS diagnostic/error limit exceeded")
		return
	}
	p.diags = append(p.diags, rawDiagnostic{Code: code, Severity: "error", Span: span, Message: msg})
	if len(p.diags) >= p.opts.MaxErrors {
		p.ensureLimitDiag(span, "RBS diagnostic/error limit exceeded")
	}
}

func (p *parser) addErrorNode(kind rbssyntax.NodeKind, span rbssyntax.Span, msg string) *rbssyntax.Node {
	flags := rbssyntax.NodeFlagError
	if kind == rbssyntax.NodeMissingToken {
		flags = rbssyntax.NodeFlagMissing
	}
	n := &rbssyntax.Node{Kind: kind, Span: span, Flags: flags, Message: msg, Field: "error"}
	p.errNodes = append(p.errNodes, n)
	return n
}

func (p *parser) expectedToken(what string) *rbssyntax.Node {
	span := p.pointSpan()
	if p.atEOF() {
		span = p.cur().Span
	}
	msg := "expected " + what
	p.addDiag("rbs/expected-token", span, msg)
	return p.addErrorNode(rbssyntax.NodeMissingToken, span, msg)
}

func (p *parser) unexpectedToken(what string) *rbssyntax.Node {
	t := p.cur()
	msg := "unexpected RBS token"
	if t.Kind != rbssyntax.TokenEOF {
		msg = "unexpected RBS token " + describeToken(t)
	}
	if what != "" {
		msg = what + ": " + msg
	}
	p.addDiag("rbs/unexpected-token", t.Span, msg)
	return p.addErrorNode(rbssyntax.NodeErrorNode, t.Span, msg)
}

func describeToken(t rbssyntax.Token) string {
	if t.Lexeme != "" {
		return "`" + clipText(t.Lexeme, 40) + "`"
	}
	return string(t.Kind)
}

func clipText(s string, max int) string {
	s = strings.ReplaceAll(s, "\n", "\\n")
	s = strings.ReplaceAll(s, "\r", "\\r")
	s = strings.ReplaceAll(s, "\t", "\\t")
	if len(s) <= max {
		return s
	}
	if max <= 3 {
		return s[:max]
	}
	return s[:max-3] + "..."
}

func (p *parser) enterDepth() bool {
	p.depth++
	if p.depth > p.opts.MaxNestingDepth {
		p.depth--
		p.depthExceeded = true
		span := p.pointSpan()
		p.addDiag("rbs/limit-exceeded", span, "RBS maximum nesting depth exceeded")
		p.addErrorNode(rbssyntax.NodeErrorNode, span, "RBS maximum nesting depth exceeded")
		return false
	}
	return true
}
func (p *parser) leaveDepth() { p.depth-- }

func (p *parser) expectKw(kw string) {
	if p.atKw(kw) {
		p.advance()
		return
	}
	p.expectedToken("`" + kw + "`")
}

func (p *parser) expectOp(op string) {
	if p.atOp(op) {
		p.advance()
		return
	}
	p.expectedToken("`" + op + "`")
}

func (p *parser) expectEOF() {
	if p.atEOF() {
		return
	}
	p.unexpectedToken("expected end of RBS input")
	if p.limit {
		return
	}
	// Consume to EOF to preserve progress and bounded diagnostics.
	for !p.atEOF() && !p.checkCanceled() {
		p.advance()
	}
}

func (p *parser) hasNewlineBetween(start, end int) bool {
	if start < 0 {
		start = 0
	}
	if end > len(p.src) {
		end = len(p.src)
	}
	if end <= start {
		return false
	}
	return bytes.IndexByte(p.src[start:end], '\n') >= 0
}

func (p *parser) parseAnnotations() []rbssyntax.Annotation {
	var out []rbssyntax.Annotation
	for p.atKind(rbssyntax.TokenAnnotation) && !p.checkCanceled() {
		tok := p.advance()
		raw := tok.Lexeme
		kind := "brace"
		text := ""
		if len(raw) >= 4 {
			switch raw[2] {
			case '(':
				kind = "paren"
			case '[':
				kind = "bracket"
			case '|':
				kind = "pipe"
			case '<':
				kind = "angle"
			}
			if len(raw) >= 4 {
				text = raw[3 : len(raw)-1]
			}
		} else {
			p.addDiag("rbs/unexpected-token", tok.Span, "malformed RBS annotation")
			p.addErrorNode(rbssyntax.NodeErrorNode, tok.Span, "malformed RBS annotation")
		}
		out = append(out, rbssyntax.Annotation{Span: p.outSpan(tok.Span), Raw: raw, Text: text, Kind: kind})
	}
	return out
}

func (p *parser) parseFileBody() *rbssyntax.File {
	start := p.cur().Span.Start
	file := &rbssyntax.File{}
	for !p.atEOF() && !p.limit && p.canceled == nil {
		if p.checkCanceled() {
			break
		}
		if p.checkCanceled() {
			break
		}
		before := p.pos
		annotations := p.parseAnnotations()
		if p.atEOF() {
			if len(annotations) > 0 {
				span := rbssyntax.Span{Start: annotations[0].Span.Start - p.opts.BaseOffset, End: annotations[len(annotations)-1].Span.End - p.opts.BaseOffset}
				p.addDiag("rbs/unexpected-token", span, "annotation must precede a declaration, member, or method type")
				p.addErrorNode(rbssyntax.NodeErrorNode, span, "unassociated RBS annotation")
			}
			break
		}
		switch {
		case p.atKw("use"):
			u := p.parseUseDirective(annotations)
			if u != nil {
				file.Uses = append(file.Uses, u)
			}
		case p.atKw("class"):
			if d := p.parseClassDecl(annotations); d != nil {
				file.Declarations = append(file.Declarations, d)
			}
		case p.atKw("module"):
			if d := p.parseModuleDecl(annotations); d != nil {
				file.Declarations = append(file.Declarations, d)
			}
		case p.atKw("interface"):
			if d := p.parseInterfaceDecl(annotations); d != nil {
				file.Declarations = append(file.Declarations, d)
			}
		case p.atKw("type"):
			if d := p.parseTypeAliasDecl(annotations); d != nil {
				file.Declarations = append(file.Declarations, d)
			}
		case p.atKind(rbssyntax.TokenGVar):
			if d := p.parseGlobalDecl(annotations); d != nil {
				file.Declarations = append(file.Declarations, d)
			}
		case p.atKind(rbssyntax.TokenConstant) || p.atOp("::"):
			if d := p.parseConstantDecl(annotations); d != nil {
				file.Declarations = append(file.Declarations, d)
			}
		default:
			p.unexpectedToken("expected RBS declaration")
			p.advance()
		}
		if p.pos == before && !p.atEOF() {
			p.unexpectedToken("expected RBS declaration")
			p.advance()
		}
	}
	_ = start
	file.Span = p.outSpan(rbssyntax.Span{Start: 0, End: len(p.src)})
	return file
}

// parseQualifiedName parses ::A::B::C style names. It stops before a trailing
// `::` when no valid segment follows.
func (p *parser) parseQualifiedName() (name string, span rbssyntax.Span, firstKind rbssyntax.TokenKind, ok bool) {
	start := p.cur().Span.Start
	var b strings.Builder
	if p.atOp("::") {
		t := p.advance()
		b.WriteString("::")
		span.Start = t.Span.Start
	}
	if !p.isNameSegment(p.cur()) {
		return "", rbssyntax.Span{Start: start, End: start}, rbssyntax.TokenKind(""), false
	}
	first := p.advance()
	firstKind = first.Kind
	b.WriteString(first.Lexeme)
	end := first.Span.End
	for p.atOp("::") && p.isNameSegment(p.peek(1)) {
		p.advance()
		seg := p.advance()
		b.WriteString("::")
		b.WriteString(seg.Lexeme)
		end = seg.Span.End
		firstKind = seg.Kind
	}
	return b.String(), rbssyntax.Span{Start: start, End: end}, firstKind, true
}

func lastSegment(name string) string {
	name = strings.TrimPrefix(name, "::")
	if i := strings.LastIndex(name, "::"); i >= 0 {
		return name[i+2:]
	}
	return name
}

func isAliasKeyword(t rbssyntax.Token) bool {
	return t.Kind == rbssyntax.TokenKeyword && (t.Lexeme == "skip" || t.Lexeme == "return")
}

func (p *parser) isNameSegment(t rbssyntax.Token) bool {
	return t.Kind == rbssyntax.TokenConstant || t.Kind == rbssyntax.TokenIdentifier || t.Kind == rbssyntax.TokenInterface || isAliasKeyword(t)
}

func isASCIIUpperPath(name string) bool {
	name = strings.TrimPrefix(name, "::")
	if name == "" {
		return false
	}
	for _, seg := range strings.Split(name, "::") {
		if seg == "" || seg[0] < 'A' || seg[0] > 'Z' {
			return false
		}
	}
	return true
}

func isASCIIInterfacePath(name string) bool {
	name = strings.TrimPrefix(name, "::")
	segs := strings.Split(name, "::")
	if len(segs) == 0 {
		return false
	}
	for i, seg := range segs {
		if seg == "" {
			return false
		}
		if i == len(segs)-1 {
			if len(seg) < 2 || seg[0] != '_' || seg[1] < 'A' || seg[1] > 'Z' {
				return false
			}
		} else if seg[0] < 'A' || seg[0] > 'Z' {
			return false
		}
	}
	return true
}

func isASCIIAliasPath(name string) bool {
	name = strings.TrimPrefix(name, "::")
	segs := strings.Split(name, "::")
	if len(segs) == 0 {
		return false
	}
	for i, seg := range segs {
		if seg == "" {
			return false
		}
		if i == len(segs)-1 {
			if seg[0] < 'a' || seg[0] > 'z' {
				return false
			}
		} else if seg[0] < 'A' || seg[0] > 'Z' {
			return false
		}
	}
	return true
}

func (p *parser) requireQualifiedName(what string, allowKinds ...rbssyntax.TokenKind) (string, rbssyntax.Span, bool) {
	name, span, first, ok := p.parseQualifiedName()
	if !ok {
		p.expectedToken(what)
		return "", span, false
	}
	if len(allowKinds) > 0 {
		effectiveKind := first
		if first == rbssyntax.TokenKeyword {
			if last := lastSegment(name); last == "skip" || last == "return" {
				effectiveKind = rbssyntax.TokenIdentifier
			}
		}
		allowed := false
		for _, k := range allowKinds {
			if effectiveKind == k {
				allowed = true
				break
			}
		}
		if !allowed {
			p.addDiag("rbs/unexpected-token", span, "invalid "+what+" name `"+clipText(name, 40)+"`")
			p.addErrorNode(rbssyntax.NodeErrorNode, span, "invalid "+what+" name")
			return name, span, false
		}
		switch effectiveKind {
		case rbssyntax.TokenConstant:
			if !isASCIIUpperPath(name) {
				p.addDiag("rbs/unexpected-token", span, "invalid "+what+" name `"+clipText(name, 40)+"`")
				p.addErrorNode(rbssyntax.NodeErrorNode, span, "invalid "+what+" name")
				return name, span, false
			}
		case rbssyntax.TokenInterface:
			if !isASCIIInterfacePath(name) {
				p.addDiag("rbs/unexpected-token", span, "invalid "+what+" name `"+clipText(name, 40)+"`")
				p.addErrorNode(rbssyntax.NodeErrorNode, span, "invalid "+what+" name")
				return name, span, false
			}
		case rbssyntax.TokenIdentifier:
			if !isASCIIAliasPath(name) {
				p.addDiag("rbs/unexpected-token", span, "invalid "+what+" name `"+clipText(name, 40)+"`")
				p.addErrorNode(rbssyntax.NodeErrorNode, span, "invalid "+what+" name")
				return name, span, false
			}
		}
	}
	return name, span, true
}

func (p *parser) parseTypeParams(allowVariance bool) []rbssyntax.TypeParam {
	if !p.atOp("[") {
		return nil
	}
	p.advance()
	if p.atOp("]") {
		p.expectedToken("type parameter")
		p.advance()
		return nil
	}
	out := p.parseTypeParamList(allowVariance, true)
	p.expectOp("]")
	return out
}

func (p *parser) parseTypeParamList(allowVariance bool, bracketed bool) []rbssyntax.TypeParam {
	var out []rbssyntax.TypeParam
	seenNames := map[string]bool{}
	seenDefault := false
	atEnd := func() bool {
		if bracketed {
			return p.atOp("]")
		}
		return p.atEOF()
	}
	endMsg := "`,` or `]`"
	if !bracketed {
		endMsg = "`,`"
	}
	for !atEnd() && !p.atEOF() && !p.limit && !p.checkCanceled() {
		before := p.pos
		tpStart := p.cur().Span.Start
		tp := rbssyntax.TypeParam{}
		if p.atKw("unchecked") {
			if !allowVariance {
				t := p.advance()
				p.addDiag("rbs/unexpected-token", t.Span, "`unchecked` is not allowed in method type parameters")
				p.addErrorNode(rbssyntax.NodeErrorNode, t.Span, "invalid method type parameter modifier")
			} else {
				p.advance()
				tp.Unchecked = true
			}
		}
		if p.atKw("in") || p.atKw("out") {
			t := p.advance()
			if !allowVariance {
				p.addDiag("rbs/unexpected-token", t.Span, "variance annotation is not allowed in method type parameters")
				p.addErrorNode(rbssyntax.NodeErrorNode, t.Span, "invalid method type parameter variance")
			} else {
				tp.Variance = t.Lexeme
			}
		}
		nameSpan := rbssyntax.Span{}
		if p.isNameSegment(p.cur()) {
			tok := p.advance()
			tp.Name = tok.Lexeme
			nameSpan = tok.Span
			if tok.Kind != rbssyntax.TokenConstant {
				p.addDiag("rbs/unexpected-token", tok.Span, "type parameter name must be a type variable `[A-Z]...`")
				p.addErrorNode(rbssyntax.NodeErrorNode, tok.Span, "invalid type parameter name")
			}
			if seenNames[tp.Name] {
				p.addDiag("rbs/unexpected-token", tok.Span, "duplicate type parameter name `"+clipText(tp.Name, 40)+"`")
				p.addErrorNode(rbssyntax.NodeErrorNode, tok.Span, "duplicate type parameter name")
			} else {
				seenNames[tp.Name] = true
			}
		} else {
			p.expectedToken("type parameter name")
			p.recoverTo(`,`, `]`)
		}
		for !p.atEOF() && !p.checkCanceled() && (p.atOp("<") || p.atOp(">")) {
			op := p.advance().Lexeme
			dup := (op == "<" && tp.Upper != nil) || (op == ">" && tp.Lower != nil)
			if dup {
				p.addDiag("rbs/unexpected-token", p.tokAt(p.pos-1).Span, "duplicate generic bound")
				p.addErrorNode(rbssyntax.NodeErrorNode, p.tokAt(p.pos-1).Span, "duplicate generic bound")
			}
			oldCtx := p.saveTypeContext(typeContext{})
			bound := p.parseType(false)
			p.typeCtx = oldCtx
			if bound != nil {
				if op == "<" && !dup {
					tp.Upper = bound
				} else if op == ">" && !dup {
					tp.Lower = bound
				}
			} else {
				p.expectedToken("generic bound type")
			}
		}
		if p.matchOp("=") {
			if !allowVariance {
				p.addDiag("rbs/unexpected-token", p.tokAt(p.pos-1).Span, "default types are not allowed in method type parameters")
				p.addErrorNode(rbssyntax.NodeErrorNode, p.tokAt(p.pos-1).Span, "invalid method type parameter default")
			}
			oldCtx := p.saveTypeContext(typeContext{voidAllowed: true})
			tp.Default = p.parseType(false)
			p.typeCtx = oldCtx
			if tp.Default == nil {
				p.expectedToken("default type")
			}
		}
		if tp.Default != nil {
			seenDefault = true
		} else if seenDefault && allowVariance && tp.Name != "" {
			p.addDiag("rbs/unexpected-token", nameSpan, "type parameters without defaults cannot follow defaulted parameters")
			p.addErrorNode(rbssyntax.NodeErrorNode, nameSpan, "invalid type parameter default ordering")
		}
		tp.Span = p.closeSpan(tpStart)
		out = append(out, tp)
		if p.matchOp(",") {
			if atEnd() {
				p.expectedToken("type parameter")
				break
			}
			continue
		}
		if atEnd() {
			break
		}
		if p.pos == before {
			p.unexpectedToken("expected " + endMsg + " in type parameters")
			p.advance()
		} else {
			p.expectedToken(endMsg)
			if !p.atEOF() && !(bracketed && p.atOp("]")) {
				p.advance()
			}
		}
	}
	if len(out) == 0 && p.atEOF() {
		p.expectedToken("type parameter")
	}
	return out
}
func (p *parser) prevEnd() int {
	if p.pos > 0 {
		return p.tokAt(p.pos - 1).Span.End
	}
	return p.cur().Span.Start
}

func spanWithAnnotations(span rbssyntax.Span, anns []rbssyntax.Annotation) rbssyntax.Span {
	for _, a := range anns {
		if a.Span.Start < span.Start {
			span.Start = a.Span.Start
		}
		if a.Span.End > span.End {
			span.End = a.Span.End
		}
	}
	return span
}

func (p *parser) closeSpan(start int) rbssyntax.Span {
	end := p.prevEnd()
	if end < start {
		end = start
	}
	return p.outSpan(rbssyntax.Span{Start: start, End: end})
}

func (p *parser) recoverTo(ops ...string) {
	for !p.atEOF() && !p.checkCanceled() {
		if p.atOp("]") {
			return
		}
		for _, op := range ops {
			if p.atOp(op) {
				return
			}
		}
		if p.atKw("end") || p.atKw("def") || p.atKw("class") || p.atKw("module") || p.atKw("interface") || p.atKw("type") || p.atKw("use") {
			return
		}
		p.advance()
	}
}

func (p *parser) parseUseDirective(annotations []rbssyntax.Annotation) *rbssyntax.UseDirective {
	return p.parseUseClauses(annotations, true)
}

func (p *parser) parseUseClauses(annotations []rbssyntax.Annotation, hasKeyword bool) *rbssyntax.UseDirective {
	start := p.cur().Span.Start
	if hasKeyword {
		p.advance() // use
	}
	u := &rbssyntax.UseDirective{Annotations: annotations}
	for !p.atEOF() && !p.limit {
		before := p.pos
		clauseStart := p.cur().Span.Start
		path, pathSpan, kind, ok := "", rbssyntax.Span{}, rbssyntax.TokenKind(""), false
		reported := false
		wildcard := false
		if p.atOp("::") && p.peek(1).Kind == rbssyntax.TokenOperator && p.peek(1).Lexeme == "*" {
			p.advance()
			p.advance()
			path = "::*"
			wildcard = true
			ok = true
		} else {
			path, pathSpan, kind, ok = p.parseQualifiedName()
			if ok && !validUsePathName(path, kind) {
				p.addDiag("rbs/unexpected-token", pathSpan, "invalid use type name `"+clipText(path, 40)+"`")
				p.addErrorNode(rbssyntax.NodeErrorNode, pathSpan, "invalid use type name")
				ok = false
				reported = true
			} else if ok && p.atOp("::") && p.peek(1).Kind == rbssyntax.TokenOperator && p.peek(1).Lexeme == "*" {
				if kind == rbssyntax.TokenConstant && isASCIIUpperPath(path) {
					p.advance()
					p.advance()
					path += "::*"
					wildcard = true
				}
			}
		}
		if !ok {
			if !reported {
				if p.atEOF() {
					p.expectedToken("use clause")
				} else {
					p.unexpectedToken("expected use directive clause")
				}
			}
			p.recoverTo(",", "use")
			if p.pos == before && !p.atEOF() {
				p.advance()
			}
			break
		}
		clause := rbssyntax.UseClause{Path: path, Wildcard: wildcard}
		if !wildcard && p.matchKw("as") {
			tok := p.cur()
			aliasKind := kind
			if aliasKind == rbssyntax.TokenKeyword {
				aliasKind = rbssyntax.TokenIdentifier
			}
			if tok.Kind != aliasKind || !validUseAliasToken(tok, aliasKind) {
				p.addDiag("rbs/unexpected-token", tok.Span, "use alias name must match imported name kind")
				p.addErrorNode(rbssyntax.NodeErrorNode, tok.Span, "invalid use alias name")
				if !p.atEOF() {
					p.advance()
				}
			} else {
				p.advance()
				clause.Alias = tok.Lexeme
			}
		}
		clause.Span = p.closeSpan(clauseStart)
		u.Clauses = append(u.Clauses, clause)
		if p.matchOp(",") {
			if p.atEOF() {
				p.expectedToken("use clause")
				break
			}
			continue
		}
		if p.pos == before {
			p.advance()
		}
		break
	}
	if len(u.Clauses) == 0 {
		p.expectedToken("use clause")
	}
	u.Span = spanWithAnnotations(p.closeSpan(start), annotations)
	return u
}

func validUsePathName(name string, kind rbssyntax.TokenKind) bool {
	switch kind {
	case rbssyntax.TokenConstant:
		return isASCIIUpperPath(name)
	case rbssyntax.TokenInterface:
		return isASCIIInterfacePath(name)
	case rbssyntax.TokenIdentifier:
		return isASCIIAliasPath(name)
	case rbssyntax.TokenKeyword:
		last := lastSegment(name)
		return (last == "skip" || last == "return") && isASCIIAliasPath(name)
	default:
		return false
	}
}

func validUseAliasToken(tok rbssyntax.Token, kind rbssyntax.TokenKind) bool {
	name := tok.Lexeme
	if len(name) == 0 {
		return false
	}
	switch kind {
	case rbssyntax.TokenConstant:
		return name[0] >= 'A' && name[0] <= 'Z'
	case rbssyntax.TokenInterface:
		return len(name) >= 2 && name[0] == '_' && name[1] >= 'A' && name[1] <= 'Z'
	case rbssyntax.TokenIdentifier:
		return name[0] >= 'a' && name[0] <= 'z'
	default:
		return false
	}
}
func (p *parser) parseClassDecl(annotations []rbssyntax.Annotation) *rbssyntax.Declaration {
	start := p.cur().Span.Start
	p.advance() // class
	name, nameSpan, ok := p.requireQualifiedName("class", rbssyntax.TokenConstant)
	if !ok && name == "" {
		return nil
	}
	if p.matchOp("=") {
		target, targetSpan, _ := p.requireQualifiedName("class alias target", rbssyntax.TokenConstant)
		d := &rbssyntax.Declaration{
			Kind: rbssyntax.DeclClassAlias, Name: name, NameSpan: p.outSpan(nameSpan),
			AliasTarget: target, AliasSpan: p.outSpan(targetSpan), Annotations: annotations,
			Span: spanWithAnnotations(p.closeSpan(start), annotations),
		}
		return d
	}
	d := &rbssyntax.Declaration{Kind: rbssyntax.DeclClass, Name: name, NameSpan: p.outSpan(nameSpan), Annotations: annotations}
	d.TypeParams = p.parseTypeParams(true)
	if p.matchOp("<") {
		oldCtx := p.saveTypeContext(typeContext{})
		overrideCtx := typeContext{voidAllowed: true, selfAllowed: false, classishAllowed: false}
		oldOverride := p.nextTypeArgsOverride
		p.nextTypeArgsOverride = &overrideCtx
		d.Super = p.parseType(false)
		p.nextTypeArgsOverride = oldOverride
		p.typeCtx = oldCtx
		if d.Super == nil {
			p.expectedToken("superclass type")
		} else if d.Super.Kind != rbssyntax.TypeClass {
			p.addDiag("rbs/unexpected-token", p.localSpan(d.Super.Span), "superclass must be a class type")
			p.addErrorNode(rbssyntax.NodeErrorNode, p.localSpan(d.Super.Span), "invalid superclass type")
		}
	}
	d.Members = p.parseMembers(false, d)
	p.expectKw("end")
	d.Span = spanWithAnnotations(p.closeSpan(start), annotations)
	return d
}

func (p *parser) parseModuleDecl(annotations []rbssyntax.Annotation) *rbssyntax.Declaration {
	start := p.cur().Span.Start
	p.advance() // module
	name, nameSpan, ok := p.requireQualifiedName("module", rbssyntax.TokenConstant)
	if !ok && name == "" {
		return nil
	}
	if p.matchOp("=") {
		target, targetSpan, _ := p.requireQualifiedName("module alias target", rbssyntax.TokenConstant)
		return &rbssyntax.Declaration{
			Kind: rbssyntax.DeclModuleAlias, Name: name, NameSpan: p.outSpan(nameSpan),
			AliasTarget: target, AliasSpan: p.outSpan(targetSpan), Annotations: annotations,
			Span: spanWithAnnotations(p.closeSpan(start), annotations),
		}
	}
	d := &rbssyntax.Declaration{Kind: rbssyntax.DeclModule, Name: name, NameSpan: p.outSpan(nameSpan), Annotations: annotations}
	d.TypeParams = p.parseTypeParams(true)
	if p.matchOp(":") {
		for !p.atEOF() && !p.limit && !p.checkCanceled() {
			t := p.parseModuleSelfType()
			if t == nil {
				p.expectedToken("module self type")
				break
			}
			d.ModuleSelf = append(d.ModuleSelf, t)
			if !p.matchOp(",") {
				break
			}
		}
	}
	d.Members = p.parseMembers(false, d)
	p.expectKw("end")
	d.Span = spanWithAnnotations(p.closeSpan(start), annotations)
	return d
}

func (p *parser) parseModuleSelfType() *rbssyntax.Type {
	oldCtx := p.saveTypeContext(typeContext{})
	t := p.parseType(false)
	p.typeCtx = oldCtx
	if t == nil {
		return nil
	}
	switch t.Kind {
	case rbssyntax.TypeSingleton:
		if len(t.Args) > 0 {
			p.addDiag("rbs/unexpected-token", p.localSpan(t.Span), "type arguments are not allowed for singleton self types")
			p.addErrorNode(rbssyntax.NodeErrorNode, p.localSpan(t.Span), "invalid singleton module self type")
		}
		return t
	case rbssyntax.TypeClass, rbssyntax.TypeInterface:
		return t
	}
	p.addDiag("rbs/unexpected-token", p.localSpan(t.Span), "module self type must be a class, interface, or singleton class type")
	p.addErrorNode(rbssyntax.NodeErrorNode, p.localSpan(t.Span), "invalid module self type")
	return t
}

func (p *parser) parseInterfaceDecl(annotations []rbssyntax.Annotation) *rbssyntax.Declaration {
	start := p.cur().Span.Start
	p.advance() // interface
	name, nameSpan, ok := p.requireQualifiedName("interface", rbssyntax.TokenInterface)
	if !ok && name == "" {
		return nil
	}
	d := &rbssyntax.Declaration{Kind: rbssyntax.DeclInterface, Name: name, NameSpan: p.outSpan(nameSpan), Annotations: annotations}
	d.TypeParams = p.parseTypeParams(true)
	d.Members = p.parseMembers(true, d)
	p.expectKw("end")
	d.Span = spanWithAnnotations(p.closeSpan(start), annotations)
	return d
}

func (p *parser) parseTypeAliasDecl(annotations []rbssyntax.Annotation) *rbssyntax.Declaration {
	start := p.cur().Span.Start
	p.advance() // type
	name, nameSpan, ok := p.requireQualifiedName("type alias", rbssyntax.TokenIdentifier)
	if !ok && name == "" {
		return nil
	}
	d := &rbssyntax.Declaration{Kind: rbssyntax.DeclTypeAlias, Name: name, NameSpan: p.outSpan(nameSpan), Annotations: annotations}
	d.TypeParams = p.parseTypeParams(true)
	p.expectOp("=")
	oldCtx := p.saveTypeContext(typeContext{})
	d.Type = p.parseType(false)
	p.typeCtx = oldCtx
	if d.Type == nil {
		p.expectedToken("type alias RHS")
	}
	d.Span = spanWithAnnotations(p.closeSpan(start), annotations)
	return d
}

func (p *parser) parseGlobalDecl(annotations []rbssyntax.Annotation) *rbssyntax.Declaration {
	tok := p.advance()
	d := &rbssyntax.Declaration{Kind: rbssyntax.DeclGlobal, Name: tok.Lexeme, NameSpan: p.outSpan(tok.Span), Annotations: annotations}
	p.expectOp(":")
	oldCtx := p.saveTypeContext(typeContext{})
	d.Type = p.parseType(false)
	p.typeCtx = oldCtx
	if d.Type == nil {
		p.expectedToken("global variable type")
	}
	d.Span = spanWithAnnotations(p.closeSpan(tok.Span.Start), annotations)
	return d
}

func (p *parser) parseConstantDecl(annotations []rbssyntax.Annotation) *rbssyntax.Declaration {
	start := p.cur().Span.Start
	name, nameSpan, ok := p.requireQualifiedName("constant", rbssyntax.TokenConstant)
	if !ok && name == "" {
		return nil
	}
	if !p.matchOp(":") {
		p.expectedToken("`:` after constant name")
		// Recover a malformed declaration without consuming declaration keywords.
		p.recoverTo(":")
		if !p.matchOp(":") {
			return nil
		}
	}
	d := &rbssyntax.Declaration{Kind: rbssyntax.DeclConstant, Name: name, NameSpan: p.outSpan(nameSpan), Annotations: annotations}
	oldCtx := p.saveTypeContext(typeContext{})
	d.Type = p.parseType(false)
	p.typeCtx = oldCtx
	if d.Type == nil {
		p.expectedToken("constant type")
	}
	d.Span = spanWithAnnotations(p.closeSpan(start), annotations)
	return d
}

func (p *parser) parseMembers(interfaceMode bool, owner *rbssyntax.Declaration) []*rbssyntax.Member {
	var out []*rbssyntax.Member
	curVis := "public"
	for !p.atEOF() && !p.limit && p.canceled == nil {
		if p.checkCanceled() {
			break
		}
		if p.checkCanceled() {
			break
		}
		if p.atKw("end") {
			break
		}
		before := p.pos
		annotations := p.parseAnnotations()
		explicitVis := ""
		if (p.atKw("public") || p.atKw("private")) && interfaceMode {
			vt := p.cur()
			p.addDiag("rbs/unexpected-token", vt.Span, "visibility members are not allowed in interfaces")
			p.addErrorNode(rbssyntax.NodeErrorNode, vt.Span, "invalid interface visibility member")
		}
		if p.atKw("public") || p.atKw("private") {
			visTok := p.cur()
			isOwnLine := p.hasNewlineBetween(visTok.Span.End, p.peek(1).Span.Start)
			next := p.peek(1)
			isModifierTarget := next.Kind == rbssyntax.TokenKeyword && (next.Lexeme == "def" || next.Lexeme == "attr_reader" || next.Lexeme == "attr_writer" || next.Lexeme == "attr_accessor")
			if isOwnLine || !isModifierTarget {
				p.advance()
				if !isOwnLine {
					p.addDiag("rbs/unexpected-token", visTok.Span, "visibility member must be followed by a newline")
					p.addErrorNode(rbssyntax.NodeErrorNode, visTok.Span, "visibility member must be followed by a newline")
				}
				if len(annotations) > 0 {
					aspan := p.localSpan(annotations[0].Span)
					p.addDiag("rbs/unexpected-token", aspan, "annotations cannot be applied to visibility members")
					p.addErrorNode(rbssyntax.NodeErrorNode, aspan, "invalid visibility member annotation")
				}
				curVis = visTok.Lexeme
				m := &rbssyntax.Member{Kind: rbssyntax.MemberVisibility, Span: spanWithAnnotations(p.outSpan(visTok.Span), annotations), Visibility: curVis, Name: curVis, NameSpan: p.outSpan(visTok.Span), Annotations: annotations}
				out = append(out, m)
				continue
			}
			// modifier for following def/attr on same line
			explicitVis = visTok.Lexeme
			p.advance()
		}
		if p.atKw("end") || p.atEOF() {
			if len(annotations) > 0 || explicitVis != "" {
				p.expectedToken("member after annotation/visibility")
			}
			break
		}
		switch {
		case !interfaceMode && (p.atKw("class") || p.atKw("module") || p.atKw("interface") || p.atKw("type") || p.atKind(rbssyntax.TokenGVar) || p.atKind(rbssyntax.TokenConstant) || p.atOp("::")):
			if !p.enterDepth() {
				return out
			}
			var nd *rbssyntax.Declaration
			switch {
			case p.atKw("class"):
				nd = p.parseClassDecl(annotations)
			case p.atKw("module"):
				nd = p.parseModuleDecl(annotations)
			case p.atKw("interface"):
				nd = p.parseInterfaceDecl(annotations)
			case p.atKw("type"):
				nd = p.parseTypeAliasDecl(annotations)
			case p.atKind(rbssyntax.TokenGVar):
				nd = p.parseGlobalDecl(annotations)
			default:
				nd = p.parseConstantDecl(annotations)
			}
			p.leaveDepth()
			if nd != nil && owner != nil {
				owner.Nested = append(owner.Nested, nd)
			}
		case p.atKw("def"):
			m := p.parseMethodMember(interfaceMode)
			if m != nil {
				if explicitVis != "" {
					m.Visibility = explicitVis
				} else if m.Visibility == "" {
					m.Visibility = curVis
				}
				if explicitVis != "" && m.MethodKind == "module_function" {
					p.addDiag("rbs/unexpected-token", p.localSpan(m.Span), "visibility modifier is not allowed with self? module-function methods")
					p.addErrorNode(rbssyntax.NodeErrorNode, p.localSpan(m.Span), "invalid module-function visibility modifier")
				}
				m.Annotations = append(append([]rbssyntax.Annotation(nil), annotations...), m.Annotations...)
				m.Span = spanWithAnnotations(m.Span, m.Annotations)
				out = append(out, m)
			}
		case p.atKw("attr_reader") || p.atKw("attr_writer") || p.atKw("attr_accessor"):
			if interfaceMode {
				t := p.cur()
				p.addDiag("rbs/unexpected-token", t.Span, "attributes are not allowed in interfaces")
				p.addErrorNode(rbssyntax.NodeErrorNode, t.Span, "invalid interface attribute")
			}
			m := p.parseAttributeMember()
			if m != nil {
				if explicitVis != "" {
					m.Visibility = explicitVis
				} else if m.Visibility == "" {
					m.Visibility = curVis
				}
				m.Annotations = annotations
				m.Span = spanWithAnnotations(m.Span, annotations)
				out = append(out, m)
			}
		case p.atKind(rbssyntax.TokenIVar) || p.atKind(rbssyntax.TokenCVar) || p.atKw("@rbs") || (p.atKw("self") && p.peek(1).Kind == rbssyntax.TokenOperator && p.peek(1).Lexeme == "." && (p.peek(2).Kind == rbssyntax.TokenIVar || (p.peek(2).Kind == rbssyntax.TokenKeyword && p.peek(2).Lexeme == "@rbs"))):
			if interfaceMode {
				t := p.cur()
				p.addDiag("rbs/unexpected-token", t.Span, "variables are not allowed in interfaces")
				p.addErrorNode(rbssyntax.NodeErrorNode, t.Span, "invalid interface variable")
			}
			if len(annotations) > 0 {
				aspan := p.localSpan(annotations[0].Span)
				p.addDiag("rbs/unexpected-token", aspan, "annotations cannot be applied to variable members")
				p.addErrorNode(rbssyntax.NodeErrorNode, aspan, "invalid variable member annotation")
			}
			if m := p.parseVarMember(); m != nil {
				m.Visibility = curVis
				m.Annotations = annotations
				m.Span = spanWithAnnotations(m.Span, annotations)
				out = append(out, m)
			}
		case p.atKw("include") || p.atKw("extend") || p.atKw("prepend"):
			if m := p.parseMixinMember(interfaceMode); m != nil {
				m.Annotations = annotations
				m.Span = spanWithAnnotations(m.Span, annotations)
				out = append(out, m)
			}
		case p.atKw("alias"):
			if m := p.parseAliasMember(interfaceMode); m != nil {
				m.Annotations = annotations
				m.Span = spanWithAnnotations(m.Span, annotations)
				out = append(out, m)
			}
		default:
			p.unexpectedToken("expected RBS member")
			p.advance()
			if p.pos == before {
				p.pos++
			}
		}
		if p.pos == before && !p.atEOF() {
			p.unexpectedToken("expected RBS member")
			p.advance()
		}
	}
	return out
}

func (p *parser) parseMethodMember(interfaceMode bool) *rbssyntax.Member {
	start := p.cur().Span.Start
	p.advance() // def
	kind := "instance"
	if p.atKw("self") {
		p.advance()
		if p.matchOp("?") {
			kind = "module_function"
			p.expectOp(".")
		} else {
			kind = "singleton"
			p.expectOp(".")
		}
	}
	if interfaceMode && kind != "instance" {
		p.addDiag("rbs/unexpected-token", rbssyntax.Span{Start: start, End: p.prevEnd()}, "interface cannot declare singleton/module-function methods")
		p.addErrorNode(rbssyntax.NodeErrorNode, rbssyntax.Span{Start: start, End: p.prevEnd()}, "invalid interface method kind")
	}
	name, nameSpan, ok := p.parseMethodName()
	if !ok {
		p.expectedToken("method name")
		return nil
	}
	m := &rbssyntax.Member{Kind: rbssyntax.MemberMethod, Name: name, NameSpan: nameSpan, MethodKind: kind}
	if p.matchOp(":") {
		oldCtx := p.saveTypeContext(typeContext{selfAllowed: true, classishAllowed: !interfaceMode})
		p.parseMethodTypes(m)
		p.typeCtx = oldCtx
	} else {
		p.expectedToken("`:` after method name")
	}
	span := p.closeSpan(start)
	for _, mt := range m.MethodTypes {
		if mt != nil && mt.Span.End > span.End {
			span.End = mt.Span.End
		}
	}
	m.Span = spanWithAnnotations(span, m.Annotations)
	return m
}

func (p *parser) parseMethodName() (string, rbssyntax.Span, bool) {
	t := p.cur()
	start := t.Span.Start
	switch t.Kind {
	case rbssyntax.TokenQuotedMethod:
		p.advance()
		raw := t.Lexeme
		if len(raw) >= 2 {
			raw = raw[1 : len(raw)-1]
		}
		if raw == "" || raw[0] == ' ' || raw[0] == ':' || strings.ContainsRune(raw, 0) {
			p.addDiag("rbs/unexpected-token", t.Span, "invalid quoted method name")
			p.addErrorNode(rbssyntax.NodeErrorNode, t.Span, "invalid quoted method name")
		}
		return raw, p.outSpan(t.Span), true
	case rbssyntax.TokenIdentifier, rbssyntax.TokenConstant, rbssyntax.TokenInterface, rbssyntax.TokenKeyword:
		p.advance()
		name := t.Lexeme
		end := t.Span.End
		for _, suf := range []string{"?", "!", "="} {
			if p.atOp(suf) && p.cur().Span.Start == end {
				op := p.advance()
				name += op.Lexeme
				end = op.Span.End
				break
			}
		}
		return name, p.outSpan(rbssyntax.Span{Start: start, End: end}), true
	case rbssyntax.TokenOperator:
		if t.Lexeme == "[" && p.peek(1).Kind == rbssyntax.TokenOperator && p.peek(1).Lexeme == "]" && p.peek(1).Span.Start == t.Span.End {
			p.advance()
			p.advance()
			name := "[]"
			end := p.prevEnd()
			if p.atOp("=") && p.cur().Span.Start == end {
				p.advance()
				name += "="
				end = p.prevEnd()
			}
			return name, p.outSpan(rbssyntax.Span{Start: start, End: end}), true
		}
		if isMethodOperator(t.Lexeme) {
			p.advance()
			name := t.Lexeme
			end := t.Span.End
			if (name == "+" || name == "-" || name == "~" || name == "!") && p.atOp("@") && p.cur().Span.Start == end {
				p.advance()
				name += "@"
				end = p.prevEnd()
			}
			return name, p.outSpan(rbssyntax.Span{Start: start, End: end}), true
		}
	}
	return "", rbssyntax.Span{Start: start, End: start}, false
}

func isMethodOperator(s string) bool {
	switch s {
	case "+", "-", "*", "/", "%", "**", "==", "===", "!=", "<", "<=", ">", ">=", "<=>", "=~", "!~", "&", "|", "^", "~", "!", "<<", ">>", "`":
		return true
	}
	return false
}

func (p *parser) parseMethodTypeSeq() ([]*rbssyntax.MethodType, bool) {
	var mts []*rbssyntax.MethodType
	inherit := false
	if p.matchOp("...") {
		return nil, true
	}
	for !p.atEOF() && !p.limit && !p.checkCanceled() {
		mt := p.parseMethodType()
		if mt != nil {
			mts = append(mts, mt)
		}
		if !p.matchOp("|") {
			break
		}
		if p.matchOp("...") {
			inherit = true
			break
		}
		if p.atEOF() || p.limit {
			p.expectedToken("method type or `...` after `|`")
			break
		}
	}
	return mts, inherit
}

func (p *parser) parseMethodTypes(m *rbssyntax.Member) {
	m.MethodTypes, m.OverloadInherit = p.parseMethodTypeSeq()
	if len(m.MethodTypes) == 0 && !m.OverloadInherit {
		p.expectedToken("method type")
	}
}
func (p *parser) parseAttributeMember() *rbssyntax.Member {
	start := p.cur().Span.Start
	attrTok := p.advance()
	m := &rbssyntax.Member{Kind: rbssyntax.MemberAttribute, AttrKind: attrTok.Lexeme}
	if p.atKw("self") && p.peek(1).Kind == rbssyntax.TokenOperator && p.peek(1).Lexeme == "." {
		p.advance()
		p.advance()
		m.SingletonAttr = true
	}
	name, nameSpan, ok := p.parseMethodName()
	if !ok {
		p.expectedToken("attribute name")
		return nil
	}
	m.Name = name
	m.NameSpan = nameSpan
	if p.matchOp("(") {
		if p.matchOp(")") {
			m.IvarOmitted = true
		} else if p.atKind(rbssyntax.TokenIVar) || p.atKw("@rbs") {
			iv := p.advance()
			m.IvarName = iv.Lexeme
			p.expectOp(")")
		} else {
			p.expectedToken("instance variable name or `)`")
			p.recoverTo(")")
			p.matchOp(")")
		}
	}
	p.expectOp(":")
	oldCtx := p.saveTypeContext(typeContext{selfAllowed: true, classishAllowed: true})
	m.Type = p.parseType(false)
	p.typeCtx = oldCtx
	if m.Type == nil {
		p.expectedToken("attribute type")
	}
	m.Span = spanWithAnnotations(p.closeSpan(start), m.Annotations)
	return m
}

func (p *parser) parseVarMember() *rbssyntax.Member {
	start := p.cur().Span.Start
	singleton := false
	if p.atKw("self") {
		p.advance()
		p.expectOp(".")
		singleton = true
	}
	tok := p.cur()
	kind := rbssyntax.MemberIvar
	if tok.Kind == rbssyntax.TokenCVar {
		kind = rbssyntax.MemberCvar
	} else if tok.Kind == rbssyntax.TokenKeyword && tok.Lexeme == "@rbs" {
		// Pinned RBS parser accepts @rbs as an instance variable name.
	} else if tok.Kind != rbssyntax.TokenIVar {
		p.expectedToken("instance or class variable")
		return nil
	}
	p.advance()
	m := &rbssyntax.Member{Kind: kind, Name: tok.Lexeme, NameSpan: p.outSpan(tok.Span), SingletonAttr: singleton}
	p.expectOp(":")
	oldCtx := p.saveTypeContext(typeContext{selfAllowed: true, classishAllowed: true})
	m.Type = p.parseType(false)
	p.typeCtx = oldCtx
	if m.Type == nil {
		p.expectedToken("variable type")
	}
	m.Span = spanWithAnnotations(p.closeSpan(start), m.Annotations)
	return m
}

func (p *parser) parseMixinMember(interfaceMode bool) *rbssyntax.Member {
	start := p.cur().Span.Start
	kw := p.advance().Lexeme
	m := &rbssyntax.Member{Kind: rbssyntax.MemberMixin, MixinKind: kw}
	oldCtx := p.saveTypeContext(typeContext{})
	argsCtx := typeContext{voidAllowed: true, selfAllowed: false, classishAllowed: !interfaceMode}
	oldOverride := p.nextTypeArgsOverride
	p.nextTypeArgsOverride = &argsCtx
	t := p.parseType(false)
	p.nextTypeArgsOverride = oldOverride
	p.typeCtx = oldCtx
	if t == nil {
		p.expectedToken("mixin type")
		m.Span = p.closeSpan(start)
		return m
	}
	if t.Kind != rbssyntax.TypeClass && t.Kind != rbssyntax.TypeInterface {
		p.addDiag("rbs/unexpected-token", p.localSpan(t.Span), "mixin target must be a class or interface type")
		p.addErrorNode(rbssyntax.NodeErrorNode, p.localSpan(t.Span), "invalid mixin target")
	}
	m.Type = t
	m.MixinTarget = t.Name
	m.Name = t.Name
	m.NameSpan = t.Span
	if interfaceMode {
		if kw != "include" || t.Kind != rbssyntax.TypeInterface {
			p.addDiag("rbs/unexpected-token", rbssyntax.Span{Start: start, End: p.prevEnd()}, "interface can only include interfaces")
			p.addErrorNode(rbssyntax.NodeErrorNode, rbssyntax.Span{Start: start, End: p.prevEnd()}, "invalid interface mixin")
		}
	}
	m.Span = spanWithAnnotations(p.closeSpan(start), m.Annotations)
	return m
}

func (p *parser) parseAliasMember(interfaceMode bool) *rbssyntax.Member {
	start := p.cur().Span.Start
	p.advance() // alias
	m := &rbssyntax.Member{Kind: rbssyntax.MemberAlias}
	newName, newSpan, newSelf, ok := p.parseAliasName()
	if !ok {
		p.expectedToken("aliased method name")
		return nil
	}
	oldName, oldSpan, oldSelf, ok2 := p.parseAliasName()
	if !ok2 {
		p.expectedToken("original method name")
	}
	span := p.outSpan(rbssyntax.Span{Start: start, End: p.prevEnd()})
	if interfaceMode && (newSelf || oldSelf) {
		p.addDiag("rbs/unexpected-token", p.localSpan(span), "self alias is not allowed in interfaces")
		p.addErrorNode(rbssyntax.NodeErrorNode, p.localSpan(span), "invalid interface alias")
	}
	if newSelf != oldSelf {
		p.addDiag("rbs/unexpected-token", p.localSpan(span), "alias must use self. on both sides or neither")
		p.addErrorNode(rbssyntax.NodeErrorNode, p.localSpan(span), "invalid alias receiver form")
	}
	m.Name = newName
	m.NameSpan = newSpan
	m.Target = oldName
	m.TargetSpan = oldSpan
	m.Span = spanWithAnnotations(span, m.Annotations)
	return m
}
func (p *parser) parseAliasName() (string, rbssyntax.Span, bool, bool) {
	start := p.cur().Span.Start
	if p.atKw("self") && p.peek(1).Kind == rbssyntax.TokenOperator && p.peek(1).Lexeme == "." {
		p.advance()
		p.advance()
		name, span, ok := p.parseMethodName()
		if !ok {
			return "", p.outSpan(rbssyntax.Span{Start: start, End: start}), false, false
		}
		return "self." + name, p.outSpan(rbssyntax.Span{Start: start, End: span.End - p.opts.BaseOffset}), true, true
	}
	name, span, ok := p.parseMethodName()
	if !ok {
		return "", p.outSpan(rbssyntax.Span{Start: start, End: start}), false, false
	}
	return name, span, false, true
}

func (p *parser) parseMethodType() *rbssyntax.MethodType {
	optBlock := p.atOp("?") && p.peek(1).Kind == rbssyntax.TokenOperator && p.peek(1).Lexeme == "{"
	if !p.atKind(rbssyntax.TokenAnnotation) && !p.atOp("[") && !p.atOp("(") && !p.atOp("->") && !p.atOp("{") && !optBlock && !p.atOp("^") {
		if !p.atEOF() {
			p.expectedToken("method type")
		}
		return nil
	}
	start := p.cur().Span.Start
	mt := &rbssyntax.MethodType{}
	baseCtx := p.typeCtx
	defer func() { p.typeCtx = baseCtx }()
	mt.Annotations = p.parseAnnotations()
	if p.atOp("[") && !(p.peek(1).Kind == rbssyntax.TokenKeyword && p.peek(1).Lexeme == "self" && p.peek(2).Kind == rbssyntax.TokenOperator && p.peek(2).Lexeme == ":") {
		mt.TypeParams = p.parseTypeParams(false)
	}
	paramCtx := baseCtx
	paramCtx.voidAllowed = false
	p.typeCtx = paramCtx
	var params []rbssyntax.Param
	var untyped bool
	if p.atOp("(") {
		params, untyped = p.parseParams()
	} else if p.atOp("->") || p.atOp("{") || (p.atOp("?") && p.peek(1).Kind == rbssyntax.TokenOperator && p.peek(1).Lexeme == "{") || (p.atOp("[") && p.peek(1).Kind == rbssyntax.TokenKeyword && p.peek(1).Lexeme == "self") {
		// no method parameters
	} else {
		p.expectedToken("`(` or `->`")
	}
	mt.Params = params
	mt.UntypedArgs = untyped
	if p.atOp("[") && p.peek(1).Kind == rbssyntax.TokenKeyword && p.peek(1).Lexeme == "self" {
		mt.SelfBinding = p.parseSelfBinding()
	}
	if p.atOp("{") || (p.atOp("?") && p.peek(1).Kind == rbssyntax.TokenOperator && p.peek(1).Lexeme == "{") {
		mt.Block = p.parseBlockType()
		if mt.UntypedArgs && mt.Block != nil {
			p.addDiag("rbs/unexpected-token", p.localSpan(mt.Block.Span), "block type cannot be combined with (?) untyped parameters")
			p.addErrorNode(rbssyntax.NodeErrorNode, p.localSpan(mt.Block.Span), "invalid untyped parameters with block")
		}
	}
	if p.matchOp("->") {
		returnCtx := baseCtx
		returnCtx.voidAllowed = true
		p.typeCtx = returnCtx
		mt.Return = p.parseOptional()
		if mt.Return == nil {
			p.expectedToken("return type")
		}
	} else {
		p.expectedToken("`->`")
	}
	mt.Span = p.closeSpan(start)
	return mt
}

func (p *parser) parseParams() ([]rbssyntax.Param, bool) {
	if !p.atOp("(") {
		return nil, false
	}
	p.advance()
	if p.matchOp(")") {
		return nil, false
	}
	if p.atOp("?") && p.peek(1).Kind == rbssyntax.TokenOperator && p.peek(1).Lexeme == ")" {
		p.advance()
		p.advance()
		return nil, true
	}
	var out []rbssyntax.Param
	seenRest := false
	seenKeywords := map[string]bool{}
	for !p.atOp(")") && !p.atEOF() && !p.limit && !p.checkCanceled() {
		before := p.pos
		paramStart := p.cur().Span.Start
		kind := "req"
		if p.atOp("?") {
			p.advance()
			kind = "opt"
		} else if p.atOp("**") {
			p.advance()
			kind = "keyrest"
		} else if p.atOp("*") {
			p.advance()
			kind = "rest"
			seenRest = true
		} else if p.atOp("&") {
			p.advance()
			kind = "block"
		}
		// Keyword parameter: identifier followed by colon.
		if (kind == "req" || kind == "opt") && p.isKeywordParamStart() {
			tok := p.advance()
			p.expectOp(":")
			if kind == "opt" {
				kind = "keyopt"
			} else {
				kind = "key"
			}
			if seenKeywords[tok.Lexeme] {
				p.addDiag("rbs/unexpected-token", tok.Span, "duplicate keyword parameter `"+clipText(tok.Lexeme, 40)+"`")
				p.addErrorNode(rbssyntax.NodeErrorNode, tok.Span, "duplicate keyword parameter")
			}
			seenKeywords[tok.Lexeme] = true
			param := rbssyntax.Param{Kind: kind, Keyword: tok.Lexeme, Name: tok.Lexeme}
			if !p.atOp(",") && !p.atOp(")") && !p.atEOF() {
				param.Type = p.parseType(false)
			}
			// Optional parameter variable name after type for keyword.
			if p.atKind(rbssyntax.TokenIdentifier) && param.Type != nil {
				vn := p.advance()
				param.Name = vn.Lexeme
			}
			if param.Type == nil {
				param.NoType = true
			}
			param.Span = p.closeSpan(paramStart)
			out = append(out, param)
		} else {
			param := rbssyntax.Param{Kind: kind}
			if seenRest && kind == "req" {
				param.Kind = "trailing"
				kind = "trailing"
			}
			param.Type = p.parseType(false)
			if param.Type == nil {
				p.expectedToken("parameter type")
				param.NoType = true
			}
			if p.atKind(rbssyntax.TokenIdentifier) {
				vn := p.advance()
				param.Name = vn.Lexeme
			}
			param.Span = p.closeSpan(paramStart)
			out = append(out, param)
		}
		if p.matchOp(",") {
			if p.atOp(")") {
				break
			}
			continue
		}
		if p.atOp(")") {
			break
		}
		p.expectedToken("`,` or `)` in parameters")
		if p.pos == before {
			p.advance()
		} else if !p.atOp(")") && !p.atEOF() {
			// recover to next comma/close
			for !p.atEOF() && !p.atOp(",") && !p.atOp(")") {
				p.advance()
			}
			p.matchOp(",")
		}
	}
	p.expectOp(")")
	return out, false
}

func (p *parser) isKeywordParamStart() bool {
	if !(p.atKind(rbssyntax.TokenIdentifier) || p.atKind(rbssyntax.TokenKeyword)) {
		return false
	}
	n := p.peek(1)
	return n.Kind == rbssyntax.TokenOperator && n.Lexeme == ":"
}

func (p *parser) parseSelfBinding() *rbssyntax.Type {
	if !(p.atOp("[") && p.peek(1).Kind == rbssyntax.TokenKeyword && p.peek(1).Lexeme == "self") {
		return nil
	}
	p.advance() // [
	p.advance() // self
	p.expectOp(":")
	t := p.parseType(false)
	if t == nil {
		p.expectedToken("self binding type")
	}
	p.expectOp("]")
	return t
}

func (p *parser) parseBlockType() *rbssyntax.BlockType {
	start := p.cur().Span.Start
	baseCtx := p.typeCtx
	defer func() { p.typeCtx = baseCtx }()
	paramsCtx := typeContext{selfAllowed: baseCtx.selfAllowed, classishAllowed: baseCtx.classishAllowed}
	p.typeCtx = paramsCtx
	bt := &rbssyntax.BlockType{}
	if p.matchOp("?") {
		bt.Optional = true
	}
	if !p.matchOp("{") {
		p.expectedToken("`{`")
		return nil
	}
	if p.atOp("(") {
		ps, untyped := p.parseParams()
		bt.Params = ps
		bt.UntypedArgs = untyped
	}
	if p.atOp("[") && p.peek(1).Kind == rbssyntax.TokenKeyword && p.peek(1).Lexeme == "self" {
		bt.SelfBinding = p.parseSelfBinding()
	}
	if p.matchOp("->") {
		returnCtx := paramsCtx
		returnCtx.voidAllowed = true
		p.typeCtx = returnCtx
		bt.Return = p.parseOptional()
		if bt.Return == nil {
			p.expectedToken("block return type")
		}
	} else {
		p.expectedToken("`->` in block type")
	}
	p.expectOp("}")
	bt.Span = p.closeSpan(start)
	return bt
}
