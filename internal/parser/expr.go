package parser

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/asimmons91/zilant/internal/syntax"
)

type argContext int

const (
	argCall argContext = iota
	argArray
	argHash
	argCommand
)

type paramContext int

const (
	paramParen paramContext = iota
	paramBare
	paramBlock
)

func (p *parser) parseExpression(minPrec int) *syntax.Node {
	if p.checkCanceled() || p.stopped {
		return nil
	}
	if !p.enterDepth() {
		return p.errorNode(p.pointSpan(), "maximum nesting depth exceeded")
	}
	defer p.leaveDepth()
	if p.groupDepth == 0 {
		// Outside grouping delimiters newlines terminate expressions unless an
		// infix operator continues the expression (handled below).
	} else {
		p.skipGroupNewlines()
	}
	left := p.parseUnary()
	if left == nil {
		return nil
	}
	for !p.stopped && !p.checkCanceled() {
		if p.cur().Kind == syntax.TokenNewline {
			// Leading-dot method chains continue across newlines at any depth
			// (Ruby allows ".method" at the start of the following line).
			n := p.pos
			for n < len(p.sig) && p.sig[n].Kind == syntax.TokenNewline {
				n++
			}
			if n >= len(p.sig) {
				break
			}
			next := p.sig[n]
			if next.Kind == syntax.TokenOperator && (next.Lexeme == "." || next.Lexeme == "&." || next.Lexeme == "::") {
				p.skipNewlines()
				left = p.parsePostfix(left)
				continue
			}
			if p.groupDepth > 0 && continuesExpression(next) {
				p.skipNewlines()
			} else {
				// Otherwise leave newline for list/statement separators.
				break
			}
		}
		if p.atEOF() || p.cur().Kind == syntax.TokenNewline || p.atOp(";") {
			break
		}
		if p.isExpressionStopKeyword() || p.atKw("then") || p.atKw("do") || p.atKw("in") {
			break
		}
		if p.atKw("if") || p.atKw("unless") || p.atKw("while") || p.atKw("until") || p.atKw("rescue") {
			const modifierPrec = 4
			if modifierPrec < minPrec {
				break
			}
			kw := p.advance().Lexeme
			p.skipNewlines()
			rhs := p.parseExpression(modifierPrec)
			if rhs == nil && !p.stopped {
				rhs = p.expectedToken("modifier expression")
			}
			mod := &syntax.Node{Kind: syntax.NodeStatementModifier, Span: p.spanFrom(left.Span.Start), Extra: kw}
			left.Field = "expression"
			mod.AddChild(left)
			if rhs != nil {
				if kw == "rescue" {
					rhs.Field = "handler"
				} else {
					rhs.Field = "condition"
				}
				mod.AddChild(rhs)
			}
			mod.Span = p.spanFrom(left.Span.Start)
			left = mod
			continue
		}
		if p.atOp("?") {
			const ternaryPrec = 15
			if ternaryPrec < minPrec {
				break
			}
			qTok := p.advance()
			p.skipNewlines()
			trueExpr := p.parseExpression(0)
			if trueExpr == nil && !p.stopped {
				trueExpr = p.expectedToken("ternary expression")
			}
			var colonMissing *syntax.Node
			if p.matchOp(":") {
				// ok
			} else {
				colonMissing = p.expectedToken(":")
			}
			p.skipNewlines()
			falseExpr := p.parseExpression(ternaryPrec)
			if falseExpr == nil && !p.stopped {
				falseExpr = p.expectedToken("ternary expression")
			}
			node := &syntax.Node{Kind: syntax.NodeTernaryExpression, Span: p.spanFrom(left.Span.Start)}
			left.Field = "condition"
			node.AddChild(left)
			if trueExpr != nil {
				trueExpr.Field = "consequent"
				node.AddChild(trueExpr)
			}
			if colonMissing != nil {
				colonMissing.Field = "colon"
				node.AddChild(colonMissing)
			}
			if falseExpr != nil {
				falseExpr.Field = "alternate"
				node.AddChild(falseExpr)
			}
			_ = qTok
			node.Span = p.spanFrom(left.Span.Start)
			left = node
			continue
		}
		prec, rightAssoc, kind, opText := infixInfo(p.cur())
		if prec == 0 || prec < minPrec {
			break
		}
		opTok := p.advance()
		p.skipNewlines()
		if kind == syntax.NodeRangeExpression {
			var rhs *syntax.Node
			if p.canStartExpression(p.cur()) && !p.atStatementBoundary() {
				rhs = p.parseExpression(prec)
			}
			node := &syntax.Node{Kind: syntax.NodeRangeExpression, Span: p.spanFrom(left.Span.Start), Extra: opText}
			left.Field = "begin"
			node.AddChild(left)
			if rhs != nil {
				rhs.Field = "end"
				node.AddChild(rhs)
			}
			node.Span = p.spanFrom(left.Span.Start)
			left = node
			continue
		}
		nextMin := prec + 1
		if rightAssoc {
			nextMin = prec
		}
		rhs := p.parseExpression(nextMin)
		if rhs == nil && !p.stopped {
			rhs = p.expectedToken("expression after " + opTok.Lexeme)
		}
		node := &syntax.Node{Kind: kind, Span: p.spanFrom(left.Span.Start), Extra: opText}
		if kind == syntax.NodeAssignment && p.blockDepth > 0 && left.Kind == syntax.NodeVariableReference && len(left.Children) == 0 && p.spanText(left.Span) == "it" {
			node.Flags |= syntax.NodeFlagError
			if !p.hasDiagCovering(left.Span) {
				p.addDiag("syntax/unexpected-token", left.Span, "can't assign to it")
			}
		}
		left.Field = "left"
		node.AddChild(left)
		if rhs != nil {
			rhs.Field = "right"
			node.AddChild(rhs)
		}
		node.Span = p.spanFrom(left.Span.Start)
		left = node
	}
	return left
}

func (p *parser) isExpressionStopKeyword() bool {
	t := p.cur()
	if t.Kind != syntax.TokenKeyword {
		return false
	}
	switch t.Lexeme {
	case "end", "else", "elsif", "when", "ensure":
		return true
	}
	return false
}

func continuesExpression(t syntax.Token) bool {
	if t.Kind == syntax.TokenEOF || t.Kind == syntax.TokenNewline {
		return false
	}
	if t.Kind == syntax.TokenOperator {
		switch t.Lexeme {
		case ".", "&.", "::":
			return true
		}
	}
	prec, _, _, _ := infixInfo(t)
	return prec > 0
}

func infixInfo(t syntax.Token) (prec int, rightAssoc bool, kind syntax.NodeKind, op string) {
	if t.Kind == syntax.TokenKeyword {
		switch t.Lexeme {
		case "and", "or":
			return 5, false, syntax.NodeOperatorExpression, t.Lexeme
		}
		return 0, false, "", ""
	}
	if t.Kind != syntax.TokenOperator {
		return 0, false, "", ""
	}
	switch t.Lexeme {
	case "=", "+=", "-=", "*=", "/=", "%=", "**=", "||=", "&&=", "&=", "|=", "^=", "<<=", ">>=":
		return 10, true, syntax.NodeAssignment, t.Lexeme
	case "..", "...":
		return 20, false, syntax.NodeRangeExpression, t.Lexeme
	case "||":
		return 25, false, syntax.NodeOperatorExpression, t.Lexeme
	case "&&":
		return 30, false, syntax.NodeOperatorExpression, t.Lexeme
	case "<=>", "==", "===", "!=", "=~", "!~", "<", "<=", ">", ">=":
		return 35, false, syntax.NodeOperatorExpression, t.Lexeme
	case "|":
		return 40, false, syntax.NodeOperatorExpression, t.Lexeme
	case "^":
		return 41, false, syntax.NodeOperatorExpression, t.Lexeme
	case "&":
		return 42, false, syntax.NodeOperatorExpression, t.Lexeme
	case "<<", ">>":
		return 45, false, syntax.NodeOperatorExpression, t.Lexeme
	case "+", "-":
		return 50, false, syntax.NodeOperatorExpression, t.Lexeme
	case "*", "/", "%":
		return 60, false, syntax.NodeOperatorExpression, t.Lexeme
	case "**":
		return 80, true, syntax.NodeOperatorExpression, t.Lexeme
	}
	return 0, false, "", ""
}

func (p *parser) parseUnary() *syntax.Node {
	if p.stopped || p.checkCanceled() {
		return nil
	}
	// Beginless range prefix: ..x / ...x
	if (p.atOp("..") || p.atOp("...")) && !p.atOp(":") {
		op := p.advance()
		var rhs *syntax.Node
		if p.canStartExpression(p.cur()) && !p.atStatementBoundary() {
			rhs = p.parseExpression(20)
		}
		node := &syntax.Node{Kind: syntax.NodeRangeExpression, Span: p.spanFrom(op.Span.Start), Extra: op.Lexeme}
		if rhs != nil {
			rhs.Field = "end"
			node.AddChild(rhs)
		} else {
			miss := p.expectedToken("range end")
			miss.Field = "end"
			node.AddChild(miss)
		}
		node.Span = p.spanFrom(op.Span.Start)
		return node
	}
	var ops []syntax.Token
	for !p.stopped {
		if p.atOp("!") || p.atOp("~") || p.atOp("+") || p.atOp("-") || p.atOp("*") || p.atOp("**") || p.atKw("not") {
			ops = append(ops, p.advance())
			continue
		}
		break
	}
	node := p.parsePostfixPrimary()
	if node == nil {
		if len(ops) > 0 {
			miss := p.expectedToken("unary operand")
			node = miss
		} else {
			return nil
		}
	}
	for i := len(ops) - 1; i >= 0; i-- {
		op := ops[i]
		span := syntax.Span{Start: op.Span.Start, End: node.Span.End}
		if span.End < span.Start {
			span.End = span.Start
		}
		un := &syntax.Node{Kind: syntax.NodeUnaryExpression, Span: span, Extra: op.Lexeme}
		node.Field = "operand"
		un.AddChild(node)
		node = un
	}
	return node
}

func (p *parser) parsePostfixPrimary() *syntax.Node {
	if p.groupDepth > 0 {
		p.skipGroupNewlines()
	}
	node := p.parsePrimary()
	if node == nil {
		return nil
	}
	return p.parsePostfix(node)
}

func (p *parser) parsePostfix(left *syntax.Node) *syntax.Node {
	for !p.stopped && !p.checkCanceled() {
		// Allow leading-dot continuation across newlines inside grouped
		// expressions or after an explicit dot already consumed.
		if p.groupDepth > 0 && p.cur().Kind == syntax.TokenNewline {
			n := p.pos
			for n < len(p.sig) && p.sig[n].Kind == syntax.TokenNewline {
				n++
			}
			if n < len(p.sig) && (p.sig[n].Lexeme == "." || p.sig[n].Lexeme == "&." || p.sig[n].Lexeme == "::") {
				p.skipNewlines()
			}
		}
		t := p.cur()
		if p.atOp("(") && p.canCall(left) {
			args := p.parseParenArgs()
			left = p.attachArgs(left, args, "paren")
			continue
		}
		if p.atOp("[") && p.canIndex(left) {
			// Preserve whitespace command-argument distinction: foo [1] is a
			// command call, not indexing, when there is a gap and left is a
			// bare/method callable.
			spaceGap := p.hasSpaceBefore(left.Span.End, t.Span.Start)
			if !(spaceGap && p.canCommandCall(left)) {
				left = p.parseIndex(left)
				continue
			}
		}
		if p.atOp(".") || p.atOp("&.") || p.atOp("::") {
			op := p.advance()
			p.skipNewlines()
			left = p.parseMethodOrConstAccess(left, op)
			continue
		}
		if (p.atKw("do") || p.atOp("{")) && p.canAttachBlock(left) {
			opener := p.advance()
			block := p.parseBlock(opener)
			left = p.attachBlock(left, block)
			continue
		}
		if p.canCommandCall(left) && p.canStartCommandArg(p.cur()) && p.hasSpaceBefore(left.Span.End, p.cur().Span.Start) {
			args := p.parseCommandArgs()
			if args != nil && len(args.Children) > 0 {
				left = p.attachArgs(left, args, "command")
				continue
			}
		}
		break
	}
	return left
}

func (p *parser) parseIndex(receiver *syntax.Node) *syntax.Node {
	start := receiver.Span.Start
	open := p.advance() // [
	p.groupDepth++
	args := &syntax.Node{Kind: syntax.NodeArgumentList}
	p.skipNewlines()
	for !p.atOp("]") && !p.atEOF() && !p.stopped {
		before := p.pos
		item := p.parseArgItem(argCall)
		if item != nil {
			item.Field = "arg"
			args.AddChild(item)
		}
		p.skipNewlines()
		if p.matchOp(",") {
			p.skipNewlines()
			continue
		}
		if p.atOp("]") {
			break
		}
		if p.pos == before {
			p.advance()
		}
		miss := p.expectedToken("comma or ]")
		miss.Field = "separator"
		args.AddChild(miss)
		recStart := p.cur().Span.Start
		for !p.atEOF() && !p.atOp("]") && !p.atOp(",") && !p.stopped {
			p.advance()
		}
		if p.cur().Span.Start > recStart || p.lastEnd > recStart {
			err := p.errorNode(p.spanFrom(recStart), "unexpected token in index arguments")
			err.Field = "error"
			args.AddChild(err)
		}
	}
	if miss := p.expectOp("]", "]"); miss != nil {
		miss.Field = "close"
		args.AddChild(miss)
	}
	p.groupDepth--
	args.Span = p.spanFrom(open.Span.Start)
	node := &syntax.Node{Kind: syntax.NodeIndexExpression, Span: p.spanFrom(start)}
	receiver.Field = "receiver"
	node.AddChild(receiver)
	args.Field = "args"
	node.AddChild(args)
	node.Span = p.spanFrom(start)
	return node
}

func (p *parser) parseMethodOrConstAccess(receiver *syntax.Node, op syntax.Token) *syntax.Node {
	tok := p.cur()
	if !isMethodNameToken(tok) {
		miss := p.expectedToken("method or constant name")
		miss.Field = "callee"
		node := &syntax.Node{Kind: syntax.NodeMethodCall, Span: p.spanFrom(receiver.Span.Start)}
		receiver.Field = "receiver"
		node.AddChild(receiver)
		node.AddChild(miss)
		node.Span = p.spanFrom(receiver.Span.Start)
		return node
	}
	p.advance()
	if op.Lexeme == "::" && tok.Kind == syntax.TokenConstant {
		node := &syntax.Node{Kind: syntax.NodeConstantReference, Span: syntax.Span{Start: receiver.Span.Start, End: tok.Span.End}}
		receiver.Field = "receiver"
		node.AddChild(receiver)
		return node
	}
	kind := syntax.NodeMethodCall
	if op.Lexeme == "&." {
		kind = syntax.NodeSafeNavigationCall
	}
	callee := &syntax.Node{Kind: syntax.NodeMethodName, Span: tok.Span}
	node := &syntax.Node{Kind: kind, Span: syntax.Span{Start: receiver.Span.Start, End: tok.Span.End}}
	receiver.Field = "receiver"
	node.AddChild(receiver)
	callee.Field = "callee"
	node.AddChild(callee)
	return node
}

func isMethodNameToken(t syntax.Token) bool {
	switch t.Kind {
	case syntax.TokenIdentifier, syntax.TokenConstant, syntax.TokenKeyword, syntax.TokenOperator:
		if t.Kind == syntax.TokenOperator {
			switch t.Lexeme {
			case "(", ")", "[", "]", "{", "}", ",", ";":
				return false
			}
		}
		return true
	}
	return false
}

func (p *parser) canCall(left *syntax.Node) bool {
	if left == nil {
		return false
	}
	switch left.Kind {
	case syntax.NodeVariableReference, syntax.NodeConstantReference:
		return len(left.Children) == 0 && p.isBareCallable(left.Span)
	case syntax.NodeMethodCall, syntax.NodeSafeNavigationCall:
		return left.Child("args") == nil && left.Child("callee") != nil
	case syntax.NodeCallExpression, syntax.NodeCommandCall, syntax.NodeRequireCall, syntax.NodeIndexExpression:
		return true
	}
	return false
}

func (p *parser) canIndex(left *syntax.Node) bool {
	if left == nil {
		return false
	}
	switch left.Kind {
	case syntax.NodeErrorNode, syntax.NodeMissingToken, syntax.NodeUnsupportedNode:
		return false
	}
	return true
}

func (p *parser) canAttachBlock(left *syntax.Node) bool {
	if left == nil {
		return false
	}
	switch left.Kind {
	case syntax.NodeVariableReference, syntax.NodeConstantReference:
		return len(left.Children) == 0 && p.isBareCallable(left.Span)
	case syntax.NodeMethodCall, syntax.NodeSafeNavigationCall, syntax.NodeCallExpression, syntax.NodeCommandCall, syntax.NodeRequireCall:
		return true
	}
	return false
}

func (p *parser) canCommandCall(left *syntax.Node) bool {
	if left == nil {
		return false
	}
	switch left.Kind {
	case syntax.NodeVariableReference, syntax.NodeConstantReference:
		return len(left.Children) == 0 && p.isBareCallable(left.Span)
	case syntax.NodeMethodCall, syntax.NodeSafeNavigationCall:
		return left.Child("args") == nil && left.Child("callee") != nil
	}
	return false
}

func (p *parser) isBareCallable(span syntax.Span) bool {
	if span.Start < 0 || span.End > len(p.src) || span.Start >= span.End {
		return false
	}
	s := string(p.src[span.Start:span.End])
	if strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return false
	}
	return r == '_' || unicode.IsLetter(r)
}

func (p *parser) hasSpaceBefore(prevEnd, nextStart int) bool {
	if nextStart <= prevEnd {
		return false
	}
	if prevEnd < 0 {
		prevEnd = 0
	}
	if nextStart > len(p.src) {
		nextStart = len(p.src)
	}
	for i := prevEnd; i < nextStart; i++ {
		switch p.src[i] {
		case ' ', '\t', '\r', '\n', '\v', '\f':
			return true
		}
	}
	return false
}

func (p *parser) spanText(span syntax.Span) string {
	if span.Start < 0 || span.End > len(p.src) || span.Start >= span.End {
		return ""
	}
	return string(p.src[span.Start:span.End])
}

func isRequireName(name string) bool { return name == "require" || name == "require_relative" }

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func (p *parser) parseParenArgs() *syntax.Node {
	open := p.advance() // (
	p.groupDepth++
	args := &syntax.Node{Kind: syntax.NodeArgumentList}
	p.skipNewlines()
	for !p.atOp(")") && !p.atEOF() && !p.stopped {
		if p.checkCanceled() {
			break
		}
		before := p.pos
		item := p.parseArgItem(argCall)
		if item != nil {
			item.Field = "arg"
			args.AddChild(item)
		}
		p.skipNewlines()
		if p.matchOp(",") {
			p.skipNewlines()
			continue
		}
		if p.atOp(")") || p.atEOF() || p.stopped {
			break
		}
		if p.pos == before {
			p.advance()
		}
		miss := p.expectedToken("comma or )")
		miss.Field = "separator"
		args.AddChild(miss)
		recStart := p.cur().Span.Start
		for !p.atEOF() && !p.atOp(")") && !p.atOp(",") && !p.stopped {
			p.advance()
		}
		if p.lastEnd > recStart || p.cur().Span.Start > recStart {
			err := p.errorNode(p.spanFrom(recStart), "unexpected token in argument list")
			err.Field = "error"
			args.AddChild(err)
		}
	}
	if miss := p.expectOp(")", ")"); miss != nil {
		miss.Field = "close"
		args.AddChild(miss)
	}
	p.groupDepth--
	args.Span = p.spanFrom(open.Span.Start)
	return args
}

func (p *parser) parseCommandArgs() *syntax.Node {
	args := &syntax.Node{Kind: syntax.NodeArgumentList}
	start := p.cur().Span.Start
	for !p.atEOF() && !p.stopped && !p.checkCanceled() {
		item := p.parseArgItem(argCommand)
		if item == nil {
			break
		}
		item.Field = "arg"
		args.AddChild(item)
		if p.matchOp(",") {
			p.skipNewlines()
			continue
		}
		break
	}
	if len(args.Children) == 0 {
		args.Span = p.pointSpan()
		return nil
	}
	args.Span = p.spanFrom(start)
	return args
}

func (p *parser) parseArgItem(ctx argContext) *syntax.Node {
	if p.atEOF() || p.stopped || p.checkCanceled() {
		return nil
	}
	start := p.cur().Span.Start
	before := p.pos
	// Splat / double-splat / block argument.
	if p.atOp("**") || p.atOp("*") || p.atOp("&") {
		op := p.advance()
		if op.Lexeme == "&" && p.isAnonymousBlockForwardingNext(ctx) {
			return p.handleAnonBlockForwarding(op.Span)
		}
		operand := p.parseExpression(0)
		if operand == nil && !p.stopped {
			operand = p.expectedToken("argument expression")
		}
		node := &syntax.Node{Kind: syntax.NodeUnaryExpression, Span: p.spanFrom(start), Extra: op.Lexeme}
		if operand != nil {
			operand.Field = "operand"
			node.AddChild(operand)
		}
		node.Span = p.spanFrom(start)
		return node
	}
	// Label / keyword argument syntax (key: value or omitted value).
	if p.isLabelStart() {
		keyTok := p.advance()
		keyNode := p.labelKeyNode(keyTok)
		colon := p.advance()
		if p.labelValueOmitted(ctx) {
			span := syntax.Span{Start: start, End: colon.Span.End}
			return p.handleHashValueOmission(keyNode, span)
		}
		p.skipGroupNewlines()
		val := p.parseExpression(0)
		if val == nil && !p.stopped {
			val = p.expectedToken("hash value")
		}
		pair := &syntax.Node{Kind: syntax.NodeHashPair, Span: p.spanFrom(start)}
		keyNode.Field = "key"
		pair.AddChild(keyNode)
		if val != nil {
			val.Field = "value"
			pair.AddChild(val)
		}
		pair.Span = p.spanFrom(start)
		return pair
	}
	expr := p.parseExpression(0)
	if expr == nil {
		if p.pos == before && !p.atEOF() && !p.stopped {
			tok := p.advance()
			if !p.hasDiagCovering(tok.Span) {
				p.addDiag("syntax/unexpected-token", tok.Span, "unexpected token "+describeToken(tok))
			}
			return p.errorNode(tok.Span, "unexpected token")
		}
		if !p.stopped {
			tok := p.cur()
			if !p.hasDiagCovering(tok.Span) {
				p.addDiag("syntax/unexpected-token", tok.Span, "unexpected token "+describeToken(tok))
			}
			return p.errorNode(tok.Span, "unexpected token")
		}
		return nil
	}
	if p.atOp("=>") {
		p.advance()
		p.skipGroupNewlines()
		val := p.parseExpression(0)
		if val == nil && !p.stopped {
			val = p.expectedToken("hash value")
		}
		pair := &syntax.Node{Kind: syntax.NodeHashPair, Span: p.spanFrom(start)}
		expr.Field = "key"
		pair.AddChild(expr)
		if val != nil {
			val.Field = "value"
			pair.AddChild(val)
		}
		pair.Span = p.spanFrom(start)
		return pair
	}
	return expr
}

func (p *parser) isLabelStart() bool {
	t := p.cur()
	if t.Kind != syntax.TokenIdentifier && t.Kind != syntax.TokenString && t.Kind != syntax.TokenConstant && t.Kind != syntax.TokenKeyword {
		return false
	}
	n := p.peek(1)
	return n.Kind == syntax.TokenOperator && n.Lexeme == ":"
}

func (p *parser) labelKeyNode(tok syntax.Token) *syntax.Node {
	switch tok.Kind {
	case syntax.TokenString:
		return &syntax.Node{Kind: syntax.NodeStringLiteral, Span: tok.Span}
	case syntax.TokenSymbol:
		return &syntax.Node{Kind: syntax.NodeSymbolLiteral, Span: tok.Span}
	case syntax.TokenIdentifier, syntax.TokenConstant, syntax.TokenKeyword:
		return &syntax.Node{Kind: syntax.NodeLiteral, Span: tok.Span, Extra: "label"}
	}
	return &syntax.Node{Kind: syntax.NodeLiteral, Span: tok.Span}
}

func (p *parser) labelValueOmitted(ctx argContext) bool {
	t := p.cur()
	if t.Kind == syntax.TokenEOF {
		return true
	}
	if t.Kind == syntax.TokenNewline {
		return true
	}
	if t.Kind == syntax.TokenOperator {
		switch t.Lexeme {
		case ",", ")", "]", "}", ";":
			return true
		}
	}
	if ctx == argCommand && t.Kind == syntax.TokenKeyword {
		switch t.Lexeme {
		case "if", "unless", "while", "until", "rescue", "do", "end", "then":
			return true
		}
	}
	return false
}

func (p *parser) isAnonymousBlockForwardingNext(ctx argContext) bool {
	t := p.cur()
	if t.Kind == syntax.TokenEOF || t.Kind == syntax.TokenNewline {
		return true
	}
	if t.Kind == syntax.TokenOperator {
		switch t.Lexeme {
		case ",", ")", "]", "}", ";", "|":
			return true
		}
	}
	if (ctx == argCommand || ctx == argCall) && t.Kind == syntax.TokenKeyword {
		switch t.Lexeme {
		case "if", "unless", "while", "until", "rescue", "do", "end", "then":
			return true
		}
	}
	return false
}

func (p *parser) handleAnonBlockForwarding(span syntax.Span) *syntax.Node {
	if node, ok := p.divergentConstruct("anonymous-block-forwarding", span, "anonymous block forwarding"); ok {
		return node
	}
	miss := p.expectedToken("block parameter or block argument")
	return miss
}

func (p *parser) handleHashValueOmission(keyNode *syntax.Node, span syntax.Span) *syntax.Node {
	if node, ok := p.divergentConstruct("hash-value-omission", span, "hash value omission"); ok {
		if keyNode != nil {
			keyNode.Field = "key"
			node.AddChild(keyNode)
		}
		return node
	}
	miss := p.expectedToken("hash value")
	pair := &syntax.Node{Kind: syntax.NodeHashPair, Span: span}
	if keyNode != nil {
		keyNode.Field = "key"
		pair.AddChild(keyNode)
	}
	miss.Field = "value"
	pair.AddChild(miss)
	pair.Span = span
	return pair
}

// divergentConstruct emits the targeted profile diagnostic only when the
// resolved profile is exact/version-sensitive and the construct is in the
// metadata-driven divergent inventory. Unknown/fallback profiles fall back to
// ordinary structural recovery (caller emits expected-token).
func (p *parser) divergentConstruct(construct string, span syntax.Span, label string) (*syntax.Node, bool) {
	dc, ok := p.opts.Profile.Divergent(construct)
	if !ok || !p.opts.Profile.Exact || !p.opts.Profile.VersionSensitive {
		return nil, false
	}
	code := dc.Diagnostic
	if code == "" {
		code = "mruby/unsupported-syntax"
	}
	msg := dc.Description
	if msg == "" {
		msg = fmt.Sprintf("%s is not supported by the %s language profile", label, p.opts.Profile.ID)
	}
	if !p.hasDiagCovering(span) {
		p.addDiag(code, span, msg)
	}
	node := &syntax.Node{
		Kind: syntax.NodeUnsupportedNode, Span: span,
		Flags: syntax.NodeFlagUnsupported, Message: label, Extra: construct,
	}
	return node, true
}

func (p *parser) parseHashLiteral() *syntax.Node {
	open := p.advance() // {
	start := open.Span.Start
	p.groupDepth++
	node := &syntax.Node{Kind: syntax.NodeHashLiteral}
	for !p.atEOF() && !p.stopped && !p.checkCanceled() {
		sawNewline := false
		for p.cur().Kind == syntax.TokenNewline {
			sawNewline = true
			p.advance()
		}
		if p.atOp("}") || p.atEOF() || p.stopped {
			break
		}
		before := p.pos
		itemStart := p.cur().Span.Start
		item := p.parseArgItem(argHash)
		if item == nil {
			if p.pos == before && !p.atEOF() {
				tok := p.advance()
				item = p.unexpectedNode(tok)
			} else {
				break
			}
		}
		switch item.Kind {
		case syntax.NodeHashPair, syntax.NodeUnsupportedNode, syntax.NodeErrorNode:
			// already a pair/unsupported/error node
		case syntax.NodeUnaryExpression:
			if item.Extra != "**" {
				miss := p.expectedToken("=>")
				pair := &syntax.Node{Kind: syntax.NodeHashPair, Span: item.Span}
				item.Field = "key"
				pair.AddChild(item)
				miss.Field = "value"
				pair.AddChild(miss)
				item = pair
			}
		default:
			miss := p.expectedToken("=>")
			pair := &syntax.Node{Kind: syntax.NodeHashPair, Span: p.spanFrom(itemStart)}
			item.Field = "key"
			pair.AddChild(item)
			miss.Field = "value"
			pair.AddChild(miss)
			pair.Span = p.spanFrom(itemStart)
			item = pair
		}
		item.Field = "pair"
		node.AddChild(item)
		for p.cur().Kind == syntax.TokenNewline {
			sawNewline = true
			p.advance()
		}
		if p.matchOp(",") {
			continue
		}
		if p.atOp("}") || p.atEOF() || p.stopped {
			break
		}
		if sawNewline {
			continue
		}
		if p.pos == before {
			p.advance()
		}
		miss := p.expectedToken("comma or }")
		miss.Field = "separator"
		node.AddChild(miss)
		recStart := p.cur().Span.Start
		for !p.atEOF() && !p.atOp("}") && !p.atOp(",") && p.cur().Kind != syntax.TokenNewline && !p.stopped {
			p.advance()
		}
		if p.lastEnd > recStart || p.cur().Span.Start > recStart {
			err := p.errorNode(p.spanFrom(recStart), "unexpected token in hash literal")
			err.Field = "error"
			node.AddChild(err)
		}
	}
	if miss := p.expectOp("}", "}"); miss != nil {
		miss.Field = "close"
		node.AddChild(miss)
	}
	p.groupDepth--
	node.Span = p.spanFrom(start)
	return node
}

func (p *parser) parseArrayLiteral() *syntax.Node {
	open := p.advance() // [
	start := open.Span.Start
	p.groupDepth++
	node := &syntax.Node{Kind: syntax.NodeArrayLiteral}
	for !p.atEOF() && !p.stopped && !p.checkCanceled() {
		sawNewline := false
		for p.cur().Kind == syntax.TokenNewline {
			sawNewline = true
			p.advance()
		}
		if p.atOp("]") || p.atEOF() || p.stopped {
			break
		}
		before := p.pos
		item := p.parseArgItem(argArray)
		if item == nil {
			if p.pos == before && !p.atEOF() {
				tok := p.advance()
				item = p.unexpectedNode(tok)
			} else {
				break
			}
		}
		if item.Kind == syntax.NodeHashPair || item.Kind == syntax.NodeUnsupportedNode {
			// Array shorthand hash element [a: 1] -> wrap pairs in HashLiteral.
			if item.Kind == syntax.NodeHashPair {
				hl := &syntax.Node{Kind: syntax.NodeHashLiteral, Span: item.Span}
				item.Field = "pair"
				hl.AddChild(item)
				item = hl
			}
		}
		item.Field = "element"
		node.AddChild(item)
		for p.cur().Kind == syntax.TokenNewline {
			sawNewline = true
			p.advance()
		}
		if p.matchOp(",") {
			continue
		}
		if p.atOp("]") || p.atEOF() || p.stopped {
			break
		}
		if sawNewline {
			continue
		}
		if p.pos == before {
			p.advance()
		}
		miss := p.expectedToken("comma or ]")
		miss.Field = "separator"
		node.AddChild(miss)
		recStart := p.cur().Span.Start
		for !p.atEOF() && !p.atOp("]") && !p.atOp(",") && p.cur().Kind != syntax.TokenNewline && !p.stopped {
			p.advance()
		}
		if p.lastEnd > recStart || p.cur().Span.Start > recStart {
			err := p.errorNode(p.spanFrom(recStart), "unexpected token in array literal")
			err.Field = "error"
			node.AddChild(err)
		}
	}
	if miss := p.expectOp("]", "]"); miss != nil {
		miss.Field = "close"
		node.AddChild(miss)
	}
	p.groupDepth--
	node.Span = p.spanFrom(start)
	return node
}

func (p *parser) unexpectedNode(tok syntax.Token) *syntax.Node {
	if !p.hasDiagCovering(tok.Span) {
		msg := tok.Message
		if msg == "" {
			msg = "unexpected token " + describeToken(tok)
		}
		p.addDiag("syntax/unexpected-token", tok.Span, msg)
	}
	return p.errorNode(tok.Span, "unexpected token")
}

func (p *parser) parseParenthesized() *syntax.Node {
	open := p.advance() // (
	start := open.Span.Start
	p.groupDepth++
	node := &syntax.Node{Kind: syntax.NodeParenthesizedExpression}
	for !p.atEOF() && !p.stopped && !p.checkCanceled() {
		p.skipSeparators()
		if p.atOp(")") || p.atEOF() || p.stopped {
			break
		}
		before := p.pos
		item := p.parseExpression(0)
		if item == nil {
			if p.pos == before && !p.atEOF() {
				tok := p.advance()
				item = p.unexpectedNode(tok)
			} else {
				break
			}
		}
		item.Field = "expression"
		node.AddChild(item)
		if p.matchOp(",") {
			continue
		}
		p.skipSeparators()
		if p.atOp(")") || p.atEOF() || p.stopped {
			break
		}
		if p.pos == before {
			p.advance()
		}
		// Remaining tokens on this statement inside parens: recover once.
		err := p.recoverParenRemainder()
		if err != nil {
			err.Field = "error"
			node.AddChild(err)
		}
	}
	if miss := p.expectOp(")", ")"); miss != nil {
		miss.Field = "close"
		node.AddChild(miss)
	}
	p.groupDepth--
	node.Span = p.spanFrom(start)
	return node
}

func (p *parser) recoverParenRemainder() *syntax.Node {
	if p.atOp(")") || p.atEOF() {
		return nil
	}
	tok := p.cur()
	start := tok.Span.Start
	if !p.hasDiagCovering(tok.Span) {
		p.addDiag("syntax/unexpected-token", tok.Span, "unexpected token "+describeToken(tok))
	}
	for !p.atEOF() && !p.atOp(")") && !p.atOp(";") && p.cur().Kind != syntax.TokenNewline && !p.stopped {
		p.advance()
	}
	span := p.spanFrom(start)
	p.suppressStart, p.suppressEnd = span.Start, span.End
	return p.errorNode(span, "unexpected token")
}

func (p *parser) parseLambda() *syntax.Node {
	start := p.advance().Span.Start // ->
	node := &syntax.Node{Kind: syntax.NodeLambda}
	if p.atOp("(") {
		params := p.parseParamsParen()
		params.Field = "params"
		node.AddChild(params)
	} else if p.canStartParam() && !p.atOp("{") && !p.atKw("do") {
		params := p.parseParamsBare(func() bool {
			return p.atEOF() || p.atOp("{") || p.atKw("do") || p.stopped
		})
		params.Field = "params"
		node.AddChild(params)
	}
	if p.atOp("{") || p.atKw("do") {
		opener := p.advance()
		block := p.parseBlock(opener)
		block.Field = "block"
		node.AddChild(block)
	} else {
		miss := p.expectedToken("lambda block")
		miss.Field = "block"
		node.AddChild(miss)
	}
	node.Span = p.spanFrom(start)
	return node
}

func (p *parser) parseBlock(opener syntax.Token) *syntax.Node {
	brace := opener.Kind == syntax.TokenOperator && opener.Lexeme == "{"
	kind := syntax.NodeDoBlock
	if brace {
		kind = syntax.NodeBlock
	}
	start := opener.Span.Start
	node := &syntax.Node{Kind: kind}
	p.blockDepth++
	defer func() { p.blockDepth-- }()
	if p.atOp("||") {
		tok := p.advance()
		params := &syntax.Node{Kind: syntax.NodeParameterList, Span: tok.Span}
		params.Field = "params"
		node.AddChild(params)
	} else if p.atOp("|") {
		params := p.parseBlockParams()
		params.Field = "params"
		node.AddChild(params)
	}
	p.skipSeparators()
	if brace {
		body := p.parseBodyNode(p.cur().Span.Start, func() bool {
			return p.atOp("}") || p.atEOF() || p.stopped
		})
		body.Field = "body"
		node.AddChild(body)
		if miss := p.expectOp("}", "}"); miss != nil {
			miss.Field = "end"
			node.AddChild(miss)
		}
	} else {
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
	}
	node.Span = p.spanFrom(start)
	return node
}

func (p *parser) parseParamsParen() *syntax.Node {
	open := p.advance() // (
	start := open.Span.Start
	p.groupDepth++
	list := &syntax.Node{Kind: syntax.NodeParameterList}
	p.skipNewlines()
	for !p.atOp(")") && !p.atEOF() && !p.stopped && !p.checkCanceled() {
		if p.isStatementStartKeyword() {
			// A statement keyword here almost certainly indicates a missing
			// ')' before the method body; stop parameter recovery instead of
			// cascading through the body.
			break
		}
		before := p.pos
		item := p.parseParamItem(paramParen)
		if item != nil {
			item.Field = "param"
			list.AddChild(item)
		}
		if p.pos == before && !p.atOp(")") && !p.atEOF() && !p.stopped {
			tok := p.advance()
			err := p.unexpectedNode(tok)
			err.Field = "error"
			list.AddChild(err)
		}
		p.skipNewlines()
		if p.matchOp(",") {
			p.skipNewlines()
			continue
		}
		if p.atOp(")") || p.atEOF() || p.stopped {
			break
		}
		miss := p.expectedToken("comma or )")
		miss.Field = "separator"
		list.AddChild(miss)
		if p.pos == before {
			p.advance()
		}
	}
	if miss := p.expectOp(")", ")"); miss != nil {
		miss.Field = "close"
		list.AddChild(miss)
	}
	p.groupDepth--
	list.Span = p.spanFrom(start)
	return list
}

func (p *parser) parseParamsBare(stop func() bool) *syntax.Node {
	start := p.cur().Span.Start
	list := &syntax.Node{Kind: syntax.NodeParameterList}
	for !p.atEOF() && !p.stopped && !stop() {
		if p.checkCanceled() {
			break
		}
		before := p.pos
		item := p.parseParamItem(paramBare)
		if item != nil {
			item.Field = "param"
			list.AddChild(item)
		}
		if p.pos == before && !stop() && !p.atEOF() {
			tok := p.advance()
			err := p.unexpectedNode(tok)
			err.Field = "error"
			list.AddChild(err)
		}
		if p.matchOp(",") {
			p.skipNewlines()
			continue
		}
		if !stop() {
			miss := p.expectedToken("comma between parameters")
			miss.Field = "separator"
			list.AddChild(miss)
		}
		break
	}
	if len(list.Children) == 0 {
		list.Span = syntax.Span{Start: start, End: start}
	} else {
		list.Span = p.spanFrom(start)
	}
	return list
}

func (p *parser) parseBlockParams() *syntax.Node {
	open := p.advance() // |
	start := open.Span.Start
	list := &syntax.Node{Kind: syntax.NodeParameterList}
	p.groupDepth++
	for !p.atOp("|") && !p.atEOF() && !p.stopped && !p.checkCanceled() {
		p.skipNewlines()
		if p.atOp("|") || p.atEOF() || p.stopped {
			break
		}
		if p.atOp(";") {
			p.advance()
			p.parseBlockLocals(list)
			break
		}
		before := p.pos
		item := p.parseParamItem(paramBlock)
		if item != nil {
			item.Field = "param"
			list.AddChild(item)
		}
		if p.pos == before && !p.atOp("|") && !p.atOp(";") && !p.atEOF() {
			tok := p.advance()
			err := p.unexpectedNode(tok)
			err.Field = "error"
			list.AddChild(err)
		}
		p.skipNewlines()
		if p.matchOp(",") {
			continue
		}
		if p.matchOp(";") {
			p.parseBlockLocals(list)
			break
		}
		if p.atOp("|") || p.atEOF() || p.stopped {
			break
		}
		miss := p.expectedToken("comma or |")
		miss.Field = "separator"
		list.AddChild(miss)
		if p.pos == before {
			p.advance()
		}
	}
	if miss := p.expectOp("|", "|"); miss != nil {
		miss.Field = "close"
		list.AddChild(miss)
	}
	p.groupDepth--
	list.Span = p.spanFrom(start)
	return list
}

func (p *parser) parseBlockLocals(list *syntax.Node) {
	for !p.atEOF() && !p.stopped && !p.checkCanceled() {
		p.skipNewlines()
		if p.atOp("|") || p.atEOF() {
			break
		}
		if !isParamNameToken(p.cur()) {
			break
		}
		tok := p.advance()
		name := &syntax.Node{Kind: syntax.NodeVariableReference, Span: tok.Span}
		param := &syntax.Node{Kind: syntax.NodeParameter, Span: tok.Span, Extra: "block-local"}
		name.Field = "name"
		param.AddChild(name)
		param.Field = "param"
		list.AddChild(param)
		if !p.matchOp(",") {
			break
		}
	}
}

func isParamNameToken(t syntax.Token) bool {
	return t.Kind == syntax.TokenIdentifier || t.Kind == syntax.TokenConstant
}
func (p *parser) isStatementStartKeyword() bool {
	t := p.cur()
	if t.Kind != syntax.TokenKeyword {
		return false
	}
	switch t.Lexeme {
	case "if", "unless", "while", "until", "for", "case", "begin", "def", "class", "module", "return", "break", "next", "alias", "undef":
		return true
	}
	return false
}

func (p *parser) canStartParam() bool {
	t := p.cur()
	if isParamNameToken(t) {
		return true
	}
	if t.Kind == syntax.TokenOperator {
		switch t.Lexeme {
		case "*", "**", "&", "...", "(":
			return true
		}
	}
	return false
}

func (p *parser) parseParamItem(ctx paramContext) *syntax.Node {
	if p.atEOF() || p.stopped || p.checkCanceled() {
		return nil
	}
	start := p.cur().Span.Start
	// Destructured parameter list: (a, b)
	if p.atOp("(") {
		open := p.advance()
		p.groupDepth++
		nested := &syntax.Node{Kind: syntax.NodeParameterList}
		p.skipNewlines()
		for !p.atOp(")") && !p.atEOF() && !p.stopped {
			before := p.pos
			item := p.parseParamItem(paramParen)
			if item != nil {
				item.Field = "param"
				nested.AddChild(item)
			}
			if p.pos == before && !p.atOp(")") && !p.atEOF() {
				tok := p.advance()
				err := p.unexpectedNode(tok)
				err.Field = "error"
				nested.AddChild(err)
			}
			p.skipNewlines()
			if p.matchOp(",") {
				p.skipNewlines()
				continue
			}
			if p.atOp(")") || p.atEOF() {
				break
			}
			miss := p.expectedToken("comma or )")
			miss.Field = "separator"
			nested.AddChild(miss)
			if p.pos == before {
				p.advance()
			}
		}
		if miss := p.expectOp(")", ")"); miss != nil {
			miss.Field = "close"
			nested.AddChild(miss)
		}
		p.groupDepth--
		nested.Span = p.spanFrom(open.Span.Start)
		param := &syntax.Node{Kind: syntax.NodeParameter, Span: p.spanFrom(start), Extra: "destructured"}
		nested.Field = "params"
		param.AddChild(nested)
		param.Span = p.spanFrom(start)
		return param
	}
	if p.atOp("...") {
		tok := p.advance()
		return &syntax.Node{Kind: syntax.NodeParameter, Span: tok.Span, Extra: "forward"}
	}
	if p.atOp("*") || p.atOp("**") {
		op := p.advance()
		extra := "rest"
		if op.Lexeme == "**" {
			extra = "keyword-rest"
		}
		if isParamNameToken(p.cur()) {
			tok := p.advance()
			name := &syntax.Node{Kind: syntax.NodeVariableReference, Span: tok.Span}
			param := &syntax.Node{Kind: syntax.NodeParameter, Span: p.spanFrom(start), Extra: extra}
			name.Field = "name"
			param.AddChild(name)
			param.Span = p.spanFrom(start)
			return param
		}
		return &syntax.Node{Kind: syntax.NodeParameter, Span: op.Span, Extra: "anonymous-" + extra}
	}
	if p.atOp("&") {
		op := p.advance()
		if isParamNameToken(p.cur()) {
			tok := p.advance()
			name := &syntax.Node{Kind: syntax.NodeVariableReference, Span: tok.Span}
			param := &syntax.Node{Kind: syntax.NodeParameter, Span: p.spanFrom(start), Extra: "block"}
			name.Field = "name"
			param.AddChild(name)
			param.Span = p.spanFrom(start)
			return param
		}
		if p.isAnonymousBlockForwardingNext(argCall) {
			return p.handleAnonBlockForwarding(op.Span)
		}
		if !p.hasDiagCovering(op.Span) {
			p.addDiag("syntax/expected-token", p.pointSpan(), "expected block parameter name")
		}
		miss := p.missingNode(p.pointSpan(), "expected block parameter name")
		return miss
	}
	if isParamNameToken(p.cur()) {
		tok := p.advance()
		if ctx == paramBlock && tok.Lexeme == "it" {
			if !p.hasDiagCovering(tok.Span) {
				p.addDiag("syntax/unexpected-token", tok.Span, "formal argument cannot be it")
			}
			return p.errorNode(tok.Span, "formal argument cannot be it")
		}
		name := &syntax.Node{Kind: syntax.NodeVariableReference, Span: tok.Span}
		param := &syntax.Node{Kind: syntax.NodeParameter, Span: tok.Span, Extra: "required"}
		name.Field = "name"
		param.AddChild(name)
		if p.matchOp("=") {
			p.skipNewlines()
			val := p.parseExpression(0)
			if val == nil && !p.stopped {
				val = p.expectedToken("default parameter value")
			}
			param.Extra = "optional"
			if val != nil {
				val.Field = "default"
				param.AddChild(val)
			}
			param.Span = p.spanFrom(start)
			return param
		}
		if p.atOp(":") {
			p.advance()
			param.Extra = "keyword"
			if p.paramDefaultPresent(ctx) {
				val := p.parseExpression(0)
				if val != nil {
					val.Field = "default"
					param.AddChild(val)
					param.Extra = "keyword-optional"
				}
			}
			param.Span = p.spanFrom(start)
			return param
		}
		param.Span = p.spanFrom(start)
		return param
	}
	return nil
}

func (p *parser) paramDefaultPresent(ctx paramContext) bool {
	t := p.cur()
	if t.Kind == syntax.TokenEOF || t.Kind == syntax.TokenNewline {
		return false
	}
	if t.Kind == syntax.TokenOperator {
		switch t.Lexeme {
		case ",", ")", "]", "}", ";", "|":
			return false
		}
	}
	return true
}

func (p *parser) parsePrimary() *syntax.Node {
	if p.stopped || p.checkCanceled() {
		return nil
	}
	t := p.cur()
	switch t.Kind {
	case syntax.TokenInteger, syntax.TokenFloat:
		p.advance()
		return &syntax.Node{Kind: syntax.NodeNumericLiteral, Span: t.Span}
	case syntax.TokenString:
		p.advance()
		return &syntax.Node{Kind: syntax.NodeStringLiteral, Span: t.Span}
	case syntax.TokenCharacter:
		p.advance()
		return &syntax.Node{Kind: syntax.NodeLiteral, Span: t.Span, Extra: "character"}
	case syntax.TokenSymbol:
		p.advance()
		return &syntax.Node{Kind: syntax.NodeSymbolLiteral, Span: t.Span}
	case syntax.TokenRegexp:
		p.advance()
		return &syntax.Node{Kind: syntax.NodeRegexpLiteral, Span: t.Span}
	case syntax.TokenPercentLiteral:
		p.advance()
		return &syntax.Node{Kind: syntax.NodePercentLiteral, Span: t.Span}
	case syntax.TokenHeredoc:
		p.advance()
		return &syntax.Node{Kind: syntax.NodeHeredocLiteral, Span: t.Span}
	case syntax.TokenIdentifier:
		p.advance()
		return &syntax.Node{Kind: syntax.NodeVariableReference, Span: t.Span}
	case syntax.TokenConstant:
		p.advance()
		return &syntax.Node{Kind: syntax.NodeConstantReference, Span: t.Span}
	case syntax.TokenIVar, syntax.TokenCVar, syntax.TokenGVar:
		p.advance()
		return &syntax.Node{Kind: syntax.NodeVariableReference, Span: t.Span}
	case syntax.TokenError, syntax.TokenInvalidLiteral:
		p.advance()
		msg := t.Message
		if msg == "" {
			msg = "unexpected token"
		}
		if !p.hasDiagCovering(t.Span) {
			code := "syntax/unexpected-token"
			if t.Kind == syntax.TokenInvalidLiteral {
				code = "syntax/invalid-literal"
			}
			p.addDiag(code, t.Span, msg)
		}
		p.suppressStart, p.suppressEnd = t.Span.Start, t.Span.End
		return p.errorNode(t.Span, msg)
	case syntax.TokenEOF:
		miss := p.expectedToken("expression")
		return miss
	case syntax.TokenKeyword:
		return p.parsePrimaryKeyword(t)
	case syntax.TokenOperator:
		switch t.Lexeme {
		case "(":
			return p.parseParenthesized()
		case "[":
			return p.parseArrayLiteral()
		case "{":
			return p.parseHashLiteral()
		case "->":
			return p.parseLambda()
		case "::":
			return p.parseLeadingConstPath()
		}
	}
	// Unexpected token: consume once, record unexpected-token unless it is a
	// lexical error that already has a diagnostic, and return explicit error.
	p.advance()
	return p.unexpectedNode(t)
}

func (p *parser) parsePrimaryKeyword(t syntax.Token) *syntax.Node {
	switch t.Lexeme {
	case "self":
		p.advance()
		return &syntax.Node{Kind: syntax.NodeVariableReference, Span: t.Span}
	case "true", "false":
		p.advance()
		return &syntax.Node{Kind: syntax.NodeLiteral, Span: t.Span, Extra: "boolean"}
	case "nil":
		p.advance()
		return &syntax.Node{Kind: syntax.NodeLiteral, Span: t.Span, Extra: "nil"}
	case "__FILE__", "__LINE__", "__ENCODING__":
		p.advance()
		return &syntax.Node{Kind: syntax.NodeLiteral, Span: t.Span, Extra: strings.ToLower(t.Lexeme)}
	case "super":
		p.advance()
		return p.parseSuper(t)
	case "yield":
		p.advance()
		return p.parseYield(t)
	case "defined?":
		p.advance()
		node := &syntax.Node{Kind: syntax.NodeDefinedExpression}
		if p.atOp("(") {
			p.groupDepth++
			p.advance()
			p.skipNewlines()
			expr := p.parseExpression(0)
			if expr != nil {
				expr.Field = "expression"
				node.AddChild(expr)
			}
			if miss := p.expectOp(")", ")"); miss != nil {
				miss.Field = "close"
				node.AddChild(miss)
			}
			p.groupDepth--
		} else {
			expr := p.parseUnary()
			if expr != nil {
				expr.Field = "expression"
				node.AddChild(expr)
			} else if !p.stopped {
				miss := p.expectedToken("expression")
				miss.Field = "expression"
				node.AddChild(miss)
			}
		}
		node.Span = p.spanFrom(t.Span.Start)
		return node
	case "return":
		p.advance()
		return p.parseKeywordJump(syntax.NodeReturnStatement, t)
	case "break":
		p.advance()
		return p.parseKeywordJump(syntax.NodeBreakStatement, t)
	case "next":
		p.advance()
		return p.parseKeywordJump(syntax.NodeNextStatement, t)
	case "redo":
		p.advance()
		return &syntax.Node{Kind: syntax.NodeRedoStatement, Span: t.Span}
	case "retry":
		p.advance()
		return &syntax.Node{Kind: syntax.NodeRetryStatement, Span: t.Span}
	case "if":
		return p.parseConditional("if", syntax.NodeIfExpression)
	case "unless":
		return p.parseConditional("unless", syntax.NodeUnlessExpression)
	case "while":
		return p.parseWhileUntil("while", syntax.NodeWhileLoop)
	case "until":
		return p.parseWhileUntil("until", syntax.NodeUntilLoop)
	case "for":
		return p.parseFor()
	case "case":
		return p.parseCase()
	case "begin":
		return p.parseBeginRescue()
	case "class":
		return p.parseClass()
	case "module":
		return p.parseModule()
	case "def":
		return p.parseDef()
	case "alias":
		return p.parseAlias()
	case "undef":
		return p.parseUndef()
	case "BEGIN", "END":
		p.advance()
		if p.atOp("{") {
			opener := p.advance()
			block := p.parseBlock(opener)
			node := &syntax.Node{Kind: syntax.NodeCallExpression, Span: p.spanFrom(t.Span.Start), Extra: t.Lexeme}
			block.Field = "block"
			node.AddChild(block)
			node.Span = p.spanFrom(t.Span.Start)
			return node
		}
		miss := p.expectedToken("{")
		node := &syntax.Node{Kind: syntax.NodeCallExpression, Span: t.Span, Extra: t.Lexeme}
		miss.Field = "block"
		node.AddChild(miss)
		return node
	}
	// `not` is consumed as a prefix operator; reaching here means it was not
	// handled (e.g. keyword used as expression start in an odd position).
	if t.Lexeme == "not" {
		p.advance()
		operand := p.parseUnary()
		node := &syntax.Node{Kind: syntax.NodeUnaryExpression, Span: p.spanFrom(t.Span.Start), Extra: "not"}
		if operand != nil {
			operand.Field = "operand"
			node.AddChild(operand)
		}
		node.Span = p.spanFrom(t.Span.Start)
		return node
	}
	p.advance()
	return p.unexpectedNode(t)
}

func (p *parser) parseLeadingConstPath() *syntax.Node {
	start := p.advance().Span.Start // ::
	t := p.cur()
	if t.Kind != syntax.TokenConstant && t.Kind != syntax.TokenIdentifier {
		miss := p.expectedToken("constant name")
		miss.Field = "name"
		node := &syntax.Node{Kind: syntax.NodeConstantReference, Span: p.spanFrom(start)}
		node.AddChild(miss)
		return node
	}
	p.advance()
	node := &syntax.Node{Kind: syntax.NodeConstantReference, Span: syntax.Span{Start: start, End: t.Span.End}}
	for p.atOp("::") {
		p.advance()
		nt := p.cur()
		if nt.Kind != syntax.TokenConstant && nt.Kind != syntax.TokenIdentifier {
			break
		}
		p.advance()
		node.Span.End = nt.Span.End
	}
	return node
}

// --- call attachment / require facts ---

func (p *parser) attachArgs(left *syntax.Node, args *syntax.Node, style string) *syntax.Node {
	if left.Kind == syntax.NodeMethodCall || left.Kind == syntax.NodeSafeNavigationCall {
		if left.Child("args") == nil && left.Child("callee") != nil {
			args.Field = "args"
			left.AddChild(args)
			if args.Span.End > left.Span.End {
				left.Span.End = args.Span.End
			}
			name := p.spanText(left.Child("callee").Span)
			if isRequireName(name) {
				left.Kind = syntax.NodeRequireCall
				p.recordRequireCall(name, left.Child("receiver"), args, left.Span)
			}
			return left
		}
	}
	if (left.Kind == syntax.NodeVariableReference || left.Kind == syntax.NodeConstantReference) && len(left.Children) == 0 && p.isBareCallable(left.Span) {
		name := p.spanText(left.Span)
		callee := &syntax.Node{Kind: syntax.NodeMethodName, Span: left.Span}
		kind := syntax.NodeCallExpression
		if style == "command" {
			kind = syntax.NodeCommandCall
		}
		if isRequireName(name) {
			kind = syntax.NodeRequireCall
		}
		node := &syntax.Node{Kind: kind, Span: syntax.Span{Start: left.Span.Start, End: maxInt(left.Span.End, args.Span.End)}}
		callee.Field = "callee"
		node.AddChild(callee)
		args.Field = "args"
		node.AddChild(args)
		if isRequireName(name) {
			p.recordRequireCall(name, nil, args, node.Span)
		}
		return node
	}
	// Fallback: calling the result of another expression (e.g. f(1)(2)).
	node := &syntax.Node{Kind: syntax.NodeCallExpression, Span: syntax.Span{Start: left.Span.Start, End: maxInt(left.Span.End, args.Span.End)}}
	left.Field = "callee"
	node.AddChild(left)
	args.Field = "args"
	node.AddChild(args)
	return node
}

func (p *parser) attachBlock(left *syntax.Node, block *syntax.Node) *syntax.Node {
	switch left.Kind {
	case syntax.NodeCallExpression, syntax.NodeCommandCall, syntax.NodeRequireCall, syntax.NodeMethodCall, syntax.NodeSafeNavigationCall:
		block.Field = "block"
		left.AddChild(block)
		if block.Span.End > left.Span.End {
			left.Span.End = block.Span.End
		}
		return left
	}
	call := &syntax.Node{Kind: syntax.NodeCallExpression, Span: syntax.Span{Start: left.Span.Start, End: block.Span.End}}
	if (left.Kind == syntax.NodeVariableReference || left.Kind == syntax.NodeConstantReference) && p.isBareCallable(left.Span) {
		callee := &syntax.Node{Kind: syntax.NodeMethodName, Span: left.Span}
		callee.Field = "callee"
		call.AddChild(callee)
	} else {
		left.Field = "callee"
		call.AddChild(left)
	}
	block.Field = "block"
	call.AddChild(block)
	return call
}

func (p *parser) recordRequireCall(callee string, receiver *syntax.Node, args *syntax.Node, span syntax.Span) {
	fact := RequireCall{Callee: callee, ArgCount: 0, FirstArgKind: "missing", Span: span}
	if receiver != nil {
		fact.HasReceiver = true
		fact.Receiver = p.spanText(receiver.Span)
	}
	if args != nil {
		for _, c := range args.Children {
			if c.Field != "arg" {
				continue
			}
			fact.ArgCount++
			if fact.ArgCount == 1 {
				fact.FirstArgSpan = c.Span
				if c.Kind == syntax.NodeStringLiteral {
					if val, ok := decodeRubyString(p.spanText(c.Span)); ok {
						fact.FirstArgKind = "literal"
						fact.FirstArgValue = val
						continue
					}
				}
				fact.FirstArgKind = "dynamic"
			}
		}
	}
	p.requireCalls = append(p.requireCalls, fact)
}

func decodeRubyString(lex string) (string, bool) {
	if len(lex) < 2 {
		return "", false
	}
	q := lex[0]
	if (q != '\'' && q != '"' && q != '`') || lex[len(lex)-1] != q {
		return "", false
	}
	inner := lex[1 : len(lex)-1]
	if strings.Contains(inner, "#{") {
		return "", false // interpolation: dynamic, not a static literal value
	}
	var b strings.Builder
	for i := 0; i < len(inner); i++ {
		c := inner[i]
		if c != '\\' {
			b.WriteByte(c)
			continue
		}
		if i+1 >= len(inner) {
			return "", false
		}
		i++
		esc := inner[i]
		if q == '\'' {
			if esc == '\\' || esc == '\'' {
				b.WriteByte(esc)
			} else {
				b.WriteByte('\\')
				b.WriteByte(esc)
			}
			continue
		}
		switch esc {
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		case 'r':
			b.WriteByte('\r')
		case '\\':
			b.WriteByte('\\')
		case '"':
			b.WriteByte('"')
		case '\'':
			b.WriteByte('\'')
		case '#':
			b.WriteByte('#')
		default:
			b.WriteByte('\\')
			b.WriteByte(esc)
		}
	}
	return b.String(), true
}

// canStartExpression reports whether t can begin a primary expression.
func (p *parser) canStartExpression(t syntax.Token) bool {
	switch t.Kind {
	case syntax.TokenInteger, syntax.TokenFloat, syntax.TokenString, syntax.TokenCharacter, syntax.TokenSymbol,
		syntax.TokenRegexp, syntax.TokenPercentLiteral, syntax.TokenHeredoc,
		syntax.TokenIdentifier, syntax.TokenConstant, syntax.TokenIVar, syntax.TokenCVar, syntax.TokenGVar:
		return true
	case syntax.TokenKeyword:
		switch t.Lexeme {
		case "self", "true", "false", "nil", "super", "yield", "defined?", "__FILE__", "__LINE__", "__ENCODING__",
			"not", "if", "unless", "case", "begin", "while", "until", "for", "class", "module", "def", "return", "break", "next", "redo", "retry":
			return true
		}
		return false
	case syntax.TokenOperator:
		switch t.Lexeme {
		case "(", "[", "{", "->", "::", "!", "~", "..", "...":
			return true
		}
	}
	return false
}

func (p *parser) canStartCommandArg(t syntax.Token) bool {
	switch t.Kind {
	case syntax.TokenInteger, syntax.TokenFloat, syntax.TokenString, syntax.TokenCharacter, syntax.TokenSymbol,
		syntax.TokenRegexp, syntax.TokenPercentLiteral, syntax.TokenHeredoc,
		syntax.TokenIdentifier, syntax.TokenConstant, syntax.TokenIVar, syntax.TokenCVar, syntax.TokenGVar:
		return true
	case syntax.TokenKeyword:
		switch t.Lexeme {
		case "self", "true", "false", "nil", "super", "yield", "defined?", "__FILE__", "__LINE__", "__ENCODING__", "not":
			return true
		}
		return false
	case syntax.TokenOperator:
		switch t.Lexeme {
		case "->", "::", "(", "[", "{":
			return true
		}
	}
	return false
}
