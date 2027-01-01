package typecheck

import (
	"regexp"
	"sort"
	"strings"

	"github.com/asimmons91/zilant/internal/inlinerbs"
	"github.com/asimmons91/zilant/internal/parser"
	"github.com/asimmons91/zilant/internal/rbssyntax"
	"github.com/asimmons91/zilant/internal/rbstypes"
	"github.com/asimmons91/zilant/internal/syntax"
)

type rubyCtx struct {
	owner     string
	singleton bool
}

func (b *builder) loadRubySyntaxAndInline() error {
	files := append([]File(nil), b.opts.RubyFiles...)
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	type parsedRuby struct {
		file        File
		res         *parser.Result
		inlineRes   *inlinerbs.Result
		uses        useSet
		brokenSpans []syntax.Span
	}
	var parsed []parsedRuby
	for _, f := range files {
		if err := b.ctx.Err(); err != nil {
			return err
		}
		if !b.consumeFile(f.Content) {
			break
		}
		b.env.sources[f.Path] = append([]byte(nil), f.Content...)
		res, err := parser.Parse(b.ctx, f.Content, parser.Options{Profile: b.opts.SyntaxProfile})
		if err != nil {
			return err
		}
		if res.LimitExceeded() || diagnosticsHaveCode(res.Diagnostics, "syntax/limit-exceeded") {
			b.env.limitHit = true
		}
		for _, d := range res.Diagnostics {
			if d.Code == "syntax/invalid-utf8" || d.Code == "syntax/limit-exceeded" {
				if d.Path == "" {
					d.Path = f.Path
				}
				b.appendDiag(d)
			}
		}
		// Inline RBS extraction (always parse/extract; Data/Struct feature gating below).
		inlineRes, ierr := inlinerbs.Extract(b.ctx, res, inlinerbs.Options{Path: f.Path, MaxDiagnostics: b.opts.MaxDiagnostics})
		if ierr != nil {
			return ierr
		}
		if inlineRes.LimitExceeded || diagnosticsHaveCode(inlineRes.Diagnostics, "rbs/limit-exceeded") {
			b.env.limitHit = true
		}
		uses := useSet{Aliases: map[string]string{}}
		b.collectUses(f.Path, inlineRes.Uses, &uses)
		for _, d := range inlineRes.Diagnostics {
			if d.Path == "" {
				d.Path = f.Path
			}
			if d.Provider == "" {
				d.Provider = "rbs"
			}
			b.appendDiag(d)
		}
		parsed = append(parsed, parsedRuby{
			file: f, res: res, inlineRes: inlineRes, uses: uses,
			brokenSpans: collectBrokenDeclarationSpans(res.Program),
		})
		if b.env.limitHit {
			break
		}
	}
	// Pre-index all inline declaration names across Ruby files before
	// canonicalizing any stored type references.
	for _, pr := range parsed {
		for _, d := range pr.inlineRes.Declarations {
			if d == nil || d.Decl == nil {
				continue
			}
			if spanWithinBroken(d.RubySpan, pr.brokenSpans) || spanWithinBroken(syntax.Span(d.Decl.Span), pr.brokenSpans) {
				continue
			}
			if d.Feature != "" && !b.featureAvailable(d.Feature) {
				continue
			}
			b.preindexDeclaration(d.Decl, d.Parent, nil)
		}
	}
	for _, pr := range parsed {
		f := pr.file
		uses := pr.uses
		inlineRes := pr.inlineRes
		brokenSpans := pr.brokenSpans
		// Explicit inline annotations layer (order 4).
		decls := append([]*inlinerbs.Declaration(nil), inlineRes.Declarations...)
		sort.SliceStable(decls, func(i, j int) bool {
			if decls[i].Decl == nil || decls[j].Decl == nil {
				return false
			}
			return decls[i].Decl.Name < decls[j].Decl.Name
		})
		for _, d := range decls {
			if d == nil || d.Decl == nil {
				continue
			}
			if b.cancelErr != nil {
				return b.cancelErr
			}
			if err := b.ctx.Err(); err != nil {
				return err
			}
			if spanWithinBroken(d.RubySpan, brokenSpans) || spanWithinBroken(syntax.Span(d.Decl.Span), brokenSpans) {
				continue
			}
			if d.Feature != "" && !b.featureAvailable(d.Feature) {
				continue
			}
			b.addDeclaration(d.Decl, f.Path, f.Path, "inline", 4, true, uses, f.Content, d.Parent, false, d.Decl.Span, d, 0)
		}
		// Embedded @rbs! declarations are already included in inlineRes.Declarations
		// with their proper parent/feature wrappers; do not re-add inlineRes.Embedded.
		// Top-level constant annotations extracted as members.
		for _, m := range inlineRes.TopLevelMembers {
			if m == nil || m.Type == nil {
				continue
			}
			if err := b.ctx.Err(); err != nil {
				return err
			}
			if !b.consumeDeclaration() {
				break
			}
			b.collectTypeRefs(m.Type, f.Path, "inline", "", map[string]bool{}, uses)
			b.mergeConstant(m.Name, b.typeFromRBS(m.Type, "", uses, nil), "inline", 4, f.Path, m.Span, f.Content)
		}
		// Syntactic Ruby fallback declarations (lowest precedence).
		if pr.res.Program != nil && pr.res.Program.Root != nil && !hasInvalidUTF8(pr.res) {
			b.addRubySyntax(pr.res, f.Path, f.Content)
		}
		if b.cancelErr != nil {
			return b.cancelErr
		}
		if err := b.ctx.Err(); err != nil {
			return err
		}
		b.addCoverage("inline", f.Path, f.Content)
	}
	return nil
}

func hasInvalidUTF8(res *parser.Result) bool {
	for _, d := range res.Diagnostics {
		if d.Code == "syntax/invalid-utf8" {
			return true
		}
	}
	return false
}

func (b *builder) featureAvailable(feature string) bool {
	if b.sigProfile == nil {
		return false
	}
	name := ""
	switch strings.ToLower(feature) {
	case "data":
		name = "Data"
	case "struct":
		name = "Struct"
	default:
		return true
	}
	e, ok := b.sigProfile.CoreEntity(name)
	return ok && e.Status == "available"
}

func nodeBroken(n *syntax.Node) bool {
	if n == nil {
		return true
	}
	if n.Kind == syntax.NodeErrorNode || n.Kind == syntax.NodeUnsupportedNode || n.Kind == syntax.NodeMissingToken {
		return true
	}
	return n.Flags&(syntax.NodeFlagError|syntax.NodeFlagUnsupported|syntax.NodeFlagMissing) != 0
}

func subtreeBroken(n *syntax.Node) bool {
	if n == nil {
		return false
	}
	if nodeBroken(n) {
		return true
	}
	for _, ch := range n.Children {
		if subtreeBroken(ch) {
			return true
		}
	}
	return false
}

func declarationNodeBroken(n *syntax.Node) bool {
	if n == nil || nodeBroken(n) {
		return true
	}
	switch n.Kind {
	case syntax.NodeClassDefinition, syntax.NodeModuleDefinition, syntax.NodeMethodDefinition, syntax.NodeSingletonMethodDefinition:
		if subtreeBroken(n.Child("name")) || subtreeBroken(n.Child("end")) {
			return true
		}
		if n.Child("params") != nil && subtreeBroken(n.Child("params")) {
			return true
		}
		if n.Child("receiver") != nil && subtreeBroken(n.Child("receiver")) {
			return true
		}
		if n.Child("superclass") != nil && subtreeBroken(n.Child("superclass")) {
			return true
		}
	}
	return false
}

func collectBrokenDeclarationSpans(program *syntax.Program) []syntax.Span {
	if program == nil || program.Root == nil {
		return nil
	}
	var out []syntax.Span
	var walk func(n *syntax.Node)
	walk = func(n *syntax.Node) {
		if n == nil {
			return
		}
		switch n.Kind {
		case syntax.NodeClassDefinition, syntax.NodeModuleDefinition, syntax.NodeMethodDefinition, syntax.NodeSingletonMethodDefinition:
			if declarationNodeBroken(n) {
				out = append(out, n.Span)
			}
		}
		for _, ch := range n.Children {
			walk(ch)
		}
	}
	walk(program.Root)
	return out
}

func spanWithinBroken(span syntax.Span, broken []syntax.Span) bool {
	if span.End <= span.Start {
		return false
	}
	for _, b := range broken {
		if b.Start <= span.Start && span.End <= b.End {
			return true
		}
	}
	return false
}

func (b *builder) addRubySyntax(res *parser.Result, path string, src []byte) {
	var walk func(n *syntax.Node, ctx rubyCtx)
	walk = func(n *syntax.Node, c rubyCtx) {
		if b.env.limitHit || b.cancelErr != nil || n == nil {
			return
		}
		if err := b.ctx.Err(); err != nil {
			b.cancelErr = err
			return
		}
		if nodeBroken(n) {
			return
		}
		switch n.Kind {
		case syntax.NodeProgram, syntax.NodeStatementList, syntax.NodeStatement, syntax.NodeBody,
			syntax.NodeIfExpression, syntax.NodeUnlessExpression, syntax.NodeWhileLoop,
			syntax.NodeUntilLoop, syntax.NodeForLoop, syntax.NodeCaseExpression, syntax.NodeWhenClause,
			syntax.NodeBeginRescue, syntax.NodeRescueClause, syntax.NodeElseClause, syntax.NodeEnsureClause,
			syntax.NodeParenthesizedExpression, syntax.NodeStatementModifier:
			for _, ch := range n.Children {
				walk(ch, c)
			}
			return
		case syntax.NodeClassDefinition:
			if n.Extra == "singleton" {
				if declarationNodeBroken(n) {
					return
				}
				recv := n.Child("receiver")
				owner := c.owner
				if recv != nil {
					t := strings.TrimSpace(nodeText(src, recv))
					if t != "" && t != "self" {
						p, ok := staticConstantPath(src, recv)
						if !ok {
							return
						}
						if resolved, ok := b.env.ResolveClassReference(c.owner, t); ok {
							p = resolved
						}
						owner = p
					}
				}
				if body := n.Child("body"); body != nil {
					walk(body, rubyCtx{owner: owner, singleton: true})
				}
				return
			}
			if declarationNodeBroken(n) {
				return
			}
			rawName := strings.TrimSpace(nodeText(src, n.Child("name")))
			nameAbs := strings.HasPrefix(rawName, "::")
			name := strings.TrimPrefix(rawName, "::")
			if name == "" || strings.ContainsAny(name, " \t\r\n") {
				return
			}
			full := name
			if !nameAbs && c.owner != "" && !strings.Contains(name, "::") {
				full = c.owner + "::" + name
			}
			super := ""
			if sn := n.Child("superclass"); sn != nil {
				super = strings.TrimSpace(nodeText(src, sn))
			}
			if !b.consumeDeclaration() {
				return
			}
			b.mergeClass(full, "class", super, "ruby-fallback", -1, path, rbssyntax.Span{Start: n.Span.Start, End: n.Span.End}, path, src, "", "", nil, full, useSet{})
			if body := n.Child("body"); body != nil {
				walk(body, rubyCtx{owner: full})
			}
			return
		case syntax.NodeModuleDefinition:
			if declarationNodeBroken(n) {
				return
			}
			rawName := strings.TrimSpace(nodeText(src, n.Child("name")))
			nameAbs := strings.HasPrefix(rawName, "::")
			name := strings.TrimPrefix(rawName, "::")
			if name == "" || strings.ContainsAny(name, " \t\r\n") {
				return
			}
			full := name
			if !nameAbs && c.owner != "" && !strings.Contains(name, "::") {
				full = c.owner + "::" + name
			}
			if !b.consumeDeclaration() {
				return
			}
			b.mergeClass(full, "module", "", "ruby-fallback", -1, path, rbssyntax.Span{Start: n.Span.Start, End: n.Span.End}, path, src, "", "", nil, full, useSet{})
			if body := n.Child("body"); body != nil {
				walk(body, rubyCtx{owner: full})
			}
			return
		case syntax.NodeMethodDefinition, syntax.NodeSingletonMethodDefinition:
			if declarationNodeBroken(n) {
				return
			}
			owner := c.owner
			if owner == "" {
				owner = "Object"
			}
			name := strings.TrimSpace(nodeText(src, n.Child("name")))
			if name == "" || strings.ContainsAny(name, " \t\r\n") {
				return
			}
			kind := "instance-method"
			if n.Kind == syntax.NodeSingletonMethodDefinition || c.singleton {
				kind = "singleton-method"
			}
			if recv := n.Child("receiver"); recv != nil {
				kind = "singleton-method"
				rt := strings.TrimSpace(nodeText(src, recv))
				if rt != "self" {
					p, ok := staticConstantPath(src, recv)
					if !ok {
						return
					}
					if resolved, ok := b.env.ResolveClassReference(c.owner, rt); ok {
						p = resolved
					}
					owner = p
				}
			}
			if !b.consumeDeclaration() {
				return
			}
			b.mergeMethod(owner, name, kind, rbstypes.Method{UntypedArgs: true, Return: rbstypes.UnknownType()}, path, "ruby-fallback", -1, rbssyntax.Span{Start: n.Span.Start, End: n.Span.End}, path, src)
			// Do not walk method bodies for declarations (nested attr/class in
			// methods are dynamic/conditional relative to class scope).
			return
		case syntax.NodeAliasStatement:
			owner := c.owner
			if owner == "" {
				owner = "Object"
			}
			text := strings.TrimSpace(nodeText(src, n))
			if m := reRubyAliasLine.FindStringSubmatch(text); m != nil {
				kind := "instance-method"
				if c.singleton {
					kind = "singleton-method"
				}
				newName := strings.Trim(strings.TrimSpace(m[1]), ":\"'")
				targetName := strings.Trim(strings.TrimSpace(m[2]), ":\"'")
				if newName != "" && targetName != "" {
					b.aliasDecls = append(b.aliasDecls, memberAliasDecl{
						owner: owner, name: newName, target: targetName, kind: kind,
						layer: "ruby-fallback", order: -1,
						span:     rbssyntax.Span{Start: n.Span.Start, End: n.Span.End},
						diagPath: path, sourcePath: path,
					})
				}
			}
			return
		case syntax.NodeAssignment:
			// Simple constant assignment creates a declaration only (untyped).
			if left := n.Child("left"); left != nil && left.Kind == syntax.NodeConstantReference {
				name := strings.TrimSpace(nodeText(src, left))
				if name != "" {
					if !b.consumeDeclaration() {
						return
					}
					id := name
					if c.owner != "" && !strings.Contains(name, "::") {
						id = c.owner + "::" + name
					}
					b.mergeOwnerConstant(c.owner, strings.TrimPrefix(id, c.owner+"::"), id, rbstypes.UnknownType(), "ruby-fallback", -1, path, rbssyntax.Span{Start: n.Span.Start, End: n.Span.End}, src)
				}
			}
			for _, ch := range n.Children {
				if ch.Field == "left" {
					continue
				}
				walk(ch, c)
			}
			return
		case syntax.NodeCallExpression, syntax.NodeCommandCall:
			name := callName(src, n)
			switch name {
			case "attr_reader", "attr_writer", "attr_accessor":
				owner := c.owner
				if owner == "" {
					break
				}
				kind := "instance-method"
				if c.singleton {
					kind = "singleton-method"
				}
				names := attrNames(src, n.Child("args"))
				for _, an := range names {
					if name == "attr_reader" || name == "attr_accessor" {
						b.mergeMethod(owner, an, kind, rbstypes.Method{UntypedArgs: true, Return: rbstypes.UnknownType()}, path, "ruby-fallback", -1, rbssyntax.Span{Start: n.Span.Start, End: n.Span.End}, path, src)
					}
					if name == "attr_writer" || name == "attr_accessor" {
						b.mergeMethod(owner, an+"=", kind, rbstypes.Method{UntypedArgs: true, Return: rbstypes.UnknownType()}, path, "ruby-fallback", -1, rbssyntax.Span{Start: n.Span.Start, End: n.Span.End}, path, src)
					}
				}
				return
			case "include", "extend", "prepend":
				if c.owner == "" {
					break
				}
				for _, mix := range constArgNames(src, n.Child("args")) {
					b.addMixin(c.owner, name, mix, "ruby-fallback", -1, path, rbssyntax.Span{Start: n.Span.Start, End: n.Span.End}, path, src, c.owner, useSet{})
				}
				return
			case "alias_method":
				owner := c.owner
				if owner == "" {
					owner = "Object"
				}
				names := attrNames(src, n.Child("args"))
				if len(names) == 2 && names[0] != "" && names[1] != "" {
					kind := "instance-method"
					if c.singleton {
						kind = "singleton-method"
					}
					b.aliasDecls = append(b.aliasDecls, memberAliasDecl{
						owner: owner, name: names[0], target: names[1], kind: kind,
						layer: "ruby-fallback", order: -1,
						span:     rbssyntax.Span{Start: n.Span.Start, End: n.Span.End},
						diagPath: path, sourcePath: path,
					})
				}
				return
			}
			// Dynamic call arguments/blocks do not open declaration scopes.
			return
		default:
			// Blocks/lambdas do not create class declarations; traverse only
			// expressions that might contain assignments? Skip to avoid false
			// declarations in dynamic contexts.
			return
		}
	}
	walk(res.Program.Root, rubyCtx{})
}

var reRubyAliasLine = regexp.MustCompile(`^alias\s+([^\s]+)\s+([^\s]+)`)

func nodeText(src []byte, n *syntax.Node) string {
	if n == nil {
		return ""
	}
	return syntax.RangeText(src, n.Span)
}

func callName(src []byte, n *syntax.Node) string {
	if n == nil {
		return ""
	}
	if c := n.Child("callee"); c != nil {
		t := strings.TrimSpace(nodeText(src, c))
		if t != "" {
			return t
		}
	}
	if len(n.Children) > 0 {
		for _, ch := range n.Children {
			if ch.Kind == syntax.NodeMethodName {
				return strings.TrimSpace(nodeText(src, ch))
			}
		}
	}
	return ""
}

func attrNames(src []byte, args *syntax.Node) []string {
	if args == nil {
		return nil
	}
	var out []string
	for _, ch := range args.Children {
		if ch.Field != "arg" {
			continue
		}
		t := strings.TrimSpace(nodeText(src, ch))
		if strings.HasPrefix(t, "*") || strings.HasPrefix(t, "&") {
			continue
		}
		t = strings.TrimSpace(strings.Trim(t, `"':`))
		if t != "" && !strings.ContainsAny(t, " \t\r\n#") {
			out = append(out, t)
		}
	}
	return out
}

func constArgNames(src []byte, args *syntax.Node) []string {
	if args == nil {
		return nil
	}
	var out []string
	for _, ch := range args.Children {
		if ch.Field != "arg" {
			continue
		}
		t := strings.TrimSpace(nodeText(src, ch))
		if t != "" && !strings.ContainsAny(t, " \t\r\n") {
			out = append(out, t)
		}
	}
	return out
}
