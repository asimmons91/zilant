package rbsparser

import (
	"strings"
	"unicode/utf8"

	"github.com/asimmons91/zilant/internal/rbssyntax"
)

func (p *parser) parseType(stopAtBar bool) *rbssyntax.Type {
	if p.atEOF() || p.limit || p.canceled != nil || p.checkCanceled() {
		return nil
	}
	if !p.enterDepth() {
		if !p.atEOF() {
			p.advance()
		}
		return nil
	}
	defer p.leaveDepth()
	start := p.cur().Span.Start
	left := p.parseIntersection(stopAtBar)
	if left == nil {
		return nil
	}
	extra := 0
	defer func() { p.depth -= extra }()
	for !stopAtBar && p.atOp("|") && !p.limit && !p.checkCanceled() {
		if p.depth >= p.opts.MaxNestingDepth {
			p.depthExceeded = true
			p.addDiag("rbs/limit-exceeded", p.cur().Span, "RBS maximum type nesting depth exceeded")
			break
		}
		if left.Kind == rbssyntax.TypeBase && left.Base == "void" {
			if p.typeCtx.voidAllowed {
				local := p.localSpan(left.Span)
				p.addDiag("rbs/unexpected-token", local, "void type is not allowed here")
				p.addErrorNode(rbssyntax.NodeErrorNode, local, "invalid void union member")
			}
		}
		p.advance()
		p.depth++
		extra++
		rightCtx := p.typeCtx
		rightCtx.voidAllowed = false
		oldCtx := p.saveTypeContext(rightCtx)
		right := p.parseIntersection(false)
		p.typeCtx = oldCtx
		if right == nil {
			p.expectedToken("union member type")
			right = &rbssyntax.Type{Kind: rbssyntax.TypeBase, Base: "untyped", Span: p.closeSpan(start)}
		}
		left = &rbssyntax.Type{Kind: rbssyntax.TypeUnion, Left: left, Right: right, Span: p.closeSpan(start)}
	}
	return left
}

func (p *parser) parseIntersection(stopAtBar bool) *rbssyntax.Type {
	_ = stopAtBar
	start := p.cur().Span.Start
	left := p.parseOptional()
	if left == nil {
		return nil
	}
	extra := 0
	defer func() { p.depth -= extra }()
	for p.atOp("&") && !p.limit && !p.checkCanceled() {
		if p.depth >= p.opts.MaxNestingDepth {
			p.depthExceeded = true
			p.addDiag("rbs/limit-exceeded", p.cur().Span, "RBS maximum type nesting depth exceeded")
			break
		}
		if left.Kind == rbssyntax.TypeBase && left.Base == "void" {
			if p.typeCtx.voidAllowed {
				local := p.localSpan(left.Span)
				p.addDiag("rbs/unexpected-token", local, "void type is not allowed here")
				p.addErrorNode(rbssyntax.NodeErrorNode, local, "invalid void intersection member")
			}
		}
		p.advance()
		p.depth++
		extra++
		rightCtx := p.typeCtx
		rightCtx.voidAllowed = false
		oldCtx := p.saveTypeContext(rightCtx)
		right := p.parseOptional()
		p.typeCtx = oldCtx
		if right == nil {
			p.expectedToken("intersection member type")
			right = &rbssyntax.Type{Kind: rbssyntax.TypeBase, Base: "untyped", Span: p.closeSpan(start)}
		}
		left = &rbssyntax.Type{Kind: rbssyntax.TypeIntersection, Left: left, Right: right, Span: p.closeSpan(start)}
	}
	return left
}

func (p *parser) parseOptional() *rbssyntax.Type {
	start := p.cur().Span.Start
	t := p.parsePrimary()
	if t == nil {
		return nil
	}
	extra := 0
	defer func() { p.depth -= extra }()
	for p.atOp("?") && !p.limit && !p.checkCanceled() {
		if p.depth >= p.opts.MaxNestingDepth {
			p.depthExceeded = true
			p.addDiag("rbs/limit-exceeded", p.cur().Span, "RBS maximum type nesting depth exceeded")
			break
		}
		if t.Kind == rbssyntax.TypeBase && t.Base == "void" {
			if p.typeCtx.voidAllowed {
				p.addDiag("rbs/unexpected-token", p.cur().Span, "void type is not allowed here")
				p.addErrorNode(rbssyntax.NodeErrorNode, p.cur().Span, "invalid optional void type")
			}
			p.advance()
			break
		}
		p.advance()
		p.depth++
		extra++
		t = &rbssyntax.Type{Kind: rbssyntax.TypeOptional, Inner: t, Span: p.closeSpan(start)}
	}
	return t
}
func (p *parser) parsePrimary() *rbssyntax.Type {
	if p.atEOF() || p.limit || p.canceled != nil {
		return nil
	}
	t := p.cur()
	start := t.Span.Start
	if t.Kind == rbssyntax.TokenKeyword {
		switch t.Lexeme {
		case "skip", "return":
			return p.parseNamedType()
		case "bool", "bot", "top", "untyped", "nil", "__todo__":
			p.advance()
			return &rbssyntax.Type{Kind: rbssyntax.TypeBase, Base: t.Lexeme, Span: p.outSpan(t.Span)}
		case "void", "self", "instance", "class":
			allowed := p.typeCtx.voidAllowed
			if t.Lexeme == "self" {
				allowed = p.typeCtx.selfAllowed
			} else if t.Lexeme == "instance" || t.Lexeme == "class" {
				allowed = p.typeCtx.classishAllowed
			}
			if !allowed {
				p.addDiag("rbs/unexpected-token", t.Span, t.Lexeme+" type is not allowed here")
				p.addErrorNode(rbssyntax.NodeErrorNode, t.Span, "invalid context for "+t.Lexeme+" type")
			}
			p.advance()
			return &rbssyntax.Type{Kind: rbssyntax.TypeBase, Base: t.Lexeme, Span: p.outSpan(t.Span)}
		case "singleton":
			return p.parseSingletonType()
		case "true", "false":
			p.advance()
			return &rbssyntax.Type{Kind: rbssyntax.TypeLiteral, LiteralKind: "boolean", Value: t.Lexeme, Span: p.outSpan(t.Span)}
		case "interface":
			// handled by declarations; not a type primary
		}
	}
	switch t.Kind {
	case rbssyntax.TokenString:
		p.advance()
		return &rbssyntax.Type{Kind: rbssyntax.TypeLiteral, LiteralKind: "string", Value: decodeRBSLiteral(t.Lexeme), Span: p.outSpan(t.Span)}
	case rbssyntax.TokenSymbol:
		p.advance()
		return &rbssyntax.Type{Kind: rbssyntax.TypeLiteral, LiteralKind: "symbol", Value: decodeRBSSymbol(t.Lexeme), Span: p.outSpan(t.Span)}
	case rbssyntax.TokenInteger:
		p.advance()
		return &rbssyntax.Type{Kind: rbssyntax.TypeLiteral, LiteralKind: "integer", Value: t.Lexeme, Span: p.outSpan(t.Span)}
	case rbssyntax.TokenOperator:
		switch t.Lexeme {
		case "(":
			p.advance()
			inner := p.parseType(false)
			if inner == nil {
				p.expectedToken("type")
				inner = &rbssyntax.Type{Kind: rbssyntax.TypeBase, Base: "untyped", Span: p.outSpan(t.Span)}
			}
			p.expectOp(")")
			cp := *inner
			cp.Span = p.closeSpan(start)
			return &cp
		case "[":
			return p.parseTupleType()
		case "{":
			return p.parseRecordType()
		case "^":
			return p.parseProcType(false)
		case "-", "+":
			// Signs are part of numeric literal tokens in RBS; a separated sign is
			// not a valid type primary.
		case "::":
			return p.parseNamedType()
		}
	case rbssyntax.TokenConstant, rbssyntax.TokenIdentifier, rbssyntax.TokenInterface:
		return p.parseNamedType()
	}
	p.expectedToken("RBS type")
	// Consume unexpected token unless it is a structural delimiter.
	if t.Kind != rbssyntax.TokenEOF && !p.atOp(",") && !p.atOp(")") && !p.atOp("]") && !p.atOp("}") && !p.atOp("|") && !p.atOp("&") && !p.atOp(">") && !p.atOp("=") && !p.atOp("->") {
		p.advance()
	}
	return nil
}

func (p *parser) parseNamedType() *rbssyntax.Type {
	start := p.cur().Span.Start
	abs := false
	if p.matchOp("::") {
		abs = true
	}
	first := p.cur()
	if !p.isNameSegment(first) {
		p.expectedToken("type name")
		return nil
	}
	p.advance()
	parts := []string{first.Lexeme}
	end := first.Span.End
	lastKind := first.Kind
	for p.atOp("::") && p.isNameSegment(p.peek(1)) {
		p.advance()
		seg := p.advance()
		parts = append(parts, seg.Lexeme)
		end = seg.Span.End
		lastKind = seg.Kind
	}
	name := strings.Join(parts, "::")
	kind := rbssyntax.TypeClass
	if lastKind == rbssyntax.TokenIdentifier && name == "boolish" && !abs {
		return &rbssyntax.Type{Kind: rbssyntax.TypeBase, Base: "boolish", Span: p.outSpan(rbssyntax.Span{Start: start, End: end})}
	}
	switch lastKind {
	case rbssyntax.TokenInterface:
		kind = rbssyntax.TypeInterface
		if !isASCIIInterfacePath(name) {
			p.addDiag("rbs/unexpected-token", rbssyntax.Span{Start: start, End: end}, "invalid type interface name `"+clipText(name, 40)+"`")
			p.addErrorNode(rbssyntax.NodeErrorNode, rbssyntax.Span{Start: start, End: end}, "invalid type name")
		}
	case rbssyntax.TokenKeyword:
		kind = rbssyntax.TypeAlias
		last := lastSegment(name)
		if (last != "skip" && last != "return") || !isASCIIAliasPath(name) {
			p.addDiag("rbs/unexpected-token", rbssyntax.Span{Start: start, End: end}, "invalid type name `"+clipText(name, 40)+"`")
			p.addErrorNode(rbssyntax.NodeErrorNode, rbssyntax.Span{Start: start, End: end}, "invalid type name")
		}
	case rbssyntax.TokenIdentifier:
		kind = rbssyntax.TypeAlias
		if !isASCIIAliasPath(name) {
			p.addDiag("rbs/unexpected-token", rbssyntax.Span{Start: start, End: end}, "invalid type alias name `"+clipText(name, 40)+"`")
			p.addErrorNode(rbssyntax.NodeErrorNode, rbssyntax.Span{Start: start, End: end}, "invalid type name")
		}
	default:
		if !isASCIIUpperPath(name) {
			p.addDiag("rbs/unexpected-token", rbssyntax.Span{Start: start, End: end}, "invalid type class name `"+clipText(name, 40)+"`")
			p.addErrorNode(rbssyntax.NodeErrorNode, rbssyntax.Span{Start: start, End: end}, "invalid type name")
		}
	}
	var args []*rbssyntax.Type
	if p.atOp("[") {
		argsCtx := typeContext{voidAllowed: true, selfAllowed: true, classishAllowed: true}
		if p.nextTypeArgsOverride != nil {
			argsCtx = *p.nextTypeArgsOverride
			p.nextTypeArgsOverride = nil
		}
		oldCtx := p.saveTypeContext(argsCtx)
		args = p.parseTypeArgs()
		p.typeCtx = oldCtx
		end = p.prevEnd()
	} else {
		p.nextTypeArgsOverride = nil
	}
	return &rbssyntax.Type{Kind: kind, Absolute: abs, Name: name, Args: args, Span: p.outSpan(rbssyntax.Span{Start: start, End: end})}
}

func (p *parser) parseTypeArgs() []*rbssyntax.Type {
	if !p.atOp("[") {
		return nil
	}
	p.advance()
	var out []*rbssyntax.Type
	if p.matchOp("]") {
		p.expectedToken("type argument")
		return out
	}
	for !p.atOp("]") && !p.atEOF() && !p.limit && !p.checkCanceled() {
		before := p.pos
		t := p.parseType(false)
		if t != nil {
			out = append(out, t)
		} else {
			p.expectedToken("type argument")
		}
		if p.matchOp(",") {
			if p.atOp("]") {
				p.expectedToken("type argument")
				break
			}
			continue
		}
		if p.atOp("]") {
			break
		}
		if p.pos == before {
			p.advance()
		} else {
			p.expectedToken("`,` or `]` in type arguments")
			for !p.atEOF() && !p.atOp(",") && !p.atOp("]") {
				p.advance()
			}
			p.matchOp(",")
		}
	}
	p.expectOp("]")
	return out
}

func (p *parser) parseSingletonType() *rbssyntax.Type {
	start := p.cur().Span.Start
	p.advance() // singleton
	p.expectOp("(")
	name, nspan, lastKind, ok := p.parseQualifiedName()
	if !ok {
		p.expectedToken("singleton class name")
	} else if lastKind != rbssyntax.TokenConstant || !isASCIIUpperPath(name) {
		p.addDiag("rbs/unexpected-token", nspan, "invalid singleton class name `"+clipText(name, 40)+"`")
		p.addErrorNode(rbssyntax.NodeErrorNode, nspan, "invalid singleton class name")
	}
	p.expectOp(")")
	abs := strings.HasPrefix(name, "::")
	name = strings.TrimPrefix(name, "::")
	var args []*rbssyntax.Type
	end := p.prevEnd()
	if p.atOp("[") {
		argsCtx := p.typeCtx
		argsCtx.voidAllowed = true
		oldCtx := p.saveTypeContext(argsCtx)
		args = p.parseTypeArgs()
		p.typeCtx = oldCtx
		end = p.prevEnd()
	}
	_ = nspan
	return &rbssyntax.Type{Kind: rbssyntax.TypeSingleton, Absolute: abs, Name: name, Args: args, Span: p.outSpan(rbssyntax.Span{Start: start, End: end})}
}

func (p *parser) parseTupleType() *rbssyntax.Type {
	start := p.cur().Span.Start
	baseCtx := p.typeCtx
	defer func() { p.typeCtx = baseCtx }()
	p.advance() // [
	elemCtx := typeContext{selfAllowed: baseCtx.selfAllowed, classishAllowed: baseCtx.classishAllowed}
	p.typeCtx = elemCtx
	t := &rbssyntax.Type{Kind: rbssyntax.TypeTuple}
	if p.matchOp("]") {
		t.Span = p.closeSpan(start)
		return t
	}
	for !p.atOp("]") && !p.atEOF() && !p.limit && !p.checkCanceled() {
		before := p.pos
		elem := p.parseType(false)
		if elem != nil {
			t.Elements = append(t.Elements, elem)
		} else {
			p.expectedToken("tuple element type")
		}
		if p.matchOp(",") {
			if p.atOp("]") {
				p.expectedToken("tuple element type")
				break
			}
			continue
		}
		if p.atOp("]") {
			break
		}
		if p.pos == before {
			p.advance()
		} else {
			p.expectedToken("`,` or `]` in tuple type")
			for !p.atEOF() && !p.atOp(",") && !p.atOp("]") {
				p.advance()
			}
			p.matchOp(",")
		}
	}
	p.expectOp("]")
	t.Span = p.closeSpan(start)
	return t
}

func (p *parser) parseRecordType() *rbssyntax.Type {
	start := p.cur().Span.Start
	p.advance() // {
	t := &rbssyntax.Type{Kind: rbssyntax.TypeRecord}
	seenKeys := map[string]bool{}
	for !p.atOp("}") && !p.atEOF() && !p.limit && !p.checkCanceled() {
		before := p.pos
		fieldStart := p.cur().Span.Start
		optional := p.matchOp("?")
		keyTok := p.cur()
		if keyTok.Kind != rbssyntax.TokenIdentifier && keyTok.Kind != rbssyntax.TokenConstant &&
			keyTok.Kind != rbssyntax.TokenKeyword && keyTok.Kind != rbssyntax.TokenString &&
			keyTok.Kind != rbssyntax.TokenSymbol && keyTok.Kind != rbssyntax.TokenInteger {
			p.expectedToken("record field name")
			if p.pos == before {
				p.advance()
			}
			continue
		}
		p.advance()
		key := keyTok.Lexeme
		normKey := key
		literalKey := false
		switch keyTok.Kind {
		case rbssyntax.TokenString:
			literalKey = true
			normKey = decodeRBSLiteral(key)
		case rbssyntax.TokenSymbol:
			literalKey = true
			normKey = decodeRBSSymbol(key)
		case rbssyntax.TokenInteger:
			literalKey = true
			normKey = normalizeRBSIntegerKey(key)
		case rbssyntax.TokenKeyword:
			if key == "true" || key == "false" {
				literalKey = true
			}
		}
		if seenKeys[normKey] {
			p.addDiag("rbs/unexpected-token", keyTok.Span, "duplicate record field `"+clipText(normKey, 40)+"`")
			p.addErrorNode(rbssyntax.NodeErrorNode, keyTok.Span, "duplicate record field")
		}
		seenKeys[normKey] = true
		expectSep := ":"
		if literalKey {
			expectSep = "=>"
		}
		if p.atOp(expectSep) {
			p.advance()
		} else if p.atOp(":") || p.atOp("=>") {
			sepTok := p.cur()
			p.advance()
			p.addDiag("rbs/unexpected-token", sepTok.Span, "expected `"+expectSep+"` after record field name")
			p.addErrorNode(rbssyntax.NodeErrorNode, sepTok.Span, "invalid record field separator")
		} else {
			p.expectedToken("`" + expectSep + "` after record field name")
			for !p.atEOF() && !p.atOp(",") && !p.atOp("}") {
				p.advance()
			}
		}
		var ft *rbssyntax.Type
		if !p.atOp(",") && !p.atOp("}") && !p.atEOF() {
			fieldCtx := typeContext{selfAllowed: p.typeCtx.selfAllowed, classishAllowed: p.typeCtx.classishAllowed}
			oldCtx := p.saveTypeContext(fieldCtx)
			ft = p.parseType(false)
			p.typeCtx = oldCtx
		}
		if ft == nil {
			p.expectedToken("record field type")
		}
		t.Fields = append(t.Fields, rbssyntax.RecordField{
			Span: p.outSpan(rbssyntax.Span{Start: fieldStart, End: p.prevEnd()}),
			Name: key, Optional: optional, Type: ft,
		})
		if p.matchOp(",") {
			if p.atOp("}") {
				break
			}
			continue
		}
		if p.atOp("}") {
			break
		}
		if p.pos == before {
			p.advance()
		} else {
			p.expectedToken("`,` or `}` in record type")
			for !p.atEOF() && !p.atOp(",") && !p.atOp("}") {
				p.advance()
			}
			p.matchOp(",")
		}
	}
	p.expectOp("}")
	t.Span = p.closeSpan(start)
	return t
}

func (p *parser) parseProcType(stopAtBar bool) *rbssyntax.Type {
	_ = stopAtBar
	start := p.cur().Span.Start
	baseCtx := p.typeCtx
	defer func() { p.typeCtx = baseCtx }()
	paramsCtx := typeContext{selfAllowed: baseCtx.selfAllowed, classishAllowed: baseCtx.classishAllowed}
	p.typeCtx = paramsCtx
	p.advance() // ^
	mt := &rbssyntax.MethodType{}
	if p.atOp("(") {
		ps, untyped := p.parseParams()
		mt.Params = ps
		mt.UntypedArgs = untyped
	}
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
		returnCtx := paramsCtx
		returnCtx.voidAllowed = true
		p.typeCtx = returnCtx
		mt.Return = p.parseOptional()
		if mt.Return == nil {
			p.expectedToken("proc return type")
		}
	} else {
		p.expectedToken("`->` in proc type")
	}
	mt.Span = p.closeSpan(start)
	return &rbssyntax.Type{Kind: rbssyntax.TypeProc, Proc: mt, Span: mt.Span}
}

func decodeRBSSymbol(lit string) string {
	if strings.HasPrefix(lit, ":\"") || strings.HasPrefix(lit, ":'") {
		return decodeRBSLiteral(lit[1:])
	}
	return strings.TrimPrefix(lit, ":")
}

func decodeRBSLiteral(lit string) string {
	if len(lit) < 2 {
		return lit
	}
	quote := lit[0]
	if quote != '\'' && quote != '"' {
		return lit
	}
	body := lit[1 : len(lit)-1]
	if quote == '\'' {
		body = strings.ReplaceAll(body, "\\'", "'")
		body = strings.ReplaceAll(body, "\\\\", "\\")
		return body
	}
	var b strings.Builder
	for i := 0; i < len(body); i++ {
		if body[i] != '\\' {
			b.WriteByte(body[i])
			continue
		}
		i++
		if i >= len(body) {
			break
		}
		switch body[i] {
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case 'b':
			b.WriteByte('\b')
		case 'f':
			b.WriteByte('\f')
		case 'v':
			b.WriteByte('\v')
		case 'a':
			b.WriteByte('\a')
		case 'e':
			b.WriteByte(0x1b)
		case 'u':
			if i+4 < len(body) {
				val := 0
				ok := true
				for j := 0; j < 4; j++ {
					c := body[i+1+j]
					if !isHex(c) {
						ok = false
						break
					}
					val = val*16 + hexVal(c)
				}
				if ok {
					b.WriteRune(rune(val))
					i += 4
					continue
				}
			}
			b.WriteByte('u')
		case 'x':
			n := 0
			val := 0
			for n < 2 && i+1+n < len(body) && isHex(body[i+1+n]) {
				val = val*16 + hexVal(body[i+1+n])
				n++
			}
			if n > 0 {
				b.WriteByte(byte(val))
				i += n
			} else {
				b.WriteByte('x')
			}
		case '0', '1', '2', '3', '4', '5', '6', '7':
			val := int(body[i] - '0')
			n := 1
			for n < 3 && i+n < len(body) && body[i+n] >= '0' && body[i+n] <= '7' {
				val = val*8 + int(body[i+n]-'0')
				n++
			}
			b.WriteByte(byte(val))
			i += n - 1
		default:
			r, _ := utf8.DecodeRuneInString(body[i:])
			if r != utf8.RuneError {
				b.WriteRune(r)
			} else {
				b.WriteByte(body[i])
			}
		}
	}
	return b.String()
}

func normalizeRBSIntegerKey(s string) string {
	sign := ""
	if strings.HasPrefix(s, "+") {
		s = s[1:]
	} else if strings.HasPrefix(s, "-") {
		sign = "-"
		s = s[1:]
	}
	s = strings.ReplaceAll(s, "_", "")
	i := 0
	for i < len(s)-1 && s[i] == '0' {
		i++
	}
	s = s[i:]
	if s == "" {
		s = "0"
	}
	if s == "0" {
		sign = ""
	}
	return sign + s
}
