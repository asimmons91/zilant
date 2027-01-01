package typecheck

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/parser"
	"github.com/asimmons91/zilant/internal/rbstypes"
	"github.com/asimmons91/zilant/internal/syntax"
)

const DefaultMaxTypeDiagnostics = 100

type CheckOptions struct {
	Path           string
	SyntaxProfile  syntax.Profile
	Severity       diag.Severity
	MaxDiagnostics int
}

// Check parses a Ruby file and runs the conservative local checker against env.
func Check(ctx context.Context, env *Environment, content []byte, opts CheckOptions) ([]diag.Diagnostic, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if env == nil {
		return nil, fmt.Errorf("typecheck: nil environment")
	}
	if env.LimitExceeded() {
		// Partial capped environments must not emit checking false positives.
		return nil, nil
	}
	if opts.Severity == "" {
		opts.Severity = diag.SeverityError
	}
	if opts.MaxDiagnostics <= 0 {
		opts.MaxDiagnostics = DefaultMaxTypeDiagnostics
	}
	res, err := parser.Parse(ctx, content, parser.Options{Profile: opts.SyntaxProfile})
	if err != nil {
		return nil, err
	}
	if !res.FullyParsed || res.Program == nil || res.Program.Root == nil {
		return nil, nil
	}
	c := &checker{
		ctx: ctx, env: env, res: res, src: content, path: opts.Path,
		severity: opts.Severity, maxDiag: opts.MaxDiagnostics, seen: map[string]bool{},
		locals: map[string]rbstypes.Type{}, declared: map[string]rbstypes.Type{},
	}
	c.visitRoot(res.Program.Root)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.diags = diag.Normalize(c.diags)
	return c.diags, nil
}

type checker struct {
	ctx      context.Context
	env      *Environment
	res      *parser.Result
	src      []byte
	path     string
	severity diag.Severity
	maxDiag  int
	diags    []diag.Diagnostic
	seen     map[string]bool

	owner       string
	singleton   bool
	selfType    rbstypes.Type
	locals      map[string]rbstypes.Type
	declared    map[string]rbstypes.Type
	methodSig   *rbstypes.Method
	methodID    string
	returnExp   *rbstypes.Type
	blockReturn *rbstypes.Type
	blockCode   string
	inMethod    bool
	inLambda    bool
}

func (c *checker) addDiag(code, msg string, span syntax.Span) {
	if len(c.diags) >= c.maxDiag {
		return
	}
	r := c.res.Range(span)
	key := code + "|" + msg + fmt.Sprintf("|%d:%d:%d:%d", r.Start.Line, r.Start.Column, r.End.Line, r.End.Column)
	if c.seen[key] {
		return
	}
	c.seen[key] = true
	c.diags = append(c.diags, diag.Diagnostic{
		Path: c.path, Range: r, Severity: c.severity, Code: code, Message: msg, Provider: "types",
	})
}

func (c *checker) ivarIsSingleton() bool {
	return c.singleton || c.selfType.Kind == rbstypes.Singleton
}

func (c *checker) visitRoot(root *syntax.Node) {
	if root == nil || c.ctx.Err() != nil {
		return
	}
	switch root.Kind {
	case syntax.NodeComment, syntax.NodeTrivia, syntax.NodeToken, syntax.NodeErrorNode,
		syntax.NodeUnsupportedNode, syntax.NodeMissingToken:
		return
	case syntax.NodeProgram, syntax.NodeBody, syntax.NodeStatementList:
		if root.Kind == syntax.NodeBody {
			if list := root.Child("statements"); list != nil {
				c.visitRoot(list)
				return
			}
		}
		for _, ch := range root.Children {
			if ch == nil {
				continue
			}
			switch ch.Kind {
			case syntax.NodeComment, syntax.NodeTrivia, syntax.NodeToken:
				continue
			case syntax.NodeStatementList, syntax.NodeBody, syntax.NodeProgram:
				c.visitRoot(ch)
			default:
				c.visitRootExecutable(ch)
			}
		}
		return
	default:
		c.visitRootExecutable(root)
	}
}

func (c *checker) visitRootExecutable(n *syntax.Node) {
	if n == nil || c.ctx.Err() != nil {
		return
	}
	_ = c.visitStatementFlow(n)
}

func (c *checker) visitClass(n *syntax.Node, _ bool) {
	if n.Extra == "singleton" {
		owner := c.owner
		if recv := n.Child("receiver"); recv != nil {
			t := strings.TrimSpace(nodeText(c.src, recv))
			if t != "" && t != "self" {
				if p, ok := c.resolveExplicitReceiver(recv); ok {
					owner = p
				} else {
					owner = ""
				}
			}
		}
		savedOwner, savedSingle, savedSelf := c.owner, c.singleton, c.selfType
		savedLocals, savedDeclared := c.locals, c.declared
		c.owner, c.singleton = owner, true
		c.locals = map[string]rbstypes.Type{}
		c.declared = map[string]rbstypes.Type{}
		if owner != "" {
			c.selfType = rbstypes.Type{Kind: rbstypes.Singleton, Name: owner}
		} else {
			c.selfType = rbstypes.UnknownType()
		}
		if body := n.Child("body"); body != nil {
			c.visitRoot(body)
		}
		c.visitSiblingClauses(n)
		c.owner, c.singleton, c.selfType = savedOwner, savedSingle, savedSelf
		c.locals, c.declared = savedLocals, savedDeclared
		return
	}
	rawName := strings.TrimSpace(nodeText(c.src, n.Child("name")))
	nameAbs := strings.HasPrefix(rawName, "::")
	name := strings.TrimPrefix(rawName, "::")
	if name == "" || strings.ContainsAny(name, " \t\r\n") {
		return
	}
	full := name
	if !nameAbs && c.owner != "" && !strings.Contains(name, "::") {
		full = c.owner + "::" + name
	}
	savedOwner, savedSingle, savedSelf := c.owner, c.singleton, c.selfType
	savedLocals, savedDeclared := c.locals, c.declared
	c.owner, c.singleton = full, false
	c.locals = map[string]rbstypes.Type{}
	c.declared = map[string]rbstypes.Type{}
	c.selfType = rbstypes.Type{Kind: rbstypes.Singleton, Name: full}
	if body := n.Child("body"); body != nil {
		c.visitRoot(body)
	}
	c.visitSiblingClauses(n)
	c.owner, c.singleton, c.selfType = savedOwner, savedSingle, savedSelf
	c.locals, c.declared = savedLocals, savedDeclared
}

func (c *checker) visitModule(n *syntax.Node) {
	rawName := strings.TrimSpace(nodeText(c.src, n.Child("name")))
	nameAbs := strings.HasPrefix(rawName, "::")
	name := strings.TrimPrefix(rawName, "::")
	if name == "" || strings.ContainsAny(name, " \t\r\n") {
		return
	}
	full := name
	if !nameAbs && c.owner != "" && !strings.Contains(name, "::") {
		full = c.owner + "::" + name
	}
	savedOwner, savedSingle, savedSelf := c.owner, c.singleton, c.selfType
	savedLocals, savedDeclared := c.locals, c.declared
	c.owner, c.singleton = full, false
	c.locals = map[string]rbstypes.Type{}
	c.declared = map[string]rbstypes.Type{}
	c.selfType = rbstypes.Type{Kind: rbstypes.Singleton, Name: full}
	if body := n.Child("body"); body != nil {
		c.visitRoot(body)
	}
	c.visitSiblingClauses(n)
	c.owner, c.singleton, c.selfType = savedOwner, savedSingle, savedSelf
	c.locals, c.declared = savedLocals, savedDeclared
}

func (c *checker) visitSiblingClauses(n *syntax.Node) {
	for _, ch := range n.Children {
		if ch.Kind != syntax.NodeRescueClause && ch.Kind != syntax.NodeElseClause && ch.Kind != syntax.NodeEnsureClause {
			continue
		}
		c.visitRescueClauseParts(ch)
		body := ch.Child("body")
		if body == nil {
			body = ch
		}
		if b := body.Child("statements"); b != nil {
			c.visitBody(b)
		} else {
			c.visitBody(body)
		}
	}
}

func (c *checker) visitRescueClauseParts(clause *syntax.Node) {
	if clause == nil || clause.Kind != syntax.NodeRescueClause {
		return
	}
	for _, ch := range clause.Children {
		if ch.Field == "exception" {
			c.visitNestedExpr(ch)
		}
		if ch.Field == "target" {
			if ch.Kind == syntax.NodeVariableReference {
				name := strings.TrimSpace(nodeText(c.src, ch))
				if name != "" && !strings.HasPrefix(name, "@") && !strings.HasPrefix(name, "$") {
					c.locals[name] = rbstypes.UnknownType()
				}
			}
		}
	}
}

func staticConstantPath(src []byte, n *syntax.Node) (string, bool) {
	if n == nil {
		return "", false
	}
	txt := strings.TrimSpace(nodeText(src, n))
	if txt == "" || strings.ContainsAny(txt, " \t\r\n") {
		return "", false
	}
	txt = strings.TrimPrefix(txt, "::")
	if txt == "" {
		return "", false
	}
	for _, seg := range strings.Split(txt, "::") {
		if seg == "" {
			return "", false
		}
		r := []rune(seg)
		if len(r) == 0 || !(r[0] >= 'A' && r[0] <= 'Z') {
			return "", false
		}
		for _, ch := range r[1:] {
			if !(ch == '_' || (ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch >= 0x80) {
				return "", false
			}
		}
	}
	return txt, true
}

func (c *checker) resolveExplicitReceiver(recv *syntax.Node) (string, bool) {
	raw := strings.TrimSpace(nodeText(c.src, recv))
	if raw == "" || raw == "self" {
		return "", false
	}
	if _, ok := staticConstantPath(c.src, recv); !ok {
		return "", false
	}
	if c.env != nil {
		if resolved, ok := c.env.ResolveClassReference(c.owner, raw); ok {
			return resolved, true
		}
	}
	return strings.TrimPrefix(raw, "::"), true
}

func (c *checker) visitMethod(n *syntax.Node) {
	owner := c.owner
	if owner == "" {
		owner = "Object"
	}
	name := strings.TrimSpace(nodeText(c.src, n.Child("name")))
	if name == "" || strings.ContainsAny(name, " \t\r\n") {
		return
	}
	kind := "instance-method"
	if n.Kind == syntax.NodeSingletonMethodDefinition || c.singleton {
		kind = "singleton-method"
	}
	recv := n.Child("receiver")
	if recv != nil {
		kind = "singleton-method"
		rt := strings.TrimSpace(nodeText(c.src, recv))
		if rt != "self" {
			if p, ok := c.resolveExplicitReceiver(recv); ok {
				owner = p
			} else {
				// Dynamic receiver: ownership/self unknown, never fall back to
				// the enclosing class.
				owner = ""
			}
		}
	}
	var sig *Method
	if owner != "" {
		sig = c.env.LookupMethod(owner, name, kind)
	}
	savedOwner, savedSingle, savedSelf := c.owner, c.singleton, c.selfType
	savedLocals, savedDeclared := c.locals, c.declared
	savedSig, savedMethodID, savedRet := c.methodSig, c.methodID, c.returnExp
	savedIn := c.inMethod
	savedInLambda := c.inLambda
	savedBlockRet, savedBlockCode := c.blockReturn, c.blockCode
	c.owner = owner
	c.singleton = kind == "singleton-method"
	if owner == "" {
		c.selfType = rbstypes.UnknownType()
	} else if c.singleton {
		c.selfType = rbstypes.Type{Kind: rbstypes.Singleton, Name: owner}
	} else {
		c.selfType = rbstypes.Named(owner)
	}
	c.locals = map[string]rbstypes.Type{}
	c.declared = map[string]rbstypes.Type{}
	c.methodSig = nil
	if sig != nil {
		ss := sig.Sig
		c.methodSig = &ss
	}
	c.methodID = owner + sepFor(kind) + name
	c.returnExp = nil
	c.blockReturn = nil
	c.blockCode = ""
	c.inMethod = true
	c.inLambda = false
	params := paramNames(c.src, n.Child("params"))
	if sig != nil && !sig.Sig.UntypedArgs {
		// Positional parameters map strictly by position (RBS labels are
		// documentation only); keyword parameters map by keyword name.
		mapped := mapParamTypes(params, sig.Sig.Params)
		for name, t := range mapped {
			c.locals[name] = t
			c.declared[name] = t
		}
	}
	// Parameters not described by signature (or untyped parameter list) remain untyped.
	for _, p := range params {
		for _, name := range p.allNames() {
			if _, ok := c.locals[name]; !ok {
				c.locals[name] = rbstypes.UnknownType()
			}
		}
	}
	if sig != nil {
		ret := sig.Sig.Return
		if ret.Kind != rbstypes.Unknown && !(ret.Kind == rbstypes.Base && (ret.Base == "untyped" || ret.Base == "void" || ret.Base == "top")) {
			rr := ret
			c.returnExp = &rr
		}
	}
	c.visitParameterDefaults(n.Child("params"))
	preBodyLocals := copyTypeMap(c.locals)
	body := n.Child("body")
	hasSiblingElse := false
	for _, ch := range n.Children {
		if ch.Kind == syntax.NodeElseClause {
			hasSiblingElse = true
			break
		}
	}
	finalFlow := c.visitBodyFlow(body)
	if c.returnExp != nil && !hasSiblingElse && !finalFlow.deflected && finalFlow.typ.Kind != rbstypes.Unknown && finalFlow.node != nil && finalFlow.node.Kind != syntax.NodeReturnStatement {
		c.checkType(*c.returnExp, finalFlow.typ, finalFlow.node.Span, "types/return-type-mismatch", "return type mismatch")
	}
	afterBodyLocals := copyTypeMap(c.locals)
	rescueStartLocals := mergePotentialLocals(preBodyLocals, afterBodyLocals)
	for _, ch := range n.Children {
		if ch.Kind != syntax.NodeRescueClause && ch.Kind != syntax.NodeElseClause && ch.Kind != syntax.NodeEnsureClause {
			continue
		}
		startLocals := afterBodyLocals
		if ch.Kind == syntax.NodeRescueClause || ch.Kind == syntax.NodeEnsureClause {
			startLocals = rescueStartLocals
		}
		c.locals = copyTypeMap(startLocals)
		c.visitRescueClauseParts(ch)
		clauseBody := ch.Child("body")
		if clauseBody == nil {
			clauseBody = ch
		}
		clauseFlow := c.visitBodyFlow(clauseBody)
		skipResult := ch.Kind == syntax.NodeEnsureClause || (ch.Kind == syntax.NodeElseClause && finalFlow.deflected)
		if !skipResult && c.returnExp != nil && !clauseFlow.deflected && clauseFlow.typ.Kind != rbstypes.Unknown && clauseFlow.node != nil && clauseFlow.node.Kind != syntax.NodeReturnStatement {
			c.checkType(*c.returnExp, clauseFlow.typ, clauseFlow.node.Span, "types/return-type-mismatch", "return type mismatch")
		}
		c.locals = copyTypeMap(afterBodyLocals)
	}
	c.owner, c.singleton, c.selfType = savedOwner, savedSingle, savedSelf
	c.locals, c.declared = savedLocals, savedDeclared
	c.methodSig, c.methodID, c.returnExp = savedSig, savedMethodID, savedRet
	c.inMethod = savedIn
	c.inLambda = savedInLambda
	c.blockReturn, c.blockCode = savedBlockRet, savedBlockCode
}

func sepFor(kind string) string {
	if kind == "singleton-method" {
		return "."
	}
	return "#"
}

type paramNameInfo struct {
	name         string
	kind         string
	destructured []string
}

func (p paramNameInfo) allNames() []string {
	if len(p.destructured) > 0 {
		return p.destructured
	}
	if p.name != "" {
		return []string{p.name}
	}
	return nil
}

func paramVariableName(src []byte, x *syntax.Node) string {
	if x == nil {
		return ""
	}
	if x.Kind == syntax.NodeVariableReference && len(x.Children) == 0 {
		t := strings.TrimSpace(nodeText(src, x))
		if t != "" && !strings.ContainsAny(t, " \t\r\n") && !strings.ContainsAny(t, "*&") {
			return t
		}
	}
	for _, ch := range x.Children {
		if v := paramVariableName(src, ch); v != "" {
			return v
		}
	}
	return ""
}

func destructuredParamNames(src []byte, n *syntax.Node) []string {
	var out []string
	seen := map[string]bool{}
	var walk func(*syntax.Node)
	walk = func(x *syntax.Node) {
		if x == nil {
			return
		}
		if x.Kind == syntax.NodeParameter {
			if x.Extra == "destructured" {
				for _, ch := range x.Children {
					walk(ch)
				}
				return
			}
			name := paramVariableName(src, x.Child("name"))
			if name == "" {
				name = paramVariableName(src, x)
			}
			if name != "" && !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
			return
		}
		if x.Kind == syntax.NodeVariableReference {
			name := paramVariableName(src, x)
			if name != "" && !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
			return
		}
		for _, ch := range x.Children {
			if ch == nil {
				continue
			}
			if ch.Kind == syntax.NodeParameter || ch.Kind == syntax.NodeParameterList ||
				ch.Field == "name" || ch.Field == "params" || ch.Field == "parameter" || ch.Field == "arg" || ch.Kind == syntax.NodeArgumentList {
				walk(ch)
			}
		}
	}
	for _, ch := range n.Children {
		if ch != nil && (ch.Kind == syntax.NodeParameter || ch.Kind == syntax.NodeParameterList) {
			walk(ch)
		}
	}
	return out
}

func paramNames(src []byte, n *syntax.Node) []paramNameInfo {
	var out []paramNameInfo
	var walk func(node *syntax.Node)
	walk = func(node *syntax.Node) {
		if node == nil {
			return
		}
		if node.Kind == syntax.NodeParameter {
			if node.Extra == "destructured" {
				if names := destructuredParamNames(src, node); len(names) > 0 {
					out = append(out, paramNameInfo{kind: "destructured", destructured: names})
				}
				return
			}
			name := paramVariableName(src, node.Child("name"))
			if name == "" {
				name = paramVariableName(src, node)
			}
			if name != "" && !strings.ContainsAny(name, "*&") {
				out = append(out, paramNameInfo{name: name, kind: node.Extra})
			}
			return
		}
		for _, ch := range node.Children {
			walk(ch)
		}
	}
	walk(n)
	return out
}

func mapParamTypes(params []paramNameInfo, rbsParams []rbstypes.Param) map[string]rbstypes.Type {
	out := map[string]rbstypes.Type{}
	var prePos, postPos []paramNameInfo
	keywords := map[string]paramNameInfo{}
	var rubyRest *paramNameInfo
	seenRubyRest := false
	var keyrest *paramNameInfo
	var block *paramNameInfo
	for i := range params {
		p := params[i]
		switch p.kind {
		case "keyword", "keyword-optional":
			keywords[p.name] = p
		case "keyword-rest":
			cp := p
			keyrest = &cp
		case "block":
			cp := p
			block = &cp
		case "rest":
			if !seenRubyRest {
				seenRubyRest = true
				cp := p
				rubyRest = &cp
			}
		case "block-local", "forward":
		default:
			if seenRubyRest {
				postPos = append(postPos, p)
			} else {
				prePos = append(prePos, p)
			}
		}
	}
	preIdx, postIdx := 0, 0
	mapPre := func(typ rbstypes.Type) {
		if preIdx < len(prePos) {
			if prePos[preIdx].name != "" {
				out[prePos[preIdx].name] = typ
			}
			preIdx++
		}
	}
	mapPost := func(typ rbstypes.Type) {
		if postIdx < len(postPos) {
			if postPos[postIdx].name != "" {
				out[postPos[postIdx].name] = typ
			}
			postIdx++
		}
	}
	rbsRestSeen := false
	for _, rp := range rbsParams {
		typ := rp.Type
		if rp.Kind == "keyrest" {
			typ = rbstypes.UnknownType()
		}
		switch rp.Kind {
		case "req", "opt":
			mapPre(typ)
		case "rest":
			rbsRestSeen = true
			if rubyRest != nil && rubyRest.name != "" {
				// A Ruby *rest parameter is an Array of the rest arguments,
				// never a scalar element type; keep it conservatively unknown.
				out[rubyRest.name] = rbstypes.UnknownType()
			}
		case "trailing":
			if seenRubyRest || rbsRestSeen {
				mapPost(typ)
			} else {
				mapPre(typ)
			}
		case "key", "keyopt":
			key := rp.Keyword
			if key == "" {
				key = rp.Name
			}
			if p, ok := keywords[key]; ok {
				out[p.name] = typ
				continue
			}
			if rp.Name != "" {
				if p, ok := keywords[rp.Name]; ok {
					out[p.name] = typ
				}
			}
		case "keyrest":
			if keyrest != nil {
				out[keyrest.name] = rbstypes.UnknownType()
			}
		case "block":
			if block != nil {
				out[block.name] = typ
			}
		}
	}
	return out
}

type stmtFlow struct {
	typ       rbstypes.Type
	node      *syntax.Node
	deflected bool
}

func (c *checker) visitBody(body *syntax.Node) (rbstypes.Type, *syntax.Node) {
	f := c.visitBodyFlow(body)
	return f.typ, f.node
}

func (c *checker) visitBodyFlow(body *syntax.Node) stmtFlow {
	if body == nil || c.ctx.Err() != nil {
		return stmtFlow{typ: rbstypes.UnknownType()}
	}
	list := body
	if body.Kind == syntax.NodeBody {
		if l := body.Child("statements"); l != nil {
			list = l
		}
	}
	if list.Kind == syntax.NodeStatementList || list.Kind == syntax.NodeProgram || list.Kind == syntax.NodeBody {
		out := stmtFlow{typ: rbstypes.UnknownType()}
		for _, st := range list.Children {
			if st == nil {
				continue
			}
			if st.Kind == syntax.NodeComment || st.Kind == syntax.NodeTrivia || st.Kind == syntax.NodeToken {
				continue
			}
			f := c.visitStatementFlow(st)
			out.typ, out.node = f.typ, f.node
			if f.deflected {
				out.deflected = true
				break
			}
		}
		return out
	}
	return c.visitStatementFlow(list)
}

func (c *checker) visitStatement(n *syntax.Node) (rbstypes.Type, *syntax.Node) {
	f := c.visitStatementFlow(n)
	return f.typ, f.node
}

func (c *checker) visitStatementFlow(n *syntax.Node) stmtFlow {
	if n == nil || c.ctx.Err() != nil {
		return stmtFlow{typ: rbstypes.UnknownType(), node: n}
	}
	switch n.Kind {
	case syntax.NodeComment, syntax.NodeTrivia, syntax.NodeToken, syntax.NodeErrorNode,
		syntax.NodeUnsupportedNode, syntax.NodeMissingToken:
		return stmtFlow{typ: rbstypes.UnknownType(), node: n}
	case syntax.NodeStatement:
		if e := n.Child("expression"); e != nil {
			f := c.visitStatementFlow(e)
			f.node = e
			return f
		}
		return stmtFlow{typ: rbstypes.UnknownType(), node: n}
	case syntax.NodeStatementModifier:
		return c.visitStatementModifierFlow(n)
	case syntax.NodeStatementList, syntax.NodeBody, syntax.NodeProgram:
		return c.visitBodyFlow(n)
	case syntax.NodeClassDefinition:
		c.visitClass(n, false)
		return stmtFlow{typ: rbstypes.UnknownType(), node: n}
	case syntax.NodeModuleDefinition:
		c.visitModule(n)
		return stmtFlow{typ: rbstypes.UnknownType(), node: n}
	case syntax.NodeMethodDefinition, syntax.NodeSingletonMethodDefinition:
		c.visitMethod(n)
		return stmtFlow{typ: rbstypes.UnknownType(), node: n}
	case syntax.NodeReturnStatement:
		t, deflected := c.visitReturnFlow(n)
		return stmtFlow{typ: t, node: n, deflected: deflected}
	case syntax.NodeIfExpression, syntax.NodeUnlessExpression, syntax.NodeTernaryExpression:
		t, deflected := c.visitConditionalResult(n)
		return stmtFlow{typ: t, node: n, deflected: deflected}
	case syntax.NodeWhileLoop, syntax.NodeUntilLoop:
		if cond := n.Child("condition"); cond != nil {
			_ = c.visitExpr(cond)
		}
		c.withBranch(func() {
			if b := n.Child("body"); b != nil {
				_ = c.visitBodyFlow(b)
			}
		})
		return stmtFlow{typ: rbstypes.UnknownType(), node: n}
	case syntax.NodeForLoop:
		var targets []*syntax.Node
		for _, ch := range n.Children {
			if ch != nil && (ch.Field == "target" || ch.Field == "iterator") {
				targets = append(targets, ch)
			}
		}
		if iter := n.Child("iterable"); iter != nil {
			_ = c.visitExpr(iter)
		}
		c.withBranch(func() {
			for _, target := range targets {
				c.markLoopTargetUnknown(target)
			}
			if b := n.Child("body"); b != nil {
				_ = c.visitBodyFlow(b)
			}
		})
		return stmtFlow{typ: rbstypes.UnknownType(), node: n}
	case syntax.NodeCaseExpression:
		t, deflected := c.visitCaseResult(n)
		return stmtFlow{typ: t, node: n, deflected: deflected}
	case syntax.NodeBeginRescue:
		t, deflected := c.visitBeginRescueResult(n)
		return stmtFlow{typ: t, node: n, deflected: deflected}
	case syntax.NodeAliasStatement, syntax.NodeUndefStatement, syntax.NodeRequireCall:
		return stmtFlow{typ: rbstypes.UnknownType(), node: n}
	default:
		return stmtFlow{typ: c.visitExpr(n), node: n}
	}
}

type modifierEval struct {
	resultType       rbstypes.Type
	bodyType         rbstypes.Type
	node             *syntax.Node
	canBody          bool
	canSkip          bool
	bodyDeflected    bool
	handlerDeflected bool
	hasHandler       bool
}

func (c *checker) evalStatementModifier(n *syntax.Node) modifierEval {
	expr := n.Child("expression")
	cond := n.Child("condition")
	handler := n.Child("handler")
	if handler != nil {
		base := copyTypeMap(c.locals)
		exprFlow := stmtFlow{typ: rbstypes.UnknownType(), node: expr}
		afterExpr := copyTypeMap(base)
		if expr != nil {
			c.locals = copyTypeMap(base)
			exprFlow = c.visitStatementFlow(expr)
			afterExpr = copyTypeMap(c.locals)
		}
		c.locals = copyTypeMap(base)
		handlerFlow := c.visitStatementFlow(handler)
		afterHandler := copyTypeMap(c.locals)
		c.mergeConditionalLocals(base, []map[string]rbstypes.Type{afterExpr, afterHandler})
		return modifierEval{
			resultType: joinTypes(exprFlow.typ, handlerFlow.typ),
			bodyType:   exprFlow.typ, node: expr,
			canBody: true, canSkip: true,
			bodyDeflected: exprFlow.deflected, handlerDeflected: handlerFlow.deflected,
			hasHandler: true,
		}
	}
	condType := rbstypes.UnknownType()
	if cond != nil {
		condType = c.visitExpr(cond)
	}
	base := copyTypeMap(c.locals)
	bodyFlow := stmtFlow{typ: rbstypes.UnknownType(), node: expr}
	bodyLocals := copyTypeMap(base)
	if expr != nil {
		c.locals = copyTypeMap(base)
		bodyFlow = c.visitStatementFlow(expr)
		bodyLocals = copyTypeMap(c.locals)
	}
	info := c.truthParts(condType, 0)
	canBody, canSkip := true, true
	if info.known {
		switch n.Extra {
		case "unless", "until":
			canBody, canSkip = info.hasFalsy, info.hasTruthy
		default:
			canBody, canSkip = info.hasTruthy, info.hasFalsy
		}
		if !canBody && !canSkip {
			canBody, canSkip = true, true
		}
	}
	switch n.Extra {
	case "while", "until":
		if !canBody {
			c.locals = copyTypeMap(base)
		} else {
			c.mergeConditionalLocals(base, []map[string]rbstypes.Type{bodyLocals})
		}
	default:
		if !canBody {
			c.locals = copyTypeMap(base)
		} else if !canSkip {
			c.locals = copyTypeMap(bodyLocals)
		} else {
			c.mergeConditionalLocals(base, []map[string]rbstypes.Type{bodyLocals})
		}
	}
	resultType := bodyFlow.typ
	if !canBody {
		resultType = rbstypes.BaseType("nil")
	} else if canSkip {
		resultType = joinTypes(bodyFlow.typ, rbstypes.BaseType("nil"))
	}
	return modifierEval{
		resultType: resultType, bodyType: bodyFlow.typ, node: expr,
		canBody: canBody, canSkip: canSkip, bodyDeflected: bodyFlow.deflected,
	}
}

func (c *checker) visitStatementModifierFlow(n *syntax.Node) stmtFlow {
	ev := c.evalStatementModifier(n)
	deflected := false
	if ev.hasHandler {
		deflected = ev.bodyDeflected && ev.handlerDeflected
	} else if ev.canBody && !ev.canSkip && ev.bodyDeflected {
		deflected = true
	}
	return stmtFlow{typ: ev.resultType, node: ev.node, deflected: deflected}
}

func (c *checker) markLoopTargetUnknown(n *syntax.Node) {
	if n == nil {
		return
	}
	if n.Kind == syntax.NodeVariableReference {
		name := strings.TrimSpace(nodeText(c.src, n))
		if name != "" && name != "self" && !strings.HasPrefix(name, "@") && !strings.HasPrefix(name, "$") {
			c.locals[name] = rbstypes.UnknownType()
		}
		return
	}
	for _, ch := range n.Children {
		c.markLoopTargetUnknown(ch)
	}
}

func (c *checker) withBranch(fn func()) {
	before := copyTypeMap(c.locals)
	if c.locals == nil {
		c.locals = map[string]rbstypes.Type{}
	}
	saved := copyTypeMap(c.locals)
	fn()
	after := c.locals
	merged := copyTypeMap(before)
	for name, afterT := range after {
		beforeT, existed := before[name]
		if !existed {
			merged[name] = rbstypes.UnknownType()
			continue
		}
		if rbstypes.FormatMethod(rbstypes.Method{Return: beforeT}) != rbstypes.FormatMethod(rbstypes.Method{Return: afterT}) {
			merged[name] = rbstypes.UnknownType()
		}
	}
	// Variables removed/unassigned in branch are also widened.
	for name := range before {
		if _, ok := after[name]; !ok {
			merged[name] = rbstypes.UnknownType()
		}
	}
	c.locals = merged
	_ = saved
}

func (c *checker) branchResult(b *syntax.Node) (rbstypes.Type, bool) {
	switch {
	case b == nil:
		return rbstypes.UnknownType(), false
	case b.Kind == syntax.NodeIfExpression:
		return c.visitConditionalResult(b)
	case b.Kind == syntax.NodeElseClause:
		body := b.Child("body")
		if body == nil {
			body = b
		}
		f := c.visitBodyFlow(body)
		if f.deflected {
			return rbstypes.UnknownType(), true
		}
		return f.typ, false
	case b.Kind == syntax.NodeBody || b.Kind == syntax.NodeStatementList:
		f := c.visitBodyFlow(b)
		if f.deflected {
			return rbstypes.UnknownType(), true
		}
		return f.typ, false
	default:
		f := c.visitStatementFlow(b)
		if f.deflected {
			return rbstypes.UnknownType(), true
		}
		return f.typ, false
	}
}

func (c *checker) visitConditional(n *syntax.Node) rbstypes.Type {
	t, _ := c.visitConditionalResult(n)
	return t
}

type conditionalArm struct {
	cond   *syntax.Node
	body   *syntax.Node
	unless bool
}

// collectConditionalArms flattens an if/elsif/else chain. The parser nests
// subsequent elsif and terminal else clauses inside the previous elsif node.
func collectConditionalArms(n *syntax.Node) ([]conditionalArm, *syntax.Node) {
	var arms []conditionalArm
	var elseNode *syntax.Node
	cur := n
	for depth := 0; cur != nil && depth < 256; depth++ {
		if cur.Kind != syntax.NodeIfExpression && cur.Kind != syntax.NodeUnlessExpression {
			break
		}
		arms = append(arms, conditionalArm{
			cond:   cur.Child("condition"),
			body:   cur.Child("consequent"),
			unless: cur.Kind == syntax.NodeUnlessExpression,
		})
		var next *syntax.Node
		for _, ch := range cur.Children {
			if ch == nil {
				continue
			}
			if ch.Field == "elsif" && next == nil {
				next = ch
				continue
			}
			if ch.Kind == syntax.NodeElseClause && elseNode == nil {
				elseNode = ch
			}
		}
		if next == nil {
			break
		}
		cur = next
	}
	return arms, elseNode
}

func (c *checker) mergeConditionalLocals(before map[string]rbstypes.Type, branchLocals []map[string]rbstypes.Type) {
	merged := copyTypeMap(before)
	for _, bl := range branchLocals {
		for name, t := range bl {
			if old, ok := merged[name]; ok {
				if rbstypes.FormatMethod(rbstypes.Method{Return: old}) != rbstypes.FormatMethod(rbstypes.Method{Return: t}) {
					merged[name] = rbstypes.UnknownType()
				}
			} else {
				merged[name] = rbstypes.UnknownType()
			}
		}
	}
	c.locals = merged
}

func joinBranchTypes(types []rbstypes.Type) rbstypes.Type {
	if len(types) == 0 {
		return rbstypes.UnknownType()
	}
	res := types[0]
	for _, t := range types[1:] {
		res = joinTypes(res, t)
	}
	return res
}

func (c *checker) visitTernaryResult(n *syntax.Node) (rbstypes.Type, bool) {
	condType := rbstypes.UnknownType()
	if cond := n.Child("condition"); cond != nil {
		condType = c.visitExpr(cond)
	}
	before := copyTypeMap(c.locals)
	info := c.truthParts(condType, 0)
	canTrue, canFalse := true, true
	if info.known {
		canTrue, canFalse = info.hasTruthy, info.hasFalsy
		if !canTrue && !canFalse {
			canTrue, canFalse = true, true
		}
	}
	var types []rbstypes.Type
	var branchLocals []map[string]rbstypes.Type
	totalPaths, deflectedCount := 0, 0
	eval := func(branch *syntax.Node, reachable bool) {
		if branch == nil {
			return
		}
		c.locals = copyTypeMap(before)
		t, def := c.branchResult(branch)
		if !reachable {
			// Traverse unreachable branch for nested diagnostics only.
			return
		}
		branchLocals = append(branchLocals, copyTypeMap(c.locals))
		totalPaths++
		if def {
			deflectedCount++
		} else {
			types = append(types, t)
		}
	}
	eval(n.Child("consequent"), canTrue)
	eval(n.Child("alternate"), canFalse)
	c.mergeConditionalLocals(before, branchLocals)
	if len(types) == 0 {
		return rbstypes.UnknownType(), totalPaths > 0 && deflectedCount == totalPaths
	}
	return joinBranchTypes(types), false
}

func (c *checker) visitConditionalResult(n *syntax.Node) (rbstypes.Type, bool) {
	if n == nil {
		return rbstypes.UnknownType(), false
	}
	if n.Kind == syntax.NodeTernaryExpression {
		return c.visitTernaryResult(n)
	}
	arms, elseNode := collectConditionalArms(n)
	if len(arms) == 0 {
		if elseNode != nil {
			return c.branchResult(elseNode)
		}
		return rbstypes.UnknownType(), false
	}
	condType := rbstypes.UnknownType()
	if arms[0].cond != nil {
		condType = c.visitExpr(arms[0].cond)
	}
	before := copyTypeMap(c.locals)
	var types []rbstypes.Type
	var branchLocals []map[string]rbstypes.Type
	totalPaths, deflectedCount := 0, 0
	reachFallthrough := true
	for i, arm := range arms {
		armReachable := reachFallthrough
		var armBase map[string]rbstypes.Type
		var ct rbstypes.Type
		if i == 0 {
			ct = condType
			armBase = copyTypeMap(before)
		} else {
			c.locals = copyTypeMap(before)
			if arm.cond != nil {
				ct = c.visitExpr(arm.cond)
			} else {
				ct = rbstypes.UnknownType()
			}
			armBase = copyTypeMap(c.locals)
			if armReachable {
				// Assignments in a condition executed on the false path persist
				// for subsequent elsif/else evaluation and merging.
				before = copyTypeMap(armBase)
			}
		}
		info := c.truthParts(ct, 0)
		canBody, canSkip := true, true
		if info.known {
			if arm.unless {
				canBody, canSkip = info.hasFalsy, info.hasTruthy
			} else {
				canBody, canSkip = info.hasTruthy, info.hasFalsy
			}
			if !canBody && !canSkip {
				canBody, canSkip = true, true
			}
		}
		// Always traverse the body for nested conservative diagnostics, but
		// only include statically reachable branches in the result/locals.
		c.locals = copyTypeMap(armBase)
		var flow stmtFlow
		if arm.body != nil {
			flow = c.visitBodyFlow(arm.body)
		}
		bodyLocals := copyTypeMap(c.locals)
		if armReachable && canBody {
			branchLocals = append(branchLocals, bodyLocals)
			totalPaths++
			if flow.deflected {
				deflectedCount++
			} else {
				types = append(types, flow.typ)
			}
		}
		if armReachable && !canSkip {
			reachFallthrough = false
		}
	}
	if elseNode != nil {
		c.locals = copyTypeMap(before)
		t, def := c.branchResult(elseNode)
		if reachFallthrough {
			branchLocals = append(branchLocals, copyTypeMap(c.locals))
			totalPaths++
			if def {
				deflectedCount++
			} else {
				types = append(types, t)
			}
		}
	} else if reachFallthrough {
		// Missing else returns implicit nil on the non-matching path.
		totalPaths++
		types = append(types, rbstypes.BaseType("nil"))
	}
	c.mergeConditionalLocals(before, branchLocals)
	if totalPaths == 0 {
		return rbstypes.UnknownType(), false
	}
	if len(types) == 0 {
		return rbstypes.UnknownType(), deflectedCount == totalPaths
	}
	return joinBranchTypes(types), false
}

func (c *checker) visitCase(n *syntax.Node) rbstypes.Type {
	t, _ := c.visitCaseResult(n)
	return t
}

func (c *checker) visitCaseResult(n *syntax.Node) (rbstypes.Type, bool) {
	if e := n.Child("subject"); e != nil {
		_ = c.visitExpr(e)
	}
	before := copyTypeMap(c.locals)
	fallthroughLocals := copyTypeMap(before)
	var types []rbstypes.Type
	branchLocals := []map[string]rbstypes.Type{}
	branches := 0
	deflectedCount := 0
	elseSeen := false
	for _, ch := range n.Children {
		if ch.Kind != syntax.NodeWhenClause && ch.Kind != syntax.NodeElseClause {
			continue
		}
		branches++
		if ch.Kind == syntax.NodeElseClause {
			elseSeen = true
			c.locals = copyTypeMap(fallthroughLocals)
		} else {
			c.locals = copyTypeMap(fallthroughLocals)
			for _, v := range ch.Children {
				if v.Field == "value" || v.Field == "condition" || v.Kind == syntax.NodeArgumentList {
					c.visitArgList(v)
				}
			}
			condLocals := copyTypeMap(c.locals)
			// False path carries condition assignments into later clauses.
			fallthroughLocals = condLocals
		}
		var flow stmtFlow
		if b := ch.Child("body"); b != nil {
			flow = c.visitBodyFlow(b)
		} else if b := ch.Child("consequent"); b != nil {
			flow = c.visitBodyFlow(b)
		} else {
			flow = c.visitBodyFlow(ch)
		}
		if flow.deflected {
			deflectedCount++
		} else {
			types = append(types, flow.typ)
		}
		branchLocals = append(branchLocals, copyTypeMap(c.locals))
	}
	if !elseSeen {
		// A case without a matching when/else returns implicit nil.
		types = append(types, rbstypes.BaseType("nil"))
		branchLocals = append(branchLocals, copyTypeMap(fallthroughLocals))
	}
	c.mergeConditionalLocals(before, branchLocals)
	if len(types) == 0 {
		return rbstypes.UnknownType(), elseSeen && branches > 0 && deflectedCount == branches
	}
	return joinBranchTypes(types), false
}

func (c *checker) visitBeginRescue(n *syntax.Node) rbstypes.Type {
	t, _ := c.visitBeginRescueResult(n)
	return t
}

func (c *checker) visitBeginRescueResult(n *syntax.Node) (rbstypes.Type, bool) {
	hasElse := false
	for _, ch := range n.Children {
		if ch.Kind == syntax.NodeElseClause {
			hasElse = true
			break
		}
	}
	before := copyTypeMap(c.locals)
	var types []rbstypes.Type
	branchLocals := []map[string]rbstypes.Type{}
	totalPaths := 0
	deflectedCount := 0
	mainDeflected := false
	for _, ch := range n.Children {
		switch ch.Kind {
		case syntax.NodeBody:
			c.locals = copyTypeMap(before)
			flow := c.visitBodyFlow(ch)
			branchLocals = append(branchLocals, copyTypeMap(c.locals))
			if hasElse {
				mainDeflected = flow.deflected
				if flow.deflected {
					totalPaths++
					deflectedCount++
				}
			} else {
				totalPaths++
				if flow.deflected {
					deflectedCount++
				} else {
					types = append(types, flow.typ)
				}
			}
		case syntax.NodeRescueClause:
			c.locals = copyTypeMap(before)
			c.visitRescueClauseParts(ch)
			body := ch.Child("body")
			if body == nil {
				body = ch
			}
			flow := c.visitBodyFlow(body)
			branchLocals = append(branchLocals, copyTypeMap(c.locals))
			totalPaths++
			if flow.deflected {
				deflectedCount++
			} else {
				types = append(types, flow.typ)
			}
		case syntax.NodeElseClause:
			c.locals = copyTypeMap(before)
			body := ch.Child("body")
			if body == nil {
				body = ch
			}
			flow := c.visitBodyFlow(body)
			branchLocals = append(branchLocals, copyTypeMap(c.locals))
			if hasElse && mainDeflected {
				// Traversed above for diagnostics, but unreachable when the
				// main body always deflects.
				continue
			}
			totalPaths++
			if flow.deflected {
				deflectedCount++
			} else {
				types = append(types, flow.typ)
			}
		case syntax.NodeEnsureClause:
			c.locals = copyTypeMap(before)
			body := ch.Child("body")
			if body == nil {
				body = ch
			}
			_ = c.visitBodyFlow(body)
			branchLocals = append(branchLocals, copyTypeMap(c.locals))
		}
	}
	merged := copyTypeMap(before)
	for _, bl := range branchLocals {
		for name, t := range bl {
			if old, ok := merged[name]; ok {
				if rbstypes.FormatMethod(rbstypes.Method{Return: old}) != rbstypes.FormatMethod(rbstypes.Method{Return: t}) {
					merged[name] = rbstypes.UnknownType()
				}
			} else {
				merged[name] = rbstypes.UnknownType()
			}
		}
	}
	c.locals = merged
	if len(types) == 0 {
		return rbstypes.UnknownType(), totalPaths > 0 && deflectedCount == totalPaths
	}
	return joinBranchTypes(types), false
}

type truthInfo struct {
	truthy    rbstypes.Type
	falsy     rbstypes.Type
	hasTruthy bool
	hasFalsy  bool
	known     bool
}

func joinTruthTypes(a, b rbstypes.Type) rbstypes.Type {
	if a.Kind == rbstypes.Unknown {
		return b
	}
	if b.Kind == rbstypes.Unknown {
		return a
	}
	return joinTypes(a, b)
}

func mergeTruthInfo(a, b truthInfo) truthInfo {
	if !a.known || !b.known {
		return truthInfo{}
	}
	out := truthInfo{known: true}
	if a.hasTruthy && b.hasTruthy {
		out.hasTruthy = true
		out.truthy = joinTruthTypes(a.truthy, b.truthy)
	} else if a.hasTruthy {
		out.hasTruthy, out.truthy = true, a.truthy
	} else if b.hasTruthy {
		out.hasTruthy, out.truthy = true, b.truthy
	}
	if a.hasFalsy && b.hasFalsy {
		out.hasFalsy = true
		out.falsy = joinTruthTypes(a.falsy, b.falsy)
	} else if a.hasFalsy {
		out.hasFalsy, out.falsy = true, a.falsy
	} else if b.hasFalsy {
		out.hasFalsy, out.falsy = true, b.falsy
	}
	return out
}

func (c *checker) truthParts(t rbstypes.Type, depth int) truthInfo {
	if depth > 32 {
		return truthInfo{}
	}
	switch t.Kind {
	case rbstypes.Base:
		switch t.Base {
		case "nil":
			return truthInfo{falsy: t, hasFalsy: true, known: true}
		case "bool":
			return truthInfo{truthy: t, falsy: t, hasTruthy: true, hasFalsy: true, known: true}
		default:
			return truthInfo{}
		}
	case rbstypes.Literal:
		if t.LiteralKind == "boolean" {
			if t.Value == "true" {
				return truthInfo{truthy: t, hasTruthy: true, known: true}
			}
			if t.Value == "false" {
				return truthInfo{falsy: t, hasFalsy: true, known: true}
			}
			return truthInfo{truthy: t, falsy: t, hasTruthy: true, hasFalsy: true, known: true}
		}
		return truthInfo{truthy: t, hasTruthy: true, known: true}
	case rbstypes.Class:
		if t.Name == "NilClass" || t.Name == "FalseClass" {
			return truthInfo{falsy: t, hasFalsy: true, known: true}
		}
		if t.Name == "TrueClass" || (t.Name != "" && t.Name != "Object" && t.Name != "BasicObject") {
			return truthInfo{truthy: t, hasTruthy: true, known: true}
		}
		return truthInfo{}
	case rbstypes.Singleton:
		if t.Name != "" || t.Inner != nil {
			return truthInfo{truthy: t, hasTruthy: true, known: true}
		}
		return truthInfo{}
	case rbstypes.Tuple, rbstypes.Record, rbstypes.Proc:
		return truthInfo{truthy: t, hasTruthy: true, known: true}
	case rbstypes.Optional:
		if t.Inner == nil {
			return truthInfo{}
		}
		inner := c.truthParts(*t.Inner, depth+1)
		if !inner.known {
			return truthInfo{}
		}
		out := inner
		out.known = true
		out.hasFalsy = true
		nilType := rbstypes.BaseType("nil")
		if inner.hasFalsy {
			out.falsy = joinTruthTypes(inner.falsy, nilType)
		} else {
			out.falsy = nilType
		}
		return out
	case rbstypes.Union:
		if t.Left == nil || t.Right == nil {
			return truthInfo{}
		}
		return mergeTruthInfo(c.truthParts(*t.Left, depth+1), c.truthParts(*t.Right, depth+1))
	case rbstypes.Intersection:
		if t.Left == nil || t.Right == nil {
			return truthInfo{}
		}
		return mergeTruthInfo(c.truthParts(*t.Left, depth+1), c.truthParts(*t.Right, depth+1))
	case rbstypes.Alias:
		if c.env != nil {
			if def, ok := c.env.ResolveAlias(t.Name, t.Args); ok {
				return c.truthParts(def, depth+1)
			}
		}
		return truthInfo{}
	}
	return truthInfo{}
}

func (c *checker) binaryOr(lt, rt rbstypes.Type) rbstypes.Type {
	info := c.truthParts(lt, 0)
	if !info.known {
		return rbstypes.UnknownType()
	}
	if !info.hasTruthy {
		return rt
	}
	if !info.hasFalsy {
		return lt
	}
	return joinTypes(info.truthy, rt)
}

func (c *checker) binaryAnd(lt, rt rbstypes.Type) rbstypes.Type {
	info := c.truthParts(lt, 0)
	if !info.known {
		return rbstypes.UnknownType()
	}
	if !info.hasTruthy {
		return lt
	}
	if !info.hasFalsy {
		return rt
	}
	return joinTypes(info.falsy, rt)
}

func joinTypes(a, b rbstypes.Type) rbstypes.Type {
	if a.Kind == rbstypes.Unknown || b.Kind == rbstypes.Unknown {
		return rbstypes.UnknownType()
	}
	if rbstypes.FormatMethod(rbstypes.Method{Return: a}) == rbstypes.FormatMethod(rbstypes.Method{Return: b}) {
		return a
	}
	// Join known primitives/classes into a union; unknown/dynamic otherwise.
	if (a.Kind == rbstypes.Class || a.Kind == rbstypes.Literal || a.Kind == rbstypes.Base) && (b.Kind == rbstypes.Class || b.Kind == rbstypes.Literal || b.Kind == rbstypes.Base) {
		return rbstypes.UnionType(a, b)
	}
	return rbstypes.UnknownType()
}

func copyTypeMap(m map[string]rbstypes.Type) map[string]rbstypes.Type {
	out := make(map[string]rbstypes.Type, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func mergePotentialLocals(pre, post map[string]rbstypes.Type) map[string]rbstypes.Type {
	out := copyTypeMap(pre)
	for name, t := range post {
		old, ok := out[name]
		if !ok || rbstypes.FormatMethod(rbstypes.Method{Return: old}) != rbstypes.FormatMethod(rbstypes.Method{Return: t}) {
			out[name] = rbstypes.UnknownType()
		}
	}
	return out
}

func returnModifierNode(n *syntax.Node) *syntax.Node {
	if n == nil {
		return nil
	}
	args := n.Child("args")
	if args == nil {
		return nil
	}
	if args.Kind == syntax.NodeStatementModifier {
		return args
	}
	if args.Kind == syntax.NodeArgumentList {
		var mod *syntax.Node
		for _, ch := range args.Children {
			if ch == nil {
				continue
			}
			switch ch.Kind {
			case syntax.NodeComment, syntax.NodeTrivia, syntax.NodeToken, syntax.NodeMissingToken:
				continue
			case syntax.NodeStatementModifier:
				if mod != nil {
					return nil
				}
				mod = ch
			default:
				if ch.Field == "arg" || ch.Field == "value" {
					return nil
				}
			}
		}
		return mod
	}
	return nil
}

func (c *checker) visitReturnFlow(n *syntax.Node) (rbstypes.Type, bool) {
	if mod := returnModifierNode(n); mod != nil {
		ev := c.evalStatementModifier(mod)
		actual := ev.bodyType
		if ev.hasHandler {
			actual = ev.resultType
		}
		span := mod.Span
		if ev.node != nil {
			span = ev.node.Span
		}
		if (ev.hasHandler || ev.canBody) && !c.inLambda && c.returnExp != nil {
			c.checkType(*c.returnExp, actual, span, "types/return-type-mismatch", "return type mismatch")
		}
		deflected := false
		if ev.hasHandler {
			// return(expr rescue handler) always exits once evaluated.
			deflected = true
		} else {
			deflected = ev.canBody && !ev.canSkip
		}
		return actual, deflected
	}
	args := n.Child("args")
	var t rbstypes.Type = rbstypes.BaseType("nil")
	var span syntax.Span = n.Span
	if args != nil {
		vals := c.evalArgValues(args, false)
		if len(vals) == 1 {
			t = vals[0].typ
			span = vals[0].span
		} else if len(vals) > 1 {
			t = rbstypes.UnknownType()
		}
	}
	// Explicit return inside a Ruby block exits the enclosing method (not the
	// block); return inside a lambda exits only the lambda and is not checked
	// against the enclosing method's declared return type.
	if !c.inLambda && c.returnExp != nil {
		c.checkType(*c.returnExp, t, span, "types/return-type-mismatch", "return type mismatch")
	}
	return t, true
}

func (c *checker) visitReturn(n *syntax.Node) rbstypes.Type {
	t, _ := c.visitReturnFlow(n)
	return t
}

type actualArg struct {
	typ           rbstypes.Type
	span          syntax.Span
	keyword       string
	splat         bool
	unknown       bool
	ambiguousHash bool
}

func (c *checker) evalArgValues(args *syntax.Node, _ bool) []actualArg {
	var out []actualArg
	if args == nil {
		return out
	}
	if args.Kind == syntax.NodeArgumentList {
		for _, ch := range args.Children {
			if ch.Kind == syntax.NodeHashPair {
				keyNode := ch.Child("key")
				val := ch.Child("value")
				if keyNode != nil {
					c.visitNestedExpr(keyNode)
				}
				var t rbstypes.Type = rbstypes.UnknownType()
				if val != nil {
					t = c.visitExpr(val)
				}
				if key, isKeyword := c.keywordArgName(ch); isKeyword {
					out = append(out, actualArg{typ: t, span: ch.Span, keyword: key})
				} else {
					out = append(out, actualArg{typ: rbstypes.UnknownType(), span: ch.Span, ambiguousHash: true})
				}
				continue
			}
			if ch.Kind == syntax.NodeUnaryExpression && (ch.Extra == "*" || ch.Extra == "**" || ch.Extra == "&") {
				if op := ch.Child("operand"); op != nil {
					_ = c.visitExpr(op)
				}
				out = append(out, actualArg{typ: rbstypes.UnknownType(), span: ch.Span, splat: true, unknown: true})
				continue
			}
			if ch.Kind == syntax.NodeComment || ch.Kind == syntax.NodeTrivia || ch.Kind == syntax.NodeToken {
				continue
			}
			if ch.Field != "arg" && ch.Kind != syntax.NodeUnaryExpression {
				continue
			}
			if ch.Kind == syntax.NodeErrorNode || ch.Kind == syntax.NodeMissingToken || ch.Kind == syntax.NodeUnsupportedNode {
				out = append(out, actualArg{typ: rbstypes.UnknownType(), span: ch.Span, unknown: true})
				continue
			}
			t := c.visitExpr(ch)
			out = append(out, actualArg{typ: t, span: ch.Span})
		}
		return out
	}
	t := c.visitExpr(args)
	return []actualArg{{typ: t, span: args.Span}}
}

func (c *checker) keywordArgName(pair *syntax.Node) (string, bool) {
	key := pair.Child("key")
	if key == nil {
		return "", false
	}
	val := pair.Child("value")
	if val != nil && key.Span.End >= 0 && key.Span.End <= val.Span.Start && val.Span.Start <= len(c.src) {
		between := string(c.src[key.Span.End:val.Span.Start])
		if strings.Contains(between, "=>") {
			return "", false
		}
	}
	switch key.Kind {
	case syntax.NodeLiteral:
		if key.Extra == "label" {
			name := strings.TrimSpace(nodeText(c.src, key))
			if name != "" {
				return name, true
			}
		}
		return "", false
	case syntax.NodeStringLiteral, syntax.NodeSymbolLiteral:
		raw := strings.TrimSpace(nodeText(c.src, key))
		if key.Kind == syntax.NodeSymbolLiteral {
			raw = strings.TrimPrefix(raw, ":")
		}
		name := decodeRubyLabel(raw)
		if name != "" {
			return name, true
		}
		return "", false
	default:
		return "", false
	}
}

func decodeRubyLabel(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) >= 2 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		if v, err := strconv.Unquote(raw); err == nil {
			return v
		}
		return raw[1 : len(raw)-1]
	}
	if len(raw) >= 2 && raw[0] == '\'' && raw[len(raw)-1] == '\'' {
		inner := raw[1 : len(raw)-1]
		inner = strings.ReplaceAll(inner, `\\'`, `'`)
		inner = strings.ReplaceAll(inner, `\\\\`, `\\`)
		return inner
	}
	return raw
}

func (c *checker) visitArgList(args *syntax.Node) []actualArg {
	// Evaluate keyword/when value lists without argument mismatch checking.
	if args == nil {
		return nil
	}
	var out []actualArg
	if args.Kind == syntax.NodeArgumentList {
		for _, ch := range args.Children {
			if ch.Field != "arg" && ch.Field != "value" && ch.Kind != syntax.NodeArgumentList {
				if ch.Kind == syntax.NodeComment || ch.Kind == syntax.NodeTrivia || ch.Kind == syntax.NodeToken || ch.Kind == syntax.NodeMissingToken {
					continue
				}
			}
			if ch.Kind == syntax.NodeArgumentList {
				out = append(out, c.visitArgList(ch)...)
				continue
			}
			t := c.visitExpr(ch)
			out = append(out, actualArg{typ: t, span: ch.Span})
		}
		return out
	}
	t := c.visitExpr(args)
	return []actualArg{{typ: t, span: args.Span}}
}

func (c *checker) visitExpr(n *syntax.Node) rbstypes.Type {
	if n == nil || c.ctx.Err() != nil {
		return rbstypes.UnknownType()
	}
	switch n.Kind {
	case syntax.NodeComment, syntax.NodeTrivia, syntax.NodeToken, syntax.NodeErrorNode,
		syntax.NodeUnsupportedNode, syntax.NodeMissingToken, syntax.NodeDefinedExpression:
		return rbstypes.UnknownType()
	case syntax.NodeLiteral:
		switch n.Extra {
		case "true", "false", "boolean":
			txt := strings.ToLower(strings.TrimSpace(nodeText(c.src, n)))
			if txt == "true" || txt == "false" {
				return rbstypes.LiteralType("boolean", txt)
			}
			return rbstypes.BaseType("bool")
		case "nil":
			return rbstypes.BaseType("nil")
		case "character":
			if c.env.HasClass("String") {
				return rbstypes.Named("String")
			}
			return rbstypes.UnknownType()
		case "label":
			if c.env.HasClass("Symbol") {
				return rbstypes.Named("Symbol")
			}
			return rbstypes.UnknownType()
		default:
			txt := strings.TrimSpace(nodeText(c.src, n))
			switch strings.ToLower(txt) {
			case "true", "false":
				return rbstypes.LiteralType("boolean", strings.ToLower(txt))
			case "nil":
				return rbstypes.BaseType("nil")
			}
			return rbstypes.UnknownType()
		}
	case syntax.NodeNumericLiteral:
		txt := strings.TrimSpace(nodeText(c.src, n))
		lower := strings.ToLower(txt)
		basePrefixed := strings.HasPrefix(lower, "0x") || strings.HasPrefix(lower, "0b") || strings.HasPrefix(lower, "0o") || strings.HasPrefix(lower, "0d")
		if basePrefixed {
			if c.env.HasClass("Integer") {
				return rbstypes.Named("Integer")
			}
			return rbstypes.UnknownType()
		}
		if strings.HasSuffix(lower, "r") || strings.HasSuffix(lower, "i") {
			// Rational/imaginary literals are conservatively unknown.
			return rbstypes.UnknownType()
		}
		if strings.ContainsAny(txt, ".eE") {
			if c.env.HasClass("Float") {
				return rbstypes.Named("Float")
			}
		} else if c.env.HasClass("Integer") {
			return rbstypes.Named("Integer")
		}
		return rbstypes.UnknownType()
	case syntax.NodeStringLiteral, syntax.NodeHeredocLiteral:
		if c.env.HasClass("String") {
			return rbstypes.Named("String")
		}
		return rbstypes.UnknownType()
	case syntax.NodeSymbolLiteral:
		if c.env.HasClass("Symbol") {
			return rbstypes.Named("Symbol")
		}
		return rbstypes.UnknownType()
	case syntax.NodeRegexpLiteral:
		if c.env.HasClass("Regexp") {
			return rbstypes.Named("Regexp")
		}
		return rbstypes.UnknownType()
	case syntax.NodePercentLiteral:
		txt := strings.TrimSpace(nodeText(c.src, n))
		if percentLiteralKind(txt, 'i') || percentLiteralKind(txt, 'I') {
			if c.env.HasClass("Array") && c.env.HasClass("Symbol") {
				return rbstypes.NamedArgs("Array", rbstypes.Named("Symbol"))
			}
			return rbstypes.UnknownType()
		}
		if percentLiteralKind(txt, 's') {
			if c.env.HasClass("Symbol") {
				return rbstypes.Named("Symbol")
			}
			return rbstypes.UnknownType()
		}
		if percentLiteralKind(txt, 'w') || percentLiteralKind(txt, 'W') {
			if c.env.HasClass("Array") && c.env.HasClass("String") {
				return rbstypes.NamedArgs("Array", rbstypes.Named("String"))
			}
			return rbstypes.UnknownType()
		}
		if percentLiteralKind(txt, 'r') {
			if c.env.HasClass("Regexp") {
				return rbstypes.Named("Regexp")
			}
			return rbstypes.UnknownType()
		}
		if c.env.HasClass("String") {
			return rbstypes.Named("String")
		}
		return rbstypes.UnknownType()
	case syntax.NodeArrayLiteral:
		for _, ch := range n.Children {
			c.visitNestedExpr(ch)
		}
		if c.env.HasClass("Array") {
			return rbstypes.NamedArgs("Array", rbstypes.UnknownType())
		}
		return rbstypes.UnknownType()
	case syntax.NodeHashLiteral:
		for _, ch := range n.Children {
			c.visitNestedExpr(ch)
		}
		if c.env.HasClass("Hash") {
			return rbstypes.NamedArgs("Hash", rbstypes.UnknownType(), rbstypes.UnknownType())
		}
		return rbstypes.UnknownType()
	case syntax.NodeHashPair:
		for _, ch := range n.Children {
			c.visitNestedExpr(ch)
		}
		return rbstypes.UnknownType()
	case syntax.NodeRangeExpression:
		for _, ch := range n.Children {
			c.visitNestedExpr(ch)
		}
		if c.env.HasClass("Range") {
			return rbstypes.NamedArgs("Range", rbstypes.UnknownType())
		}
		return rbstypes.UnknownType()
	case syntax.NodeParenthesizedExpression:
		if e := n.Child("expression"); e != nil {
			return c.visitExpr(e)
		}
		if len(n.Children) > 0 {
			return c.visitExpr(n.Children[0])
		}
		return rbstypes.UnknownType()
	case syntax.NodeStatementModifier:
		t, _ := c.visitStatement(n)
		return t
	case syntax.NodeVariableReference:
		name := strings.TrimSpace(nodeText(c.src, n))
		if name == "self" {
			return c.selfType
		}
		if strings.HasPrefix(name, "@") && !strings.HasPrefix(name, "@@") {
			if t, ok := c.env.LookupIvar(c.owner, name, c.ivarIsSingleton()); ok {
				return t
			}
			return rbstypes.UnknownType()
		}
		if strings.HasPrefix(name, "$") {
			if t, ok := c.env.LookupConstant("", "global:"+name); ok {
				return t
			}
			return rbstypes.UnknownType()
		}
		if t, ok := c.locals[name]; ok {
			return t
		}
		return rbstypes.UnknownType()
	case syntax.NodeConstantReference:
		raw := strings.TrimSpace(nodeText(c.src, n))
		if cls, ok := c.env.ResolveClassReference(c.owner, raw); ok {
			return rbstypes.Type{Kind: rbstypes.Singleton, Name: cls}
		}
		if t, ok := c.env.ResolveConstantReference(c.owner, raw); ok {
			return t
		}
		return rbstypes.UnknownType()
	case syntax.NodeAssignment:
		return c.visitAssignment(n)
	case syntax.NodeOperatorExpression:
		return c.visitOperator(n)
	case syntax.NodeUnaryExpression:
		return c.visitUnary(n)
	case syntax.NodeTernaryExpression, syntax.NodeIfExpression, syntax.NodeUnlessExpression:
		return c.visitConditional(n)
	case syntax.NodeWhileLoop, syntax.NodeUntilLoop, syntax.NodeForLoop, syntax.NodeCaseExpression, syntax.NodeBeginRescue:
		t, _ := c.visitStatement(n)
		return t
	case syntax.NodeMethodCall, syntax.NodeSafeNavigationCall:
		return c.visitCall(n)
	case syntax.NodeCallExpression, syntax.NodeCommandCall, syntax.NodeRequireCall:
		return c.visitCall(n)
	case syntax.NodeIndexExpression:
		recvType := rbstypes.UnknownType()
		if recv := n.Child("receiver"); recv != nil {
			recvType = c.visitExpr(recv)
		}
		var idxArgs []actualArg
		if args := n.Child("args"); args != nil {
			idxArgs = c.evalArgValues(args, false)
		}
		return c.checkReceiverCall(recvType, "[]", idxArgs, nil, n.Span)
	case syntax.NodeYieldStatement:
		return c.visitYield(n)
	case syntax.NodeLambda:
		c.visitLambda(n)
		return rbstypes.UnknownType()
	case syntax.NodeBlock, syntax.NodeDoBlock:
		c.visitBlock(n, nil)
		return rbstypes.UnknownType()
	case syntax.NodeReturnStatement:
		return c.visitReturn(n)
	case syntax.NodeBreakStatement, syntax.NodeNextStatement:
		if args := n.Child("args"); args != nil {
			c.visitArgList(args)
		}
		return rbstypes.UnknownType()
	case syntax.NodeRedoStatement, syntax.NodeRetryStatement:
		return rbstypes.UnknownType()
	}
	return rbstypes.UnknownType()
}

func percentLiteralKind(txt string, kind byte) bool {
	return len(txt) >= 2 && txt[0] == '%' && txt[1] == kind
}

func (c *checker) visitNestedExpr(n *syntax.Node) {
	if n == nil {
		return
	}
	switch n.Kind {
	case syntax.NodeComment, syntax.NodeTrivia, syntax.NodeToken, syntax.NodeErrorNode,
		syntax.NodeUnsupportedNode, syntax.NodeMissingToken:
		return
	}
	_ = c.visitExpr(n)
}

func (c *checker) visitAssignment(n *syntax.Node) rbstypes.Type {
	op := n.Extra
	left := n.Child("left")
	right := n.Child("right")
	var rhsType rbstypes.Type = rbstypes.UnknownType()
	if right != nil {
		rhsType = c.visitExpr(right)
	}
	if left == nil {
		return rhsType
	}
	if op != "=" {
		// Compound assignment result is conservatively unknown; widen local
		// values (including declared parameters) so stale narrow types do not
		// cause false positives.
		if left.Kind == syntax.NodeVariableReference {
			name := strings.TrimSpace(nodeText(c.src, left))
			if name != "" && !strings.HasPrefix(name, "@") && !strings.HasPrefix(name, "$") {
				c.locals[name] = rbstypes.UnknownType()
			}
		}
		return rbstypes.UnknownType()
	}
	switch left.Kind {
	case syntax.NodeMethodCall, syntax.NodeSafeNavigationCall:
		return c.checkSetterAssignment(left, rhsType, right, n)
	case syntax.NodeIndexExpression:
		return c.checkIndexedWriteAssignment(left, rhsType, right, n)
	case syntax.NodeVariableReference:
		name := strings.TrimSpace(nodeText(c.src, left))
		if strings.HasPrefix(name, "@") && !strings.HasPrefix(name, "@@") {
			if exp, ok := c.env.LookupIvar(c.owner, name, c.ivarIsSingleton()); ok {
				if c.checkType(exp, rhsType, assignmentSpan(right, n), "types/assignment-type-mismatch", fmt.Sprintf("assignment to %s type mismatch", name)) {
					return rbstypes.UnknownType()
				}
			}
			return rhsType
		}
		if strings.HasPrefix(name, "$") {
			if exp, ok := c.env.LookupConstant("", "global:"+name); ok {
				if c.checkType(exp, rhsType, assignmentSpan(right, n), "types/assignment-type-mismatch", fmt.Sprintf("assignment to %s type mismatch", name)) {
					return rbstypes.UnknownType()
				}
			}
			return rhsType
		}
		if exp, ok := c.declared[name]; ok {
			if c.checkType(exp, rhsType, assignmentSpan(right, n), "types/assignment-type-mismatch", fmt.Sprintf("assignment to %s type mismatch", name)) {
				c.locals[name] = rbstypes.UnknownType()
				return rbstypes.UnknownType()
			}
			if rhsType.Kind == rbstypes.Unknown {
				c.locals[name] = rbstypes.UnknownType()
			} else {
				c.locals[name] = rhsType
			}
			return rhsType
		}
		c.locals[name] = rhsType
		return rhsType
	case syntax.NodeConstantReference:
		raw := strings.TrimSpace(nodeText(c.src, left))
		name := strings.TrimPrefix(raw, "::")
		if exp, ok := c.env.ResolveConstantReference(c.owner, raw); ok {
			if c.checkType(exp, rhsType, assignmentSpan(right, n), "types/assignment-type-mismatch", fmt.Sprintf("assignment to %s type mismatch", name)) {
				return rbstypes.UnknownType()
			}
		}
		return rhsType
	case syntax.NodeArgumentList:
		// Multiple assignment: evaluate targets conservatively.
		for _, t := range left.Children {
			if t.Kind == syntax.NodeVariableReference {
				name := strings.TrimSpace(nodeText(c.src, t))
				if name != "" && !strings.HasPrefix(name, "@") && !strings.HasPrefix(name, "$") {
					c.locals[name] = rbstypes.UnknownType()
				}
			}
		}
		return rhsType
	}
	return rhsType
}

func (c *checker) checkIndexedWriteAssignment(left *syntax.Node, rhsType rbstypes.Type, right, assign *syntax.Node) rbstypes.Type {
	if left == nil {
		return rhsType
	}
	recvType := rbstypes.UnknownType()
	if recv := left.Child("receiver"); recv != nil {
		recvType = c.visitExpr(recv)
	}
	var args []actualArg
	if a := left.Child("args"); a != nil {
		args = c.evalArgValues(a, false)
	}
	args = append(args, actualArg{typ: rhsType, span: assignmentSpan(right, assign)})
	recvType = c.resolveReceiverAlias(recvType)
	if recvType.Kind == rbstypes.Unknown || recvType.Kind == rbstypes.Optional || recvType.Kind == rbstypes.Union {
		return rhsType
	}
	owner, kind := receiverOwnerKind(recvType)
	if owner == "" {
		return rhsType
	}
	sig := c.env.LookupMethod(owner, "[]=", kind)
	if sig == nil {
		return rhsType
	}
	sig = c.substituteReceiverMethod(sig, recvType)
	if sig.Sig.UntypedArgs {
		return rhsType
	}
	before := len(c.diags)
	c.checkArgsAgainst(owner+sepFor(kind)+"[]=", sig.Sig.Params, sig.Sig.Params, args, assign.Span,
		"types/argument-type-mismatch", "argument type mismatch")
	if len(c.diags) > before {
		return rbstypes.UnknownType()
	}
	return rhsType
}

func receiverOwnerKind(recvType rbstypes.Type) (string, string) {
	switch recvType.Kind {
	case rbstypes.Singleton:
		return recvType.Name, "singleton-method"
	case rbstypes.Class, rbstypes.Interface, rbstypes.Alias:
		return recvType.Name, "instance-method"
	case rbstypes.Literal:
		return literalBaseName(recvType), "instance-method"
	case rbstypes.Base:
		if recvType.Base == "bool" {
			return "TrueClass", "instance-method"
		}
		if recvType.Base == "nil" {
			return "NilClass", "instance-method"
		}
	}
	return "", ""
}

func (c *checker) checkSetterAssignment(left *syntax.Node, rhsType rbstypes.Type, right, assign *syntax.Node) rbstypes.Type {
	if left == nil {
		return rhsType
	}
	name := strings.TrimSpace(nodeText(c.src, left.Child("callee")))
	recvType := c.selfType
	if recv := left.Child("receiver"); recv != nil {
		recvType = c.visitExpr(recv)
	}
	if name == "" {
		return rhsType
	}
	if left.Kind == syntax.NodeSafeNavigationCall {
		if recvType.Kind == rbstypes.Unknown || recvType.Kind == rbstypes.Optional || recvType.Kind == rbstypes.Union ||
			(recvType.Kind == rbstypes.Base && (recvType.Base == "nil" || recvType.Base == "untyped")) {
			return rhsType
		}
	}
	recvType = c.resolveReceiverAlias(recvType)
	if recvType.Kind == rbstypes.Unknown || recvType.Kind == rbstypes.Optional || recvType.Kind == rbstypes.Union {
		return rhsType
	}
	owner, kind := receiverOwnerKind(recvType)
	if owner == "" {
		return rhsType
	}
	setterName := name
	if !strings.HasSuffix(setterName, "=") {
		setterName += "="
	}
	sig := c.env.LookupMethod(owner, setterName, kind)
	if sig == nil {
		return rhsType
	}
	sig = c.substituteReceiverMethod(sig, recvType)
	if sig.Sig.UntypedArgs {
		return rhsType
	}
	before := len(c.diags)
	c.checkArgsAgainst(owner+sepFor(kind)+setterName, sig.Sig.Params, sig.Sig.Params,
		[]actualArg{{typ: rhsType, span: assignmentSpan(right, assign)}}, assign.Span,
		"types/argument-type-mismatch", "argument type mismatch")
	if len(c.diags) > before {
		return rbstypes.UnknownType()
	}
	return rhsType
}

func assignmentSpan(right, assign *syntax.Node) syntax.Span {
	if right != nil {
		return right.Span
	}
	return assign.Span
}

func (c *checker) visitOperator(n *syntax.Node) rbstypes.Type {
	op := n.Extra
	left := n.Child("left")
	right := n.Child("right")
	if op == "&&" || op == "and" || op == "||" || op == "or" {
		if left == nil || right == nil {
			if left != nil {
				_ = c.visitExpr(left)
			}
			if right != nil {
				_ = c.visitExpr(right)
			}
			return rbstypes.UnknownType()
		}
		lt := c.visitExpr(left)
		afterLeft := copyTypeMap(c.locals)
		c.locals = copyTypeMap(afterLeft)
		rt := c.visitExpr(right)
		afterRight := copyTypeMap(c.locals)
		info := c.truthParts(lt, 0)
		reachableRight, guaranteedRight := true, false
		if op == "&&" || op == "and" {
			if info.known {
				reachableRight = info.hasTruthy
				guaranteedRight = info.hasTruthy && !info.hasFalsy
			}
		} else {
			if info.known {
				reachableRight = info.hasFalsy
				guaranteedRight = info.hasFalsy && !info.hasTruthy
			}
		}
		switch {
		case !reachableRight:
			c.locals = afterLeft
		case guaranteedRight:
			c.locals = afterRight
		default:
			c.mergeConditionalLocals(afterLeft, []map[string]rbstypes.Type{afterRight})
		}
		if op == "&&" || op == "and" {
			return c.binaryAnd(lt, rt)
		}
		return c.binaryOr(lt, rt)
	}
	var lt, rt rbstypes.Type = rbstypes.UnknownType(), rbstypes.UnknownType()
	if left != nil {
		lt = c.visitExpr(left)
	}
	if right != nil {
		rt = c.visitExpr(right)
	}
	switch op {
	case "..", "...":
		if c.env.HasClass("Range") {
			return rbstypes.NamedArgs("Range", rbstypes.UnknownType())
		}
		return rbstypes.UnknownType()
	}
	// Lower operators to method calls when receiver class and signature exist.
	if left != nil && right != nil {
		return c.checkReceiverCall(lt, op, []actualArg{{typ: rt, span: right.Span}}, nil, right.Span)
	}
	return rbstypes.UnknownType()
}

func (c *checker) visitUnary(n *syntax.Node) rbstypes.Type {
	op := n.Extra
	operand := n.Child("operand")
	if operand == nil {
		return rbstypes.UnknownType()
	}
	t := c.visitExpr(operand)
	switch op {
	case "!", "not":
		return rbstypes.BaseType("bool")
	case "~":
		// Lower unary ~ to its method signature when a known receiver method
		// exists; otherwise remain unknown (never assume boolean).
		return c.checkReceiverCall(t, "~", nil, nil, operand.Span)
	case "+", "-":
		if strings.HasPrefix(t.Render(), "Integer") || strings.HasPrefix(t.Render(), "Float") || strings.HasPrefix(t.Render(), "Numeric") {
			return t
		}
		return rbstypes.UnknownType()
	case "*", "**", "&":
		// Splat/dynamic forwarding marker.
		return rbstypes.UnknownType()
	}
	return rbstypes.UnknownType()
}

func (c *checker) visitYield(n *syntax.Node) rbstypes.Type {
	var args []actualArg
	if a := n.Child("args"); a != nil {
		args = c.evalArgValues(a, true)
	}
	if c.methodSig == nil || c.methodSig.Block == nil {
		return rbstypes.UnknownType()
	}
	blk := c.methodSig.Block
	if len(args) > 0 && !blk.UntypedArgs {
		c.checkArgsAgainst(c.methodID+" block yield", blk.Params, blk.Params, args, n.Span, "types/block-type-mismatch", "block argument type mismatch")
	}
	return blk.Return
}

func (c *checker) visitCall(n *syntax.Node) rbstypes.Type {
	if n.Kind == syntax.NodeRequireCall {
		if a := n.Child("args"); a != nil {
			_ = c.visitArgList(a)
		}
		return rbstypes.UnknownType()
	}
	var recvType rbstypes.Type
	name := ""
	switch n.Kind {
	case syntax.NodeMethodCall, syntax.NodeSafeNavigationCall:
		if recv := n.Child("receiver"); recv != nil {
			recvType = c.visitExpr(recv)
		}
		name = strings.TrimSpace(nodeText(c.src, n.Child("callee")))
		if n.Kind == syntax.NodeSafeNavigationCall {
			if recvType.Kind == rbstypes.Unknown || recvType.Kind == rbstypes.Base && (recvType.Base == "nil" || recvType.Base == "untyped") {
				// Still evaluate args/block for nested calls.
				if a := n.Child("args"); a != nil {
					c.visitArgList(a)
				}
				if b := n.Child("block"); b != nil {
					c.visitBlock(b, nil)
				}
				return rbstypes.UnknownType()
			}
		}
	case syntax.NodeCallExpression, syntax.NodeCommandCall:
		if n.Extra == "super" {
			if a := n.Child("args"); a != nil {
				_ = c.evalArgValues(a, true)
			}
			if b := n.Child("block"); b != nil {
				c.visitBlock(b, nil)
			}
			return rbstypes.UnknownType()
		}
		name = callName(c.src, n)
		recvType = c.selfType
		if recvType.Kind == rbstypes.Unknown {
			recvType = rbstypes.UnknownType()
		}
	default:
		return rbstypes.UnknownType()
	}
	if name == "" {
		// Dynamic/callee-expression calls still traverse nested arguments,
		// receiver/callee expressions, and blocks for diagnostics.
		for _, ch := range n.Children {
			switch ch.Field {
			case "args":
				c.visitArgList(ch)
			case "block":
				c.visitBlock(ch, nil)
			case "callee", "receiver":
				c.visitNestedExpr(ch)
			}
		}
		return rbstypes.UnknownType()
	}
	if (n.Kind == syntax.NodeCallExpression || n.Kind == syntax.NodeCommandCall) && isVisibilityWrapperCall(name) {
		c.visitVisibilityWrapperArgs(n)
		return rbstypes.UnknownType()
	}
	if isDynamicMethod(name) {
		if a := n.Child("args"); a != nil {
			c.visitArgList(a)
		}
		if b := n.Child("block"); b != nil {
			c.visitBlock(b, nil)
		}
		return rbstypes.UnknownType()
	}
	var args []actualArg
	if a := n.Child("args"); a != nil {
		args = c.evalArgValues(a, true)
	}
	blockNode := n.Child("block")
	// attr/include/etc class-level DSL calls are not instance checks.
	if !c.inMethod && (name == "attr_reader" || name == "attr_writer" || name == "attr_accessor" || name == "include" || name == "extend" || name == "prepend") {
		if blockNode != nil {
			c.visitBlock(blockNode, nil)
		}
		return rbstypes.UnknownType()
	}
	ret := c.checkReceiverCall(recvType, name, args, blockNode, n.Span)
	return ret
}

func (c *checker) visitVisibilityWrapperArgs(n *syntax.Node) {
	for _, arg := range callArgNodes(n) {
		if arg == nil {
			continue
		}
		switch arg.Kind {
		case syntax.NodeMethodDefinition, syntax.NodeSingletonMethodDefinition:
			c.visitMethod(arg)
		case syntax.NodeClassDefinition:
			c.visitClass(arg, false)
		case syntax.NodeModuleDefinition:
			c.visitModule(arg)
		case syntax.NodeCallExpression, syntax.NodeCommandCall:
			if isVisibilityWrapperCall(callName(c.src, arg)) {
				c.visitVisibilityWrapperArgs(arg)
			} else {
				_ = c.visitCall(arg)
			}
		case syntax.NodeComment, syntax.NodeTrivia, syntax.NodeToken, syntax.NodeMissingToken:
		default:
			_ = c.visitExpr(arg)
		}
	}
}

func isDynamicMethod(name string) bool {
	switch name {
	case "send", "__send__", "public_send", "method_missing", "define_method", "define_singleton_method",
		"eval", "instance_eval", "class_eval", "module_eval", "const_get", "respond_to?", "method", "public_method",
		"instance_variable_get", "instance_variable_set", "binding", "tap", "then", "itself":
		return true
	}
	return false
}

func (c *checker) resolveReceiverAlias(t rbstypes.Type) rbstypes.Type {
	if c == nil || c.env == nil {
		return t
	}
	switch t.Kind {
	case rbstypes.Class, rbstypes.Interface, rbstypes.Alias:
		if def, ok := c.env.ResolveAlias(t.Name, t.Args); ok && def.Kind != rbstypes.Unknown {
			if def.Kind == rbstypes.Class || def.Kind == rbstypes.Interface || def.Kind == rbstypes.Alias {
				return def
			}
		}
	case rbstypes.Singleton:
		if def, ok := c.env.ResolveAlias(t.Name, nil); ok && def.Kind == rbstypes.Class && def.Name != "" {
			return rbstypes.Type{Kind: rbstypes.Singleton, Name: def.Name}
		}
	}
	return t
}

func (c *checker) checkReceiverCall(recvType rbstypes.Type, name string, args []actualArg, blockNode *syntax.Node, callSpan syntax.Span) rbstypes.Type {
	// Safe navigation on optional/union is unknown; check known class only.
	if recvType.Kind == rbstypes.Unknown || recvType.Kind == rbstypes.Optional || recvType.Kind == rbstypes.Union {
		if blockNode != nil {
			c.visitBlock(blockNode, nil)
		}
		return rbstypes.UnknownType()
	}
	recvType = c.resolveReceiverAlias(recvType)
	if recvType.Kind == rbstypes.Unknown || recvType.Kind == rbstypes.Optional || recvType.Kind == rbstypes.Union {
		if blockNode != nil {
			c.visitBlock(blockNode, nil)
		}
		return rbstypes.UnknownType()
	}
	owner := ""
	kind := "instance-method"
	if recvType.Kind == rbstypes.Singleton {
		owner = recvType.Name
		kind = "singleton-method"
	} else if recvType.Kind == rbstypes.Class || recvType.Kind == rbstypes.Interface || recvType.Kind == rbstypes.Alias {
		owner = recvType.Name
		kind = "instance-method"
	} else if recvType.Kind == rbstypes.Literal {
		// Literal values fall back to literal base class.
		base := literalBaseName(recvType)
		owner = base
	} else if recvType.Kind == rbstypes.Base && recvType.Base == "bool" {
		owner = "TrueClass"
	} else if recvType.Kind == rbstypes.Base && recvType.Base == "nil" {
		owner = "NilClass"
	}
	if owner == "" {
		if blockNode != nil {
			c.visitBlock(blockNode, nil)
		}
		return rbstypes.UnknownType()
	}
	// Constructors: an explicit singleton self.new signature takes precedence;
	// otherwise Class.new maps to instance initialize and returns owner.
	if kind == "singleton-method" && name == "new" {
		if explicit := c.env.LookupMethod(owner, "new", "singleton-method"); explicit != nil {
			explicit = c.substituteReceiverMethod(explicit, recvType)
			return c.applySignature(owner+".new", explicit, args, blockNode, callSpan)
		}
		if sig := c.env.LookupMethod(owner, "initialize", "instance-method"); sig != nil {
			if !sig.Sig.UntypedArgs {
				c.checkArgsAgainst(owner+".new", sig.Sig.Params, sig.Sig.Params, args, callSpan, "types/argument-type-mismatch", "argument type mismatch")
			}
			if blockNode != nil {
				c.visitBlock(blockNode, sig.Sig.Block)
			}
		} else if blockNode != nil {
			c.visitBlock(blockNode, nil)
		}
		if c.env.HasClass(owner) {
			return rbstypes.Named(owner)
		}
		return rbstypes.UnknownType()
	}
	sig := c.env.LookupMethod(owner, name, kind)
	if sig == nil {
		if blockNode != nil {
			c.visitBlock(blockNode, nil)
		}
		return rbstypes.UnknownType()
	}
	sig = c.substituteReceiverMethod(sig, recvType)
	return c.applySignature(owner+sepFor(kind)+name, sig, args, blockNode, callSpan)
}

func (c *checker) substituteReceiverMethod(sig *Method, recvType rbstypes.Type) *Method {
	if sig == nil || c.env == nil {
		return sig
	}
	owner := recvType.Name
	args := recvType.Args
	if recvType.Kind == rbstypes.Singleton && recvType.Inner != nil {
		owner = recvType.Inner.Name
		args = recvType.Inner.Args
	}
	if owner == "" {
		return sig
	}
	params, ok := c.env.GenericParams(owner)
	if !ok || len(params) == 0 || len(args) > len(params) {
		return sig
	}
	for i := len(args); i < len(params); i++ {
		if params[i].Default == nil {
			return sig
		}
	}
	subst := make(map[string]rbstypes.Type, len(params))
	for i, p := range params {
		typ := rbstypes.UnknownType()
		if i < len(args) {
			typ = args[i]
		} else {
			typ = substituteAliasType(*p.Default, subst, map[string]bool{}, 0)
		}
		if p.Name != "" {
			subst[p.Name] = typ
		}
	}
	if len(subst) == 0 {
		return sig
	}
	cp := *sig
	cp.Sig = substituteAliasMethod(sig.Sig, subst, map[string]bool{}, 0)
	return &cp
}

func (c *checker) applySignature(label string, sig *Method, args []actualArg, blockNode *syntax.Node, callSpan syntax.Span) rbstypes.Type {
	if sig == nil {
		return rbstypes.UnknownType()
	}
	if !sig.Sig.UntypedArgs {
		c.checkArgsAgainst(label, sig.Sig.Params, sig.Sig.Params, args, callSpan, "types/argument-type-mismatch", "argument type mismatch")
	}
	if blockNode != nil {
		c.visitBlock(blockNode, sig.Sig.Block)
	}
	ret := sig.Sig.Return
	if ret.Kind == rbstypes.Unknown || (ret.Kind == rbstypes.Base && (ret.Base == "untyped" || ret.Base == "void")) {
		return rbstypes.UnknownType()
	}
	return ret
}

func literalBaseName(t rbstypes.Type) string {
	switch t.LiteralKind {
	case "string":
		return "String"
	case "symbol":
		return "Symbol"
	case "integer":
		return "Integer"
	case "float":
		return "Float"
	}
	return ""
}

func (c *checker) checkArgsAgainst(name string, _ []rbstypes.Param, params []rbstypes.Param, args []actualArg, span syntax.Span, code, label string) {
	if len(args) == 0 {
		// Still validate required arity below.
	}
	hasUnknown := false
	hasKeyword := false
	var positional []actualArg
	for _, a := range args {
		if a.splat || a.unknown || a.ambiguousHash {
			hasUnknown = true
		}
		if a.keyword != "" {
			hasKeyword = true
			continue
		}
		if !a.splat && !a.unknown {
			positional = append(positional, a)
		}
	}
	// Determine positional parameter bounds and keyword requirements.
	var req, opt int
	var rest, keyrest bool
	reqKw := map[string]rbstypes.Type{}
	hasKeyParams := false
	for _, p := range params {
		switch p.Kind {
		case "req", "trailing":
			req++
		case "opt":
			opt++
		case "rest":
			rest = true
		case "key":
			hasKeyParams = true
			reqKw[p.Keyword] = p.Type
		case "keyopt":
			hasKeyParams = true
		case "keyrest":
			keyrest = true
			hasKeyParams = true
		}
	}
	// Unknown/splat arguments and keyword arguments passed to methods
	// without keyword parameters (Ruby hash argument ambiguity) skip arity
	// and conservative type checks.
	if hasUnknown || (hasKeyword && !hasKeyParams) {
		return
	}
	if !hasUnknown {
		if !rest && len(positional) > req+opt {
			c.addDiag(code, fmt.Sprintf("%s: wrong number of arguments (expected %d..%d, got %d)", name, req, req+opt, len(positional)), span)
			return
		}
		if len(positional) < req {
			c.addDiag(code, fmt.Sprintf("%s: wrong number of arguments (expected at least %d, got %d)", name, req, len(positional)), span)
			return
		}
		if hasKeyParams && len(reqKw) > 0 {
			seen := map[string]bool{}
			for _, a := range args {
				if a.keyword != "" {
					seen[a.keyword] = true
				}
			}
			var missing []string
			for k := range reqKw {
				if !seen[k] {
					missing = append(missing, k)
				}
			}
			if len(missing) > 0 {
				sort.Strings(missing)
				c.addDiag(code, fmt.Sprintf("%s: missing required keyword argument(s): %s", name, strings.Join(missing, ", ")), span)
				return
			}
		}
	}
	if hasUnknown || hasKeyword && !hasKeyParams {
		return
	}
	// Match positional params in order (req, opt, trailing; rest consumes only
	// the middle arguments, reserving trailing parameters at the end).
	trailingSuffix := make([]int, len(params)+1)
	for i := len(params) - 1; i >= 0; i-- {
		trailingSuffix[i] = trailingSuffix[i+1]
		if params[i].Kind == "trailing" {
			trailingSuffix[i]++
		}
	}
	pi := 0
	ai := 0
	for idx, p := range params {
		if p.Kind == "key" || p.Kind == "keyopt" || p.Kind == "keyrest" || p.Kind == "block" {
			continue
		}
		switch p.Kind {
		case "req", "opt", "trailing":
			if ai >= len(positional) {
				continue
			}
			a := positional[ai]
			ai++
			pi++
			if p.Type.Kind != rbstypes.Unknown {
				if ok, known := rbstypes.Compatible(p.Type, a.typ, c.env); known && !ok {
					c.addDiag(code, fmt.Sprintf("%s: %s (argument %d): expected %s, got %s", name, label, pi, p.Type.Render(), a.typ.Render()), a.span)
				}
			}
		case "rest":
			restLimit := len(positional) - trailingSuffix[idx+1]
			if restLimit < ai {
				restLimit = ai
			}
			for ; ai < restLimit; ai++ {
				a := positional[ai]
				if p.Type.Kind != rbstypes.Unknown {
					if ok, known := rbstypes.Compatible(p.Type, a.typ, c.env); known && !ok {
						c.addDiag(code, fmt.Sprintf("%s: %s (rest argument): expected %s, got %s", name, label, p.Type.Render(), a.typ.Render()), a.span)
					}
				}
			}
		}
	}
	_ = keyrest
	// Check keyword argument types when expected keyword names match.
	if hasKeyword {
		for _, a := range args {
			if a.keyword == "" {
				continue
			}
			for _, p := range params {
				if (p.Kind == "key" || p.Kind == "keyopt") && p.Keyword == a.keyword && p.Type.Kind != rbstypes.Unknown {
					if ok, known := rbstypes.Compatible(p.Type, a.typ, c.env); known && !ok {
						c.addDiag(code, fmt.Sprintf("%s: %s (keyword %s): expected %s, got %s", name, label, a.keyword, p.Type.Render(), a.typ.Render()), a.span)
					}
				}
			}
		}
	}
}

func isRequiredParam(p rbstypes.Param) bool {
	// RBS optional keyword params are represented as opt? F13 Param.Kind for
	// keyword is "key" and optional indicator may be in Name; conservatively
	// treat all key params with Keyword set as required unless Name? The RBS
	// parser sets Kind "key" for both "key: T" and "?key: T" (distinguished by
	// Param.Kind/Name?); inspect: optional keyword uses Kind "key" and Name may
	// begin "?"? We conservatively only require when Kind is "key" and Type
	// known; if optional metadata unavailable this might false-positive, so
	// only enforce required keywords when all params are key/req? Keep safe:
	// check p.Kind == "key" and p.Name == "" (RBS parser sets NoType etc).
	return p.Kind == "key"
}

func (c *checker) visitBlock(block *syntax.Node, expected *rbstypes.Block) {
	if block == nil {
		return
	}
	c.visitClosure(block.Child("params"), block.Child("body"), expected, collectClauses(block))
}

func collectClauses(n *syntax.Node) []*syntax.Node {
	var out []*syntax.Node
	for _, ch := range n.Children {
		if ch.Kind == syntax.NodeRescueClause || ch.Kind == syntax.NodeElseClause || ch.Kind == syntax.NodeEnsureClause {
			out = append(out, ch)
		}
	}
	return out
}

func (c *checker) visitParameterDefaults(params *syntax.Node) {
	if params == nil {
		return
	}
	saved := copyTypeMap(c.locals)
	var walk func(*syntax.Node)
	walk = func(n *syntax.Node) {
		if n == nil || c.ctx.Err() != nil {
			return
		}
		if n.Field == "default" {
			c.locals = copyTypeMap(saved)
			c.visitNestedExpr(n)
			c.locals = copyTypeMap(saved)
			return
		}
		for _, ch := range n.Children {
			walk(ch)
		}
	}
	walk(params)
	c.locals = copyTypeMap(saved)
}

func (c *checker) visitLambda(n *syntax.Node) {
	block := n.Child("block")
	params := n.Child("params")
	body := (*syntax.Node)(nil)
	var clauses []*syntax.Node
	if block != nil {
		if params == nil {
			params = block.Child("params")
		}
		body = block.Child("body")
		clauses = collectClauses(block)
	}
	savedInLambda := c.inLambda
	c.inLambda = true
	c.visitClosure(params, body, nil, clauses)
	c.inLambda = savedInLambda
}

func (c *checker) visitClosure(paramsNode, body *syntax.Node, expected *rbstypes.Block, clauses []*syntax.Node) {
	savedLocals, savedDeclared := c.locals, c.declared
	savedBlockRet, savedBlockCode := c.blockReturn, c.blockCode
	c.blockReturn = nil
	c.blockCode = ""
	c.locals = copyTypeMap(c.locals)
	if c.locals == nil {
		c.locals = map[string]rbstypes.Type{}
	}
	c.declared = copyTypeMap(c.declared)
	if c.declared == nil {
		c.declared = map[string]rbstypes.Type{}
	}
	params := paramNames(c.src, paramsNode)
	shadowed := map[string]bool{}
	// Block/lambda parameters shadow outer locals and enclosing method
	// parameter declarations (including when expected block signature is unknown).
	for _, p := range params {
		for _, name := range p.allNames() {
			if name == "" {
				continue
			}
			shadowed[name] = true
			c.locals[name] = rbstypes.UnknownType()
			delete(c.declared, name)
		}
	}
	if expected != nil {
		if !expected.UntypedArgs {
			mapped := mapParamTypes(params, expected.Params)
			for name, t := range mapped {
				c.locals[name] = t
				c.declared[name] = t
			}
		}
		if expected.Return.Kind != rbstypes.Unknown && !(expected.Return.Kind == rbstypes.Base && (expected.Return.Base == "untyped" || expected.Return.Base == "void")) {
			rr := expected.Return
			c.blockReturn = &rr
			c.blockCode = "types/block-type-mismatch"
		}
	}
	c.visitParameterDefaults(paramsNode)
	preBodyLocals := copyTypeMap(c.locals)
	hasSiblingElse := false
	for _, ch := range clauses {
		if ch != nil && ch.Kind == syntax.NodeElseClause {
			hasSiblingElse = true
			break
		}
	}
	finalFlow := c.visitBodyFlow(body)
	if c.blockReturn != nil && !hasSiblingElse && !finalFlow.deflected && finalFlow.typ.Kind != rbstypes.Unknown && finalFlow.node != nil && finalFlow.node.Kind != syntax.NodeReturnStatement {
		c.checkType(*c.blockReturn, finalFlow.typ, finalFlow.node.Span, "types/block-type-mismatch", "block return type mismatch")
	}
	afterBodyLocals := copyTypeMap(c.locals)
	rescueStartLocals := mergePotentialLocals(preBodyLocals, afterBodyLocals)
	observedLocals := []map[string]rbstypes.Type{copyTypeMap(afterBodyLocals)}
	for _, ch := range clauses {
		startLocals := afterBodyLocals
		if ch.Kind == syntax.NodeRescueClause || ch.Kind == syntax.NodeEnsureClause {
			startLocals = rescueStartLocals
		}
		c.locals = copyTypeMap(startLocals)
		c.visitRescueClauseParts(ch)
		clauseBody := ch.Child("body")
		if clauseBody == nil {
			clauseBody = ch
		}
		clauseFlow := c.visitBodyFlow(clauseBody)
		skipResult := ch.Kind == syntax.NodeEnsureClause || (ch.Kind == syntax.NodeElseClause && finalFlow.deflected)
		if !skipResult && c.blockReturn != nil && !clauseFlow.deflected && clauseFlow.typ.Kind != rbstypes.Unknown && clauseFlow.node != nil && clauseFlow.node.Kind != syntax.NodeReturnStatement {
			c.checkType(*c.blockReturn, clauseFlow.typ, clauseFlow.node.Span, "types/block-type-mismatch", "block return type mismatch")
		}
		observedLocals = append(observedLocals, copyTypeMap(c.locals))
		c.locals = copyTypeMap(afterBodyLocals)
	}
	// Propagate conservative widening of pre-existing outer locals modified
	// inside the closure (shadowed parameters never leak outward).
	for name, oldT := range savedLocals {
		if shadowed[name] {
			continue
		}
		oldKey := rbstypes.FormatMethod(rbstypes.Method{Return: oldT})
		for _, obs := range observedLocals {
			newT, ok := obs[name]
			if !ok || rbstypes.FormatMethod(rbstypes.Method{Return: newT}) != oldKey {
				savedLocals[name] = rbstypes.UnknownType()
				break
			}
		}
	}
	c.locals, c.declared = savedLocals, savedDeclared
	c.blockReturn, c.blockCode = savedBlockRet, savedBlockCode
}

func (c *checker) checkType(expected, actual rbstypes.Type, span syntax.Span, code, label string) bool {
	if expected.Kind == rbstypes.Unknown || actual.Kind == rbstypes.Unknown {
		return false
	}
	if expected.Kind == rbstypes.Base && (expected.Base == "void" || expected.Base == "untyped" || expected.Base == "top") {
		return false
	}
	if actual.Kind == rbstypes.Base && (actual.Base == "void" || actual.Base == "untyped" || actual.Base == "top") {
		return false
	}
	ok, known := rbstypes.Compatible(expected, actual, c.env)
	if !known || ok {
		return false
	}
	c.addDiag(code, fmt.Sprintf("%s: expected %s, got %s", label, expected.Render(), actual.Render()), span)
	return true
}
