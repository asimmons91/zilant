// Package inlinerbs implements Zilant Inline RBS v1 extraction over Milestone 1
// Ruby parser results and comments. It never executes Ruby or invokes Prism.
package inlinerbs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/encoding"
	"github.com/asimmons91/zilant/internal/parser"
	"github.com/asimmons91/zilant/internal/rbsparser"
	"github.com/asimmons91/zilant/internal/rbssyntax"
	"github.com/asimmons91/zilant/internal/syntax"
)

type Options struct {
	Path string
}

// AnnotationRef is one raw inline annotation with its target/comment spans.
type AnnotationRef struct {
	Kind       string
	Tag        string
	Raw        string
	Span       syntax.Span
	TargetSpan syntax.Span
}

// Declaration wraps an extracted normalized RBS declaration with Ruby/source
// provenance, parent nesting, and conditional feature metadata.
type Declaration struct {
	Decl            *rbssyntax.Declaration
	RubySpan        syntax.Span
	NameSpan        syntax.Span
	Parent          string
	Feature         string // data | struct | block | embedded | ""
	Conditional     bool
	FeatureOptions  []string
	AnnotationSpans []syntax.Span
}

// EmbeddedRBS records one @rbs! embedded RBS fragment extraction.
type EmbeddedRBS struct {
	Span         syntax.Span
	Text         string
	Declarations []*rbssyntax.Declaration
	Diagnostics  []diag.Diagnostic
}

// Directive records a recognized # rbs_inline directive.
type Directive struct {
	Value string // enabled | disabled
	Span  syntax.Span
}

// Result is the immutable inline extraction result. Extracted spans are
// absolute source byte offsets in the Ruby file.
type Result struct {
	Path            string
	SourceSHA256    string
	Enabled         bool
	Directive       *Directive
	Uses            []*rbssyntax.UseDirective
	Declarations    []*Declaration
	TopLevelMembers []*rbssyntax.Member
	Annotations     []AnnotationRef
	Embedded        []EmbeddedRBS
	Diagnostics     []diag.Diagnostic
	FullyParsed     bool
}

func (r *Result) Limits() {}

// Extract extracts Zilant Inline RBS v1 declarations from a parsed Ruby result.
func Extract(ctx context.Context, ruby *parser.Result, opts Options) (*Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if ruby == nil {
		return &Result{Path: opts.Path, Enabled: true, FullyParsed: false}, nil
	}
	sum := sha256.Sum256(ruby.Source)
	res := &Result{
		Path: opts.Path, SourceSHA256: hex.EncodeToString(sum[:]), Enabled: true, FullyParsed: true,
	}
	for _, d := range ruby.Diagnostics {
		if d.Code == "syntax/invalid-utf8" {
			res.Enabled = true
			res.FullyParsed = false
			return res, nil
		}
	}
	e := &extractor{
		ctx: ctx, ruby: ruby, src: ruby.Source, opts: opts, res: res,
		lineIdx: encoding.NewLineIndex(ruby.Source),
	}
	e.initLines()
	e.processDirectives()
	if !e.res.Enabled {
		res.FullyParsed = len(res.Diagnostics) == 0
		return res, nil
	}
	e.buildCommentBlocks()
	if ruby.Program != nil && ruby.Program.Root != nil {
		e.processContainer(ruby.Program.Root, &scope{visibility: "public"})
	}
	// Standalone embedded @rbs! blocks not attached to a following declaration
	// are still parsed in file/scope context.
	for _, b := range e.blocks {
		if e.consumed[b] || b.trailing {
			continue
		}
		for i, ci := range b.comments {
			if strings.HasPrefix(strings.TrimSpace(e.commentContent(ci)), "@rbs!") {
				e.consumed[b] = true
				e.processEmbeddedBlock(b, i, ci.c.Span)
				break
			}
		}
	}
	e.finish()
	return res, nil
}

type scope struct {
	decl           *Declaration
	parentPath     string
	singleton      bool
	visibility     string
	moduleFunction bool
	visOverrides   map[string]string
	mfOverrides    map[string]bool
}

type extractor struct {
	ctx        context.Context
	ruby       *parser.Result
	src        []byte
	opts       Options
	res        *Result
	lineIdx    *encoding.LineIndex
	lineStarts []int

	comments       []commentInfo
	blocks         []*commentBlock
	leading        map[blockKey][]*commentBlock
	trailing       map[int][]*commentBlock
	consumed       map[*commentBlock]bool
	directiveSpans map[int]bool

	scopeStack []*scope
	decls      []*Declaration
}

type commentInfo struct {
	c         syntax.Comment
	startLine int
	indent    int
	whole     bool
}

type blockKey struct {
	line   int
	indent int
}

type commentBlock struct {
	comments  []commentInfo
	startLine int
	endLine   int
	indent    int
	trailing  bool
}

func (e *extractor) initLines() {
	e.lineStarts = append(e.lineStarts, 0)
	for i, b := range e.src {
		if b == '\n' {
			e.lineStarts = append(e.lineStarts, i+1)
		}
	}
	e.directiveSpans = map[int]bool{}
}

func (e *extractor) lineOf(off int) int {
	if off < 0 {
		off = 0
	}
	if off > len(e.src) {
		off = len(e.src)
	}
	lo, hi := 0, len(e.lineStarts)
	for lo < hi {
		mid := (lo + hi) / 2
		if e.lineStarts[mid] <= off {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo == 0 {
		return 1
	}
	return lo
}

func (e *extractor) lineStart(off int) int {
	l := e.lineOf(off)
	if l <= 0 || l > len(e.lineStarts) {
		return 0
	}
	return e.lineStarts[l-1]
}

func (e *extractor) indentAt(off int) int {
	ls := e.lineStart(off)
	i := ls
	if i+3 <= len(e.src) && e.src[i] == 0xEF && e.src[i+1] == 0xBB && e.src[i+2] == 0xBF {
		i += 3
	}
	n := 0
	for i < len(e.src) {
		switch e.src[i] {
		case ' ':
			n++
			i++
		case '\t':
			n += 4
			i++
		default:
			return n
		}
	}
	return n
}

func (e *extractor) isWholeLineComment(c syntax.Comment) bool {
	ls := e.lineStart(c.Span.Start)
	prefix := e.src[ls:c.Span.Start]
	if len(prefix) >= 3 && prefix[0] == 0xEF && prefix[1] == 0xBB && prefix[2] == 0xBF {
		prefix = prefix[3:]
	}
	return strings.TrimSpace(string(prefix)) == ""
}

func (e *extractor) text(span syntax.Span) string {
	if span.Start < 0 {
		span.Start = 0
	}
	if span.End > len(e.src) {
		span.End = len(e.src)
	}
	if span.End < span.Start {
		return ""
	}
	return string(e.src[span.Start:span.End])
}

func (e *extractor) addDiag(code string, span syntax.Span, msg string) {
	e.res.Diagnostics = append(e.res.Diagnostics, diag.Diagnostic{
		Path: e.opts.Path, Range: e.lineIdx.Range(span.Start, span.End),
		Severity: diag.SeverityError, Code: code, Message: msg, Provider: "rbs",
	})
}

func (e *extractor) addInlineDiag(span syntax.Span, msg string) {
	e.addDiag("rbs/invalid-inline-annotation", span, msg)
}

func (e *extractor) finish() {
	e.res.Declarations = e.decls
	sort.SliceStable(e.res.Declarations, func(i, j int) bool {
		a, b := e.res.Declarations[i], e.res.Declarations[j]
		if a.RubySpan.Start != b.RubySpan.Start {
			return a.RubySpan.Start < b.RubySpan.Start
		}
		if a.RubySpan.End != b.RubySpan.End {
			return a.RubySpan.End < b.RubySpan.End
		}
		if a.Parent != b.Parent {
			return a.Parent < b.Parent
		}
		return a.Decl.Name < b.Decl.Name
	})
	sort.SliceStable(e.res.Annotations, func(i, j int) bool {
		a, b := e.res.Annotations[i], e.res.Annotations[j]
		if a.Span.Start != b.Span.Start {
			return a.Span.Start < b.Span.Start
		}
		return a.Tag < b.Tag
	})
	e.res.Diagnostics = diag.Normalize(e.res.Diagnostics)
	e.res.FullyParsed = len(e.res.Diagnostics) == 0
}

// --- directives ---

func (e *extractor) processDirectives() {
	firstSig := len(e.src)
	for _, tok := range e.ruby.SignificantTokens() {
		if tok.Kind != syntax.TokenEOF {
			firstSig = tok.Span.Start
			break
		}
	}
	var parsed []Directive
	var dirErrors []syntax.Span
	for _, c := range e.ruby.Comments() {
		raw := e.text(c.Span)
		if !looksLikeDirective(raw) {
			continue
		}
		e.directiveSpans[c.TokenIndex] = true
		whole := e.isWholeLineComment(c)
		header := c.Span.End <= firstSig
		val, ok := parseDirective(raw)
		if !ok || !whole || !header {
			e.addDiag("rbs/invalid-inline-directive", c.Span, "malformed or misplaced # rbs_inline directive")
			dirErrors = append(dirErrors, c.Span)
			continue
		}
		parsed = append(parsed, Directive{Value: val, Span: c.Span})
	}
	if len(parsed) > 1 {
		e.addDiag("rbs/invalid-inline-directive", parsed[1].Span, "duplicate # rbs_inline directive")
		dirErrors = append(dirErrors, parsed[1].Span)
	}
	if len(dirErrors) == 0 && len(parsed) == 1 {
		d := parsed[0]
		e.res.Directive = &d
		if d.Value == "disabled" {
			e.res.Enabled = false
		}
	}
}

func looksLikeDirective(raw string) bool {
	s := strings.TrimLeft(raw, "#")
	if !strings.HasPrefix(s, " ") && !strings.HasPrefix(s, "\t") && !strings.HasPrefix(s, "rbs_inline:") {
		// allow #rbs_inline too for diagnostic detection
	}
	s = strings.TrimLeft(s, " \t")
	return strings.HasPrefix(s, "rbs_inline:")
}

func parseDirective(raw string) (string, bool) {
	s := strings.TrimRight(raw, " \t")
	if !strings.HasPrefix(s, "#") {
		return "", false
	}
	s = strings.TrimLeft(s[1:], " \t")
	if !strings.HasPrefix(s, "rbs_inline:") {
		return "", false
	}
	val := strings.TrimSpace(strings.TrimPrefix(s, "rbs_inline:"))
	if val == "enabled" || val == "disabled" {
		return val, true
	}
	return "", false
}

// --- comment blocks and association ---

func (e *extractor) buildCommentBlocks() {
	e.comments = e.comments[:0]
	for _, c := range e.ruby.Comments() {
		if e.directiveSpans[c.TokenIndex] {
			continue
		}
		ci := commentInfo{c: c, startLine: e.lineOf(c.Span.Start), indent: e.indentAt(c.Span.Start), whole: e.isWholeLineComment(c)}
		e.comments = append(e.comments, ci)
	}
	e.leading = map[blockKey][]*commentBlock{}
	e.trailing = map[int][]*commentBlock{}
	e.consumed = map[*commentBlock]bool{}
	var cur *commentBlock
	for _, ci := range e.comments {
		if !ci.whole {
			b := &commentBlock{comments: []commentInfo{ci}, startLine: ci.startLine, endLine: ci.startLine, indent: ci.indent, trailing: true}
			e.blocks = append(e.blocks, b)
			e.trailing[ci.startLine] = append(e.trailing[ci.startLine], b)
			cur = nil
			continue
		}
		if cur != nil && cur.endLine+1 == ci.startLine && cur.indent == ci.indent {
			cur.comments = append(cur.comments, ci)
			cur.endLine = ci.startLine
			continue
		}
		b := &commentBlock{comments: []commentInfo{ci}, startLine: ci.startLine, endLine: ci.startLine, indent: ci.indent}
		e.blocks = append(e.blocks, b)
		cur = b
	}
	for _, b := range e.blocks {
		if !b.trailing {
			e.leading[blockKey{line: b.endLine + 1, indent: b.indent}] = append(e.leading[blockKey{line: b.endLine + 1, indent: b.indent}], b)
		}
	}
}

func (e *extractor) leadingBlockFor(span syntax.Span, indent int) *commentBlock {
	line := e.lineOf(span.Start)
	for _, b := range e.leading[blockKey{line: line, indent: indent}] {
		if !e.consumed[b] {
			e.consumed[b] = true
			return b
		}
	}
	return nil
}

func (e *extractor) trailingBlockFor(span syntax.Span, indent int) *commentBlock {
	_ = indent
	endLine := e.lineOf(maxInt(span.Start, span.End-1))
	startLine := e.lineOf(span.Start)
	for _, line := range []int{startLine, endLine} {
		for _, b := range e.trailing[line] {
			if e.consumed[b] {
				continue
			}
			raw := strings.TrimSpace(e.commentContent(b.comments[0]))
			if strings.HasPrefix(raw, ":") || strings.HasPrefix(raw, "[") || strings.HasPrefix(raw, "@rbs") {
				e.consumed[b] = true
				return b
			}
		}
	}
	return nil
}

func (e *extractor) commentContent(ci commentInfo) string {
	raw := e.text(ci.c.Span)
	if !strings.HasPrefix(raw, "#") {
		return raw
	}
	rest := raw[1:]
	if strings.HasPrefix(rest, " ") {
		rest = rest[1:]
	}
	return rest
}

func (e *extractor) commentContentStart(ci commentInfo) int {
	off := ci.c.Span.Start
	raw := e.text(ci.c.Span)
	if strings.HasPrefix(raw, "#") {
		off++
		if off < ci.c.Span.End && e.src[off] == ' ' {
			off++
		}
	}
	return off
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// --- annotation block parsing ---

type docParam struct {
	kind string
	name string
	typ  *rbssyntax.Type
}

type parsedBlock struct {
	skip        bool
	override    bool
	inherits    *rbssyntax.Type
	uses        []*rbssyntax.UseDirective
	generics    []rbssyntax.TypeParam
	methodTypes []*rbssyntax.MethodType
	returnType  *rbssyntax.Type
	params      []docParam
	ivars       []*rbssyntax.Member
	blockDecl   *rbssyntax.Declaration
	aliasKind   string
	aliasTarget string
	annotations []rbssyntax.Annotation
	refs        []AnnotationRef
	hasContent  bool
}

func (e *extractor) parseLeadingBlock(b *commentBlock, targetSpan syntax.Span) *parsedBlock {
	pb := &parsedBlock{}
	if b == nil {
		return pb
	}
	consumedEmbedded := false
	for idx := 0; idx < len(b.comments); idx++ {
		ci := b.comments[idx]
		raw := e.text(ci.c.Span)
		content := e.commentContent(ci)
		trimmed := strings.TrimSpace(content)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "rbs_inline:") {
			continue // directive lines already handled/diagnosed
		}
		if strings.HasPrefix(trimmed, "@rbs!") {
			if consumedEmbedded {
				continue
			}
			consumedEmbedded = true
			e.processEmbeddedBlock(b, idx, targetSpan)
			pb.hasContent = true
			pb.refs = append(pb.refs, AnnotationRef{Kind: "embedded", Tag: "@rbs!", Raw: trimmed, Span: syntax.Span(ci.c.Span), TargetSpan: targetSpan})
			idx = len(b.comments) - 1
			continue
		}
		if strings.HasPrefix(trimmed, "@rbs") && (len(trimmed) == 4 || trimmed[4] == ' ' || trimmed[4] == '\t') {
			payload := strings.TrimSpace(strings.TrimPrefix(trimmed, "@rbs"))
			idxInRaw := strings.Index(raw, "@rbs")
			payloadRel := idxInRaw + 4
			for payloadRel < len(raw) && (raw[payloadRel] == ' ' || raw[payloadRel] == '\t') {
				payloadRel++
			}
			payloadStart := ci.c.Span.Start + payloadRel
			pb.hasContent = true
			e.parseRBSAnnotationLine(pb, payload, payloadStart, syntax.Span(ci.c.Span), targetSpan)
			continue
		}
		if strings.HasPrefix(trimmed, "%a") {
			// bare %a annotation line
			payloadStart := ci.c.Span.Start + strings.Index(raw, "%a")
			pb.hasContent = true
			e.parseArbitraryAnnotation(pb, trimmed, payloadStart, syntax.Span(ci.c.Span), targetSpan)
			continue
		}
		if strings.HasPrefix(trimmed, ":") {
			// leading `#: Type` annotation (used for Data/Struct/attr style)
			payload := strings.TrimSpace(strings.TrimPrefix(trimmed, ":"))
			payloadStart := ci.c.Span.Start + strings.Index(raw, ":") + 1
			for payloadStart < ci.c.Span.End && (e.src[payloadStart] == ' ' || e.src[payloadStart] == '\t') {
				payloadStart++
			}
			pb.hasContent = true
			e.parseTrailingAnnotation(pb, payload, payloadStart, syntax.Span(ci.c.Span), targetSpan, "leading")
			continue
		}
		// Ordinary doc comments are preserved by Ruby formatter and ignored here.
	}
	return pb
}

func (e *extractor) parseTrailingBlock(b *commentBlock, targetSpan syntax.Span) *parsedBlock {
	pb := &parsedBlock{}
	if b == nil || len(b.comments) == 0 {
		return pb
	}
	ci := b.comments[0]
	raw := e.text(ci.c.Span)
	trimmedRaw := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmedRaw, "#:") {
		content := strings.TrimSpace(strings.TrimPrefix(trimmedRaw, "#:"))
		payloadStart := ci.c.Span.Start + strings.Index(raw, "#:") + 2
		for payloadStart < ci.c.Span.End && (e.src[payloadStart] == ' ' || e.src[payloadStart] == '\t') {
			payloadStart++
		}
		pb.hasContent = true
		e.parseTrailingAnnotation(pb, content, payloadStart, syntax.Span(ci.c.Span), targetSpan, "trailing")
	} else if strings.HasPrefix(trimmedRaw, "#[") {
		payload := strings.TrimSpace(strings.TrimPrefix(trimmedRaw, "#["))
		_ = payload
		// Mixin type arguments handled by caller from the raw comment.
		pb.hasContent = true
	}
	pb.refs = append(pb.refs, AnnotationRef{Kind: "trailing", Tag: "trailing", Raw: trimmedRaw, Span: syntax.Span(ci.c.Span), TargetSpan: targetSpan})
	return pb
}

func (e *extractor) parseTrailingAnnotation(pb *parsedBlock, payload string, payloadStart int, span syntax.Span, targetSpan syntax.Span, kind string) {
	fields := strings.Fields(payload)
	if len(fields) >= 1 && (fields[0] == "class-alias" || fields[0] == "module-alias" || fields[0] == "module-self") {
		pb.aliasKind = fields[0]
		if len(fields) >= 2 {
			pb.aliasTarget = fields[1]
		}
		pb.refs = append(pb.refs, AnnotationRef{Kind: kind, Tag: fields[0], Raw: e.text(span), Span: span, TargetSpan: targetSpan})
		return
	}
	if payload == "" {
		e.addInlineDiag(span, "empty inline RBS annotation")
		return
	}
	if strings.HasPrefix(payload, "[") {
		// Type argument list for following mixin/attribute call; represent as tuple.
		t, ds := e.parseTypeFragment(payload, payloadStart, span)
		for _, d := range ds {
			e.res.Diagnostics = append(e.res.Diagnostics, d)
		}
		if t != nil {
			pb.params = append(pb.params, docParam{kind: "typeargs", typ: t})
		}
		pb.refs = append(pb.refs, AnnotationRef{Kind: kind, Tag: "typeargs", Raw: payload, Span: span, TargetSpan: targetSpan})
		return
	}
	// Method return type if method target; otherwise a type annotation. The
	// caller decides how to apply pb.returnType vs pb.constType based on target.
	t, ds := e.parseTypeFragment(payload, payloadStart, span)
	for _, d := range ds {
		e.res.Diagnostics = append(e.res.Diagnostics, d)
	}
	if t != nil {
		pb.returnType = t
	}
	pb.refs = append(pb.refs, AnnotationRef{Kind: kind, Tag: "type", Raw: payload, Span: span, TargetSpan: targetSpan})
}

func (e *extractor) parseRBSAnnotationLine(pb *parsedBlock, payload string, payloadStart int, span syntax.Span, targetSpan syntax.Span) {
	if payload == "" {
		e.addInlineDiag(span, "empty @rbs annotation")
		return
	}
	fields := strings.Fields(payload)
	tag := fields[0]
	switch tag {
	case "skip":
		pb.skip = true
		pb.refs = append(pb.refs, AnnotationRef{Kind: "leading", Tag: "skip", Raw: payload, Span: span, TargetSpan: targetSpan})
		return
	case "override":
		pb.override = true
		pb.refs = append(pb.refs, AnnotationRef{Kind: "leading", Tag: "override", Raw: payload, Span: span, TargetSpan: targetSpan})
		return
	case "inherits":
		restStart := payloadStart + strings.Index(payload, "inherits") + len("inherits")
		for restStart < span.End && (e.src[restStart] == ' ' || e.src[restStart] == '\t') {
			restStart++
		}
		rest := strings.TrimSpace(strings.TrimPrefix(payload, "inherits"))
		t, ds := e.parseTypeFragment(rest, restStart, span)
		for _, d := range ds {
			e.res.Diagnostics = append(e.res.Diagnostics, d)
		}
		if t != nil {
			pb.inherits = t
		}
		pb.refs = append(pb.refs, AnnotationRef{Kind: "leading", Tag: "inherits", Raw: payload, Span: span, TargetSpan: targetSpan})
		return
	case "use":
		restStart := payloadStart + strings.Index(payload, "use") + len("use")
		for restStart < span.End && (e.src[restStart] == ' ' || e.src[restStart] == '\t') {
			restStart++
		}
		rest := strings.TrimSpace(strings.TrimPrefix(payload, "use"))
		ures, err := rbsparser.ParseUseClauses(e.ctx, []byte(rest), rbsparser.Options{Path: e.opts.Path, ParentSource: e.src, BaseOffset: restStart})
		if err != nil {
			e.addInlineDiag(span, "invalid @rbs use annotation: "+err.Error())
		} else if ures != nil {
			for _, d := range ures.Diagnostics {
				e.addInlineDiag(span, "invalid @rbs use annotation: "+d.Message)
			}
			for _, u := range ures.File.Uses {
				pb.uses = append(pb.uses, u)
				e.res.Uses = append(e.res.Uses, u)
			}
		}
		pb.refs = append(pb.refs, AnnotationRef{Kind: "leading", Tag: "use", Raw: payload, Span: span, TargetSpan: targetSpan})
		return
	case "generic":
		restStart := payloadStart + strings.Index(payload, "generic") + len("generic")
		for restStart < span.End && (e.src[restStart] == ' ' || e.src[restStart] == '\t') {
			restStart++
		}
		rest := strings.TrimSpace(strings.TrimPrefix(payload, "generic"))
		tps, ds := e.parseTypeParamsFragment(rest, restStart, span, true)
		e.res.Diagnostics = append(e.res.Diagnostics, ds...)
		pb.generics = append(pb.generics, tps...)
		pb.refs = append(pb.refs, AnnotationRef{Kind: "leading", Tag: "generic", Raw: payload, Span: span, TargetSpan: targetSpan})
		return
	case "class", "module":
		// Declaration header annotation: parse a synthetic RBS header ending in a
		// synthetic `end` to reuse the RBS parser with exact payload mapping.
		payloadFull := payload
		synth := []byte(payloadFull + "\nend\n")
		pres, err := rbsparser.ParseDeclarations(e.ctx, synth, rbsparser.Options{Path: e.opts.Path, ParentSource: e.src, BaseOffset: payloadStart})
		if err != nil {
			e.addInlineDiag(span, "invalid @rbs declaration annotation: "+err.Error())
		} else if pres != nil {
			for _, d := range pres.Diagnostics {
				e.addInlineDiag(span, "invalid @rbs declaration annotation: "+d.Message)
			}
			if len(pres.Declarations) > 0 && pres.Declarations[0] != nil {
				pb.blockDecl = pres.Declarations[0]
				pb.blockDecl.Span = rbssyntax.Span{Start: span.Start, End: span.End}
			} else {
				e.addInlineDiag(span, "invalid @rbs declaration annotation")
			}
		}
		pb.refs = append(pb.refs, AnnotationRef{Kind: "leading", Tag: tag, Raw: payload, Span: span, TargetSpan: targetSpan})
		return
	}
	// %a annotation payload
	if strings.HasPrefix(payload, "%a") {
		e.parseArbitraryAnnotation(pb, payload, payloadStart, span, targetSpan)
		return
	}
	// @ivar / @ivar: Type / self.@ivar: Type
	if strings.HasPrefix(payload, "@") || strings.HasPrefix(payload, "self.@") {
		e.parseIvarAnnotation(pb, payload, payloadStart, span, targetSpan)
		return
	}
	// return: Type and named doc-style parameter annotations
	if strings.HasPrefix(payload, "return:") {
		restStart := payloadStart + len("return:")
		for restStart < span.End && (e.src[restStart] == ' ' || e.src[restStart] == '\t') {
			restStart++
		}
		rest := strings.TrimSpace(strings.TrimPrefix(payload, "return:"))
		t, ds := e.parseTypeFragment(rest, restStart, span)
		e.res.Diagnostics = append(e.res.Diagnostics, ds...)
		if t != nil {
			pb.returnType = t
		}
		pb.refs = append(pb.refs, AnnotationRef{Kind: "leading", Tag: "return", Raw: payload, Span: span, TargetSpan: targetSpan})
		return
	}
	if isDocParamTag(payload) {
		e.parseDocParamAnnotation(pb, payload, payloadStart, span, targetSpan)
		return
	}
	// Method type annotation (contains arrow or begins with type-param/parameter list)
	if looksLikeMethodType(payload) {
		mtres, err := rbsparser.ParseMethodType(e.ctx, []byte(payload), rbsparser.Options{Path: e.opts.Path, ParentSource: e.src, BaseOffset: payloadStart})
		if err != nil {
			e.addInlineDiag(span, "invalid @rbs method type annotation: "+err.Error())
		} else if mtres != nil {
			if !mtres.FullyParsed {
				for _, d := range mtres.Diagnostics {
					e.addInlineDiag(span, "invalid @rbs method type annotation: "+d.Message)
				}
			}
			if mtres.MethodType != nil && mtres.FullyParsed {
				pb.methodTypes = append(pb.methodTypes, mtres.MethodType)
			}
		}
		pb.refs = append(pb.refs, AnnotationRef{Kind: "leading", Tag: "method-type", Raw: payload, Span: span, TargetSpan: targetSpan})
		return
	}
	e.addInlineDiag(span, "unknown inline RBS annotation `@rbs "+payload+"`")
	pb.refs = append(pb.refs, AnnotationRef{Kind: "leading", Tag: "unknown", Raw: payload, Span: span, TargetSpan: targetSpan})
}

func looksLikeMethodType(payload string) bool {
	if strings.Contains(payload, "->") {
		return true
	}
	if strings.HasPrefix(payload, "(") || strings.HasPrefix(payload, "[") || strings.HasPrefix(payload, "%a") {
		return true
	}
	return false
}

func isDocParamTag(payload string) bool {
	idx := strings.IndexByte(payload, ':')
	if idx <= 0 {
		return false
	}
	name := payload[:idx]
	name = strings.TrimLeft(name, "?*&")
	if name == "" {
		return false
	}
	for i, r := range name {
		if i == 0 && !(r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')) {
			return false
		}
		if !(r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
			return false
		}
	}
	return true
}

func (e *extractor) parseDocParamAnnotation(pb *parsedBlock, payload string, payloadStart int, span syntax.Span, targetSpan syntax.Span) {
	idx := strings.IndexByte(payload, ':')
	prefix := payload[:idx]
	// Reject type-like names such as "name" only if prefix has >1 colon-free words? Already simple.
	name := strings.TrimLeft(prefix, "?*&")
	kind := "key"
	optional := strings.HasPrefix(prefix, "?") || strings.HasPrefix(prefix, "*")
	rest := payload[idx+1:]
	if strings.HasPrefix(prefix, "**") {
		kind = "keyrest"
	} else if strings.HasPrefix(prefix, "*") {
		kind = "rest"
	} else if strings.HasPrefix(prefix, "&") {
		kind = "block"
	} else if strings.HasPrefix(prefix, "?") {
		kind = "opt"
	} else if strings.HasPrefix(payload, prefix+":") {
		kind = "req-or-key"
	}
	_ = optional
	restStart := payloadStart + idx + 1
	for restStart < span.End && (e.src[restStart] == ' ' || e.src[restStart] == '\t') {
		restStart++
	}
	rest = strings.TrimSpace(rest)
	t, ds := e.parseTypeFragment(rest, restStart, span)
	e.res.Diagnostics = append(e.res.Diagnostics, ds...)
	if t == nil {
		return
	}
	if kind == "req-or-key" {
		// Decide later from Ruby method parameter names if possible; default key
		// style is represented as named req to remain conservative.
		kind = "req"
	}
	pb.params = append(pb.params, docParam{kind: kind, name: name, typ: t})
	pb.refs = append(pb.refs, AnnotationRef{Kind: "leading", Tag: "param:" + name, Raw: payload, Span: span, TargetSpan: targetSpan})
}

func (e *extractor) parseIvarAnnotation(pb *parsedBlock, payload string, payloadStart int, span syntax.Span, targetSpan syntax.Span) {
	idx := strings.IndexByte(payload, ':')
	if idx <= 0 {
		e.addInlineDiag(span, "malformed @ivar annotation")
		return
	}
	name := payload[:idx]
	rest := payload[idx+1:]
	restStart := payloadStart + idx + 1
	for restStart < span.End && (e.src[restStart] == ' ' || e.src[restStart] == '\t') {
		restStart++
	}
	rest = strings.TrimSpace(rest)
	t, ds := e.parseTypeFragment(rest, restStart, span)
	e.res.Diagnostics = append(e.res.Diagnostics, ds...)
	if t == nil {
		return
	}
	kind := rbssyntax.MemberIvar
	singleton := false
	if strings.HasPrefix(name, "self.") {
		singleton = true
		name = strings.TrimPrefix(name, "self.")
	}
	if strings.HasPrefix(name, "@@") {
		kind = rbssyntax.MemberCvar
	}
	if !strings.HasPrefix(name, "@") {
		e.addInlineDiag(span, "malformed @ivar annotation name")
		return
	}
	m := &rbssyntax.Member{
		Kind: kind, Name: name, NameSpan: rbssyntax.Span(span), Type: t,
		Span:          rbssyntax.Span{Start: span.Start, End: payloadEnd(e.src, payloadStart, payload)},
		SingletonAttr: singleton,
	}
	pb.ivars = append(pb.ivars, m)
	pb.refs = append(pb.refs, AnnotationRef{Kind: "leading", Tag: "ivar", Raw: payload, Span: span, TargetSpan: targetSpan})
}

func payloadEnd(src []byte, start int, text string) int {
	end := start + len(text)
	if end > len(src) {
		end = len(src)
	}
	return end
}

func (e *extractor) parseArbitraryAnnotation(pb *parsedBlock, payload string, payloadStart int, span syntax.Span, targetSpan syntax.Span) {
	if !strings.HasPrefix(payload, "%a") || len(payload) < 2 {
		e.addInlineDiag(span, "malformed %a annotation")
		return
	}
	open := payload[2]
	close := byte('}')
	switch open {
	case '(':
		close = ')'
	case '[':
		close = ']'
	case '|':
		close = '|'
	case '<':
		close = '>'
	case '{':
	default:
		e.addInlineDiag(span, "malformed %a annotation delimiter")
		return
	}
	if payload[len(payload)-1] != close {
		e.addInlineDiag(span, "unterminated %a annotation")
		return
	}
	kind := "brace"
	switch open {
	case '(':
		kind = "paren"
	case '[':
		kind = "bracket"
	case '|':
		kind = "pipe"
	case '<':
		kind = "angle"
	}
	text := payload[3 : len(payload)-1]
	ann := rbssyntax.Annotation{Span: rbssyntax.Span{Start: payloadStart, End: payloadStart + len(payload)}, Raw: payload, Text: text, Kind: kind}
	pb.annotations = append(pb.annotations, ann)
	pb.refs = append(pb.refs, AnnotationRef{Kind: "leading", Tag: "%a", Raw: payload, Span: span, TargetSpan: targetSpan})
}

func (e *extractor) parseTypeFragment(payload string, start int, span syntax.Span) (*rbssyntax.Type, []diag.Diagnostic) {
	payload = strings.TrimSpace(payload)
	if payload == "" {
		e.addInlineDiag(span, "empty inline RBS type annotation")
		return nil, nil
	}
	// Adjust start to first non-space in source.
	for start < span.End && (e.src[start] == ' ' || e.src[start] == '\t') {
		start++
	}
	res, err := rbsparser.ParseType(e.ctx, []byte(payload), rbsparser.Options{Path: e.opts.Path, ParentSource: e.src, BaseOffset: start})
	if err != nil {
		e.addInlineDiag(span, "inline RBS type parse error: "+err.Error())
		return nil, nil
	}
	if res == nil {
		e.addInlineDiag(span, "inline RBS type parse error")
		return nil, nil
	}
	var ds []diag.Diagnostic
	for _, d := range res.Diagnostics {
		d.Code = "rbs/invalid-inline-annotation"
		d.Message = "invalid inline RBS type: " + d.Message
		ds = append(ds, d)
	}
	if res.Type == nil {
		return nil, ds
	}
	return res.Type, ds
}

func (e *extractor) parseTypeParamsFragment(payload string, start int, span syntax.Span, allowVariance bool) ([]rbssyntax.TypeParam, []diag.Diagnostic) {
	payload = strings.TrimSpace(payload)
	if payload == "" {
		e.addInlineDiag(span, "empty generic type parameter annotation")
		return nil, nil
	}
	for start < span.End && (e.src[start] == ' ' || e.src[start] == '\t') {
		start++
	}
	var res *rbsparser.Result
	var err error
	if allowVariance {
		res, err = rbsparser.ParseTypeParams(e.ctx, []byte(payload), rbsparser.Options{Path: e.opts.Path, ParentSource: e.src, BaseOffset: start})
	} else {
		res, err = rbsparser.ParseMethodTypeParams(e.ctx, []byte(payload), rbsparser.Options{Path: e.opts.Path, ParentSource: e.src, BaseOffset: start})
	}
	if err != nil {
		e.addInlineDiag(span, "inline generic parse error: "+err.Error())
		return nil, nil
	}
	if res == nil {
		e.addInlineDiag(span, "inline generic parse error")
		return nil, nil
	}
	var ds []diag.Diagnostic
	for _, d := range res.Diagnostics {
		d.Code = "rbs/invalid-inline-annotation"
		d.Message = "invalid inline generic type parameter: " + d.Message
		ds = append(ds, d)
	}
	return res.TypeParams, ds
}

// --- embedded RBS ---

type fragSegment struct {
	fragStart int
	length    int
	srcStart  int
}

type fragBuilder struct {
	b    strings.Builder
	segs []fragSegment
}

func (fb *fragBuilder) add(srcStart int, text string) {
	if text == "" {
		return
	}
	fb.segs = append(fb.segs, fragSegment{fragStart: fb.b.Len(), length: len(text), srcStart: srcStart})
	fb.b.WriteString(text)
}

func (fb *fragBuilder) addSynthetic(text string) {
	if text != "" {
		fb.b.WriteString(text)
	}
}

func (fb *fragBuilder) mapOffset(off int) int {
	if len(fb.segs) == 0 {
		return off
	}
	for _, s := range fb.segs {
		if off >= s.fragStart && off <= s.fragStart+s.length {
			return s.srcStart + (off - s.fragStart)
		}
	}
	// Find nearest segment.
	if off < fb.segs[0].fragStart {
		return fb.segs[0].srcStart
	}
	last := fb.segs[len(fb.segs)-1]
	return last.srcStart + last.length
}

func (e *extractor) processEmbeddedBlock(b *commentBlock, startIdx int, targetSpan syntax.Span) {
	var fb fragBuilder
	blockSpanStart := b.comments[startIdx].c.Span.Start
	for i := startIdx; i < len(b.comments); i++ {
		ci := b.comments[i]
		raw := e.text(ci.c.Span)
		content := e.commentContent(ci)
		trimmed := strings.TrimSpace(content)
		if i == startIdx {
			idx := strings.Index(raw, "@rbs!")
			if idx < 0 {
				continue
			}
			payloadIdx := idx + len("@rbs!")
			for payloadIdx < len(raw) && (raw[payloadIdx] == ' ' || raw[payloadIdx] == '\t') {
				payloadIdx++
			}
			payload := raw[payloadIdx:]
			fb.add(ci.c.Span.Start+payloadIdx, payload)
		} else {
			if trimmed == "" {
				fb.addSynthetic("\n")
				continue
			}
			// Strip `#` and one optional space from the raw comment line.
			rest := raw
			rel := 0
			if strings.HasPrefix(rest, "#") {
				rel = 1
				if rel < len(rest) && rest[rel] == ' ' {
					rel++
				}
			}
			rest = rest[rel:]
			fb.addSynthetic("\n")
			fb.add(ci.c.Span.Start+rel, rest)
		}
	}
	text := fb.b.String()
	pres, err := rbsparser.ParseDeclarations(e.ctx, []byte(text), rbsparser.Options{Path: e.opts.Path})
	if err != nil {
		e.addInlineDiag(syntax.Span{Start: blockSpanStart, End: b.comments[startIdx].c.Span.End}, "embedded @rbs! RBS parse error: "+err.Error())
		return
	}
	if pres == nil {
		return
	}
	blockEnd := b.comments[len(b.comments)-1].c.Span.End
	emb := EmbeddedRBS{
		Span: syntax.Span{Start: blockSpanStart, End: blockEnd}, Text: text,
		Declarations: pres.Declarations,
	}
	for _, d := range pres.Diagnostics {
		startOff := fb.mapOffset(d.Range.StartOffset)
		endOff := fb.mapOffset(d.Range.EndOffset)
		if endOff < startOff {
			endOff = startOff
		}
		nd := diag.Diagnostic{
			Path: e.opts.Path, Range: e.lineIdx.Range(startOff, endOff),
			Severity: d.Severity, Code: d.Code, Message: d.Message, Provider: "rbs",
		}
		emb.Diagnostics = append(emb.Diagnostics, nd)
		e.res.Diagnostics = append(e.res.Diagnostics, nd)
	}
	for _, d := range pres.Declarations {
		if d == nil {
			continue
		}
		remapDeclaration(d, fb.mapOffset)
		parent := ""
		if len(e.scopeStack) > 0 {
			parent = e.scopeStack[len(e.scopeStack)-1].parentPath
		}
		wrapper := &Declaration{
			Decl: d, RubySpan: syntax.Span{Start: blockSpanStart, End: blockEnd},
			NameSpan: syntax.Span(d.NameSpan), Parent: parent, Feature: "embedded",
			AnnotationSpans: []syntax.Span{{Start: blockSpanStart, End: blockEnd}},
		}
		e.decls = append(e.decls, wrapper)
	}
	e.res.Embedded = append(e.res.Embedded, emb)
}

func remapSpan(span rbssyntax.Span, m func(int) int) rbssyntax.Span {
	if span.Start == 0 && span.End == 0 {
		return span
	}
	return rbssyntax.Span{Start: m(span.Start), End: m(span.End)}
}

func remapType(t *rbssyntax.Type, m func(int) int) {
	if t == nil {
		return
	}
	t.Span = remapSpan(t.Span, m)
	for _, a := range t.Args {
		remapType(a, m)
	}
	for _, e := range t.Elements {
		remapType(e, m)
	}
	for i := range t.Fields {
		t.Fields[i].Span = remapSpan(t.Fields[i].Span, m)
		remapType(t.Fields[i].Type, m)
	}
	remapType(t.Left, m)
	remapType(t.Right, m)
	remapType(t.Inner, m)
	if t.Proc != nil {
		remapMethodType(t.Proc, m)
	}
}

func remapMethodType(mt *rbssyntax.MethodType, m func(int) int) {
	if mt == nil {
		return
	}
	mt.Span = remapSpan(mt.Span, m)
	for i := range mt.TypeParams {
		remapTypeParam(&mt.TypeParams[i], m)
	}
	for i := range mt.Params {
		mt.Params[i].Span = remapSpan(mt.Params[i].Span, m)
		remapType(mt.Params[i].Type, m)
	}
	if mt.Block != nil {
		mt.Block.Span = remapSpan(mt.Block.Span, m)
		for i := range mt.Block.Params {
			mt.Block.Params[i].Span = remapSpan(mt.Block.Params[i].Span, m)
			remapType(mt.Block.Params[i].Type, m)
		}
		remapType(mt.Block.SelfBinding, m)
		remapType(mt.Block.Return, m)
	}
	remapType(mt.SelfBinding, m)
	remapType(mt.Return, m)
}

func remapTypeParam(tp *rbssyntax.TypeParam, m func(int) int) {
	tp.Span = remapSpan(tp.Span, m)
	remapType(tp.Upper, m)
	remapType(tp.Lower, m)
	remapType(tp.Default, m)
}

func remapDeclaration(d *rbssyntax.Declaration, m func(int) int) {
	d.Span = remapSpan(d.Span, m)
	d.NameSpan = remapSpan(d.NameSpan, m)
	d.AliasSpan = remapSpan(d.AliasSpan, m)
	for i := range d.TypeParams {
		remapTypeParam(&d.TypeParams[i], m)
	}
	remapType(d.Super, m)
	for _, ms := range d.ModuleSelf {
		remapType(ms, m)
	}
	remapType(d.Type, m)
	for _, mem := range d.Members {
		mem.Span = remapSpan(mem.Span, m)
		mem.NameSpan = remapSpan(mem.NameSpan, m)
		mem.TargetSpan = remapSpan(mem.TargetSpan, m)
		remapType(mem.Type, m)
		for _, mt := range mem.MethodTypes {
			remapMethodType(mt, m)
		}
	}
}

// --- AST traversal and declaration extraction ---

func (e *extractor) currentScope() *scope {
	if len(e.scopeStack) == 0 {
		return nil
	}
	return e.scopeStack[len(e.scopeStack)-1]
}

func (e *extractor) pathFor(name string) string {
	sc := e.currentScope()
	if sc == nil {
		return ""
	}
	base := sc.parentPath
	if sc.decl != nil {
		if base == "" {
			base = sc.decl.Decl.Name
		} else {
			base = base + "::" + sc.decl.Decl.Name
		}
	}
	if name == "" {
		return base
	}
	if base == "" {
		return name
	}
	return base + "::" + name
}

func (e *extractor) processContainer(node *syntax.Node, sc *scope) {
	if node == nil || e.ctx.Err() != nil {
		return
	}
	switch node.Kind {
	case syntax.NodeProgram, syntax.NodeStatementList, syntax.NodeBody, syntax.NodeDoBlock, syntax.NodeBlock, syntax.NodeLambda:
		// Recurse into structural containers, but not into method bodies.
		for _, c := range node.Children {
			if c == nil {
				continue
			}
			switch c.Kind {
			case syntax.NodeStatement:
				e.processStatement(c, sc)
			case syntax.NodeStatementList:
				e.processStatements(c, sc)
			default:
				if isStatementExpression(c.Kind) {
					e.processStatementExpr(c, sc)
				} else {
					e.processContainer(c, sc)
				}
			}
		}
	default:
		if node.Kind == syntax.NodeStatement {
			e.processStatement(node, sc)
			return
		}
		if isStatementExpression(node.Kind) {
			e.processStatementExpr(node, sc)
		}
	}
}

func isStatementExpression(k syntax.NodeKind) bool {
	switch k {
	case syntax.NodeClassDefinition, syntax.NodeModuleDefinition, syntax.NodeMethodDefinition, syntax.NodeSingletonMethodDefinition,
		syntax.NodeCallExpression, syntax.NodeCommandCall, syntax.NodeMethodCall, syntax.NodeSafeNavigationCall, syntax.NodeRequireCall,
		syntax.NodeAssignment, syntax.NodeAliasStatement, syntax.NodeUndefStatement, syntax.NodeVariableReference:
		return true
	}
	return false
}

func (e *extractor) processStatements(list *syntax.Node, sc *scope) {
	if list == nil {
		return
	}
	for _, c := range list.Children {
		if c == nil {
			continue
		}
		if c.Kind == syntax.NodeStatement {
			e.processStatement(c, sc)
		} else if isStatementExpression(c.Kind) {
			e.processStatementExpr(c, sc)
		} else {
			e.processContainer(c, sc)
		}
	}
}

func (e *extractor) processStatement(stmt *syntax.Node, sc *scope) {
	if stmt == nil || e.ctx.Err() != nil {
		return
	}
	if expr := stmt.Child("expression"); expr != nil {
		e.processStatementExpr(expr, sc)
		return
	}
	for _, c := range stmt.Children {
		if c != nil && c.Kind != syntax.NodeErrorNode {
			e.processStatementExpr(c, sc)
		}
	}
}

func bodyStatements(node *syntax.Node) []*syntax.Node {
	if node == nil {
		return nil
	}
	var body *syntax.Node
	if node.Kind == syntax.NodeBody {
		body = node
	} else {
		body = node.Child("body")
	}
	if body == nil {
		for _, c := range node.Children {
			if c != nil && c.Kind == syntax.NodeBody {
				body = c
				break
			}
		}
	}
	if body == nil {
		return nil
	}
	var list *syntax.Node
	for _, c := range body.Children {
		if c != nil && c.Kind == syntax.NodeStatementList {
			list = c
			break
		}
	}
	if list == nil {
		return nil
	}
	var out []*syntax.Node
	for _, c := range list.Children {
		if c == nil {
			continue
		}
		if c.Kind == syntax.NodeStatement {
			if expr := c.Child("expression"); expr != nil {
				out = append(out, expr)
			} else if len(c.Children) > 0 {
				for _, cc := range c.Children {
					if cc != nil && cc.Kind != syntax.NodeErrorNode {
						out = append(out, cc)
					}
				}
			}
		} else {
			out = append(out, c)
		}
	}
	return out
}

func (e *extractor) processStatementExpr(node *syntax.Node, sc *scope) {
	if node == nil || e.ctx.Err() != nil {
		return
	}
	switch node.Kind {
	case syntax.NodeClassDefinition:
		if node.Extra == "singleton" {
			child := *sc
			child.singleton = true
			for _, st := range bodyStatements(node) {
				e.processStatementExpr(st, &child)
			}
			return
		}
		e.extractClass(node, sc, rbssyntax.DeclClass, "")
		return
	case syntax.NodeModuleDefinition:
		e.extractClass(node, sc, rbssyntax.DeclModule, "")
		return
	case syntax.NodeMethodDefinition, syntax.NodeSingletonMethodDefinition:
		e.extractMethod(node, sc)
		return
	case syntax.NodeAliasStatement:
		e.extractAliasStatement(node, sc)
		return
	case syntax.NodeAssignment:
		e.extractAssignment(node, sc)
		return
	case syntax.NodeCallExpression, syntax.NodeCommandCall, syntax.NodeMethodCall, syntax.NodeSafeNavigationCall, syntax.NodeRequireCall:
		e.extractCall(node, sc)
		return
	case syntax.NodeVariableReference:
		if sc == nil || sc.decl == nil {
			return
		}
		switch strings.TrimSpace(e.text(node.Span)) {
		case "private", "public":
			sc.visibility = strings.TrimSpace(e.text(node.Span))
		case "module_function":
			sc.moduleFunction = true
		}
		return
	}
}

func (e *extractor) extractClass(node *syntax.Node, sc *scope, kind rbssyntax.DeclKind, feature string) *Declaration {
	indent := e.indentAt(node.Span.Start)
	leadBlock := e.leadingBlockFor(node.Span, indent)
	trailBlock := e.trailingBlockFor(node.Span, indent)
	pb := e.parseLeadingBlock(leadBlock, node.Span)
	tp := e.parseTrailingBlock(trailBlock, node.Span)
	mergeParsedBlocks(pb, tp)

	name := ""
	nameSpan := syntax.Span{}
	if nn := node.Child("name"); nn != nil {
		name = strings.TrimSpace(e.text(nn.Span))
		nameSpan = nn.Span
	}
	var super *rbssyntax.Type
	if sn := node.Child("superclass"); sn != nil {
		// Parse the superclass expression source as a Type fragment.
		if t, ds := e.parseTypeFragment(e.text(sn.Span), sn.Span.Start, sn.Span); t != nil {
			super = t
		} else {
			e.res.Diagnostics = append(e.res.Diagnostics, ds...)
		}
	}
	return e.finishClass(node, sc, kind, feature, name, nameSpan, super, pb, &parsedBlock{})
}

func (e *extractor) finishClass(node *syntax.Node, sc *scope, kind rbssyntax.DeclKind, feature, name string, nameSpan syntax.Span, super *rbssyntax.Type, pb, tp *parsedBlock) *Declaration {
	if pb.skip {
		return nil
	}
	decl := &rbssyntax.Declaration{
		Kind: kind, Span: rbssyntax.Span(node.Span), Name: name, NameSpan: rbssyntax.Span(nameSpan),
		Super: super, Annotations: append(append([]rbssyntax.Annotation(nil), pb.annotations...), tp.annotations...),
	}
	if pb.blockDecl != nil {
		if decl.Name == "" || feature == "block" {
			decl.Name = pb.blockDecl.Name
			// NameSpan maps the payload; use annotation span if no Ruby name.
			if decl.NameSpan.Empty() {
				decl.NameSpan = pb.blockDecl.NameSpan
			}
		}
		decl.TypeParams = append([]rbssyntax.TypeParam(nil), pb.blockDecl.TypeParams...)
		decl.Super = pb.blockDecl.Super
		decl.ModuleSelf = append([]*rbssyntax.Type(nil), pb.blockDecl.ModuleSelf...)
	}
	if pb.inherits != nil {
		decl.Super = pb.inherits
	}
	if len(pb.generics) > 0 {
		decl.TypeParams = append(decl.TypeParams, pb.generics...)
	}
	decl.Members = append(decl.Members, pb.ivars...)
	decl.Members = append(decl.Members, tp.ivars...)
	parent := e.pathFor("")
	childScope := &scope{
		parentPath: e.pathFor(name), visibility: "public", visOverrides: map[string]string{}, mfOverrides: map[string]bool{},
	}
	// Note: pathFor(name) uses parent path + current decl name; current decl is
	// added below so compute parent explicitly.
	if sc != nil {
		base := sc.parentPath
		if sc.decl != nil {
			if base == "" {
				base = sc.decl.Decl.Name
			} else {
				base += "::" + sc.decl.Decl.Name
			}
		}
		parent = base
	}
	childPath := decl.Name
	if parent != "" {
		childPath = parent + "::" + decl.Name
	}
	childScope.parentPath = childPath
	wrapper := &Declaration{
		Decl: decl, RubySpan: node.Span, NameSpan: nameSpan, Parent: parent,
		Feature: feature, Conditional: feature == "data" || feature == "struct",
		AnnotationSpans: blockSpans(pb, tp),
	}
	childScope.decl = wrapper
	e.scopeStack = append(e.scopeStack, childScope)
	for _, st := range bodyStatements(node) {
		e.processStatementExpr(st, childScope)
	}
	e.scopeStack = e.scopeStack[:len(e.scopeStack)-1]
	e.applyScopeOverrides(childScope)
	if wrapper.RubySpan.End == 0 && wrapper.RubySpan.Start == 0 {
		wrapper.RubySpan = node.Span
	}
	e.decls = append(e.decls, wrapper)
	return wrapper
}

func (pb *parsedBlock) blockDeclParams() []rbssyntax.TypeParam {
	if pb.blockDecl != nil {
		return pb.blockDecl.TypeParams
	}
	return nil
}

func blockSpans(pb, tp *parsedBlock) []syntax.Span {
	var out []syntax.Span
	seen := map[syntax.Span]bool{}
	for _, r := range append(append([]AnnotationRef(nil), pb.refs...), tp.refs...) {
		if !seen[r.Span] {
			seen[r.Span] = true
			out = append(out, r.Span)
		}
	}
	return out
}

func mergeParsedBlocks(dst, src *parsedBlock) {
	if src == nil {
		return
	}
	dst.skip = dst.skip || src.skip
	dst.override = dst.override || src.override
	if src.inherits != nil && dst.inherits == nil {
		dst.inherits = src.inherits
	}
	dst.uses = append(dst.uses, src.uses...)
	dst.generics = append(dst.generics, src.generics...)
	dst.methodTypes = append(dst.methodTypes, src.methodTypes...)
	if src.returnType != nil && dst.returnType == nil {
		dst.returnType = src.returnType
	}
	dst.params = append(dst.params, src.params...)
	dst.ivars = append(dst.ivars, src.ivars...)
	if src.blockDecl != nil && dst.blockDecl == nil {
		dst.blockDecl = src.blockDecl
	}
	if src.aliasKind != "" {
		dst.aliasKind = src.aliasKind
	}
	if src.aliasTarget != "" {
		dst.aliasTarget = src.aliasTarget
	}
	dst.annotations = append(dst.annotations, src.annotations...)
	dst.refs = append(dst.refs, src.refs...)
	dst.hasContent = dst.hasContent || src.hasContent
}

func (e *extractor) extractMethod(node *syntax.Node, sc *scope) {
	if sc == nil || sc.decl == nil {
		indent := e.indentAt(node.Span.Start)
		if b := e.leadingBlockFor(node.Span, indent); b != nil {
			pb := e.parseLeadingBlock(b, node.Span)
			if pb.hasContent {
				e.addInlineDiag(node.Span, "top-level method inline RBS declarations are not supported")
			}
		}
		return
	}
	indent := e.indentAt(node.Span.Start)
	leadBlock := e.leadingBlockFor(node.Span, indent)
	trailBlock := e.trailingBlockFor(node.Span, indent)
	pb := e.parseLeadingBlock(leadBlock, node.Span)
	tp := e.parseTrailingBlock(trailBlock, node.Span)
	mergeParsedBlocks(pb, tp)
	// Record annotation refs even for skipped declarations.
	e.res.Annotations = append(e.res.Annotations, pb.refs...)
	// Ivar doc annotations inside a method's leading block belong to enclosing class.
	if len(pb.ivars) > 0 {
		for _, iv := range pb.ivars {
			sc.decl.Decl.Members = append(sc.decl.Decl.Members, iv)
		}
	}
	if pb.skip {
		return
	}
	name := ""
	nameSpan := syntax.Span{}
	if nn := node.Child("name"); nn != nil {
		name = strings.TrimSpace(e.text(nn.Span))
		nameSpan = nn.Span
	}
	if name == "" {
		return
	}
	kind := "instance"
	if node.Kind == syntax.NodeSingletonMethodDefinition || sc.singleton {
		kind = "singleton"
	}
	mf := sc.moduleFunction || sc.mfOverrides[name]
	if mf && kind == "instance" {
		kind = "module_function"
	}
	vis := sc.visibility
	if vis == "" {
		vis = "public"
	}
	if ov, ok := sc.visOverrides[name]; ok {
		vis = ov
	}
	m := &rbssyntax.Member{
		Kind: rbssyntax.MemberMethod, Name: name, NameSpan: rbssyntax.Span(nameSpan),
		Visibility: vis, MethodKind: kind, Span: rbssyntax.Span(node.Span),
		Override: pb.override, Unannotated: len(pb.methodTypes) == 0,
	}
	if len(pb.methodTypes) > 0 {
		for _, mt := range pb.methodTypes {
			m.MethodTypes = append(m.MethodTypes, cloneMethodType(mt))
		}
	} else {
		mt := &rbssyntax.MethodType{Span: rbssyntax.Span(node.Span), Return: pb.returnType}
		for _, dp := range pb.params {
			mt.Params = append(mt.Params, rbssyntax.Param{
				Kind: dp.kind, Name: dp.name, Type: cloneType(dp.typ), Span: rbssyntax.Span(node.Span),
			})
		}
		if pb.returnType != nil || len(pb.params) > 0 {
			m.Unannotated = false
		}
		if len(mt.Params) > 0 || mt.Return != nil {
			m.MethodTypes = append(m.MethodTypes, mt)
		}
	}
	if len(m.MethodTypes) == 0 && len(pb.methodTypes) == 0 && pb.returnType != nil {
		m.MethodTypes = append(m.MethodTypes, &rbssyntax.MethodType{Span: rbssyntax.Span(node.Span), Return: cloneType(pb.returnType)})
	}
	m.Annotations = append([]rbssyntax.Annotation(nil), pb.annotations...)
	sc.decl.Decl.Members = append(sc.decl.Decl.Members, m)
}

func cloneType(t *rbssyntax.Type) *rbssyntax.Type {
	if t == nil {
		return nil
	}
	cp := *t
	cp.Args = append([]*rbssyntax.Type(nil), t.Args...)
	cp.Elements = append([]*rbssyntax.Type(nil), t.Elements...)
	cp.Fields = append([]rbssyntax.RecordField(nil), t.Fields...)
	if t.Proc != nil {
		p := *t.Proc
		cp.Proc = &p
	}
	return &cp
}

func cloneMethodType(mt *rbssyntax.MethodType) *rbssyntax.MethodType {
	if mt == nil {
		return nil
	}
	cp := *mt
	cp.Params = append([]rbssyntax.Param(nil), mt.Params...)
	cp.TypeParams = append([]rbssyntax.TypeParam(nil), mt.TypeParams...)
	return &cp
}

func (e *extractor) extractAliasStatement(node *syntax.Node, sc *scope) {
	if sc == nil || sc.decl == nil {
		return
	}
	newNode := node.Child("new")
	oldNode := node.Child("old")
	if newNode == nil || oldNode == nil {
		return
	}
	newName := e.methodNameFromTarget(newNode)
	oldName := e.methodNameFromTarget(oldNode)
	if newName == "" || oldName == "" {
		return
	}
	sc.decl.Decl.Members = append(sc.decl.Decl.Members, &rbssyntax.Member{
		Kind: rbssyntax.MemberAlias, Name: newName, NameSpan: rbssyntax.Span(newNode.Span),
		Target: oldName, TargetSpan: rbssyntax.Span(oldNode.Span), Span: rbssyntax.Span(node.Span),
		Visibility: sc.visibility,
	})
}

func (e *extractor) methodNameFromTarget(n *syntax.Node) string {
	t := strings.TrimSpace(e.text(n.Span))
	t = strings.TrimPrefix(t, ":")
	t = strings.Trim(t, "\"'")
	return t
}

func (e *extractor) extractAssignment(node *syntax.Node, sc *scope) {
	left := node.Child("left")
	right := node.Child("right")
	if left == nil || right == nil {
		return
	}
	if left.Kind != syntax.NodeConstantReference {
		return
	}
	name := strings.TrimSpace(e.text(left.Span))
	name = strings.TrimPrefix(name, "::")
	indent := e.indentAt(node.Span.Start)
	leadBlock := e.leadingBlockFor(node.Span, indent)
	trailBlock := e.trailingBlockFor(node.Span, indent)
	pb := e.parseLeadingBlock(leadBlock, node.Span)
	tp := e.parseTrailingBlock(trailBlock, node.Span)
	mergeParsedBlocks(pb, tp)
	e.res.Annotations = append(e.res.Annotations, pb.refs...)
	if pb.skip {
		return
	}
	// Data.define / Struct.new
	if feature, opts, attrs, blockNode := e.dataOrStructCall(right); feature != "" {
		decl := &rbssyntax.Declaration{
			Kind: rbssyntax.DeclClass, Span: rbssyntax.Span(node.Span), Name: name,
			NameSpan:    rbssyntax.Span(left.Span),
			Annotations: append([]rbssyntax.Annotation(nil), pb.annotations...),
		}
		attrKind := "attr_reader"
		if feature == "struct" {
			attrKind = "attr_accessor"
		}
		for _, attr := range attrs {
			m := &rbssyntax.Member{
				Kind: rbssyntax.MemberAttribute, Name: attr.name, NameSpan: rbssyntax.Span(attr.span),
				AttrKind: attrKind, IvarName: "@" + attr.name, Unannotated: true,
				Span: rbssyntax.Span(attr.span), Visibility: "public",
			}
			if tp.returnType != nil && len(attrs) == 1 {
				m.Type = cloneType(tp.returnType)
				m.Unannotated = false
			}
			decl.Members = append(decl.Members, m)
		}
		if len(attrs) == 0 && tp.returnType != nil {
			// Type annotation with no attributes is not meaningful for Data/Struct.
		}
		parent := e.pathFor("")
		if sc != nil && sc.decl != nil {
			parent = sc.parentPath
		}
		path := name
		if parent != "" {
			path = parent + "::" + name
		}
		wrapper := &Declaration{
			Decl: decl, RubySpan: node.Span, NameSpan: left.Span, Parent: parent,
			Feature: feature, Conditional: true, FeatureOptions: opts,
			AnnotationSpans: blockSpans(pb, tp),
		}
		child := &scope{decl: wrapper, parentPath: path, visibility: "public", visOverrides: map[string]string{}, mfOverrides: map[string]bool{}}
		e.scopeStack = append(e.scopeStack, child)
		if blockNode != nil {
			for _, st := range bodyStatements(blockNode) {
				e.processStatementExpr(st, child)
			}
		}
		e.scopeStack = e.scopeStack[:len(e.scopeStack)-1]
		e.decls = append(e.decls, wrapper)
		return
	}
	// Class/module aliases via trailing #: class-alias / module-alias
	if tp.aliasKind == "class-alias" || tp.aliasKind == "module-alias" {
		target := tp.aliasTarget
		if target == "" && right.Kind == syntax.NodeConstantReference {
			target = strings.TrimSpace(e.text(right.Span))
		}
		kind := rbssyntax.DeclClassAlias
		if tp.aliasKind == "module-alias" {
			kind = rbssyntax.DeclModuleAlias
		}
		parent := ""
		if sc != nil && sc.decl != nil {
			parent = sc.parentPath
		}
		wrapper := &Declaration{
			Decl: &rbssyntax.Declaration{
				Kind: kind, Name: name, NameSpan: rbssyntax.Span(left.Span),
				AliasTarget: target, AliasSpan: rbssyntax.Span(right.Span),
				Span: rbssyntax.Span(node.Span),
			},
			RubySpan: node.Span, NameSpan: left.Span, Parent: parent,
			AnnotationSpans: blockSpans(pb, tp),
		}
		e.decls = append(e.decls, wrapper)
		e.res.Annotations = append(e.res.Annotations, tp.refs...)
		return
	}
	// Constant declaration with optional type annotation.
	typ := tp.returnType
	if typ == nil {
		typ = pb.returnType
	}
	m := &rbssyntax.Member{
		Kind: rbssyntax.MemberConstant, Name: name, NameSpan: rbssyntax.Span(left.Span),
		Type: cloneType(typ), Span: rbssyntax.Span(node.Span), Unannotated: typ == nil,
	}
	if sc != nil && sc.decl != nil {
		m.Visibility = sc.visibility
		sc.decl.Decl.Members = append(sc.decl.Decl.Members, m)
	} else {
		e.res.TopLevelMembers = append(e.res.TopLevelMembers, m)
	}
}

type attrSpec struct {
	name string
	span syntax.Span
}

func (e *extractor) dataOrStructCall(right *syntax.Node) (feature string, options []string, attrs []attrSpec, block *syntax.Node) {
	if right == nil {
		return
	}
	callee, receiver := e.callInfo(right)
	if callee == "" {
		return
	}
	if receiver == "Data" && callee == "define" {
		feature = "data"
	} else if receiver == "Struct" && callee == "new" {
		feature = "struct"
	} else {
		return
	}
	args := right.Child("args")
	if args != nil {
		for _, a := range args.Children {
			if a == nil {
				continue
			}
			switch a.Kind {
			case syntax.NodeSymbolLiteral, syntax.NodeStringLiteral:
				nm := strings.TrimSpace(e.text(a.Span))
				if a.Kind == syntax.NodeSymbolLiteral {
					nm = strings.TrimPrefix(nm, ":")
				}
				nm = strings.Trim(nm, "\"'")
				if nm != "" {
					attrs = append(attrs, attrSpec{name: nm, span: a.Span})
				}
			case syntax.NodeHashPair:
				if k := a.Child("key"); k != nil {
					options = append(options, strings.TrimSpace(e.text(k.Span)))
				}
			}
		}
	}
	block = callBlockNode(right)
	return
}

func callBlockNode(node *syntax.Node) *syntax.Node {
	if node == nil {
		return nil
	}
	if b := node.Child("block"); b != nil {
		return b
	}
	for _, c := range node.Children {
		if c != nil && (c.Kind == syntax.NodeDoBlock || c.Kind == syntax.NodeBlock) {
			return c
		}
	}
	return nil
}

func (e *extractor) callInfo(node *syntax.Node) (callee string, receiver string) {
	if node == nil {
		return "", ""
	}
	switch node.Kind {
	case syntax.NodeMethodCall, syntax.NodeSafeNavigationCall:
		if c := node.Child("callee"); c != nil {
			callee = strings.TrimSpace(e.text(c.Span))
		} else if node.Extra != "" {
			callee = node.Extra
		}
		if r := node.Child("receiver"); r != nil {
			receiver = strings.TrimSpace(e.text(r.Span))
		}
		return callee, receiver
	case syntax.NodeCallExpression, syntax.NodeCommandCall, syntax.NodeRequireCall:
		if c := node.Child("callee"); c != nil {
			callee = strings.TrimSpace(e.text(c.Span))
		}
		if callee == "" && node.Extra != "" {
			callee = node.Extra
		}
		return callee, ""
	}
	if node.Extra != "" {
		return node.Extra, ""
	}
	return "", ""
}

func (e *extractor) extractCall(node *syntax.Node, sc *scope) {
	callee, receiver := e.callInfo(node)
	if callee == "" {
		return
	}
	// Data/Struct blocks standalone ignored (handled by assignment).
	if receiver == "Data" || receiver == "Struct" {
		return
	}
	indent := e.indentAt(node.Span.Start)
	leadBlock := e.leadingBlockFor(node.Span, indent)
	trailBlock := e.trailingBlockFor(node.Span, indent)
	pb := e.parseLeadingBlock(leadBlock, node.Span)
	tp := e.parseTrailingBlock(trailBlock, node.Span)
	mergeParsedBlocks(pb, tp)
	args := node.Child("args")
	switch callee {
	case "attr_reader", "attr_writer", "attr_accessor":
		if sc == nil || sc.decl == nil {
			return
		}
		e.res.Annotations = append(e.res.Annotations, pb.refs...)
		if pb.skip {
			return
		}
		names := e.literalArgs(args)
		typ := tp.returnType
		if typ == nil {
			typ = pb.returnType
		}
		for _, a := range names {
			m := &rbssyntax.Member{
				Kind: rbssyntax.MemberAttribute, Name: a.name, NameSpan: rbssyntax.Span(a.span),
				AttrKind: callee, IvarName: "@" + a.name, SingletonAttr: sc.singleton,
				Type: cloneType(typ), Unannotated: typ == nil,
				Span: rbssyntax.Span(node.Span), Visibility: sc.visibility,
			}
			if len(pb.ivars) > 0 {
				// ivar annotations on attr call attach to class context
				for _, iv := range pb.ivars {
					sc.decl.Decl.Members = append(sc.decl.Decl.Members, iv)
				}
			}
			sc.decl.Decl.Members = append(sc.decl.Decl.Members, m)
		}
		return
	case "include", "extend", "prepend":
		if sc == nil || sc.decl == nil {
			return
		}
		e.res.Annotations = append(e.res.Annotations, pb.refs...)
		if pb.skip {
			return
		}
		var argsList []*syntax.Node
		if args != nil {
			argsList = args.Children
		}
		for _, a := range argsList {
			if a == nil || a.Kind != syntax.NodeConstantReference {
				continue
			}
			name := strings.TrimSpace(e.text(a.Span))
			var targs []*rbssyntax.Type
			if trailBlock != nil {
				raw := strings.TrimSpace(e.text(trailBlock.comments[0].c.Span))
				if strings.HasPrefix(raw, "#[") {
					// extract bracket list and parse as tuple type
					payload := strings.TrimPrefix(raw, "#")
					payload = strings.TrimSpace(payload)
					start := trailBlock.comments[0].c.Span.Start + strings.Index(e.text(trailBlock.comments[0].c.Span), "[")
					if tt, _ := e.parseTypeFragment(payload, start, trailBlock.comments[0].c.Span); tt != nil && tt.Kind == rbssyntax.TypeTuple {
						targs = tt.Elements
					}
				}
			}
			kind := rbssyntax.TypeClass
			if strings.HasPrefix(name, "_") {
				kind = rbssyntax.TypeInterface
			}
			abs := strings.HasPrefix(name, "::")
			name = strings.TrimPrefix(name, "::")
			t := &rbssyntax.Type{Kind: kind, Name: name, Absolute: abs, Args: targs, Span: rbssyntax.Span(a.Span)}
			sc.decl.Decl.Members = append(sc.decl.Decl.Members, &rbssyntax.Member{
				Kind: rbssyntax.MemberMixin, MixinKind: callee, MixinTarget: name, Name: name,
				NameSpan: rbssyntax.Span(a.Span), Type: t, Span: rbssyntax.Span(node.Span),
			})
			e.res.Annotations = append(e.res.Annotations, tp.refs...)
		}
		return
	case "alias_method":
		if sc == nil || sc.decl == nil {
			return
		}
		names := e.literalArgs(args)
		if len(names) >= 2 {
			sc.decl.Decl.Members = append(sc.decl.Decl.Members, &rbssyntax.Member{
				Kind: rbssyntax.MemberAlias, Name: names[0].name, NameSpan: rbssyntax.Span(names[0].span),
				Target: names[1].name, TargetSpan: rbssyntax.Span(names[1].span),
				Span: rbssyntax.Span(node.Span), Visibility: sc.visibility,
			})
			e.res.Annotations = append(e.res.Annotations, pb.refs...)
		}
		return
	case "private", "public", "module_function":
		if sc == nil || sc.decl == nil {
			return
		}
		// Modifier + def form (e.g. `private def foo`, `module_function def foo`).
		if args != nil {
			for _, a := range args.Children {
				if a == nil || (a.Kind != syntax.NodeMethodDefinition && a.Kind != syntax.NodeSingletonMethodDefinition) {
					continue
				}
				child := *sc
				child.visOverrides = cloneStringMap(sc.visOverrides)
				child.mfOverrides = cloneBoolMap(sc.mfOverrides)
				name := ""
				if nn := a.Child("name"); nn != nil {
					name = strings.TrimSpace(e.text(nn.Span))
				}
				if callee == "module_function" {
					child.mfOverrides[name] = true
				} else {
					child.visOverrides[name] = callee
				}
				e.extractMethod(a, &child)
				return
			}
		}
		names := e.literalArgs(args)
		if len(names) == 0 {
			if callee == "module_function" {
				sc.moduleFunction = true
			} else {
				sc.visibility = callee
			}
			return
		}
		for _, n := range names {
			if callee == "module_function" {
				sc.mfOverrides[n.name] = true
			} else {
				sc.visOverrides[n.name] = callee
			}
		}
		e.applyScopeOverrides(sc)
		return
	case "class_methods", "instance_methods":
		// handled by generic block logic below
	}
	// Block handling: annotated block declarations or transparent blocks.
	if block := callBlockNode(node); block != nil {
		e.res.Annotations = append(e.res.Annotations, pb.refs...)
		if pb.skip {
			return
		}
		if pb.blockDecl != nil {
			decl := pb.blockDecl
			kind := decl.Kind
			if kind != rbssyntax.DeclClass && kind != rbssyntax.DeclModule {
				kind = rbssyntax.DeclClass
				decl.Kind = kind
			}
			// Span the synth header to the Ruby call/block span; fields keep
			// mapped source spans.
			decl.Span = rbssyntax.Span(node.Span)
			decl.Members = append(decl.Members, pb.ivars...)
			parent := e.pathFor("")
			if sc != nil && sc.decl != nil {
				parent = sc.parentPath
			}
			path := decl.Name
			if parent != "" {
				path = parent + "::" + decl.Name
			}
			wrapper := &Declaration{
				Decl: decl, RubySpan: node.Span, NameSpan: syntax.Span(decl.NameSpan),
				Parent: parent, Feature: "block", AnnotationSpans: blockSpans(pb, tp),
			}
			child := &scope{decl: wrapper, parentPath: path, visibility: "public", visOverrides: map[string]string{}, mfOverrides: map[string]bool{}}
			e.scopeStack = append(e.scopeStack, child)
			for _, st := range bodyStatements(block) {
				e.processStatementExpr(st, child)
			}
			e.scopeStack = e.scopeStack[:len(e.scopeStack)-1]
			if len(pb.generics) > 0 {
				wrapper.Decl.TypeParams = append(wrapper.Decl.TypeParams, pb.generics...)
			}
			e.decls = append(e.decls, wrapper)
			return
		}
		if pb.hasContent && pb.blockDecl == nil && len(pb.methodTypes) > 0 {
			// Annotations on a generic block without class/module header are
			// malformed for the supported dialect.
			e.addInlineDiag(node.Span, "annotated block requires @rbs class or @rbs module declaration")
			return
		}
		// Unannotated blocks are transparent inside an enclosing declaration and
		// produce no top-level declaration.
		if sc != nil && sc.decl != nil {
			for _, st := range bodyStatements(block) {
				e.processStatementExpr(st, sc)
			}
		} else if len(pb.params) > 0 {
			e.addInlineDiag(node.Span, "block annotations at top level are not supported")
		}
	}
}

type litArg struct {
	name string
	span syntax.Span
}

func cloneStringMap(in map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneBoolMap(in map[string]bool) map[string]bool {
	out := map[string]bool{}
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (e *extractor) literalArgs(args *syntax.Node) []litArg {
	if args == nil {
		return nil
	}
	var out []litArg
	for _, a := range args.Children {
		if a == nil {
			continue
		}
		nm := ""
		switch a.Kind {
		case syntax.NodeSymbolLiteral, syntax.NodeStringLiteral, syntax.NodeMethodName, syntax.NodeVariableReference:
			nm = strings.TrimSpace(e.text(a.Span))
			if a.Kind == syntax.NodeSymbolLiteral {
				nm = strings.TrimPrefix(nm, ":")
			}
			nm = strings.Trim(nm, "\"'")
		default:
			continue
		}
		if nm != "" {
			out = append(out, litArg{name: nm, span: a.Span})
		}
	}
	return out
}

func (e *extractor) applyScopeOverrides(sc *scope) {
	if sc == nil || sc.decl == nil {
		return
	}
	for _, m := range sc.decl.Decl.Members {
		if m.Kind != rbssyntax.MemberMethod {
			continue
		}
		if v, ok := sc.visOverrides[m.Name]; ok {
			m.Visibility = v
		}
		if sc.mfOverrides[m.Name] && m.MethodKind == "instance" {
			m.MethodKind = "module_function"
		}
	}
}

func (e *extractor) parseRange(span syntax.Span) (int, int) {
	return span.Start, span.End
}
