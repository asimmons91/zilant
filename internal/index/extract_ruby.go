package index

import (
	"fmt"
	"sort"
	"strings"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/parser"
	"github.com/asimmons91/zilant/internal/syntax"
	"github.com/asimmons91/zilant/internal/workspace"
)

type rubyScope struct {
	owner          string
	singleton      bool
	moduleFunction bool
	visibility     string
	conditional    bool
	inMethod       bool
	inBlock        bool
	suppressDecl   bool
	methodID       string
	scopeSpan      syntax.Span
	doc            bool
}

func (b *builder) extractRubyFile(fs *FileSummary, res *parser.Result, src []byte, fileID workspace.FileID, path string) {
	if b == nil || res == nil || res.Program == nil || res.Program.Root == nil {
		return
	}
	prevFile := b.currentFile
	b.currentFile = fs
	defer func() { b.currentFile = prevFile }()
	if res.LimitExceeded() || hasInvalidUTF8Diag(res.Diagnostics) {
		return
	}
	b.walkRuby(res.Program.Root, rubyScope{visibility: "public", scopeSpan: syntax.Span{Start: 0, End: len(src)}}, res, src, fileID, path, nil)
}

func hasInvalidUTF8Diag(diags []diag.Diagnostic) bool {
	for _, d := range diags {
		if d.Code == "syntax/invalid-utf8" {
			return true
		}
	}
	return false
}

func enclosingScopeID(sc rubyScope) string {
	if sc.methodID != "" {
		return sc.methodID
	}
	return sc.owner
}

func (b *builder) locFromParser(res *parser.Result, fileID workspace.FileID, path string, span syntax.Span) Location {
	if res != nil {
		return Location{FileID: fileID, Path: path, RawPath: path, Span: span, Range: res.Range(span)}
	}
	return Location{FileID: fileID, Path: path, RawPath: path, Span: span}
}

func nodeText(src []byte, n *syntax.Node) string {
	if n == nil {
		return ""
	}
	return syntax.RangeText(src, n.Span)
}

func rubyNodeBroken(n *syntax.Node) bool {
	if n == nil {
		return true
	}
	if n.Kind == syntax.NodeErrorNode || n.Kind == syntax.NodeUnsupportedNode || n.Kind == syntax.NodeMissingToken {
		return true
	}
	return n.Flags&(syntax.NodeFlagError|syntax.NodeFlagUnsupported|syntax.NodeFlagMissing) != 0
}

func subtreeHasErrors(n *syntax.Node) bool {
	if n == nil {
		return false
	}
	if n.Flags&(syntax.NodeFlagError|syntax.NodeFlagUnsupported|syntax.NodeFlagMissing) != 0 ||
		n.Kind == syntax.NodeErrorNode || n.Kind == syntax.NodeMissingToken || n.Kind == syntax.NodeUnsupportedNode {
		return true
	}
	for _, c := range n.Children {
		if subtreeHasErrors(c) {
			return true
		}
	}
	return false
}

func declarationAstBroken(n *syntax.Node) bool {
	if rubyNodeBroken(n) {
		return true
	}
	for _, role := range []string{"name", "end", "receiver", "superclass", "params"} {
		if subtreeHasErrors(n.Child(role)) {
			return true
		}
	}
	return false
}

func staticConstPath(src []byte, n *syntax.Node) (string, bool) {
	if n == nil || subtreeHasErrors(n) {
		return "", false
	}
	raw := strings.TrimSpace(nodeText(src, n))
	if raw == "" || strings.ContainsAny(raw, " \t\r\n()[]{}'\"`") {
		return "", false
	}
	body := strings.TrimPrefix(raw, "::")
	if body == "" {
		return "", false
	}
	parts := strings.Split(body, "::")
	for _, p := range parts {
		if p == "" || p[0] < 'A' || p[0] > 'Z' {
			return "", false
		}
		for _, r := range p {
			if !(r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
				return "", false
			}
		}
	}
	return raw, true
}

func (b *builder) resolveClassNamespace(currentOwner, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if b != nil && b.typeEnv != nil {
		if resolved, ok := b.typeEnv.ResolveClassReference(currentOwner, raw); ok && resolved != "" {
			return CanonicalNamespace(resolved)
		}
	}
	return CanonicalNamespaceID(currentOwner, raw, strings.HasPrefix(raw, "::"))
}

func (b *builder) walkRubyBody(n *syntax.Node, sc rubyScope, res *parser.Result, src []byte, fileID workspace.FileID, path string) {
	if n == nil {
		return
	}
	for _, ch := range n.Children {
		if b.ctx.Err() != nil {
			return
		}
		if ch == nil {
			continue
		}
		// Bare visibility/module_function directives change subsequent body
		// statement visibility/kind.
		if name, bare := bareVisibilityDirective(src, ch); bare {
			switch name {
			case "private":
				sc.visibility = "private"
			case "public":
				sc.visibility = "public"
			case "protected":
				sc.visibility = "protected"
			case "module_function":
				sc.moduleFunction = true
			}
			continue
		}
		b.walkRuby(ch, sc, res, src, fileID, path, n)
	}
}

func (b *builder) walkRubyBodyAndClauses(n *syntax.Node, sc rubyScope, res *parser.Result, src []byte, fileID workspace.FileID, path string) {
	if n == nil {
		return
	}
	body := n.Child("body")
	if body != nil {
		b.walkRuby(body, sc, res, src, fileID, path, n)
	}
	for _, ch := range n.Children {
		if ch == nil || ch == body {
			continue
		}
		switch ch.Kind {
		case syntax.NodeRescueClause, syntax.NodeEnsureClause, syntax.NodeElseClause:
			cs := sc
			cs.conditional = true
			b.walkRuby(ch, cs, res, src, fileID, path, n)
		}
	}
}

func unwrapSingleStatement(n *syntax.Node) *syntax.Node {
	for n != nil && n.Kind == syntax.NodeStatement && len(n.Children) == 1 {
		n = n.Children[0]
	}
	return n
}

func visibilityWrappedDeclaration(src []byte, n *syntax.Node) bool {
	n = unwrapSingleStatement(n)
	if n == nil {
		return false
	}
	switch n.Kind {
	case syntax.NodeMethodDefinition, syntax.NodeSingletonMethodDefinition,
		syntax.NodeClassDefinition, syntax.NodeModuleDefinition, syntax.NodeAliasStatement:
		return true
	case syntax.NodeCallExpression, syntax.NodeCommandCall, syntax.NodeMethodCall:
		switch callName(src, n) {
		case "attr_reader", "attr_writer", "attr_accessor", "attr", "alias_method",
			"private", "public", "protected", "module_function",
			"private_class_method", "public_class_method":
			return true
		}
	}
	return false
}

func bareVisibilityDirective(src []byte, n *syntax.Node) (string, bool) {
	for n != nil && n.Kind == syntax.NodeStatement && len(n.Children) == 1 {
		n = n.Children[0]
	}
	if n == nil {
		return "", false
	}
	name := strings.TrimSpace(nodeText(src, n))
	if n.Kind == syntax.NodeCallExpression || n.Kind == syntax.NodeCommandCall {
		name = callName(src, n)
	}
	switch name {
	case "private", "public", "protected", "module_function":
	default:
		return "", false
	}
	if n.Kind != syntax.NodeVariableReference && n.Kind != syntax.NodeCallExpression && n.Kind != syntax.NodeCommandCall {
		return "", false
	}
	if args := n.Child("args"); args != nil && len(args.Children) > 0 {
		return "", false
	}
	return name, true
}

func (b *builder) walkRuby(n *syntax.Node, sc rubyScope, res *parser.Result, src []byte, fileID workspace.FileID, path string, parent *syntax.Node) {
	if n == nil || b == nil || b.ctx.Err() != nil || rubyNodeBroken(n) {
		return
	}
	b.rubyDepth++
	defer func() { b.rubyDepth-- }()
	if b.rubyDepth > b.opts.MaxNestingDepth {
		b.limits.add("nesting", b.opts.MaxNestingDepth, b.rubyDepth, "ruby")
		addNestingLimitPhase(b.currentFile, "ruby")
		return
	}
	loc := func(span syntax.Span) Location { return b.locFromParser(res, fileID, path, span) }
	switch n.Kind {
	case syntax.NodeProgram, syntax.NodeStatementList, syntax.NodeBody:
		b.walkRubyBody(n, sc, res, src, fileID, path)
	case syntax.NodeStatement:
		for _, ch := range n.Children {
			b.walkRuby(ch, sc, res, src, fileID, path, n)
		}
	case syntax.NodeIfExpression, syntax.NodeUnlessExpression, syntax.NodeCaseExpression,
		syntax.NodeTernaryExpression, syntax.NodeConditionalExpression,
		syntax.NodeWhileLoop, syntax.NodeUntilLoop, syntax.NodeForLoop,
		syntax.NodeStatementModifier:
		cs := sc
		cs.conditional = true
		for _, ch := range n.Children {
			b.walkRuby(ch, cs, res, src, fileID, path, n)
		}
	case syntax.NodeBeginRescue:
		for _, ch := range n.Children {
			if ch.Kind == syntax.NodeRescueClause || ch.Kind == syntax.NodeEnsureClause || ch.Kind == syntax.NodeElseClause {
				cs := sc
				cs.conditional = true
				b.walkRuby(ch, cs, res, src, fileID, path, n)
			} else {
				b.walkRuby(ch, sc, res, src, fileID, path, n)
			}
		}
	case syntax.NodeRescueClause, syntax.NodeEnsureClause, syntax.NodeElseClause:
		cs := sc
		cs.conditional = true
		for _, ch := range n.Children {
			b.walkRuby(ch, cs, res, src, fileID, path, n)
		}
	case syntax.NodeSafeNavigationCall:
		cs := sc
		cs.conditional = true
		b.walkRubyCall(n, cs, res, src, fileID, path, loc)
	case syntax.NodeOperatorExpression:
		cs := sc
		if n.Extra == "&&" || n.Extra == "||" || n.Extra == "and" || n.Extra == "or" {
			cs.conditional = true
		}
		for _, ch := range n.Children {
			b.walkRuby(ch, cs, res, src, fileID, path, n)
		}
	case syntax.NodeAssignment:
		if n.Extra == "||=" || n.Extra == "&&=" {
			sc.conditional = true
		}
		b.walkRubyAssignment(n, sc, res, src, fileID, path, loc)
	case syntax.NodeClassDefinition:
		b.walkRubyClass(n, sc, res, src, fileID, path)
	case syntax.NodeModuleDefinition:
		b.walkRubyModule(n, sc, res, src, fileID, path)
	case syntax.NodeMethodDefinition, syntax.NodeSingletonMethodDefinition:
		b.walkRubyMethod(n, sc, res, src, fileID, path)
	case syntax.NodeAliasStatement:
		b.walkRubyAlias(n, sc, res, src, fileID, path)
	case syntax.NodeCallExpression, syntax.NodeCommandCall, syntax.NodeMethodCall:
		b.walkRubyCall(n, sc, res, src, fileID, path, loc)
	case syntax.NodeRequireCall:
		// Require references are joined from F18 resolution data; still walk
		// arguments for nested references/render targets.
		for _, ch := range n.Children {
			b.walkRuby(ch, sc, res, src, fileID, path, n)
		}
	case syntax.NodeIndexExpression:
		if b.walkRenderTarget(n, sc, res, src, fileID, path, parent) {
			return
		}
		for _, ch := range n.Children {
			b.walkRuby(ch, sc, res, src, fileID, path, n)
		}
	case syntax.NodeConstantReference:
		if !subtreeHasErrors(n) {
			raw := strings.TrimSpace(nodeText(src, n))
			if raw != "" && !strings.ContainsAny(raw, " \t\r\n") {
				b.addReference(Reference{
					ID:   referenceID(fileID, n.Span, ReferenceConstant, raw),
					Kind: ReferenceConstant, Name: raw, Source: SourceRuby,
					Location: loc(n.Span), EnclosingSymbol: enclosingScopeID(sc),
				})
			}
		}
		for _, ch := range n.Children {
			b.walkRuby(ch, sc, res, src, fileID, path, n)
		}
	case syntax.NodeBlock, syntax.NodeDoBlock:
		b.walkRubyBlock(n, sc, res, src, fileID, path)
	case syntax.NodeLambda:
		b.walkRubyLambda(n, sc, res, src, fileID, path)
	default:
		for _, ch := range n.Children {
			b.walkRuby(ch, sc, res, src, fileID, path, n)
		}
	}
}

func (b *builder) walkRubyClass(n *syntax.Node, sc rubyScope, res *parser.Result, src []byte, fileID workspace.FileID, path string) {
	if declarationAstBroken(n) {
		return
	}
	var owner string
	if n.Extra == "singleton" {
		recv := n.Child("receiver")
		owner = sc.owner
		if recv != nil {
			raw := strings.TrimSpace(nodeText(src, recv))
			if raw != "self" && raw != "" {
				p, ok := staticConstPath(src, recv)
				if !ok {
					b.addAmbiguity(AmbiguityRecord{
						Owner: sc.owner, Kind: "singleton-class", Status: StatusDynamic,
						Reason: "unresolved-singleton-class-receiver", Source: SourceRuby,
						Location: b.locFromParser(res, fileID, path, n.Span),
					})
					return
				}
				owner = b.resolveClassNamespace(sc.owner, p)
			}
		}
		if owner == "" {
			owner = "Object"
		}
		cs := sc
		cs.owner = owner
		cs.singleton = true
		cs.visibility = "public"
		cs.moduleFunction = false
		cs.scopeSpan = n.Span
		b.walkRubyBodyAndClauses(n, cs, res, src, fileID, path)
		return
	}
	rawName := strings.TrimSpace(nodeText(src, n.Child("name")))
	if rawName == "" || strings.ContainsAny(rawName, " \t\r\n") {
		return
	}
	full := CanonicalNamespaceID(sc.owner, rawName, strings.HasPrefix(rawName, "::"))
	if full == "" {
		return
	}
	if sc.inMethod || sc.inBlock || sc.suppressDecl {
		b.addAmbiguity(AmbiguityRecord{
			ID: full, Owner: sc.owner, Name: SimpleName(full), Kind: "class-definition",
			Status: StatusDynamic, Reason: "definition-in-dynamic-context", Source: SourceRuby,
			Location: b.locFromParser(res, fileID, path, n.Span),
		})
	} else {
		decl := Declaration{
			ID: full, SymbolID: full, Kind: SymbolClass, RawKind: "ruby-class",
			Source: SourceRuby, Layer: "ruby-fallback", Owner: OwnerOf(full), Name: SimpleName(full),
			Conditional: sc.conditional, Location: b.locFromParser(res, fileID, path, n.Span),
			Provenance: []string{"M1 parser AST class declaration"},
		}
		if sup := n.Child("superclass"); sup != nil && !subtreeHasErrors(sup) {
			if raw, ok := staticConstPath(src, sup); ok && raw != "" {
				decl.Superclass = raw
				supLoc := b.locFromParser(res, fileID, path, sup.Span)
				b.addRelation(Relation{
					ID: relationID(full, RelationSuperclass, raw, fileID, sup.Span), Kind: RelationSuperclass,
					SourceID: full, TargetName: raw, Status: RefUnknown, Source: SourceRuby,
					Location: supLoc, Provenance: []string{"M1 parser AST superclass"},
				})
				b.addReference(Reference{
					ID: referenceID(fileID, sup.Span, ReferenceType, raw), Kind: ReferenceType,
					Name: raw, Source: SourceRuby, Location: supLoc, EnclosingSymbol: full,
				})
			} else if strings.TrimSpace(nodeText(src, sup)) != "" {
				b.addAmbiguity(AmbiguityRecord{
					Owner: full, Kind: "superclass", Status: StatusDynamic,
					Reason: "unresolved-superclass-expression", Source: SourceRuby,
					Location: b.locFromParser(res, fileID, path, sup.Span),
				})
			}
		}
		b.addDeclaration(decl)
	}
	cs := sc
	cs.owner = full
	cs.singleton = false
	cs.visibility = "public"
	cs.moduleFunction = false
	cs.inMethod = false
	cs.inBlock = false
	cs.suppressDecl = sc.suppressDecl || sc.inMethod || sc.inBlock
	cs.scopeSpan = n.Span
	b.walkRubyBodyAndClauses(n, cs, res, src, fileID, path)
}

func (b *builder) walkRubyModule(n *syntax.Node, sc rubyScope, res *parser.Result, src []byte, fileID workspace.FileID, path string) {
	if declarationAstBroken(n) {
		return
	}
	rawName := strings.TrimSpace(nodeText(src, n.Child("name")))
	if rawName == "" || strings.ContainsAny(rawName, " \t\r\n") {
		return
	}
	full := CanonicalNamespaceID(sc.owner, rawName, strings.HasPrefix(rawName, "::"))
	if full == "" {
		return
	}
	if sc.inMethod || sc.inBlock || sc.suppressDecl {
		b.addAmbiguity(AmbiguityRecord{
			ID: full, Owner: sc.owner, Name: SimpleName(full), Kind: "module-definition",
			Status: StatusDynamic, Reason: "definition-in-dynamic-context", Source: SourceRuby,
			Location: b.locFromParser(res, fileID, path, n.Span),
		})
	} else {
		b.addDeclaration(Declaration{
			ID: full, SymbolID: full, Kind: SymbolModule, RawKind: "ruby-module",
			Source: SourceRuby, Layer: "ruby-fallback", Owner: OwnerOf(full), Name: SimpleName(full),
			Conditional: sc.conditional, Location: b.locFromParser(res, fileID, path, n.Span),
			Provenance: []string{"M1 parser AST module declaration"},
		})
	}
	cs := sc
	cs.owner = full
	cs.singleton = false
	cs.visibility = "public"
	cs.moduleFunction = false
	cs.inMethod = false
	cs.inBlock = false
	cs.suppressDecl = sc.suppressDecl || sc.inMethod || sc.inBlock
	cs.scopeSpan = n.Span
	b.walkRubyBodyAndClauses(n, cs, res, src, fileID, path)
}

func (b *builder) walkRubyMethod(n *syntax.Node, sc rubyScope, res *parser.Result, src []byte, fileID workspace.FileID, path string) {
	if declarationAstBroken(n) {
		return
	}
	owner := sc.owner
	name := strings.TrimSpace(nodeText(src, n.Child("name")))
	if name == "" || strings.ContainsAny(name, " \t\r\n") {
		return
	}
	kind := SymbolInstanceMethod
	if n.Kind == syntax.NodeSingletonMethodDefinition || sc.singleton {
		kind = SymbolSingletonMethod
	} else if sc.moduleFunction {
		kind = SymbolModuleFunction
	}
	if recv := n.Child("receiver"); recv != nil {
		kind = SymbolSingletonMethod
		rt := strings.TrimSpace(nodeText(src, recv))
		if rt != "self" {
			p, ok := staticConstPath(src, recv)
			if !ok {
				b.addAmbiguity(AmbiguityRecord{
					Owner: owner, Name: name, Kind: "method-definition", Status: StatusDynamic,
					Reason: "unresolved-singleton-receiver", Source: SourceRuby,
					Location: b.locFromParser(res, fileID, path, n.Span),
				})
				b.walkRubyMethodBody(n, sc, res, src, fileID, path, "")
				return
			}
			owner = b.resolveClassNamespace(owner, p)
		}
	}
	if owner == "" {
		owner = "Object"
	}
	id := CanonicalMethodID(owner, kind, name)
	if sc.inMethod || sc.inBlock || sc.suppressDecl {
		b.addAmbiguity(AmbiguityRecord{
			ID: id, Owner: owner, Name: name, Kind: "method-definition",
			Status: StatusDynamic, Reason: "definition-in-dynamic-context", Source: SourceRuby,
			Location: b.locFromParser(res, fileID, path, n.Span),
		})
		b.walkRubyMethodBody(n, sc, res, src, fileID, path, "")
		return
	}
	// Ensure owner namespace symbol exists? Not fabricated; owner may be external.
	params, sig := rubyParams(src, n.Child("params"), res, fileID, path, b)
	decl := Declaration{
		ID: id, SymbolID: id, Kind: kind, RawKind: "ruby-def",
		Source: SourceRuby, Layer: "ruby-fallback", Owner: owner, Name: name,
		Visibility: visibilityOrDefault(sc.visibility), Conditional: sc.conditional,
		Signature: &sig, Location: b.locFromParser(res, fileID, path, n.Span),
		Provenance: []string{"M1 parser AST method declaration"},
	}
	b.addDeclaration(decl)
	// Module-function methods are callable in singleton form via alias lookup.
	if kind == SymbolModuleFunction {
		// alias is derived in finalizeSymbols, not a separate declaration.
	}
	scopeID := id
	for _, p := range params {
		p.Kind = "param"
		p.ScopeID = scopeID
		p.ScopeSpan = n.Span
		p.Source = SourceRuby
		b.addLocalBinding(p)
	}
	b.walkRubyMethodBody(n, sc, res, src, fileID, path, id)
}

func visibilityOrDefault(v string) string {
	if v == "" {
		return "public"
	}
	return v
}

func (b *builder) walkRubyMethodBody(n *syntax.Node, sc rubyScope, res *parser.Result, src []byte, fileID workspace.FileID, path, methodID string) {
	// Walk parameter default expressions for references/render targets.
	if params := n.Child("params"); params != nil {
		var walkDefaults func(*syntax.Node)
		walkDefaults = func(p *syntax.Node) {
			for _, ch := range p.Children {
				if ch.Field == "default" || ch.Kind == syntax.NodeAssignment || ch.Kind == syntax.NodeOperatorExpression {
					b.walkRuby(ch, sc, res, src, fileID, path, p)
				} else if ch.Kind == syntax.NodeParameter || ch.Kind == syntax.NodeParameterList {
					walkDefaults(ch)
				}
			}
		}
		walkDefaults(params)
	}
	cs := sc
	cs.inMethod = true
	cs.inBlock = false
	cs.methodID = methodID
	cs.owner = ownerFromMethodID(methodID, sc.owner)
	cs.scopeSpan = n.Span
	b.walkRubyBodyAndClauses(n, cs, res, src, fileID, path)
}

func ownerFromMethodID(id, fallback string) string {
	if owner, _, _, ok := SplitMethodID(id); ok && owner != "" {
		return owner
	}
	if fallback != "" {
		return fallback
	}
	return "Object"
}

func rubyParams(src []byte, params *syntax.Node, res *parser.Result, fileID workspace.FileID, path string, b *builder) ([]LocalBinding, SignatureInfo) {
	sig := SignatureInfo{Untyped: true}
	if params == nil {
		return nil, sig
	}
	var bindings []LocalBinding
	var names []string
	var visit func(*syntax.Node)
	visit = func(n *syntax.Node) {
		if n == nil {
			return
		}
		if n.Kind == syntax.NodeParameterList {
			for _, c := range n.Children {
				visit(c)
			}
			return
		}
		if n.Kind == syntax.NodeParameter {
			nameNode := n.Child("name")
			if nameNode == nil {
				// Destructured parameters store nested parameter list in "params".
				if nested := n.Child("params"); nested != nil {
					visit(nested)
				}
				return
			}
			name := strings.TrimSpace(nodeText(src, nameNode))
			if name != "" && !strings.ContainsAny(name, " \t\r\n") {
				names = append(names, name)
				kind := "param"
				if n.Extra == "rest" || n.Extra == "keyword-rest" || n.Extra == "block" {
					kind = "param"
				}
				loc := b.locFromParser(res, fileID, path, nameNode.Span)
				bindings = append(bindings, LocalBinding{Name: name, Kind: kind, Location: loc})
			}
		}
	}
	visit(params)
	sig.ParamNames = append([]string(nil), names...)
	sig.ParamCount = len(names)
	return bindings, sig
}

func (b *builder) walkRubyAlias(n *syntax.Node, sc rubyScope, res *parser.Result, src []byte, fileID workspace.FileID, path string) {
	owner := sc.owner
	if owner == "" {
		owner = "Object"
	}
	newNode := n.Child("new")
	oldNode := n.Child("old")
	newName, newSingleton, ok1 := aliasTargetName(src, newNode)
	oldName, oldSingleton, ok2 := aliasTargetName(src, oldNode)
	if !ok1 || !ok2 || newName == "" || oldName == "" {
		b.addAmbiguity(AmbiguityRecord{
			Owner: owner, Kind: "alias", Status: StatusDynamic,
			Reason: "dynamic-alias-target", Source: SourceRuby,
			Location: b.locFromParser(res, fileID, path, n.Span),
		})
		return
	}
	kind := SymbolInstanceMethod
	oldKind := SymbolInstanceMethod
	if sc.singleton || newSingleton {
		kind = SymbolSingletonMethod
	}
	if sc.singleton || oldSingleton {
		oldKind = SymbolSingletonMethod
	}
	b.addRubyAlias(owner, kind, newName, oldName, oldKind, sc, res, src, fileID, path, n.Span)
}

func aliasTargetName(src []byte, n *syntax.Node) (name string, singleton bool, ok bool) {
	if n == nil || subtreeHasErrors(n) {
		return "", false, false
	}
	raw := strings.TrimSpace(nodeText(src, n))
	if raw == "" {
		return "", false, false
	}
	if strings.HasPrefix(raw, "self.") {
		return strings.TrimPrefix(raw, "self."), true, true
	}
	if n.Kind == syntax.NodeSymbolLiteral {
		name, ok := decodeSymbolLiteral(raw)
		return name, false, ok
	}
	if n.Kind == syntax.NodeMethodName || n.Kind == syntax.NodeVariableReference && strings.HasPrefix(raw, "$") {
		if strings.ContainsAny(raw, " \t\r\n") {
			return "", false, false
		}
		return strings.Trim(raw, ":'\""), false, true
	}
	return "", false, false
}

func (b *builder) addRubyAlias(owner string, kind SymbolKind, newName, oldName string, oldKind SymbolKind, sc rubyScope, res *parser.Result, src []byte, fileID workspace.FileID, path string, span syntax.Span) {
	if sc.inMethod || sc.inBlock || sc.suppressDecl {
		id := CanonicalAliasID(owner, kind, newName)
		b.addAmbiguity(AmbiguityRecord{
			ID: id, Owner: owner, Name: newName, Kind: "alias", Status: StatusDynamic,
			Reason: "alias-in-dynamic-context", Source: SourceRuby,
			Location: b.locFromParser(res, fileID, path, span),
		})
		return
	}
	id := CanonicalAliasID(owner, kind, newName)
	target := CanonicalMethodID(owner, oldKind, oldName)
	loc := b.locFromParser(res, fileID, path, span)
	decl := Declaration{
		ID: id, SymbolID: id, Kind: SymbolAlias, RawKind: "ruby-alias",
		Source: SourceRuby, Layer: "ruby-fallback", Owner: owner, Name: newName,
		Visibility: visibilityOrDefault(sc.visibility), AliasTarget: target, Conditional: sc.conditional,
		Location: loc, Provenance: []string{"M1 parser AST alias declaration"},
	}
	b.addDeclaration(decl)
	b.addRelation(Relation{
		ID: relationID(id, RelationAlias, target, fileID, span), Kind: RelationAlias,
		SourceID: id, TargetName: target, Status: RefUnknown, Source: SourceRuby,
		Location: loc, Provenance: []string{"M1 parser AST alias declaration"},
	})
	b.addReference(Reference{
		ID: referenceID(fileID, span, ReferenceAlias, target), Kind: ReferenceAlias,
		Name: target, Source: SourceRuby, Location: loc, EnclosingSymbol: owner,
	})
}

func (b *builder) walkRubyAssignment(n *syntax.Node, sc rubyScope, res *parser.Result, src []byte, fileID workspace.FileID, path string, loc func(syntax.Span) Location) {
	left := n.Child("left")
	right := n.Child("right")
	if left != nil && left.Kind == syntax.NodeVariableReference {
		raw := strings.TrimSpace(nodeText(src, left))
		if isLocalIdentifier(raw) {
			scopeID := sc.methodID
			if scopeID == "" {
				if sc.owner != "" {
					scopeID = sc.owner
				} else {
					scopeID = fileID.String()
				}
			}
			b.addLocalBinding(LocalBinding{
				Name: raw, Kind: "local", ScopeID: scopeID, ScopeSpan: sc.scopeSpan,
				Source: SourceRuby, Location: loc(left.Span),
			})
		}
	}
	if left != nil && left.Kind == syntax.NodeConstantReference && !subtreeHasErrors(left) {
		raw := strings.TrimSpace(nodeText(src, left))
		if raw != "" && !strings.ContainsAny(raw, " \t\r\n") {
			id := CanonicalConstantID(sc.owner, raw, strings.HasPrefix(raw, "::"))
			if sc.inMethod || sc.inBlock || sc.suppressDecl {
				b.addAmbiguity(AmbiguityRecord{
					ID: id, Owner: sc.owner, Name: SimpleName(id), Kind: "constant-assignment",
					Status: StatusDynamic, Reason: "definition-in-dynamic-context", Source: SourceRuby,
					Location: loc(n.Span),
				})
			} else if id != "" {
				cond := sc.conditional || n.Extra != "="
				decl := Declaration{
					ID: id, SymbolID: id, Kind: SymbolConstant, RawKind: "constant-assignment",
					Source: SourceRuby, Layer: "ruby-fallback", Owner: OwnerOf(id), Name: SimpleName(id),
					Conditional: cond, Location: loc(n.Span),
					Provenance: []string{"M1 parser AST constant assignment"},
				}
				// A plain constant assignment to another static constant is a
				// static alias candidate (e.g. NewName = OldName).
				if n.Extra == "=" && right != nil && right.Kind == syntax.NodeConstantReference {
					if targetRaw, ok := staticConstPath(src, right); ok {
						target := CanonicalConstantID(sc.owner, targetRaw, strings.HasPrefix(strings.TrimSpace(nodeText(src, right)), "::"))
						decl.AliasTarget = target
						b.addRelation(Relation{
							ID: relationID(id, RelationAlias, target, fileID, n.Span), Kind: RelationAlias,
							SourceID: id, TargetName: target, Status: RefUnknown, Source: SourceRuby,
							Location: loc(n.Span), Provenance: []string{"M1 parser AST constant alias"},
						})
					}
				}
				b.addDeclaration(decl)
			}
		}
		if right != nil {
			b.walkRuby(right, sc, res, src, fileID, path, n)
		}
		return
	}
	for _, ch := range n.Children {
		b.walkRuby(ch, sc, res, src, fileID, path, n)
	}
}

func isLocalIdentifier(raw string) bool {
	if raw == "" {
		return false
	}
	c := raw[0]
	if !(c == '_' || (c >= 'a' && c <= 'z')) {
		return false
	}
	for _, r := range raw {
		if !(r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
			return false
		}
	}
	switch raw {
	case "self", "nil", "true", "false", "__FILE__", "__LINE__", "__ENCODING__", "super", "yield":
		return false
	}
	return true
}

func isRubyDeclarationMacro(name string) bool {
	switch name {
	case "private", "public", "protected", "private_class_method", "public_class_method",
		"module_function", "private_constant", "attr_reader", "attr_writer", "attr_accessor",
		"attr", "include", "extend", "prepend", "alias_method":
		return true
	}
	return false
}

func (b *builder) walkRubyCall(n *syntax.Node, sc rubyScope, res *parser.Result, src []byte, fileID workspace.FileID, path string, loc func(syntax.Span) Location) {
	name := callName(src, n)
	if name == "" || strings.ContainsAny(name, " \t\r\n()[]{}") {
		for _, ch := range n.Children {
			b.walkRuby(ch, sc, res, src, fileID, path, n)
		}
		return
	}
	if n.Child("receiver") != nil && isRubyDeclarationMacro(name) {
		b.addMethodCallReference(n, name, sc, src, fileID, path, loc)
		for _, ch := range n.Children {
			b.walkRuby(ch, sc, res, src, fileID, path, n)
		}
		return
	}
	switch name {
	case "private", "public", "protected", "private_class_method", "public_class_method", "module_function", "private_constant":
		args := callArgNodes(n)
		cs := sc
		owner := sc.owner
		if owner == "" {
			owner = "Object"
		}
		if callHasDynamicArgs(n) {
			b.addAmbiguity(AmbiguityRecord{
				Owner: owner, Kind: name, Status: StatusDynamic,
				Reason: "dynamic-visibility-args", Source: SourceRuby, Location: loc(n.Span),
			})
		}
		for _, arg := range args {
			wrapped := unwrapSingleStatement(arg)
			if wrapped != nil && visibilityWrappedDeclaration(src, wrapped) {
				wcs := sc
				switch name {
				case "private", "public", "protected":
					wcs.visibility = name
				case "private_class_method":
					wcs.visibility = "private"
				case "public_class_method":
					wcs.visibility = "public"
				case "module_function":
					wcs.moduleFunction = true
				}
				b.walkRuby(wrapped, wcs, res, src, fileID, path, n)
				continue
			}
			if argName, ok := staticNameArg(src, arg); ok && argName != "" {
				switch name {
				case "private", "public", "protected":
					kind := SymbolInstanceMethod
					if sc.singleton {
						kind = SymbolSingletonMethod
					}
					b.setVisibilityOverride(CanonicalMethodID(owner, kind, argName), name, fileID)
				case "private_class_method", "public_class_method":
					vis := "private"
					if name == "public_class_method" {
						vis = "public"
					}
					b.setVisibilityOverride(CanonicalMethodID(owner, SymbolSingletonMethod, argName), vis, fileID)
				case "private_constant":
					b.setVisibilityOverride(CanonicalConstantID(sc.owner, argName, false), "private", fileID)
				case "module_function":
					id := CanonicalMethodID(owner, SymbolModuleFunction, argName)
					if !sc.inMethod && !sc.inBlock && !sc.suppressDecl {
						decl := Declaration{
							ID: id, SymbolID: id, Kind: SymbolModuleFunction, RawKind: "ruby-module-function-directive",
							Source: SourceRuby, Layer: "ruby-fallback", Owner: owner, Name: argName,
							Conditional: sc.conditional,
							Location:    loc(arg.Span), Provenance: []string{"M1 parser AST module_function directive"},
						}
						b.addDeclaration(decl)
					} else {
						b.addAmbiguity(AmbiguityRecord{
							ID: id, Owner: owner, Name: argName, Kind: "module-function",
							Status: StatusDynamic, Reason: "module-function-in-dynamic-context", Source: SourceRuby,
							Location: loc(arg.Span),
						})
					}
				}
				continue
			}
			// Non-static visibility/module_function name (e.g. computed symbol):
			// walk the expression for references and record ambiguity rather
			// than guessing a target declaration.
			b.addAmbiguity(AmbiguityRecord{
				Owner: owner, Kind: name, Status: StatusDynamic,
				Reason: "dynamic-visibility-name", Source: SourceRuby,
				Location: loc(arg.Span),
			})
			b.walkRuby(arg, cs, res, src, fileID, path, n)
		}
		return
	case "attr_reader", "attr_writer", "attr_accessor", "attr":
		b.walkRubyAttr(n, sc, res, src, fileID, path, loc)
		return
	case "include", "extend", "prepend":
		if sc.owner != "" && !sc.inMethod && !sc.suppressDecl {
			for _, arg := range callArgNodes(n) {
				raw, ok := staticConstPath(src, arg)
				if !ok || raw == "" || raw == "self" {
					b.addAmbiguity(AmbiguityRecord{
						Owner: sc.owner, Kind: "mixin", Status: StatusDynamic,
						Reason: "dynamic-mixin-target", Source: SourceRuby,
						Location: loc(arg.Span),
					})
					b.walkRuby(arg, sc, res, src, fileID, path, n)
					continue
				}
				relKind := RelationInclude
				if name == "extend" {
					relKind = RelationExtend
				} else if name == "prepend" {
					relKind = RelationPrepend
				}
				target := raw
				b.addRelation(Relation{
					ID: relationID(sc.owner, relKind, target, fileID, arg.Span), Kind: relKind,
					SourceID: sc.owner, TargetName: target, Status: RefUnknown, Source: SourceRuby,
					Location: loc(arg.Span), Provenance: []string{"M1 parser AST mixin call"},
				})
				b.addReference(Reference{
					ID: referenceID(fileID, arg.Span, ReferenceMixin, target), Kind: ReferenceMixin,
					Name: target, Source: SourceRuby, Location: loc(arg.Span), EnclosingSymbol: sc.owner,
				})
			}
		}
		return
	case "alias_method":
		args := callArgNodes(n)
		if len(args) == 2 && !callHasDynamicArgs(n) && !sc.inMethod && !sc.inBlock {
			newName, ok1 := staticNameArg(src, args[0])
			oldName, ok2 := staticNameArg(src, args[1])
			if ok1 && ok2 && newName != "" && oldName != "" {
				owner := sc.owner
				if owner == "" {
					owner = "Object"
				}
				kind := SymbolInstanceMethod
				if sc.singleton {
					kind = SymbolSingletonMethod
				}
				b.addRubyAlias(owner, kind, newName, oldName, kind, sc, res, src, fileID, path, n.Span)
				return
			}
		}
		b.addAmbiguity(AmbiguityRecord{
			Owner: sc.owner, Kind: "alias-method", Status: StatusDynamic,
			Reason: "dynamic-alias-method", Source: SourceRuby, Location: loc(n.Span),
		})
		return
	case "define_method", "define_singleton_method", "class_eval", "module_eval", "instance_eval", "eval", "const_set", "const_get", "remove_const", "send", "public_send":
		owner := sc.owner
		if recv := n.Child("receiver"); recv != nil {
			if raw, ok := staticConstPath(src, recv); ok && raw != "" {
				owner = b.resolveClassNamespace(sc.owner, raw)
			}
		}
		if owner == "" && strings.HasPrefix(name, "define_") {
			owner = "Object"
		}
		nameArg := ""
		if args := callArgNodes(n); len(args) > 0 {
			if v, ok := staticNameArg(src, args[0]); ok {
				nameArg = v
			}
		}
		rec := AmbiguityRecord{
			Owner: owner, Name: nameArg, Kind: name, Status: StatusDynamic,
			Reason: "metaprogramming-" + name, Source: SourceRuby,
			Location:   loc(n.Span),
			Provenance: []string{"M1 parser AST dynamic/metaprogrammed call"},
		}
		if nameArg != "" && strings.HasPrefix(name, "define_") && owner != "" {
			kind := SymbolInstanceMethod
			if name == "define_singleton_method" || sc.singleton {
				kind = SymbolSingletonMethod
			}
			rec.ID = CanonicalMethodID(owner, kind, nameArg)
		}
		b.addAmbiguity(rec)
		cs := sc
		cs.suppressDecl = true
		cs.inMethod = true
		for _, ch := range n.Children {
			if ch.Field == "callee" {
				continue
			}
			b.walkRuby(ch, cs, res, src, fileID, path, n)
		}
		return
	}
	// Ordinary call reference (method call) plus recursive child indexing.
	b.addMethodCallReference(n, name, sc, src, fileID, path, loc)
	for _, ch := range n.Children {
		b.walkRuby(ch, sc, res, src, fileID, path, n)
	}
}

func (b *builder) walkRubyAttr(n *syntax.Node, sc rubyScope, res *parser.Result, src []byte, fileID workspace.FileID, path string, loc func(syntax.Span) Location) {
	name := callName(src, n)
	owner := sc.owner
	if owner == "" {
		owner = "Object"
	}
	if sc.inMethod || sc.inBlock || sc.suppressDecl {
		b.addAmbiguity(AmbiguityRecord{
			Owner: owner, Kind: name, Status: StatusDynamic,
			Reason: "attribute-in-dynamic-context", Source: SourceRuby, Location: loc(n.Span),
		})
		return
	}
	args := callArgNodes(n)
	if len(args) == 0 {
		b.addAmbiguity(AmbiguityRecord{
			Owner: owner, Kind: name, Status: StatusDynamic,
			Reason: "dynamic-attribute-names", Source: SourceRuby, Location: loc(n.Span),
		})
		return
	}
	if callHasDynamicArgs(n) {
		b.addAmbiguity(AmbiguityRecord{
			Owner: owner, Kind: name, Status: StatusDynamic,
			Reason: "dynamic-attribute-splat", Source: SourceRuby, Location: loc(n.Span),
		})
	}
	kind := SymbolInstanceMethod
	if sc.singleton {
		kind = SymbolSingletonMethod
	}
	mk := func(attrName string, argLoc Location, readAlso, writeAlso bool) {
		emit := func(nm string) {
			id := CanonicalMethodID(owner, kind, nm)
			decl := Declaration{
				ID: id, SymbolID: id, Kind: SymbolAttribute, RawKind: name,
				Source: SourceRuby, Layer: "ruby-fallback", Owner: owner, Name: nm,
				AttributeKind: name, Visibility: visibilityOrDefault(sc.visibility),
				Conditional: sc.conditional, Location: argLoc,
				Provenance: []string{"M1 parser AST attribute declaration"},
			}
			b.addDeclaration(decl)
		}
		if readAlso {
			emit(attrName)
		}
		if writeAlso {
			emit(attrName + "=")
		}
	}
	if name == "attr" {
		attrName, ok := staticNameArg(src, args[0])
		if !ok || attrName == "" {
			b.addAmbiguity(AmbiguityRecord{
				Owner: owner, Kind: name, Status: StatusDynamic,
				Reason: "dynamic-attribute-name", Source: SourceRuby, Location: loc(args[0].Span),
			})
			return
		}
		writeAlso := false
		if len(args) > 1 {
			raw := strings.TrimSpace(nodeText(src, args[1]))
			if raw == "true" {
				writeAlso = true
			} else if raw != "false" && raw != "nil" {
				b.addAmbiguity(AmbiguityRecord{
					Owner: owner, Kind: name, Status: StatusDynamic,
					Reason: "dynamic-attribute-writer-flag", Source: SourceRuby, Location: loc(args[1].Span),
				})
			}
		}
		if len(args) > 2 {
			for _, arg := range args[2:] {
				b.addAmbiguity(AmbiguityRecord{
					Owner: owner, Kind: name, Status: StatusDynamic,
					Reason: "unexpected-attribute-argument", Source: SourceRuby, Location: loc(arg.Span),
				})
			}
		}
		mk(attrName, loc(args[0].Span), true, writeAlso)
		return
	}
	readAlso := name == "attr_reader" || name == "attr_accessor"
	writeAlso := name == "attr_writer" || name == "attr_accessor"
	for _, arg := range args {
		attrName, ok := staticNameArg(src, arg)
		if !ok || attrName == "" {
			b.addAmbiguity(AmbiguityRecord{
				Owner: owner, Kind: name, Status: StatusDynamic,
				Reason: "dynamic-attribute-name", Source: SourceRuby, Location: loc(arg.Span),
			})
			continue
		}
		mk(attrName, loc(arg.Span), readAlso, writeAlso)
	}
}

func (b *builder) walkBlockParamBindings(params *syntax.Node, scopeID string, scopeSpan syntax.Span, res *parser.Result, src []byte, fileID workspace.FileID, path string) {
	if params == nil {
		return
	}
	var visit func(*syntax.Node)
	visit = func(p *syntax.Node) {
		if p == nil {
			return
		}
		if p.Kind == syntax.NodeParameterList {
			for _, c := range p.Children {
				visit(c)
			}
			return
		}
		if p.Kind == syntax.NodeParameter {
			if nameNode := p.Child("name"); nameNode != nil {
				name := strings.TrimSpace(nodeText(src, nameNode))
				if isLocalIdentifier(name) || (name != "" && !strings.ContainsAny(name, " \t\r\n")) {
					b.addLocalBinding(LocalBinding{
						Name: name, Kind: "block-param", ScopeID: scopeID, ScopeSpan: scopeSpan,
						Source: SourceRuby, Location: b.locFromParser(res, fileID, path, nameNode.Span),
					})
				}
			} else if nested := p.Child("params"); nested != nil {
				visit(nested)
			}
		}
	}
	visit(params)
}

func (b *builder) blockScopeID(sc rubyScope, fileID workspace.FileID) string {
	if sc.methodID != "" {
		return sc.methodID
	}
	if sc.owner != "" {
		return sc.owner
	}
	return fileID.String()
}

func (b *builder) walkRubyBlock(n *syntax.Node, sc rubyScope, res *parser.Result, src []byte, fileID workspace.FileID, path string) {
	scopeID := b.blockScopeID(sc, fileID)
	b.walkBlockParamBindings(n.Child("params"), scopeID, n.Span, res, src, fileID, path)
	cs := sc
	cs.inBlock = true
	cs.scopeSpan = n.Span
	b.walkRubyBodyAndClauses(n, cs, res, src, fileID, path)
}

func (b *builder) walkRubyLambda(n *syntax.Node, sc rubyScope, res *parser.Result, src []byte, fileID workspace.FileID, path string) {
	scopeID := b.blockScopeID(sc, fileID)
	b.walkBlockParamBindings(n.Child("params"), scopeID, n.Span, res, src, fileID, path)
	block := n.Child("block")
	if block == nil {
		return
	}
	cs := sc
	cs.inBlock = true
	cs.scopeSpan = n.Span
	b.walkRubyBodyAndClauses(block, cs, res, src, fileID, path)
}

func (b *builder) addMethodCallReference(n *syntax.Node, name string, sc rubyScope, src []byte, fileID workspace.FileID, path string, loc func(syntax.Span) Location) {
	receiver := ""
	dynamicReceiver := false
	if recv := n.Child("receiver"); recv != nil {
		raw := strings.TrimSpace(nodeText(src, recv))
		if raw == "self" {
			receiver = "self"
		} else if raw == "$gtk" || raw == "args" || strings.HasPrefix(raw, "$") {
			receiver = raw
		} else if p, ok := staticConstPath(src, recv); ok {
			receiver = p
		} else if strings.ContainsAny(raw, " \t\r\n") || raw == "" || raw == "nil" {
			dynamicReceiver = true
			receiver = "dynamic"
		} else if isLocalIdentifier(raw) || strings.HasPrefix(raw, "@") {
			dynamicReceiver = true
			receiver = "local"
		} else {
			dynamicReceiver = true
			receiver = "dynamic"
		}
	}
	sp := n.Span
	if c := n.Child("callee"); c != nil {
		sp = c.Span
	}
	b.addReference(Reference{
		ID: referenceID(fileID, sp, ReferenceMethodCall, name), Kind: ReferenceMethodCall,
		Name: name, Receiver: receiver, Source: SourceRuby,
		Location: loc(sp), EnclosingSymbol: enclosingScopeID(sc),
	})
	_ = dynamicReceiver
}

func callName(src []byte, n *syntax.Node) string {
	if n == nil {
		return ""
	}
	if c := n.Child("callee"); c != nil {
		switch c.Kind {
		case syntax.NodeMethodName, syntax.NodeVariableReference, syntax.NodeConstantReference:
			if len(c.Children) == 0 {
				return strings.TrimSpace(nodeText(src, c))
			}
		}
		return ""
	}
	for _, ch := range n.Children {
		if ch.Kind == syntax.NodeMethodName {
			return strings.TrimSpace(nodeText(src, ch))
		}
	}
	if n.Kind == syntax.NodeVariableReference || n.Kind == syntax.NodeConstantReference {
		return strings.TrimSpace(nodeText(src, n))
	}
	return ""
}

func callArgNodes(n *syntax.Node) []*syntax.Node {
	if n == nil {
		return nil
	}
	args := n.Child("args")
	if args == nil {
		return nil
	}
	var out []*syntax.Node
	for _, ch := range args.Children {
		if ch.Field != "arg" {
			continue
		}
		if rubyNodeBroken(ch) {
			continue
		}
		if ch.Kind == syntax.NodeUnaryExpression && (ch.Extra == "*" || ch.Extra == "**" || ch.Extra == "&") {
			continue
		}
		out = append(out, ch)
	}
	return out
}

func callHasDynamicArgs(n *syntax.Node) bool {
	if n == nil {
		return false
	}
	args := n.Child("args")
	if args == nil {
		return false
	}
	for _, ch := range args.Children {
		if ch.Field != "arg" {
			continue
		}
		if rubyNodeBroken(ch) {
			return true
		}
		if ch.Kind == syntax.NodeUnaryExpression && (ch.Extra == "*" || ch.Extra == "**" || ch.Extra == "&") {
			return true
		}
	}
	return false
}

func staticNameArg(src []byte, n *syntax.Node) (string, bool) {
	if n == nil {
		return "", false
	}
	raw := strings.TrimSpace(nodeText(src, n))
	if raw == "" {
		return "", false
	}
	if n.Kind == syntax.NodeSymbolLiteral {
		return decodeSymbolLiteral(raw)
	}
	if n.Kind == syntax.NodeStringLiteral {
		v, ok := parser.DecodeStringLiteral(raw)
		return v, ok
	}
	return "", false
}

func decodeSymbolLiteral(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if len(raw) < 2 || raw[0] != ':' {
		return "", false
	}
	body := raw[1:]
	if len(body) >= 2 && (body[0] == '"' || body[0] == '\'') && body[len(body)-1] == body[0] {
		v, ok := parser.DecodeStringLiteral(body)
		if !ok || strings.ContainsAny(v, " \t\r\n") {
			return "", false
		}
		return v, true
	}
	if strings.ContainsAny(body, " \t\r\n") {
		return "", false
	}
	return body, true
}

// --- render targets ---

func isSplatArgNode(n *syntax.Node) bool {
	return n != nil && n.Kind == syntax.NodeUnaryExpression && (n.Extra == "*" || n.Extra == "**" || n.Extra == "&")
}

func rawCallArgNodes(n *syntax.Node) []*syntax.Node {
	if n == nil {
		return nil
	}
	args := n.Child("args")
	if args == nil {
		return nil
	}
	var out []*syntax.Node
	for _, ch := range args.Children {
		if ch.Field == "arg" {
			out = append(out, ch)
		}
	}
	return out
}

func (b *builder) walkRenderTarget(n *syntax.Node, sc rubyScope, res *parser.Result, src []byte, fileID workspace.FileID, path string, parent *syntax.Node) bool {
	recv := n.Child("receiver")
	recvForm, matchedReceiver := renderTargetReceiver(src, recv)
	if !matchedReceiver {
		if recv != nil && methodCallName(src, recv) == "outputs" {
			raw := strings.TrimSpace(nodeText(src, recv))
			b.addRenderTargetSkip(RenderTargetSkip{
				Kind: RenderTargetSkipBadReceiver, Reason: "unrecognized render-target receiver form",
				Source: SourceRuby, Location: b.locFromParser(res, fileID, path, n.Span),
				ReceiverForm: raw,
			})
		}
		return false
	}
	args := n.Child("args")
	rawArgs := rawCallArgNodes(n)
	argNodes := callArgNodes(n)
	loc := b.locFromParser(res, fileID, path, n.Span)
	if args == nil || len(rawArgs) != 1 || isSplatArgNode(rawArgs[0]) || len(argNodes) != 1 {
		skipLoc := loc
		if args != nil {
			skipLoc = b.locFromParser(res, fileID, path, args.Span)
		}
		b.addRenderTargetSkip(RenderTargetSkip{
			Kind: RenderTargetSkipMultiArg, Reason: "render-target index requires exactly one static symbol key",
			Source: SourceRuby, Location: skipLoc, ReceiverForm: recvForm,
		})
		// Walk arguments for nested expressions/render targets.
		if args != nil {
			for _, ch := range args.Children {
				b.walkRuby(ch, sc, res, src, fileID, path, n)
			}
		}
		return true
	}
	key := argNodes[0]
	if key.Kind == syntax.NodeSymbolLiteral && !subtreeHasErrors(key) {
		name, ok := decodeSymbolLiteral(nodeText(src, key))
		if !ok || name == "" {
			b.addRenderTargetSkip(RenderTargetSkip{
				Kind: RenderTargetSkipDynamic, Reason: "dynamic or interpolated symbol key",
				Source: SourceRuby, Location: b.locFromParser(res, fileID, path, key.Span), ReceiverForm: recvForm,
			})
			return true
		}
		kind := RenderTargetOccurrenceK
		if parent != nil && parent.Kind == syntax.NodeAssignment && parent.Child("left") == n {
			kind = RenderTargetDeclaration
		}
		b.addRenderTargetOccurrence(name, recvForm, kind, loc, []string{"M1 parser AST render-target index expression"})
		return true
	}
	reason := "non-symbol key (dynamic/interpolated/non-symbol render-target keys are not fabricated)"
	skipKind := RenderTargetSkipNonSymbol
	if key.Kind == syntax.NodeStringLiteral || key.Kind == syntax.NodeNumericLiteral || key.Kind == syntax.NodeSymbolLiteral {
		skipKind = RenderTargetSkipNonSymbol
	}
	if key.Kind == syntax.NodeVariableReference || key.Kind == syntax.NodeConstantReference ||
		key.Kind == syntax.NodeMethodCall || key.Kind == syntax.NodeCallExpression ||
		key.Kind == syntax.NodeOperatorExpression || key.Kind == syntax.NodeTernaryExpression {
		skipKind = RenderTargetSkipDynamic
	}
	b.addRenderTargetSkip(RenderTargetSkip{
		Kind: skipKind, Reason: reason, Source: SourceRuby,
		Location: b.locFromParser(res, fileID, path, key.Span), ReceiverForm: recvForm,
	})
	// Walk dynamic key expression for nested references/render targets.
	b.walkRuby(key, sc, res, src, fileID, path, n)
	return true
}

func renderTargetReceiver(src []byte, recv *syntax.Node) (string, bool) {
	if recv == nil {
		return "", false
	}
	raw := strings.TrimSpace(nodeText(src, recv))
	if raw == "outputs" && recv.Kind == syntax.NodeVariableReference {
		return "outputs", true
	}
	if raw == "args.outputs" || raw == "$gtk.args.outputs" {
		// Verify receiver is a no-argument method/chain call named outputs.
		if methodCallName(src, recv) == "outputs" {
			return raw, true
		}
	}
	if recv.Kind == syntax.NodeMethodCall && methodCallName(src, recv) == "outputs" && recv.Child("args") == nil {
		base := recv.Child("receiver")
		baseRaw := strings.TrimSpace(nodeText(src, base))
		if base != nil && base.Kind == syntax.NodeVariableReference && baseRaw == "args" {
			return "args.outputs", true
		}
		if base != nil && base.Kind == syntax.NodeMethodCall && methodCallName(src, base) == "args" && base.Child("args") == nil {
			root := base.Child("receiver")
			if root != nil && root.Kind == syntax.NodeVariableReference && strings.TrimSpace(nodeText(src, root)) == "$gtk" {
				return "$gtk.args.outputs", true
			}
		}
	}
	return "", false
}

func methodCallName(src []byte, n *syntax.Node) string {
	if n == nil {
		return ""
	}
	if c := n.Child("callee"); c != nil {
		return strings.TrimSpace(nodeText(src, c))
	}
	return ""
}

func referenceID(fileID workspace.FileID, span syntax.Span, kind ReferenceKind, name string) string {
	return fmt.Sprintf("ref:%s:%d-%d:%s:%s", fileID.Path, span.Start, span.End, strings.ToLower(string(kind)), name)
}

func relationID(sourceID string, kind RelationKind, target string, fileID workspace.FileID, span syntax.Span) string {
	return fmt.Sprintf("rel:%s:%s:%s:%s:%d-%d", fileID.Path, sourceID, kind, target, span.Start, span.End)
}

func sortRubyScopesLocals(locals []LocalBinding) []LocalBinding {
	out := append([]LocalBinding(nil), locals...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Location.FileID != out[j].Location.FileID {
			return out[i].Location.FileID.String() < out[j].Location.FileID.String()
		}
		if out[i].Location.Span.Start != out[j].Location.Span.Start {
			return out[i].Location.Span.Start < out[j].Location.Span.Start
		}
		return out[i].Name < out[j].Name
	})
	return out
}
