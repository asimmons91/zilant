package parser

import (
	"github.com/asimmons91/zilant/internal/syntax"
)

// parseProgram parses the full source into a normalized Program AST whose only
// child is a StatementList; CST construction later weaves trivia/comments in.
func (p *parser) parseProgram() *syntax.Node {
	root := &syntax.Node{Kind: syntax.NodeProgram, Span: syntax.Span{Start: 0, End: len(p.src)}}
	list := p.parseStatementsUntil(func() bool { return false })
	list.Field = "body"
	root.AddChild(list)
	if p.stopped && p.limit {
		// Wrap the unconsumed remainder (if any) in an explicit error node so
		// limits are visible in AST as well as CST/diagnostics.
		off := p.cur().Span.Start
		if off < len(p.src) {
			errNode := p.errorNode(syntax.Span{Start: off, End: len(p.src)}, "parser limit exceeded; remainder not parsed")
			errNode.Field = "error"
			root.AddChild(errNode)
		}
	}
	return root
}

func (p *parser) parseStatementsUntil(stop func() bool) *syntax.Node {
	list := &syntax.Node{Kind: syntax.NodeStatementList}
	for !p.atEOF() && !p.stopped && !stop() {
		if p.checkCanceled() {
			break
		}
		p.skipSeparators()
		if p.atEOF() || p.stopped || stop() {
			break
		}
		before := p.pos
		stmt := p.parseStatement()
		if stmt != nil {
			list.AddChild(stmt)
		}
		if p.pos == before && !p.atEOF() && !p.stopped && !stop() {
			// Defensive progress guard.
			tok := p.cur()
			errNode := p.recoverStatement(tok, "unexpected token "+describeToken(tok))
			st := &syntax.Node{Kind: syntax.NodeStatement, Span: errNode.Span}
			errNode.Field = "error"
			st.AddChild(errNode)
			list.AddChild(st)
		}
	}
	if len(list.Children) > 0 {
		first := list.Children[0]
		last := list.Children[len(list.Children)-1]
		list.Span = syntax.Span{Start: first.Span.Start, End: last.Span.End}
	} else {
		list.Span = p.pointSpan()
	}
	return list
}

func (p *parser) parseStatement() *syntax.Node {
	if p.checkCanceled() || p.stopped {
		return nil
	}
	if !p.enterDepth() {
		tok := p.cur()
		if !p.atEOF() {
			p.advance()
		}
		errNode := p.errorNode(tok.Span, "maximum nesting depth exceeded")
		st := &syntax.Node{Kind: syntax.NodeStatement, Span: tok.Span}
		errNode.Field = "error"
		st.AddChild(errNode)
		return st
	}
	defer p.leaveDepth()

	start := p.cur().Span.Start
	var node *syntax.Node
	switch {
	case p.atKw("alias"):
		node = p.parseAlias()
	case p.atKw("undef"):
		node = p.parseUndef()
	default:
		node = p.parseExpression(0)
	}
	if node == nil && !p.stopped {
		tok := p.cur()
		if p.atStatementBoundary() || p.atEOF() {
			node = p.missingNode(p.pointSpan(), "expected statement")
		} else {
			node = p.recoverStatement(tok, "expected statement")
		}
	}
	// Multi-assignment statement form: a, b = 1, 2 (single-LHS assignments are
	// handled by the Pratt expression parser).
	if !p.stopped && p.atOp(",") && !p.atStatementBoundary() {
		items := []*syntax.Node{node}
		for p.matchOp(",") {
			p.skipGroupNewlines()
			if p.atStatementBoundary() || p.atEOF() {
				break
			}
			item := p.parseExpression(15)
			if item == nil {
				break
			}
			items = append(items, item)
		}
		if opTok, ok := p.atAssignmentOp(); ok {
			p.advance()
			rhs := p.parseAssignmentRHS()
			assign := &syntax.Node{Kind: syntax.NodeAssignment, Span: p.spanFrom(start), Extra: opTok.Lexeme}
			lhs := &syntax.Node{Kind: syntax.NodeArgumentList, Span: syntax.Span{Start: items[0].Span.Start, End: items[len(items)-1].Span.End}}
			for _, it := range items {
				it.Field = "target"
				lhs.AddChild(it)
			}
			lhs.Field = "left"
			assign.AddChild(lhs)
			if rhs != nil {
				rhs.Field = "right"
				assign.AddChild(rhs)
			}
			node = assign
		} else {
			seq := &syntax.Node{Kind: syntax.NodeOperatorExpression, Span: p.spanFrom(start), Extra: ",", Flags: syntax.NodeFlagError}
			for _, it := range items {
				it.Field = "operand"
				seq.AddChild(it)
			}
			miss := p.expectedToken("= after multiple assignment targets")
			miss.Field = "assignment"
			seq.AddChild(miss)
			seq.Span = p.spanFrom(start)
			node = seq
		}
	}
	// Statement modifiers (if/unless/while/until/rescue).
	for !p.stopped && !p.atEOF() && p.canceled == nil {
		var kw string
		if p.atKw("if") || p.atKw("unless") || p.atKw("while") || p.atKw("until") || p.atKw("rescue") {
			kw = p.cur().Lexeme
		} else {
			break
		}
		modTok := p.advance()
		rhs := p.parseExpression(0)
		if rhs == nil && !p.stopped {
			rhs = p.missingNode(p.pointSpan(), "expected modifier expression")
		}
		wrap := &syntax.Node{Kind: syntax.NodeStatementModifier, Span: p.spanFrom(start), Extra: kw}
		_ = modTok
		if node != nil {
			node.Field = "expression"
			wrap.AddChild(node)
		}
		if rhs != nil {
			if kw == "rescue" {
				rhs.Field = "handler"
			} else {
				rhs.Field = "condition"
			}
			wrap.AddChild(rhs)
		}
		node = wrap
	}
	var extraErr *syntax.Node
	if !p.stopped && !p.atStatementBoundary() && !p.atEOF() && p.canceled == nil {
		tok := p.cur()
		extraErr = p.recoverStatement(tok, "unexpected token "+describeToken(tok))
	}
	stmt := &syntax.Node{Kind: syntax.NodeStatement, Span: p.spanFrom(start)}
	if node != nil {
		node.Field = "expression"
		stmt.AddChild(node)
	}
	if extraErr != nil {
		extraErr.Field = "error"
		stmt.AddChild(extraErr)
	}
	return stmt
}

func (p *parser) atAssignmentOp() (syntax.Token, bool) {
	t := p.cur()
	if t.Kind != syntax.TokenOperator {
		return syntax.Token{}, false
	}
	switch t.Lexeme {
	case "=", "+=", "-=", "*=", "/=", "%=", "**=", "||=", "&&=", "&=", "|=", "^=", "<<=", ">>=":
		return t, true
	}
	return syntax.Token{}, false
}

func (p *parser) parseAssignmentRHS() *syntax.Node {
	p.skipNewlines()
	first := p.parseExpression(0)
	if first == nil {
		return p.missingNode(p.pointSpan(), "expected assignment value")
	}
	items := []*syntax.Node{first}
	for p.matchOp(",") {
		p.skipNewlines()
		if p.atStatementBoundary() || p.atEOF() {
			break
		}
		it := p.parseExpression(0)
		if it == nil {
			break
		}
		items = append(items, it)
	}
	if len(items) == 1 {
		return first
	}
	list := &syntax.Node{Kind: syntax.NodeArgumentList, Span: syntax.Span{Start: first.Span.Start, End: items[len(items)-1].Span.End}}
	for _, it := range items {
		it.Field = "value"
		list.AddChild(it)
	}
	return list
}

func (p *parser) parseBodyNode(start int, stop func() bool) *syntax.Node {
	body := &syntax.Node{Kind: syntax.NodeBody}
	list := p.parseStatementsUntil(stop)
	list.Field = "statements"
	body.AddChild(list)
	body.Span = p.spanFrom(start)
	return body
}

// parseBodyAndClauses parses statements plus optional rescue/else/ensure
// clauses, stopping before a closing end keyword (not consumed).
func (p *parser) parseBodyAndClauses() (*syntax.Node, []*syntax.Node) {
	start := p.cur().Span.Start
	p.skipSeparators()
	body := p.parseBodyNode(start, func() bool { return p.isClauseOrEnd() })
	clauses := p.parseClauses()
	return body, clauses
}

func (p *parser) isClauseOrEnd() bool {
	return p.atKw("rescue") || p.atKw("else") || p.atKw("ensure") || p.atKw("end")
}

func (p *parser) parseClauses() []*syntax.Node {
	var out []*syntax.Node
	for p.atKw("rescue") && !p.stopped {
		out = append(out, p.parseRescueClause())
		p.skipSeparators()
	}
	if p.atKw("else") && !p.stopped {
		start := p.advance().Span.Start
		p.skipSeparators()
		body := p.parseBodyNode(p.cur().Span.Start, func() bool { return p.atKw("ensure") || p.atKw("end") })
		node := &syntax.Node{Kind: syntax.NodeElseClause, Span: p.spanFrom(start)}
		body.Field = "body"
		node.AddChild(body)
		out = append(out, node)
		p.skipSeparators()
	}
	if p.atKw("ensure") && !p.stopped {
		start := p.advance().Span.Start
		p.skipSeparators()
		body := p.parseBodyNode(p.cur().Span.Start, func() bool { return p.atKw("end") })
		node := &syntax.Node{Kind: syntax.NodeEnsureClause, Span: p.spanFrom(start)}
		body.Field = "body"
		node.AddChild(body)
		out = append(out, node)
	}
	return out
}

func (p *parser) parseRescueClause() *syntax.Node {
	start := p.advance().Span.Start // rescue
	node := &syntax.Node{Kind: syntax.NodeRescueClause}
	// Optional exception list until newline/;/then/=>.
	if !p.atStatementBoundary() && !p.atKw("then") && !p.atOp("=>") && !p.atEOF() {
		for {
			ex := p.parseExpression(0)
			if ex != nil {
				ex.Field = "exception"
				node.AddChild(ex)
			}
			if p.matchOp(",") {
				p.skipNewlines()
				continue
			}
			break
		}
	}
	if p.matchOp("=>") {
		p.skipNewlines()
		target := p.parseExpression(0)
		if target != nil {
			target.Field = "target"
			node.AddChild(target)
		} else {
			miss := p.expectedToken("exception variable")
			miss.Field = "target"
			node.AddChild(miss)
		}
	}
	if p.matchKw("then") {
		// optional then
	}
	p.skipSeparators()
	if !p.atStatementBoundary() && !p.atKw("rescue") && !p.atKw("else") && !p.atKw("ensure") && !p.atKw("end") && !p.atEOF() && !p.stopped {
		// Same-line rescue body.
	}
	body := p.parseBodyNode(p.cur().Span.Start, func() bool { return p.isClauseOrEnd() })
	body.Field = "body"
	node.AddChild(body)
	node.Span = p.spanFrom(start)
	return node
}

func (p *parser) parseAlias() *syntax.Node {
	startTok := p.advance()
	node := &syntax.Node{Kind: syntax.NodeAliasStatement}
	first := p.parseAliasTarget()
	if first != nil {
		first.Field = "new"
		node.AddChild(first)
	}
	second := p.parseAliasTarget()
	if second != nil {
		second.Field = "old"
		node.AddChild(second)
	} else {
		miss := p.expectedToken("aliased method name")
		miss.Field = "old"
		node.AddChild(miss)
	}
	node.Span = p.spanFrom(startTok.Span.Start)
	return node
}

func (p *parser) parseAliasTarget() *syntax.Node {
	t := p.cur()
	switch t.Kind {
	case syntax.TokenSymbol:
		p.advance()
		return &syntax.Node{Kind: syntax.NodeSymbolLiteral, Span: t.Span}
	case syntax.TokenGVar:
		p.advance()
		return &syntax.Node{Kind: syntax.NodeVariableReference, Span: t.Span}
	case syntax.TokenIdentifier, syntax.TokenConstant, syntax.TokenKeyword:
		p.advance()
		span := t.Span
		if p.atOp("=") {
			eq := p.advance()
			span.End = eq.Span.End
		}
		return &syntax.Node{Kind: syntax.NodeMethodName, Span: span}
	case syntax.TokenOperator:
		if t.Lexeme == "[" && p.peek(1).Lexeme == "]" {
			p.advance()
			end := p.advance()
			span := syntax.Span{Start: t.Span.Start, End: end.Span.End}
			if p.atOp("=") {
				end = p.advance()
				span.End = end.Span.End
			}
			return &syntax.Node{Kind: syntax.NodeMethodName, Span: span}
		}
		p.advance()
		return &syntax.Node{Kind: syntax.NodeMethodName, Span: t.Span}
	}
	return nil
}

func (p *parser) parseUndef() *syntax.Node {
	startTok := p.advance()
	node := &syntax.Node{Kind: syntax.NodeUndefStatement}
	for {
		target := p.parseAliasTarget()
		if target == nil {
			break
		}
		target.Field = "method"
		node.AddChild(target)
		if !p.matchOp(",") {
			break
		}
		p.skipNewlines()
	}
	if len(node.Children) == 0 {
		miss := p.expectedToken("method name")
		miss.Field = "method"
		node.AddChild(miss)
	}
	node.Span = p.spanFrom(startTok.Span.Start)
	return node
}

// --- definitions ---

func (p *parser) parseClass() *syntax.Node {
	startTok := p.advance() // class
	start := startTok.Span.Start
	node := &syntax.Node{Kind: syntax.NodeClassDefinition}
	if p.atOp("<<") {
		p.advance()
		node.Extra = "singleton"
		p.skipNewlines()
		receiver := p.parseExpression(0)
		if receiver != nil {
			receiver.Field = "receiver"
			node.AddChild(receiver)
		} else {
			miss := p.expectedToken("class receiver")
			miss.Field = "receiver"
			node.AddChild(miss)
		}
	} else {
		name := p.parseConstPath()
		if name != nil {
			name.Field = "name"
			node.AddChild(name)
		} else {
			miss := p.expectedToken("class name")
			miss.Field = "name"
			node.AddChild(miss)
		}
		if p.matchOp("<") {
			p.skipNewlines()
			superExpr := p.parseExpression(0)
			if superExpr != nil {
				superExpr.Field = "superclass"
				node.AddChild(superExpr)
			} else {
				miss := p.expectedToken("superclass expression")
				miss.Field = "superclass"
				node.AddChild(miss)
			}
		}
	}
	p.skipSeparators()
	body, clauses := p.parseBodyAndClauses()
	body.Field = "body"
	node.AddChild(body)
	for _, c := range clauses {
		node.AddChild(c)
	}
	if miss := p.expectKw("end"); miss != nil {
		miss.Field = "end"
		node.AddChild(miss)
	}
	node.Span = p.spanFrom(start)
	return node
}

func (p *parser) parseModule() *syntax.Node {
	start := p.advance().Span.Start // module
	node := &syntax.Node{Kind: syntax.NodeModuleDefinition}
	name := p.parseConstPath()
	if name != nil {
		name.Field = "name"
		node.AddChild(name)
	} else {
		miss := p.expectedToken("module name")
		miss.Field = "name"
		node.AddChild(miss)
	}
	p.skipSeparators()
	body, clauses := p.parseBodyAndClauses()
	body.Field = "body"
	node.AddChild(body)
	for _, c := range clauses {
		node.AddChild(c)
	}
	if miss := p.expectKw("end"); miss != nil {
		miss.Field = "end"
		node.AddChild(miss)
	}
	node.Span = p.spanFrom(start)
	return node
}

func (p *parser) parseConstPath() *syntax.Node {
	start := p.cur().Span.Start
	var node *syntax.Node
	if p.atOp("::") {
		p.advance()
		if p.cur().Kind == syntax.TokenConstant || p.cur().Kind == syntax.TokenIdentifier {
			tok := p.advance()
			node = &syntax.Node{Kind: syntax.NodeConstantReference, Span: syntax.Span{Start: start, End: tok.Span.End}}
		}
	} else if p.cur().Kind == syntax.TokenConstant || p.cur().Kind == syntax.TokenIdentifier {
		tok := p.advance()
		node = &syntax.Node{Kind: syntax.NodeConstantReference, Span: tok.Span}
	}
	if node == nil {
		return nil
	}
	for p.atOp("::") {
		p.advance()
		tok := p.cur()
		if tok.Kind != syntax.TokenConstant && tok.Kind != syntax.TokenIdentifier {
			break
		}
		p.advance()
		node = &syntax.Node{Kind: syntax.NodeConstantReference, Span: syntax.Span{Start: start, End: tok.Span.End}}
	}
	return node
}

func (p *parser) parseDef() *syntax.Node {
	start := p.advance().Span.Start // def
	node := &syntax.Node{Kind: syntax.NodeMethodDefinition}
	// Optional receiver (singleton method definition).
	if p.atKw("self") && (p.peek(1).Lexeme == "." || p.peek(1).Lexeme == "::") {
		rt := p.advance()
		recv := &syntax.Node{Kind: syntax.NodeVariableReference, Span: rt.Span}
		p.advance() // . or ::
		p.skipGroupNewlines()
		recv.Field = "receiver"
		node.AddChild(recv)
		node.Kind = syntax.NodeSingletonMethodDefinition
	} else if (p.cur().Kind == syntax.TokenIdentifier || p.cur().Kind == syntax.TokenConstant) &&
		(p.peek(1).Kind == syntax.TokenOperator && (p.peek(1).Lexeme == "." || p.peek(1).Lexeme == "::")) {
		rt := p.advance()
		kind := syntax.NodeVariableReference
		if rt.Kind == syntax.TokenConstant {
			kind = syntax.NodeConstantReference
		}
		recv := &syntax.Node{Kind: kind, Span: rt.Span}
		p.advance()
		p.skipGroupNewlines()
		recv.Field = "receiver"
		node.AddChild(recv)
		node.Kind = syntax.NodeSingletonMethodDefinition
	}
	nameNode, _, isSetter := p.parseMethodName()
	if nameNode == nil {
		miss := p.expectedToken("method name")
		miss.Field = "name"
		node.AddChild(miss)
	} else {
		nameNode.Field = "name"
		node.AddChild(nameNode)
	}
	// Parameters.
	if p.atOp("(") {
		params := p.parseParamsParen()
		params.Field = "params"
		node.AddChild(params)
	} else if p.canStartParam() && !p.atOp("=") {
		params := p.parseParamsBare(func() bool {
			return p.atEOF() || p.cur().Kind == syntax.TokenNewline || p.atOp(";") || p.atOp("=") || p.isStopKeyword()
		})
		params.Field = "params"
		node.AddChild(params)
	}
	// Endless method definition.
	if p.atOp("=") {
		if isSetter {
			tok := p.advance()
			p.addDiag("syntax/unexpected-token", tok.Span, "setter method cannot be defined by endless method definition")
			node.Flags |= syntax.NodeFlagError
		} else {
			p.advance()
			p.skipNewlines()
			rhs := p.parseExpression(0)
			if rhs == nil && !p.stopped {
				miss := p.expectedToken("endless method body")
				rhs = miss
			}
			node.Extra = "endless"
			body := &syntax.Node{Kind: syntax.NodeBody, Span: p.spanFrom(p.cur().Span.Start)}
			if rhs != nil {
				rhs.Field = "expression"
				body.AddChild(rhs)
				body.Span = rhs.Span
			}
			body.Field = "body"
			node.AddChild(body)
			node.Span = p.spanFrom(start)
			return node
		}
	}
	p.skipSeparators()
	body, clauses := p.parseBodyAndClauses()
	body.Field = "body"
	node.AddChild(body)
	for _, c := range clauses {
		node.AddChild(c)
	}
	if miss := p.expectKw("end"); miss != nil {
		miss.Field = "end"
		node.AddChild(miss)
	}
	node.Span = p.spanFrom(start)
	return node
}

// parseMethodName consumes a method name token sequence including operator
// method names and setter names followed by '(' (e.g. def foo=(x)).
func (p *parser) parseMethodName() (node *syntax.Node, text string, isSetter bool) {
	t := p.cur()
	start := t.Span.Start
	switch t.Kind {
	case syntax.TokenIdentifier, syntax.TokenConstant, syntax.TokenKeyword:
		p.advance()
		node = &syntax.Node{Kind: syntax.NodeMethodName, Span: t.Span}
		text = t.Lexeme
	case syntax.TokenOperator:
		// Operator method names: + - * / % ** == != < <= > >= <=> === =~ !~ & | ^ ~ << >> [] []= +@ -@ `.
		p.advance()
		end := t.Span.End
		text = t.Lexeme
		if t.Lexeme == "[" && p.atOp("]") {
			end = p.advance().Span.End
			text += "]"
			if p.atOp("=") && p.peek(1).Lexeme == "(" {
				end = p.advance().Span.End
				text += "="
			}
		} else if (t.Lexeme == "+" || t.Lexeme == "-" || t.Lexeme == "!" || t.Lexeme == "~") && p.atOp("@") {
			end = p.advance().Span.End
			text += "@"
		}
		node = &syntax.Node{Kind: syntax.NodeMethodName, Span: syntax.Span{Start: start, End: end}}
	default:
		return nil, "", false
	}
	// Setter method definition: name=(params). Only treat '=' as part of the
	// name when followed by '('.
	if p.atOp("=") && p.peek(1).Lexeme == "(" {
		eq := p.advance()
		node.Span.End = eq.Span.End
		text += "="
		isSetter = true
	}
	return node, text, isSetter
}

// --- control flow ---

func (p *parser) parseConditional(kw string, kind syntax.NodeKind) *syntax.Node {
	start := p.advance().Span.Start // if/unless
	node := &syntax.Node{Kind: kind}
	cond := p.parseExpression(0)
	if cond == nil && !p.stopped {
		cond = p.expectedToken("condition")
	}
	if cond != nil {
		cond.Field = "condition"
		node.AddChild(cond)
	}
	if p.matchKw("then") {
		// optional then
	}
	p.skipSeparators()
	body := p.parseBodyNode(p.cur().Span.Start, func() bool {
		return p.atKw("elsif") || p.atKw("else") || p.atKw("end") || p.atEOF() || p.stopped
	})
	body.Field = "consequent"
	node.AddChild(body)
	for p.atKw("elsif") && !p.stopped {
		elsifNode := p.parseElsifBranch()
		elsifNode.Field = "elsif"
		node.AddChild(elsifNode)
	}
	if p.atKw("else") && !p.stopped {
		node.AddChild(p.parseElseClause(false))
	}
	if miss := p.expectKw("end"); miss != nil {
		miss.Field = "end"
		node.AddChild(miss)
	}
	node.Span = p.spanFrom(start)
	return node
}

func (p *parser) parseElsifBranch() *syntax.Node {
	start := p.advance().Span.Start // elsif
	node := &syntax.Node{Kind: syntax.NodeIfExpression, Extra: "elsif"}
	cond := p.parseExpression(0)
	if cond != nil {
		cond.Field = "condition"
		node.AddChild(cond)
	} else if !p.stopped {
		miss := p.expectedToken("condition")
		miss.Field = "condition"
		node.AddChild(miss)
	}
	if p.matchKw("then") {
	}
	p.skipSeparators()
	body := p.parseBodyNode(p.cur().Span.Start, func() bool {
		return p.atKw("elsif") || p.atKw("else") || p.atKw("end") || p.atEOF() || p.stopped
	})
	body.Field = "consequent"
	node.AddChild(body)
	for p.atKw("elsif") && !p.stopped {
		child := p.parseElsifBranch()
		child.Field = "elsif"
		node.AddChild(child)
	}
	if p.atKw("else") && !p.stopped {
		node.AddChild(p.parseElseClause(false))
	}
	node.Span = p.spanFrom(start)
	return node
}

func (p *parser) parseElseClause(consumeEnd bool) *syntax.Node {
	start := p.advance().Span.Start // else
	p.skipSeparators()
	body := p.parseBodyNode(p.cur().Span.Start, func() bool {
		return p.atKw("end") || p.atKw("ensure") || p.atEOF() || p.stopped
	})
	node := &syntax.Node{Kind: syntax.NodeElseClause}
	body.Field = "body"
	node.AddChild(body)
	if consumeEnd {
		if miss := p.expectKw("end"); miss != nil {
			miss.Field = "end"
			node.AddChild(miss)
		}
	}
	node.Span = p.spanFrom(start)
	return node
}

func (p *parser) parseWhileUntil(kw string, kind syntax.NodeKind) *syntax.Node {
	start := p.advance().Span.Start
	node := &syntax.Node{Kind: kind}
	cond := p.parseExpression(0)
	if cond == nil && !p.stopped {
		cond = p.expectedToken("condition")
	}
	if cond != nil {
		cond.Field = "condition"
		node.AddChild(cond)
	}
	if p.matchKw("do") {
		// optional do
	}
	p.skipSeparators()
	body := p.parseBodyNode(p.cur().Span.Start, func() bool {
		return p.atKw("end") || p.atEOF() || p.stopped
	})
	body.Field = "body"
	node.AddChild(body)
	if miss := p.expectKw("end"); miss != nil {
		miss.Field = "end"
		node.AddChild(miss)
	}
	node.Span = p.spanFrom(start)
	return node
}

func (p *parser) parseFor() *syntax.Node {
	start := p.advance().Span.Start // for
	node := &syntax.Node{Kind: syntax.NodeForLoop}
	// Loop variables comma-separated until `in`.
	for {
		tgt := p.parseExpression(0)
		if tgt != nil {
			tgt.Field = "target"
			node.AddChild(tgt)
		} else {
			miss := p.expectedToken("loop variable")
			miss.Field = "target"
			node.AddChild(miss)
			break
		}
		if p.matchOp(",") {
			p.skipNewlines()
			continue
		}
		break
	}
	if !p.matchKw("in") {
		miss := p.expectedToken("in")
		miss.Field = "in"
		node.AddChild(miss)
	}
	p.skipNewlines()
	iter := p.parseExpression(0)
	if iter != nil {
		iter.Field = "iterable"
		node.AddChild(iter)
	} else if !p.stopped {
		miss := p.expectedToken("iterable expression")
		miss.Field = "iterable"
		node.AddChild(miss)
	}
	if p.matchKw("do") {
	}
	p.skipSeparators()
	body := p.parseBodyNode(p.cur().Span.Start, func() bool {
		return p.atKw("end") || p.atEOF() || p.stopped
	})
	body.Field = "body"
	node.AddChild(body)
	if miss := p.expectKw("end"); miss != nil {
		miss.Field = "end"
		node.AddChild(miss)
	}
	node.Span = p.spanFrom(start)
	return node
}

func (p *parser) parseCase() *syntax.Node {
	start := p.advance().Span.Start // case
	node := &syntax.Node{Kind: syntax.NodeCaseExpression}
	if !p.atEOF() && p.cur().Kind != syntax.TokenNewline && !p.atOp(";") && !p.atKw("when") && !p.atKw("else") && !p.atKw("end") {
		subject := p.parseExpression(0)
		if subject != nil {
			subject.Field = "subject"
			node.AddChild(subject)
		}
	}
	p.skipSeparators()
	for p.atKw("when") && !p.stopped {
		node.AddChild(p.parseWhenClause())
		p.skipSeparators()
	}
	if p.atKw("else") && !p.stopped {
		node.AddChild(p.parseElseClause(false))
		p.skipSeparators()
	}
	if miss := p.expectKw("end"); miss != nil {
		miss.Field = "end"
		node.AddChild(miss)
	}
	node.Span = p.spanFrom(start)
	return node
}

func (p *parser) parseWhenClause() *syntax.Node {
	start := p.advance().Span.Start // when
	node := &syntax.Node{Kind: syntax.NodeWhenClause}
	for {
		var item *syntax.Node
		if p.atOp("*") {
			star := p.advance()
			operand := p.parseExpression(0)
			item = &syntax.Node{Kind: syntax.NodeUnaryExpression, Span: p.spanFrom(star.Span.Start), Extra: "*"}
			if operand != nil {
				operand.Field = "operand"
				item.AddChild(operand)
			}
		} else {
			item = p.parseExpression(0)
		}
		if item == nil {
			break
		}
		item.Field = "condition"
		node.AddChild(item)
		if p.matchOp(",") {
			p.skipNewlines()
			continue
		}
		break
	}
	if p.matchKw("then") {
	}
	p.skipSeparators()
	body := p.parseBodyNode(p.cur().Span.Start, func() bool {
		return p.atKw("when") || p.atKw("else") || p.atKw("end") || p.atEOF() || p.stopped
	})
	body.Field = "body"
	node.AddChild(body)
	node.Span = p.spanFrom(start)
	return node
}

func (p *parser) parseBeginRescue() *syntax.Node {
	start := p.advance().Span.Start // begin
	node := &syntax.Node{Kind: syntax.NodeBeginRescue}
	p.skipSeparators()
	body, clauses := p.parseBodyAndClauses()
	body.Field = "body"
	node.AddChild(body)
	for _, c := range clauses {
		node.AddChild(c)
	}
	if miss := p.expectKw("end"); miss != nil {
		miss.Field = "end"
		node.AddChild(miss)
	}
	node.Span = p.spanFrom(start)
	return node
}

func (p *parser) parseKeywordJump(kind syntax.NodeKind, kwTok syntax.Token) *syntax.Node {
	node := &syntax.Node{Kind: kind}
	start := kwTok.Span.Start
	if p.atOp("(") {
		args := p.parseParenArgs()
		args.Field = "args"
		node.AddChild(args)
	} else if (p.canStartCommandArg(p.cur()) || p.atOp("*") || p.atOp("**") || p.atOp("&")) && p.hasSpaceBefore(kwTok.Span.End, p.cur().Span.Start) {
		args := p.parseCommandArgs()
		if args != nil {
			args.Field = "args"
			node.AddChild(args)
		}
	}
	node.Span = p.spanFrom(start)
	return node
}

func (p *parser) parseSuper(kwTok syntax.Token) *syntax.Node {
	node := &syntax.Node{Kind: syntax.NodeCallExpression, Extra: "super"}
	start := kwTok.Span.Start
	if p.atOp("(") {
		args := p.parseParenArgs()
		args.Field = "args"
		node.AddChild(args)
	} else if (p.canStartCommandArg(p.cur()) || p.atOp("*") || p.atOp("**") || p.atOp("&")) && p.hasSpaceBefore(kwTok.Span.End, p.cur().Span.Start) {
		args := p.parseCommandArgs()
		if args != nil {
			args.Field = "args"
			node.AddChild(args)
		}
	}
	node.Span = p.spanFrom(start)
	return node
}

func (p *parser) parseYield(kwTok syntax.Token) *syntax.Node {
	node := &syntax.Node{Kind: syntax.NodeYieldStatement}
	start := kwTok.Span.Start
	if p.atOp("(") {
		args := p.parseParenArgs()
		args.Field = "args"
		node.AddChild(args)
	} else if (p.canStartCommandArg(p.cur()) || p.atOp("*") || p.atOp("**") || p.atOp("&")) && p.hasSpaceBefore(kwTok.Span.End, p.cur().Span.Start) {
		args := p.parseCommandArgs()
		if args != nil {
			args.Field = "args"
			node.AddChild(args)
		}
	}
	node.Span = p.spanFrom(start)
	return node
}

func describeToken(t syntax.Token) string {
	switch {
	case t.Kind == syntax.TokenEOF:
		return "end of file"
	case t.Kind == syntax.TokenKeyword || t.Kind == syntax.TokenOperator:
		if t.Lexeme != "" {
			return string(t.Kind) + " " + quoteShort(t.Lexeme)
		}
		return string(t.Kind)
	default:
		// Do not echo arbitrary identifier/literal lexemes in diagnostics; avoid
		// leaking source contents/secrets while keeping deterministic details.
		return string(t.Kind)
	}
}

func quoteShort(s string) string {
	if len(s) > 32 {
		s = s[:32] + "..."
	}
	return "\"" + s + "\""
}
