package index

import (
	"sort"
	"strings"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/inlinerbs"
	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/parser"
	"github.com/asimmons91/zilant/internal/rbsparser"
	"github.com/asimmons91/zilant/internal/rbssigs"
	"github.com/asimmons91/zilant/internal/rbssyntax"
	"github.com/asimmons91/zilant/internal/rbstypes"
	"github.com/asimmons91/zilant/internal/syntax"
	"github.com/asimmons91/zilant/internal/workspace"
)

type rbsExtractContext struct {
	fileID        workspace.FileID
	path          string
	source        SourceKind
	layer         string
	parseRes      *rbsparser.Result
	inlineRes     *parser.Result
	inlineSpan    *syntax.Span
	collectRefs   bool
	conditional   bool
	skipSelf      bool
	annotatedOnly bool
	errorSpans    []syntax.Span
	allow         func(id string, kind rbssyntax.DeclKind) bool
	typeVars      map[string]bool
}

func (b *builder) extractRBSFile(fs *FileSummary, res *rbsparser.Result, fileID workspace.FileID, path string, source SourceKind, layer string, collectRefs bool) {
	if b == nil || res == nil {
		return
	}
	prevFile := b.currentFile
	b.currentFile = fs
	defer func() { b.currentFile = prevFile }()
	if res.LimitExceeded() || hasInvalidUTF8Diag(res.Diagnostics) {
		return
	}
	var decls []*rbssyntax.Declaration
	if res.File != nil && len(res.File.Declarations) > 0 {
		decls = res.File.Declarations
	} else {
		decls = res.Declarations
	}
	ctx := rbsExtractContext{
		fileID: fileID, path: path, source: source, layer: layer, parseRes: res,
		collectRefs: collectRefs, errorSpans: rbsDiagnosticErrorSpans(res),
	}
	for _, d := range decls {
		b.addRBSDeclaration(d, "", ctx, 0)
	}
}

func (b *builder) extractInlineRBSFile(fs *FileSummary, rubyRes *parser.Result, inlineRes *inlinerbs.Result, fileID workspace.FileID, path string) {
	if b == nil || inlineRes == nil {
		return
	}
	prevFile := b.currentFile
	b.currentFile = fs
	defer func() { b.currentFile = prevFile }()
	ctx := rbsExtractContext{
		fileID: fileID, path: path, source: SourceInlineRBS, layer: "inline",
		inlineRes: rubyRes, collectRefs: true,
	}
	for _, d := range inlineRes.Declarations {
		if d == nil || d.Decl == nil {
			continue
		}
		if d.Feature != "" && !b.featureAvailable(d.Feature) {
			continue
		}
		span := d.RubySpan
		if span.Empty() {
			span = syntax.Span{Start: d.Decl.Span.Start, End: d.Decl.Span.End}
		}
		dc := ctx
		dc.inlineSpan = &span
		dc.conditional = d.Conditional || d.Feature == "data" || d.Feature == "struct"
		isContainer := d.Decl.Kind == rbssyntax.DeclClass || d.Decl.Kind == rbssyntax.DeclModule || d.Decl.Kind == rbssyntax.DeclInterface
		if isContainer && d.Feature == "" && len(d.AnnotationSpans) == 0 {
			// Unannotated Ruby containers are already represented by the Ruby
			// fallback pass; only extract annotated members from this wrapper.
			dc.skipSelf = true
			dc.annotatedOnly = true
		} else if isContainer && d.Feature == "" {
			dc.annotatedOnly = true
		}
		b.addRBSDeclaration(d.Decl, d.Parent, dc, 0)
	}
	// Top-level annotated constants/members beyond declarations.
	owner := ""
	for _, m := range inlineRes.TopLevelMembers {
		if m == nil {
			continue
		}
		// Unannotated Ruby constants are indexed by the Ruby fallback pass.
		if m.Kind == rbssyntax.MemberConstant && m.Type == nil {
			continue
		}
		ctx.conditional = false
		b.addRBSMember(owner, m, ctx, 0)
	}
}

func (b *builder) rbsLocation(span rbssyntax.Span, c rbsExtractContext) Location {
	sspan := syntax.Span{Start: span.Start, End: span.End}
	if c.source == SourceInlineRBS {
		valid := c.inlineRes != nil && sspan.Start >= 0 && sspan.End <= len(c.inlineRes.Source) && sspan.End > sspan.Start
		if !valid && c.inlineSpan != nil {
			sspan = *c.inlineSpan
		} else if !valid && c.inlineSpan == nil && sspan.End < sspan.Start {
			sspan.End = sspan.Start
		}
	}
	rng := diag.Range{}
	if c.source == SourceInlineRBS && c.inlineRes != nil {
		rng = c.inlineRes.Range(sspan)
	} else if c.parseRes != nil {
		rng = c.parseRes.Range(rbssyntax.Span{Start: sspan.Start, End: sspan.End})
	}
	return Location{FileID: c.fileID, Path: c.path, RawPath: c.path, Span: sspan, Range: rng}
}

func (b *builder) rbsLocationSub(span rbssyntax.Span, c rbsExtractContext) Location {
	return b.rbsLocation(span, c)
}

func rbsDiagnosticErrorSpans(res *rbsparser.Result) []syntax.Span {
	if res == nil {
		return nil
	}
	var out []syntax.Span
	for _, d := range res.Diagnostics {
		if d.Code == "rbs/limit-exceeded" || d.Code == "syntax/invalid-utf8" || d.Severity != diag.SeverityError {
			continue
		}
		start := d.Range.StartOffset
		end := d.Range.EndOffset
		if end < start {
			end = start
		}
		out = append(out, syntax.Span{Start: start, End: end})
	}
	return out
}

func rbsSpanOverlapsSpan(span rbssyntax.Span, errs []syntax.Span) bool {
	if len(errs) == 0 {
		return false
	}
	s := syntax.Span{Start: span.Start, End: span.End}
	for _, e := range errs {
		if s.Start == s.End {
			if e.Start <= s.Start && s.Start <= e.End {
				return true
			}
			continue
		}
		if e.Start == e.End {
			if s.Start <= e.Start && e.Start <= s.End {
				return true
			}
			continue
		}
		if s.Start < e.End && e.Start < s.End {
			return true
		}
	}
	return false
}

func (b *builder) featureAvailable(feature string) bool {
	name := ""
	switch strings.ToLower(feature) {
	case "data":
		name = "Data"
	case "struct":
		name = "Struct"
	default:
		return true
	}
	if b.metadata != nil {
		if avail, ok := b.metadata.RBSCoreAvailability(name); ok {
			return avail.Status == "available"
		}
	}
	if b.signatures != nil {
		if ent, ok := b.signatures.CoreEntity(name); ok {
			return ent.Status == "available"
		}
	}
	return false
}

func rbsTypeParamNames(params []rbssyntax.TypeParam) []string {
	if len(params) == 0 {
		return nil
	}
	out := make([]string, 0, len(params))
	for _, tp := range params {
		if tp.Name != "" {
			out = append(out, tp.Name)
		}
	}
	return out
}

func rbsTypeVarSet(params []rbssyntax.TypeParam) map[string]bool {
	if len(params) == 0 {
		return nil
	}
	out := map[string]bool{}
	for _, tp := range params {
		if tp.Name != "" {
			out[tp.Name] = true
		}
	}
	return out
}

func mergeTypeVars(base map[string]bool, params []rbssyntax.TypeParam) map[string]bool {
	if len(params) == 0 {
		return base
	}
	out := map[string]bool{}
	for k := range base {
		out[k] = true
	}
	for _, tp := range params {
		if tp.Name != "" {
			out[tp.Name] = true
		}
	}
	return out
}

func rbsMemberAnnotated(m *rbssyntax.Member) bool {
	if m == nil {
		return false
	}
	if len(m.Annotations) > 0 {
		return true
	}
	switch m.Kind {
	case rbssyntax.MemberMethod:
		return !m.Unannotated || len(m.MethodTypes) > 0 || m.OverloadInherit || m.Override
	case rbssyntax.MemberAttribute, rbssyntax.MemberConstant:
		return !m.Unannotated || m.Type != nil
	case rbssyntax.MemberAlias:
		return false
	case rbssyntax.MemberMixin:
		return (m.Type != nil && len(m.Type.Args) > 0) || m.Type != nil && strings.HasPrefix(m.MixinTarget, "_")
	case rbssyntax.MemberIvar, rbssyntax.MemberCvar:
		return m.Type != nil
	default:
		return false
	}
}

func (b *builder) addRBSDeclaration(d *rbssyntax.Declaration, parent string, c rbsExtractContext, depth int) {
	if d == nil || b.ctx.Err() != nil {
		return
	}
	if depth > b.opts.MaxNestingDepth {
		b.limits.add("nesting", b.opts.MaxNestingDepth, depth, "rbs")
		addNestingLimitPhase(b.currentFile, "rbs")
		return
	}
	nameRaw := strings.TrimSpace(d.Name)
	if nameRaw == "" {
		return
	}
	conditional := c.conditional
	declTypeVars := mergeTypeVars(c.typeVars, d.TypeParams)
	if d.Kind == rbssyntax.DeclGlobal {
		id := nameRaw
		if !strings.HasPrefix(id, "$") {
			id = "$" + id
		}
		if len(c.errorSpans) > 0 && rbsSpanOverlapsSpan(d.NameSpan, c.errorSpans) {
			return
		}
		if c.allow != nil && !c.allow(id, d.Kind) {
			return
		}
		b.addDeclaration(Declaration{
			ID: id, SymbolID: id, Kind: SymbolGlobal, RawKind: "rbs-global",
			Source: c.source, Layer: c.layer, Conditional: conditional, Name: SimpleName(id),
			Location: b.rbsLocation(d.Span, c), Provenance: rbsProvenance(c, "global"),
		})
		b.collectRBSTypeRefs(d.Type, id, c, c.typeVars)
		return
	}
	full := CanonicalNamespaceID(parent, nameRaw, strings.HasPrefix(nameRaw, "::"))
	if full == "" {
		return
	}
	container := d.Kind == rbssyntax.DeclClass || d.Kind == rbssyntax.DeclModule || d.Kind == rbssyntax.DeclInterface
	inErr := false
	if len(c.errorSpans) > 0 {
		if rbsSpanOverlapsSpan(d.NameSpan, c.errorSpans) {
			inErr = true
		}
		if container {
			if d.Super != nil && rbsSpanOverlapsSpan(d.Super.Span, c.errorSpans) {
				inErr = true
			}
			for _, tp := range d.TypeParams {
				if rbsSpanOverlapsSpan(tp.Span, c.errorSpans) {
					inErr = true
				}
			}
		} else if rbsSpanOverlapsSpan(d.Span, c.errorSpans) {
			inErr = true
		}
	}
	allow := !inErr && !c.skipSelf
	if c.allow != nil {
		allow = allow && c.allow(full, d.Kind)
	}
	memberCtx := c
	memberCtx.typeVars = declTypeVars
	if container && c.skipSelf && !inErr {
		for _, m := range d.Members {
			if m != nil {
				b.addRBSMember(full, m, memberCtx, depth+1)
			}
		}
		for _, n := range d.Nested {
			if n != nil {
				b.addRBSDeclaration(n, full, memberCtx, depth+1)
			}
		}
		return
	}
	if allow {
		switch d.Kind {
		case rbssyntax.DeclClass, rbssyntax.DeclModule, rbssyntax.DeclInterface:
			kind := SymbolClass
			if d.Kind == rbssyntax.DeclModule {
				kind = SymbolModule
			} else if d.Kind == rbssyntax.DeclInterface {
				kind = SymbolInterface
			}
			decl := Declaration{
				ID: full, SymbolID: full, Kind: kind, RawKind: string(d.Kind),
				Source: c.source, Layer: c.layer, Owner: OwnerOf(full), Name: SimpleName(full),
				Visibility: d.Visibility, Conditional: conditional, TypeParams: rbsTypeParamNames(d.TypeParams),
				Location: b.rbsLocation(d.Span, c), Provenance: rbsProvenance(c, "declaration"),
			}
			if d.Super != nil {
				decl.Superclass = rbsTypeDisplayName(d.Super)
				if decl.Superclass != "" {
					b.addRelation(Relation{
						ID:   relationID(full, RelationSuperclass, decl.Superclass, c.fileID, syntax.Span{Start: d.Span.Start, End: d.Span.End}),
						Kind: RelationSuperclass, SourceID: full, TargetName: decl.Superclass,
						Status: RefUnknown, Source: c.source, Location: b.rbsLocationSub(d.Super.Span, c),
						Provenance: rbsProvenance(c, "superclass"),
					})
				}
			}
			b.addDeclaration(decl)
			if c.collectRefs {
				if d.Super != nil {
					b.collectRBSTypeRefs(d.Super, full, c, declTypeVars)
				}
				for _, ms := range d.ModuleSelf {
					b.collectRBSTypeRefs(ms, full, c, declTypeVars)
				}
			}
			for _, m := range d.Members {
				if m != nil {
					b.addRBSMember(full, m, memberCtx, depth+1)
				}
			}
		case rbssyntax.DeclTypeAlias:
			sig := &SignatureInfo{}
			if d.Type != nil {
				sig.ReturnType = rbstypes.FromRBS(d.Type).Render()
			} else {
				sig.Untyped = true
			}
			b.addDeclaration(Declaration{
				ID: full, SymbolID: full, Kind: SymbolTypeAlias, RawKind: "rbs-type-alias",
				Source: c.source, Layer: c.layer, Owner: OwnerOf(full), Name: SimpleName(full),
				AliasTarget: d.AliasTarget, Signature: sig, Conditional: conditional,
				TypeParams: rbsTypeParamNames(d.TypeParams),
				Location:   b.rbsLocation(d.Span, c), Provenance: rbsProvenance(c, "type-alias"),
			})
			if c.collectRefs {
				b.collectRBSTypeRefs(d.Type, full, c, declTypeVars)
			}
		case rbssyntax.DeclConstant:
			b.addDeclaration(Declaration{
				ID: full, SymbolID: full, Kind: SymbolConstant, RawKind: "rbs-constant",
				Source: c.source, Layer: c.layer, Owner: OwnerOf(full), Name: SimpleName(full),
				Conditional: conditional, Location: b.rbsLocation(d.Span, c), Provenance: rbsProvenance(c, "constant"),
			})
			if c.collectRefs {
				b.collectRBSTypeRefs(d.Type, full, c, declTypeVars)
			}
		case rbssyntax.DeclClassAlias, rbssyntax.DeclModuleAlias:
			target := NormalizeRBSAliasTarget(d.AliasTarget)
			aliasLoc := b.rbsLocation(d.Span, c)
			if d.AliasSpan.End > d.AliasSpan.Start {
				aliasLoc = b.rbsLocationSub(d.AliasSpan, c)
			}
			b.addDeclaration(Declaration{
				ID: full, SymbolID: full, Kind: SymbolAlias, RawKind: string(d.Kind),
				Source: c.source, Layer: c.layer, Owner: OwnerOf(full), Name: SimpleName(full),
				AliasTarget: target, Conditional: conditional, Location: aliasLoc,
				Provenance: rbsProvenance(c, "alias-declaration"),
			})
			if target != "" {
				b.addRelation(Relation{
					ID:   relationID(full, RelationAlias, target, c.fileID, syntax.Span{Start: d.Span.Start, End: d.Span.End}),
					Kind: RelationAlias, SourceID: full, TargetName: target,
					Status: RefUnknown, Source: c.source, Location: aliasLoc,
					Provenance: rbsProvenance(c, "alias-declaration"),
				})
				if c.collectRefs {
					b.addReference(Reference{
						ID:   referenceID(c.fileID, syntax.Span{Start: d.Span.Start, End: d.Span.End}, ReferenceType, target),
						Kind: ReferenceType, Name: target, Source: c.source, Location: aliasLoc,
						EnclosingSymbol: full,
					})
				}
			}
		}
	}
	// Even when a bundled declaration is unavailable, do not recurse to avoid
	// fabricating members of unavailable classes. Project/inline malformed
	// containers may still yield valid nested declarations outside errors.
	if !allow && c.source == SourceProfileSignature {
		return
	}
	if container {
		for _, n := range d.Nested {
			if n != nil {
				b.addRBSDeclaration(n, full, memberCtx, depth+1)
			}
		}
	}
}

func (b *builder) addRBSMember(owner string, m *rbssyntax.Member, c rbsExtractContext, depth int) {
	if m == nil || b.ctx.Err() != nil {
		return
	}
	if depth > b.opts.MaxNestingDepth {
		b.limits.add("nesting", b.opts.MaxNestingDepth, depth, "rbs")
		addNestingLimitPhase(b.currentFile, "rbs")
		return
	}
	if len(c.errorSpans) > 0 && rbsSpanOverlapsSpan(m.NameSpan, c.errorSpans) {
		return
	}
	if c.annotatedOnly && !rbsMemberAnnotated(m) {
		return
	}
	owner = CanonicalNamespace(owner)
	conditional := c.conditional
	allow := func(id string, kind rbssyntax.DeclKind) bool {
		if c.allow == nil {
			return true
		}
		return c.allow(id, kind)
	}
	switch m.Kind {
	case rbssyntax.MemberMethod:
		kind := SymbolInstanceMethod
		switch m.MethodKind {
		case "singleton":
			kind = SymbolSingletonMethod
		case "module_function":
			kind = SymbolModuleFunction
		}
		id := CanonicalMethodID(owner, kind, m.Name)
		if m.Name == "" || !allow(id, rbssyntax.DeclClass) {
			return
		}
		sig := rbsSignatureInfo(m)
		b.addDeclaration(Declaration{
			ID: id, SymbolID: id, Kind: kind, RawKind: "rbs-method",
			Source: c.source, Layer: c.layer, Owner: owner, Name: m.Name,
			Visibility: m.Visibility, Signature: &sig, Conditional: conditional,
			Location: b.rbsLocation(m.Span, c), Provenance: rbsProvenance(c, "method"),
		})
		if c.collectRefs {
			for _, mt := range m.MethodTypes {
				if mt == nil {
					continue
				}
				mv := mergeTypeVars(c.typeVars, mt.TypeParams)
				for _, p := range mt.Params {
					b.collectRBSTypeRefs(p.Type, id, c, mv)
				}
				if mt.Block != nil {
					for _, p := range mt.Block.Params {
						b.collectRBSTypeRefs(p.Type, id, c, mv)
					}
					b.collectRBSTypeRefs(mt.Block.Return, id, c, mv)
				}
				b.collectRBSTypeRefs(mt.Return, id, c, mv)
				b.collectRBSTypeRefs(mt.SelfBinding, id, c, mv)
			}
		}
	case rbssyntax.MemberAttribute:
		if m.Name == "" || owner == "" {
			return
		}
		kind := SymbolInstanceMethod
		if m.SingletonAttr {
			kind = SymbolSingletonMethod
		}
		mk := func(name, rawKind string) {
			id := CanonicalMethodID(owner, kind, name)
			if !allow(id, rbssyntax.DeclClass) {
				return
			}
			sig := SignatureInfo{Untyped: true, ParamCount: 0}
			if m.Type != nil {
				sig.Untyped = false
				sig.ReturnType = rbstypes.FromRBS(m.Type).Render()
			}
			b.addDeclaration(Declaration{
				ID: id, SymbolID: id, Kind: SymbolAttribute, RawKind: rawKind,
				Source: c.source, Layer: c.layer, Owner: owner, Name: name,
				Visibility: m.Visibility, AttributeKind: m.AttrKind, Signature: &sig,
				Conditional: conditional, Location: b.rbsLocation(m.Span, c),
				Provenance: rbsProvenance(c, "attribute"),
			})
		}
		switch m.AttrKind {
		case "attr_reader":
			mk(m.Name, "rbs-attr_reader")
		case "attr_writer":
			mk(m.Name+"=", "rbs-attr_writer")
		case "attr_accessor":
			mk(m.Name, "rbs-attr_reader")
			mk(m.Name+"=", "rbs-attr_writer")
		default:
			mk(m.Name, "rbs-attr")
		}
		if c.collectRefs {
			b.collectRBSTypeRefs(m.Type, owner, c, c.typeVars)
		}
	case rbssyntax.MemberConstant:
		if m.Name == "" {
			return
		}
		if owner == "" && m.Type == nil {
			return
		}
		id := CanonicalConstantID(owner, m.Name, strings.HasPrefix(m.Name, "::"))
		if id == "" || !allow(id, rbssyntax.DeclConstant) {
			return
		}
		declOwner := owner
		if declOwner == "" {
			declOwner = OwnerOf(id)
		}
		sig := &SignatureInfo{Untyped: true}
		if m.Type != nil {
			sig.Untyped = false
			sig.ReturnType = rbstypes.FromRBS(m.Type).Render()
		}
		b.addDeclaration(Declaration{
			ID: id, SymbolID: id, Kind: SymbolConstant, RawKind: "rbs-constant",
			Source: c.source, Layer: c.layer, Owner: declOwner, Name: SimpleName(id),
			Visibility: m.Visibility, Signature: sig, Conditional: conditional,
			Location: b.rbsLocation(m.Span, c), Provenance: rbsProvenance(c, "constant-member"),
		})
		if c.collectRefs {
			b.collectRBSTypeRefs(m.Type, id, c, c.typeVars)
		}
	case rbssyntax.MemberAlias:
		if owner == "" || m.Name == "" {
			return
		}
		kind := SymbolInstanceMethod
		oldKind := SymbolInstanceMethod
		newName := strings.TrimPrefix(m.Name, "self.")
		oldName := strings.TrimPrefix(m.Target, "self.")
		if strings.HasPrefix(m.Name, "self.") || strings.HasPrefix(m.Target, "self.") {
			kind = SymbolSingletonMethod
			oldKind = SymbolSingletonMethod
		}
		id := CanonicalAliasID(owner, kind, newName)
		target := CanonicalMethodID(owner, oldKind, oldName)
		if !allow(id, rbssyntax.DeclClass) {
			return
		}
		loc := b.rbsLocation(m.Span, c)
		b.addDeclaration(Declaration{
			ID: id, SymbolID: id, Kind: SymbolAlias, RawKind: "rbs-alias",
			Source: c.source, Layer: c.layer, Owner: owner, Name: newName,
			AliasTarget: target, Conditional: conditional, Location: loc,
			Provenance: rbsProvenance(c, "alias-member"),
		})
		b.addRelation(Relation{
			ID:   relationID(id, RelationAlias, target, c.fileID, syntax.Span{Start: m.Span.Start, End: m.Span.End}),
			Kind: RelationAlias, SourceID: id, TargetName: target, Status: RefUnknown,
			Source: c.source, Location: loc, Provenance: rbsProvenance(c, "alias-member"),
		})
		if c.collectRefs {
			span := syntax.Span{Start: m.Span.Start, End: m.Span.End}
			b.addReference(Reference{
				ID: referenceID(c.fileID, span, ReferenceAlias, target), Kind: ReferenceAlias,
				Name: target, Source: c.source, Location: loc, EnclosingSymbol: id,
			})
		}
	case rbssyntax.MemberMixin:
		if owner == "" {
			return
		}
		target := ""
		if m.Type != nil {
			target = rbsTypeDisplayName(m.Type)
		}
		if target == "" {
			target = m.MixinTarget
		}
		if target == "" {
			return
		}
		canonicalTarget := CanonicalNamespace(target)
		relKind := RelationInclude
		switch m.MixinKind {
		case "extend":
			relKind = RelationExtend
		case "prepend":
			relKind = RelationPrepend
		}
		span := syntax.Span{Start: m.Span.Start, End: m.Span.End}
		loc := b.rbsLocation(m.Span, c)
		mixinID := "mixin:" + owner + ":" + string(relKind) + ":" + canonicalTarget
		if allow(mixinID, rbssyntax.DeclClass) {
			b.addDeclaration(Declaration{
				ID: mixinID, SymbolID: mixinID, Kind: SymbolMixin, RawKind: string(relKind),
				Source: c.source, Layer: c.layer, Owner: owner, Name: canonicalTarget, AliasTarget: target,
				Conditional: conditional, Location: loc, Provenance: rbsProvenance(c, "mixin"),
			})
		}
		b.addRelation(Relation{
			ID: relationID(owner, relKind, target, c.fileID, span), Kind: relKind,
			SourceID: owner, TargetName: target, Status: RefUnknown, Source: c.source,
			Location: loc, Provenance: rbsProvenance(c, "mixin"),
		})
		if c.collectRefs {
			if m.Type != nil {
				b.collectRBSTypeRefs(m.Type, owner, c, c.typeVars)
			} else {
				b.addReference(Reference{
					ID: referenceID(c.fileID, span, ReferenceType, target), Kind: ReferenceType,
					Name: target, Source: c.source, Location: loc, EnclosingSymbol: owner,
				})
			}
		}
	case rbssyntax.MemberIvar, rbssyntax.MemberCvar:
		if owner == "" || m.Name == "" {
			return
		}
		prefix := "@"
		if m.Kind == rbssyntax.MemberCvar {
			prefix = "@@"
		}
		fieldName := prefix + strings.TrimLeft(m.Name, "@")
		id := owner + fieldName
		if m.SingletonAttr {
			id = owner + "." + fieldName
		}
		if !allow(id, rbssyntax.DeclClass) {
			return
		}
		sig := &SignatureInfo{Untyped: true}
		if m.Type != nil {
			sig.Untyped = false
			sig.ReturnType = rbstypes.FromRBS(m.Type).Render()
		}
		b.addDeclaration(Declaration{
			ID: id, SymbolID: id, Kind: SymbolField, RawKind: string(m.Kind),
			Source: c.source, Layer: c.layer, Owner: owner, Name: fieldName,
			Signature: sig, Conditional: conditional,
			Location: b.rbsLocation(m.Span, c), Provenance: rbsProvenance(c, "field"),
		})
		if c.collectRefs {
			b.collectRBSTypeRefs(m.Type, owner, c, c.typeVars)
		}
	case rbssyntax.MemberVisibility:
		// Visibility-only declaration does not introduce an entity; no symbol.
	}
}

func rbsSignatureInfo(m *rbssyntax.Member) SignatureInfo {
	mk := m.MethodKind
	if mk == "" {
		mk = "instance"
	}
	sig := SignatureInfo{MethodKind: mk}
	if len(m.MethodTypes) == 0 {
		sig.Untyped = true
		sig.Overloaded = m.OverloadInherit
		return sig
	}
	if len(m.MethodTypes) > 1 {
		sig.Overloaded = true
	}
	mt := m.MethodTypes[0]
	if mt == nil {
		sig.Untyped = true
		return sig
	}
	sig.Untyped = mt.UntypedArgs
	sig.ParamCount = len(mt.Params)
	for _, p := range mt.Params {
		name := p.Name
		if name == "" {
			name = p.Keyword
		}
		sig.ParamNames = append(sig.ParamNames, name)
	}
	if mt.Return != nil {
		sig.ReturnType = rbstypes.FromRBS(mt.Return).Render()
	}
	return sig
}

func rbsProvenance(c rbsExtractContext, what string) []string {
	return []string{"F13 RBS " + what + " (" + string(c.source) + (": " + c.layer) + ")"}
}

func rbsTypeDisplayName(t *rbssyntax.Type) string {
	if t == nil {
		return ""
	}
	switch t.Kind {
	case rbssyntax.TypeClass, rbssyntax.TypeInterface, rbssyntax.TypeAlias:
		name := strings.TrimPrefix(t.Name, "::")
		if t.Absolute && name != "" {
			return "::" + name
		}
		return name
	default:
		return ""
	}
}

func NormalizeRBSAliasTarget(raw string) string {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimPrefix(raw, "type ")
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "::") {
		return "::" + CanonicalNamespace(raw)
	}
	return CanonicalNamespace(raw)
}

func (b *builder) collectRBSTypeRefs(t *rbssyntax.Type, enclosing string, c rbsExtractContext, typeVars map[string]bool) {
	if t == nil || !c.collectRefs || b.ctx.Err() != nil {
		return
	}
	switch t.Kind {
	case rbssyntax.TypeClass, rbssyntax.TypeInterface, rbssyntax.TypeAlias:
		rawName := strings.TrimSpace(t.Name)
		if !t.Absolute && typeVars != nil && typeVars[rawName] {
			// Bound generic type parameter, not an entity reference.
			for _, arg := range t.Args {
				b.collectRBSTypeRefs(arg, enclosing, c, typeVars)
			}
			return
		}
		name := rawName
		if name != "" && t.Absolute {
			name = "::" + strings.TrimPrefix(name, "::")
		}
		if name != "" && name != "untyped" && name != "void" {
			span := syntax.Span{Start: t.Span.Start, End: t.Span.End}
			b.addReference(Reference{
				ID: referenceID(c.fileID, span, ReferenceType, name), Kind: ReferenceType,
				Name: name, Source: c.source, Location: b.rbsLocationSub(t.Span, c),
				EnclosingSymbol: enclosing,
			})
		}
		for _, arg := range t.Args {
			b.collectRBSTypeRefs(arg, enclosing, c, typeVars)
		}
	case rbssyntax.TypeSingleton:
		name := strings.TrimSpace(t.Name)
		if name != "" && t.Absolute {
			name = "::" + strings.TrimPrefix(name, "::")
		}
		if name != "" {
			span := syntax.Span{Start: t.Span.Start, End: t.Span.End}
			b.addReference(Reference{
				ID: referenceID(c.fileID, span, ReferenceType, name), Kind: ReferenceType,
				Name: name, Source: c.source, Location: b.rbsLocationSub(t.Span, c),
				EnclosingSymbol: enclosing,
			})
		}
		for _, arg := range t.Args {
			b.collectRBSTypeRefs(arg, enclosing, c, typeVars)
		}
	case rbssyntax.TypeOptional:
		b.collectRBSTypeRefs(t.Inner, enclosing, c, typeVars)
	case rbssyntax.TypeUnion, rbssyntax.TypeIntersection:
		b.collectRBSTypeRefs(t.Left, enclosing, c, typeVars)
		b.collectRBSTypeRefs(t.Right, enclosing, c, typeVars)
	case rbssyntax.TypeTuple:
		for _, e := range t.Elements {
			b.collectRBSTypeRefs(e, enclosing, c, typeVars)
		}
	case rbssyntax.TypeRecord:
		for _, f := range t.Fields {
			b.collectRBSTypeRefs(f.Type, enclosing, c, typeVars)
		}
	case rbssyntax.TypeProc:
		if t.Proc != nil {
			for _, p := range t.Proc.Params {
				b.collectRBSTypeRefs(p.Type, enclosing, c, typeVars)
			}
			b.collectRBSTypeRefs(t.Proc.Return, enclosing, c, typeVars)
		}
	}
}

// --- available-only bundled profile signatures ---

func (b *builder) joinAvailabilityMap(joins metadata.RBSJoins) map[string]string {
	out := map[string]string{}
	set := func(id, status string) {
		if id == "" || status == "" {
			return
		}
		if _, exists := out[id]; !exists {
			out[id] = status
		}
	}
	for _, row := range joins.Rows {
		set(row.TargetID, row.Availability)
		set(row.SourceID, row.Availability)
	}
	for _, owner := range joins.Owners {
		set(owner.Name, owner.Availability)
		set(owner.SignatureID, owner.Availability)
	}
	return out
}

func (b *builder) extractBundledSignatures(projectFiles int) error {
	if b == nil || b.opts.SkipBundledSignatures {
		return nil
	}
	budget := b.opts.MaxFiles - projectFiles
	if budget < 0 {
		budget = 0
	}
	view := b.signatures
	if view == nil {
		if b.profileID == "" {
			return nil
		}
		loaded, err := rbssigs.Load(b.profileID)
		if err != nil {
			// No signature pack for an unknown profile; remain silent rather
			// than fabricating available declarations.
			return nil
		}
		view = loaded
		b.signatures = loaded
	}
	joins := view.Joins()
	joinAvail := b.joinAvailabilityMap(joins)
	lookup := func(id string) string {
		if id == "" {
			return ""
		}
		if s, ok := joinAvail[id]; ok {
			return s
		}
		if ent, ok := view.CoreEntity(id); ok {
			return ent.Status
		}
		if owner := OwnerOf(id); owner != "" && owner != id {
			if s, ok := joinAvail[owner]; ok {
				return s
			}
			if ent, ok := view.CoreEntity(owner); ok {
				return ent.Status
			}
		}
		return ""
	}
	for _, layer := range view.Layers() {
		layerDecls := map[string]metadata.RBSSignatureDeclaration{}
		var declOrder []metadata.RBSSignatureDeclaration
		for _, d := range layer.Declarations() {
			layerDecls[d.ID] = d
			declOrder = append(declOrder, d)
		}
		// Compute deterministic available/absent status for every declaration
		// and manifest alias before extracting declarations.
		for _, d := range declOrder {
			status := ""
			switch d.Status {
			case "deferred", "absent", "uncertain", "unavailable":
				status = d.Status
			}
			if status == "" {
				status = lookup(d.ID)
			}
			if status == "" {
				owner := d.Owner
				if owner == "" {
					owner = OwnerOf(d.ID)
				}
				if owner != "" {
					status = lookup(owner)
				}
			}
			if status == "" {
				if _, ok := view.CoreEntity(d.ID); !ok {
					if b.metadata != nil {
						if _, ok := b.metadata.Entity(d.ID); ok {
							status = "available"
						} else if owner := d.Owner; owner != "" {
							if _, ok := b.metadata.Entity(owner); ok {
								status = "available"
							}
						}
					}
				}
			}
			if status == "" {
				status = "unavailable"
			}
			if status == "signed" || status == "untyped" || status == "joined" {
				status = "available"
			}
			b.setAvailability(d.ID, status)
			for _, alias := range d.Aliases {
				b.setAvailability(alias, status)
				b.bundledAliases[d.ID] = append(b.bundledAliases[d.ID], alias)
			}
		}
		allow := func(id string, kind rbssyntax.DeclKind) bool {
			if b.ctx.Err() != nil {
				return false
			}
			if status, ok := b.sigAvailability[id]; ok {
				return status == "available"
			}
			if md, ok := layerDecls[id]; ok {
				switch md.Status {
				case "deferred", "absent", "uncertain", "unavailable":
					return false
				}
			}
			return lookup(id) == "available"
		}
		sourceFiles := layer.SourceFiles()
		sort.Slice(sourceFiles, func(i, j int) bool { return sourceFiles[i].Path < sourceFiles[j].Path })
		for _, sf := range sourceFiles {
			if b.ctx.Err() != nil {
				return b.ctx.Err()
			}
			if len(b.bundledDeclarations) >= budget {
				b.limits.add("files", b.opts.MaxFiles, projectFiles+len(b.bundledDeclarations)+1, "profile-signature")
				return nil
			}
			data, ok := layer.File(sf.Path)
			if !ok {
				continue
			}
			res, err := rbsparser.Parse(b.ctx, data, rbsparser.Options{
				Path: sf.Path, MaxDiagnostics: b.opts.MaxDiagnostics,
				MaxNestingDepth: b.opts.MaxNestingDepth,
			})
			if err != nil {
				return err
			}
			if res.LimitExceeded() || hasInvalidUTF8Diag(res.Diagnostics) {
				b.limits.add("parse-limit", 1, 1, "profile-signature")
				continue
			}
			syntheticScope := workspace.ScopeID{Kind: workspace.ScopeKind("profile-signature"), Root: b.profileID}
			fileID := workspace.FileID{Scope: syntheticScope, Path: layer.ID() + "/" + sf.Path}
			display := layer.ID() + "/" + sf.Path
			ctx := rbsExtractContext{
				fileID: fileID, path: display, source: SourceProfileSignature, layer: layer.ID(),
				parseRes: res, collectRefs: false, allow: allow,
				errorSpans: rbsDiagnosticErrorSpans(res),
			}
			var decls []*rbssyntax.Declaration
			if res.File != nil && len(res.File.Declarations) > 0 {
				decls = res.File.Declarations
			} else {
				decls = res.Declarations
			}
			for _, d := range decls {
				b.addRBSDeclaration(d, "", ctx, 0)
			}
			b.bundledDeclarations = append(b.bundledDeclarations, display)
		}
	}
	return nil
}
