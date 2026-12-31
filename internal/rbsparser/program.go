package rbsparser

import (
	"sort"
	"strings"

	"github.com/asimmons91/zilant/internal/rbssyntax"
)

func (p *parser) buildProgram() *rbssyntax.Node {
	root := &rbssyntax.Node{Kind: rbssyntax.NodeProgram}
	root.Span = rbssyntax.Span{Start: p.opts.BaseOffset, End: p.opts.BaseOffset + len(p.src)}
	if p.res.File != nil {
		list := &rbssyntax.Node{Kind: rbssyntax.NodeDeclarationList, Field: "body"}
		for _, u := range p.res.File.Uses {
			if p.checkCanceled() {
				return nil
			}
			list.AddChild(nodeFromUse(u))
		}
		for _, d := range p.res.File.Declarations {
			if p.checkCanceled() {
				return nil
			}
			list.AddChild(nodeFromDecl(d))
		}
		if len(list.Children) > 0 {
			list.Span = list.Children[0].Span
			for _, c := range list.Children[1:] {
				list.Span = list.Span.Union(c.Span)
			}
		} else {
			list.Span = rbssyntax.Span{Start: p.opts.BaseOffset, End: p.opts.BaseOffset}
		}
		root.AddChild(list)
	} else if p.res.MethodType != nil {
		n := nodeFromMethodType(p.res.MethodType)
		n.Field = "methodType"
		root.AddChild(n)
	} else if len(p.res.MethodTypes) > 0 || p.res.OverloadInherit {
		if p.res.OverloadInherit {
			root.Extra = "overload-inherit"
		}
		for _, mt := range p.res.MethodTypes {
			n := nodeFromMethodType(mt)
			n.Field = "methodType"
			root.AddChild(n)
		}
	} else if p.res.Type != nil {
		n := nodeFromType(p.res.Type)
		n.Field = "type"
		root.AddChild(n)
	} else if len(p.res.TypeParams) > 0 {
		list := &rbssyntax.Node{Kind: rbssyntax.NodeDeclarationList, Field: "typeParams", Span: spanOfTypeParams(p.res.TypeParams)}
		for _, tp := range p.res.TypeParams {
			list.AddChild(nodeFromTypeParam(tp))
		}
		root.AddChild(list)
	}
	for _, errN := range p.errNodes {
		if p.checkCanceled() {
			return nil
		}
		cp := copyNode(errN)
		cp.Span = p.outSpan(errN.Span)
		cp.Field = "error"
		attachErrorNode(root, cp)
	}
	// Sort root children deterministically by source order, with errors after
	// same-start structural nodes.
	sort.SliceStable(root.Children, func(i, j int) bool {
		a, b := root.Children[i], root.Children[j]
		if a.Span.Start != b.Span.Start {
			return a.Span.Start < b.Span.Start
		}
		if a.Span.End != b.Span.End {
			return a.Span.End < b.Span.End
		}
		return a.Field < b.Field
	})
	return root
}

func spanContains(parent, child rbssyntax.Span) bool {
	if child.Empty() {
		return parent.Start <= child.Start && child.Start <= parent.End
	}
	return parent.Start <= child.Start && child.End <= parent.End
}

func attachErrorNode(parent, errNode *rbssyntax.Node) {
	if parent == nil || errNode == nil {
		return
	}
	// Choose the deepest existing non-error node whose span contains the error.
	var best *rbssyntax.Node
	var walk func(n *rbssyntax.Node)
	walk = func(n *rbssyntax.Node) {
		if n == nil || n.Flags&rbssyntax.NodeFlagError != 0 {
			return
		}
		if spanContains(n.Span, errNode.Span) {
			if best == nil || (n.Span.End-n.Span.Start) <= (best.Span.End-best.Span.Start) {
				best = n
			}
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(parent)
	if best == nil {
		best = parent
	}
	best.AddChild(errNode)
}

func nodeFromAnnotations(anns []rbssyntax.Annotation, parent *rbssyntax.Node) {
	for _, a := range anns {
		n := &rbssyntax.Node{Kind: rbssyntax.NodeAnnotation, Span: a.Span, Field: "annotation", Extra: a.Raw}
		parent.AddChild(n)
	}
}

func nodeFromUse(u *rbssyntax.UseDirective) *rbssyntax.Node {
	n := &rbssyntax.Node{Kind: rbssyntax.NodeUseDirective, Span: u.Span, Field: "use"}
	nodeFromAnnotations(u.Annotations, n)
	for _, c := range u.Clauses {
		extra := c.Path
		if c.Alias != "" {
			extra += " as " + c.Alias
		}
		n.AddChild(&rbssyntax.Node{Kind: rbssyntax.NodeUseClause, Span: c.Span, Field: "clause", Extra: extra})
	}
	return n
}

func nodeFromDecl(d *rbssyntax.Declaration) *rbssyntax.Node {
	n := &rbssyntax.Node{Kind: declNodeKind(d.Kind), Span: d.Span, Field: "declaration", Extra: d.Name}
	nodeFromAnnotations(d.Annotations, n)
	if len(d.TypeParams) > 0 {
		tpList := &rbssyntax.Node{Kind: rbssyntax.NodeDeclarationList, Span: spanOfTypeParams(d.TypeParams), Field: "typeParams"}
		for _, tp := range d.TypeParams {
			tpList.AddChild(nodeFromTypeParam(tp))
		}
		n.AddChild(tpList)
	}
	if d.Super != nil {
		sup := nodeFromType(d.Super)
		sup.Field = "super"
		n.AddChild(sup)
	}
	for i, ms := range d.ModuleSelf {
		child := nodeFromType(ms)
		child.Field = "moduleSelf"
		if i == 0 {
			n.AddChild(child)
		} else {
			n.AddChild(child)
		}
	}
	if len(d.Members) > 0 {
		list := &rbssyntax.Node{Kind: rbssyntax.NodeMemberList, Field: "members", Span: spanOfMembers(d.Members)}
		for _, m := range d.Members {
			list.AddChild(nodeFromMember(m))
		}
		n.AddChild(list)
	}
	for _, nested := range d.Nested {
		if nested != nil {
			child := nodeFromDecl(nested)
			child.Field = "nested"
			n.AddChild(child)
		}
	}
	if d.Type != nil {
		t := nodeFromType(d.Type)
		t.Field = "type"
		n.AddChild(t)
	}
	if d.AliasTarget != "" {
		n.Extra += " = " + d.AliasTarget
	}
	return n
}

func coveringSpan(spans []rbssyntax.Span) rbssyntax.Span {
	if len(spans) == 0 {
		return rbssyntax.Span{}
	}
	start, end := spans[0].Start, spans[0].End
	for _, sp := range spans[1:] {
		if sp.Start < start {
			start = sp.Start
		}
		if sp.End > end {
			end = sp.End
		}
	}
	return rbssyntax.Span{Start: start, End: end}
}

func spanOfTypeParams(ps []rbssyntax.TypeParam) rbssyntax.Span {
	spans := make([]rbssyntax.Span, 0, len(ps))
	for _, p := range ps {
		spans = append(spans, p.Span)
	}
	return coveringSpan(spans)
}

func spanOfMembers(ms []*rbssyntax.Member) rbssyntax.Span {
	spans := make([]rbssyntax.Span, 0, len(ms))
	for _, m := range ms {
		if m != nil {
			spans = append(spans, m.Span)
		}
	}
	return coveringSpan(spans)
}

func declNodeKind(k rbssyntax.DeclKind) rbssyntax.NodeKind {
	switch k {
	case rbssyntax.DeclClass:
		return rbssyntax.NodeClassDecl
	case rbssyntax.DeclModule:
		return rbssyntax.NodeModuleDecl
	case rbssyntax.DeclInterface:
		return rbssyntax.NodeInterfaceDecl
	case rbssyntax.DeclTypeAlias:
		return rbssyntax.NodeTypeAliasDecl
	case rbssyntax.DeclConstant:
		return rbssyntax.NodeConstantDecl
	case rbssyntax.DeclGlobal:
		return rbssyntax.NodeGlobalDecl
	case rbssyntax.DeclClassAlias:
		return rbssyntax.NodeClassAliasDecl
	case rbssyntax.DeclModuleAlias:
		return rbssyntax.NodeModuleAliasDecl
	}
	return rbssyntax.NodeErrorNode
}

func nodeFromMember(m *rbssyntax.Member) *rbssyntax.Node {
	kind := rbssyntax.NodeMethodMember
	switch m.Kind {
	case rbssyntax.MemberAttribute:
		kind = rbssyntax.NodeAttributeMember
	case rbssyntax.MemberIvar:
		kind = rbssyntax.NodeIvarMember
	case rbssyntax.MemberCvar:
		kind = rbssyntax.NodeCvarMember
	case rbssyntax.MemberMixin:
		kind = rbssyntax.NodeMixinMember
	case rbssyntax.MemberAlias:
		kind = rbssyntax.NodeAliasMember
	case rbssyntax.MemberVisibility:
		kind = rbssyntax.NodeVisibilityMember
	case rbssyntax.MemberConstant:
		kind = rbssyntax.NodeConstantMember
	}
	extra := m.Name
	if m.Kind == rbssyntax.MemberMethod {
		extra = m.MethodKind + " " + m.Name
	} else if m.Kind == rbssyntax.MemberMixin {
		extra = m.MixinKind + " " + m.MixinTarget
	} else if m.Kind == rbssyntax.MemberAlias {
		extra = m.Name + " " + m.Target
	} else if m.Visibility != "" {
		extra = m.Visibility + " " + extra
	}
	n := &rbssyntax.Node{Kind: kind, Span: m.Span, Field: "member", Extra: extra}
	nodeFromAnnotations(m.Annotations, n)
	if m.Type != nil {
		t := nodeFromType(m.Type)
		t.Field = "type"
		n.AddChild(t)
	}
	for _, mt := range m.MethodTypes {
		n.AddChild(nodeFromMethodType(mt))
	}
	return n
}

func nodeFromTypeParam(tp rbssyntax.TypeParam) *rbssyntax.Node {
	extra := tp.Name
	if tp.Unchecked {
		extra = "unchecked " + extra
	}
	if tp.Variance != "" {
		extra = tp.Variance + " " + extra
	}
	n := &rbssyntax.Node{Kind: rbssyntax.NodeTypeParam, Span: tp.Span, Field: "typeParam", Extra: extra}
	if tp.Upper != nil {
		c := nodeFromType(tp.Upper)
		c.Field = "upper"
		n.AddChild(c)
	}
	if tp.Lower != nil {
		c := nodeFromType(tp.Lower)
		c.Field = "lower"
		n.AddChild(c)
	}
	if tp.Default != nil {
		c := nodeFromType(tp.Default)
		c.Field = "default"
		n.AddChild(c)
	}
	return n
}

func nodeFromMethodType(mt *rbssyntax.MethodType) *rbssyntax.Node {
	if mt == nil {
		return nil
	}
	n := &rbssyntax.Node{Kind: rbssyntax.NodeMethodType, Span: mt.Span, Field: "methodType"}
	nodeFromAnnotations(mt.Annotations, n)
	if len(mt.TypeParams) > 0 {
		list := &rbssyntax.Node{Kind: rbssyntax.NodeDeclarationList, Field: "typeParams", Span: spanOfTypeParams(mt.TypeParams)}
		for _, tp := range mt.TypeParams {
			list.AddChild(nodeFromTypeParam(tp))
		}
		n.AddChild(list)
	}
	for _, pr := range mt.Params {
		n.AddChild(nodeFromParam(pr))
	}
	if mt.SelfBinding != nil {
		c := nodeFromType(mt.SelfBinding)
		c.Field = "selfBinding"
		n.AddChild(c)
	}
	if mt.Block != nil {
		b := &rbssyntax.Node{Kind: rbssyntax.NodeBlockType, Span: mt.Block.Span, Field: "block"}
		if mt.Block.Optional {
			b.Extra = "optional"
		}
		for _, pr := range mt.Block.Params {
			b.AddChild(nodeFromParam(pr))
		}
		if mt.Block.SelfBinding != nil {
			c := nodeFromType(mt.Block.SelfBinding)
			c.Field = "selfBinding"
			b.AddChild(c)
		}
		if mt.Block.Return != nil {
			c := nodeFromType(mt.Block.Return)
			c.Field = "return"
			b.AddChild(c)
		}
		n.AddChild(b)
	}
	if mt.Return != nil {
		r := nodeFromType(mt.Return)
		r.Field = "return"
		n.AddChild(r)
	}
	if mt.UntypedArgs {
		n.Extra = "untyped-args"
	}
	return n
}

func nodeFromParam(pr rbssyntax.Param) *rbssyntax.Node {
	extra := pr.Kind
	if pr.Keyword != "" {
		extra += " " + pr.Keyword
	} else if pr.Name != "" {
		extra += " " + pr.Name
	}
	n := &rbssyntax.Node{Kind: rbssyntax.NodeParameter, Span: pr.Span, Field: "param", Extra: strings.TrimSpace(extra)}
	if pr.Type != nil {
		c := nodeFromType(pr.Type)
		c.Field = "type"
		n.AddChild(c)
	}
	return n
}

func nodeFromType(t *rbssyntax.Type) *rbssyntax.Node {
	if t == nil {
		return nil
	}
	n := &rbssyntax.Node{Kind: typeNodeKind(t.Kind), Span: t.Span, Field: "type"}
	switch t.Kind {
	case rbssyntax.TypeClass, rbssyntax.TypeInterface, rbssyntax.TypeAlias, rbssyntax.TypeVariable:
		n.Extra = t.Name
		if t.Absolute {
			n.Extra = "::" + n.Extra
		}
		for _, a := range t.Args {
			if a == nil {
				continue
			}
			c := nodeFromType(a)
			c.Field = "arg"
			n.AddChild(c)
		}
	case rbssyntax.TypeSingleton:
		n.Extra = t.Name
		if t.Absolute {
			n.Extra = "::" + n.Extra
		}
		for _, a := range t.Args {
			c := nodeFromType(a)
			c.Field = "arg"
			n.AddChild(c)
		}
	case rbssyntax.TypeLiteral:
		n.Extra = t.LiteralKind + ":" + t.Value
	case rbssyntax.TypeUnion, rbssyntax.TypeIntersection:
		if t.Left != nil {
			c := nodeFromType(t.Left)
			c.Field = "left"
			n.AddChild(c)
		}
		if t.Right != nil {
			c := nodeFromType(t.Right)
			c.Field = "right"
			n.AddChild(c)
		}
	case rbssyntax.TypeOptional:
		if t.Inner != nil {
			c := nodeFromType(t.Inner)
			c.Field = "inner"
			n.AddChild(c)
		}
	case rbssyntax.TypeTuple:
		for _, e := range t.Elements {
			c := nodeFromType(e)
			c.Field = "element"
			n.AddChild(c)
		}
	case rbssyntax.TypeRecord:
		for _, f := range t.Fields {
			fn := &rbssyntax.Node{Kind: rbssyntax.NodeRecordField, Span: f.Span, Field: "field", Extra: f.Name}
			if f.Optional {
				fn.Extra = "?" + fn.Extra
			}
			if f.Type != nil {
				c := nodeFromType(f.Type)
				c.Field = "type"
				fn.AddChild(c)
			}
			n.AddChild(fn)
		}
	case rbssyntax.TypeBase:
		n.Extra = t.Base
	case rbssyntax.TypeProc:
		if t.Proc != nil {
			child := nodeFromMethodType(t.Proc)
			child.Field = "proc"
			n.AddChild(child)
		}
	}
	return n
}

func typeNodeKind(k rbssyntax.TypeKind) rbssyntax.NodeKind {
	switch k {
	case rbssyntax.TypeClass, rbssyntax.TypeInterface, rbssyntax.TypeAlias, rbssyntax.TypeVariable:
		return rbssyntax.NodeNamedType
	case rbssyntax.TypeSingleton:
		return rbssyntax.NodeSingletonType
	case rbssyntax.TypeLiteral:
		return rbssyntax.NodeLiteralType
	case rbssyntax.TypeUnion:
		return rbssyntax.NodeUnionType
	case rbssyntax.TypeIntersection:
		return rbssyntax.NodeIntersectionType
	case rbssyntax.TypeOptional:
		return rbssyntax.NodeOptionalType
	case rbssyntax.TypeRecord:
		return rbssyntax.NodeRecordType
	case rbssyntax.TypeTuple:
		return rbssyntax.NodeTupleType
	case rbssyntax.TypeBase:
		return rbssyntax.NodeBaseType
	case rbssyntax.TypeProc:
		return rbssyntax.NodeProcType
	}
	return rbssyntax.NodeErrorNode
}
