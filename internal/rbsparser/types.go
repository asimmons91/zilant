package rbsparser

import (
	"strings"

	"github.com/asimmons91/zilant/internal/rbssyntax"
)

func (p *parser) parseType(stopAtBar bool) *rbssyntax.Type {
	if p.atEOF() || p.limit || p.canceled != nil {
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
	for !stopAtBar && p.atOp("|") && !p.limit {
		p.advance()
		right := p.parseIntersection(false)
		if right == nil {
			p.expectedToken("union member type")
			right = &rbssyntax.Type{Kind: rbssyntax.TypeBase, Base: "untyped", Span: p.spanFrom(start)}
		}
		left = &rbssyntax.Type{Kind: rbssyntax.TypeUnion, Left: left, Right: right, Span: p.outSpan(rbssyntax.Span{Start: start, End: p.prevEnd()})}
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
	for p.atOp("&") && !p.limit {
		p.advance()
		right := p.parseOptional()
		if right == nil {
			p.expectedToken("intersection member type")
			right = &rbssyntax.Type{Kind: rbssyntax.TypeBase, Base: "untyped", Span: p.spanFrom(start)}
		}
		left = &rbssyntax.Type{Kind: rbssyntax.TypeIntersection, Left: left, Right: right, Span: p.outSpan(rbssyntax.Span{Start: start, End: p.prevEnd()})}
	}
	return left
}

func (p *parser) parseOptional() *rbssyntax.Type {
	start := p.cur().Span.Start
	t := p.parsePrimary()
	if t == nil {
		return nil
	}
	for p.atOp("?") && !p.limit {
		p.advance()
		t = &rbssyntax.Type{Kind: rbssyntax.TypeOptional, Inner: t, Span: p.outSpan(rbssyntax.Span{Start: start, End: p.prevEnd()})}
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
		case "bool", "bot", "top", "untyped", "nil", "void", "self", "instance", "class":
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
		return &rbssyntax.Type{Kind: rbssyntax.TypeLiteral, LiteralKind: "string", Value: t.Lexeme, Span: p.outSpan(t.Span)}
	case rbssyntax.TokenSymbol:
		p.advance()
		return &rbssyntax.Type{Kind: rbssyntax.TypeLiteral, LiteralKind: "symbol", Value: t.Lexeme, Span: p.outSpan(t.Span)}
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
			cp.Span = p.outSpan(rbssyntax.Span{Start: start, End: p.prevEnd()})
			return &cp
		case "[":
			return p.parseTupleType()
		case "{":
			return p.parseRecordType()
		case "^":
			return p.parseProcType(false)
		case "-":
			if p.peek(1).Kind == rbssyntax.TokenInteger {
				p.advance()
				num := p.advance()
				return &rbssyntax.Type{Kind: rbssyntax.TypeLiteral, LiteralKind: "integer", Value: "-" + num.Lexeme, Span: p.outSpan(rbssyntax.Span{Start: start, End: num.Span.End})}
			}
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
	switch lastKind {
	case rbssyntax.TokenInterface:
		kind = rbssyntax.TypeInterface
	case rbssyntax.TokenIdentifier:
		if name == "boolish" && !abs {
			return &rbssyntax.Type{Kind: rbssyntax.TypeBase, Base: "boolish", Span: p.outSpan(rbssyntax.Span{Start: start, End: end})}
		}
		kind = rbssyntax.TypeAlias
	}
	var args []*rbssyntax.Type
	if p.atOp("[") {
		args = p.parseTypeArgs()
		end = p.prevEnd()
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
		return out
	}
	for !p.atOp("]") && !p.atEOF() && !p.limit {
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
	name, nspan, _, ok := p.parseQualifiedName()
	if !ok {
		p.expectedToken("singleton class name")
	}
	p.expectOp(")")
	abs := strings.HasPrefix(name, "::")
	name = strings.TrimPrefix(name, "::")
	var args []*rbssyntax.Type
	end := p.prevEnd()
	if p.atOp("[") {
		args = p.parseTypeArgs()
		end = p.prevEnd()
	}
	_ = nspan
	return &rbssyntax.Type{Kind: rbssyntax.TypeSingleton, Absolute: abs, Name: name, Args: args, Span: p.outSpan(rbssyntax.Span{Start: start, End: end})}
}

func (p *parser) parseTupleType() *rbssyntax.Type {
	start := p.cur().Span.Start
	p.advance() // [
	t := &rbssyntax.Type{Kind: rbssyntax.TypeTuple}
	if p.matchOp("]") {
		t.Span = p.outSpan(rbssyntax.Span{Start: start, End: p.prevEnd()})
		return t
	}
	for !p.atOp("]") && !p.atEOF() && !p.limit {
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
	t.Span = p.outSpan(rbssyntax.Span{Start: start, End: p.prevEnd()})
	return t
}

func (p *parser) parseRecordType() *rbssyntax.Type {
	start := p.cur().Span.Start
	p.advance() // {
	t := &rbssyntax.Type{Kind: rbssyntax.TypeRecord}
	for !p.atOp("}") && !p.atEOF() && !p.limit {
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
		if !p.matchOp(":") {
			p.expectedToken("`:` after record field name")
			for !p.atEOF() && !p.atOp(",") && !p.atOp("}") {
				p.advance()
			}
		}
		var ft *rbssyntax.Type
		if !p.atOp(",") && !p.atOp("}") && !p.atEOF() {
			ft = p.parseType(false)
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
	t.Span = p.outSpan(rbssyntax.Span{Start: start, End: p.prevEnd()})
	return t
}

func (p *parser) parseProcType(stopAtBar bool) *rbssyntax.Type {
	start := p.cur().Span.Start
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
	}
	if p.matchOp("->") {
		mt.Return = p.parseType(stopAtBar)
		if mt.Return == nil {
			p.expectedToken("proc return type")
		}
	} else {
		p.expectedToken("`->` in proc type")
	}
	mt.Span = p.outSpan(rbssyntax.Span{Start: start, End: p.prevEnd()})
	return &rbssyntax.Type{Kind: rbssyntax.TypeProc, Proc: mt, Span: mt.Span}
}
