// Package inlinerbs implements Zilant Inline RBS v1 extraction over Milestone 1
// Ruby parser results and comments. It never executes Ruby or invokes Prism.
package inlinerbs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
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
	Path           string
	MaxDiagnostics int
	MaxErrors      int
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
	LimitExceeded   bool
}

// Extract extracts Zilant Inline RBS v1 declarations from a parsed Ruby result.
func Extract(ctx context.Context, ruby *parser.Result, opts Options) (*Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if opts.MaxDiagnostics < 0 || opts.MaxErrors < 0 {
		return nil, fmt.Errorf("inlinerbs: limits must be >= 0")
	}
	if opts.MaxDiagnostics == 0 {
		opts.MaxDiagnostics = 100
	}
	if opts.MaxErrors == 0 {
		opts.MaxErrors = 100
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
		maxDiag: opts.MaxDiagnostics, maxErr: opts.MaxErrors,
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
	if err := e.cancelled(); err != nil {
		return nil, err
	}
	// Standalone embedded @rbs! blocks outside any declaration are still parsed
	// in file/scope context (class/block scopes consume their own blocks inline).
	e.processStandaloneEmbedded(&scope{visibility: "public"}, syntax.Span{Start: 0, End: len(ruby.Source)})
	e.diagnoseUnattachedAnnotations()
	if err := e.cancelled(); err != nil {
		return nil, err
	}
	e.finish()
	if err := e.cancelled(); err != nil {
		return nil, err
	}
	return res, nil
}

type scope struct {
	decl           *Declaration
	path           string
	singleton      bool
	visibility     string
	moduleFunction bool
	visOverrides   map[string]string
	mfOverrides    map[string]bool
	span           syntax.Span
	nestedSpans    []syntax.Span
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

	scopeStack   []*scope
	decls        []*Declaration
	cancelErr    error
	maxDiag      int
	maxErr       int
	limitAdded   bool
	limitHit     bool
	methodSpans  []syntax.Span
	skippedSpans []syntax.Span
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

func (e *extractor) ensureLimitDiag(span syntax.Span) {
	if e.limitHit {
		return
	}
	e.limitHit = true
	e.res.LimitExceeded = true
	d := diag.Diagnostic{
		Path: e.opts.Path, Range: e.lineIdx.Range(span.Start, span.End),
		Severity: diag.SeverityError, Code: "rbs/limit-exceeded",
		Message: "inline RBS diagnostic/error limit exceeded", Provider: "rbs",
	}
	if len(e.res.Diagnostics) >= e.maxDiag {
		if e.maxDiag > 0 {
			e.res.Diagnostics[e.maxDiag-1] = d
		}
		e.limitAdded = true
		return
	}
	e.res.Diagnostics = append(e.res.Diagnostics, d)
	e.limitAdded = true
}

func (e *extractor) pickFragmentDiag(res *rbsparser.Result, span syntax.Span) (diag.Diagnostic, bool) {
	if res == nil {
		return diag.Diagnostic{}, false
	}
	for _, d := range res.Diagnostics {
		if d.Code == "rbs/limit-exceeded" {
			return d, true
		}
	}
	if len(res.Diagnostics) > 0 {
		return res.Diagnostics[0], true
	}
	if res.LimitExceeded() {
		return diag.Diagnostic{
			Path: e.opts.Path, Range: e.lineIdx.Range(span.Start, span.End),
			Severity: diag.SeverityError, Code: "rbs/limit-exceeded",
			Message: "RBS limit exceeded", Provider: "rbs",
		}, true
	}
	return diag.Diagnostic{}, false
}

func (e *extractor) appendEmbeddedDiag(emb *EmbeddedRBS, d diag.Diagnostic) {
	if d.Code == "rbs/limit-exceeded" {
		e.res.LimitExceeded = true
	}
	if e.limitHit {
		return
	}
	span := syntax.Span{Start: d.Range.StartOffset, End: d.Range.EndOffset}
	if len(e.res.Diagnostics) >= e.maxDiag-1 || len(e.res.Diagnostics) >= e.maxErr-1 {
		before := e.limitAdded
		e.ensureLimitDiag(span)
		if !before && e.limitHit {
			for i := len(e.res.Diagnostics) - 1; i >= 0; i-- {
				if e.res.Diagnostics[i].Code == "rbs/limit-exceeded" {
					emb.Diagnostics = append(emb.Diagnostics, e.res.Diagnostics[i])
					break
				}
			}
		}
		return
	}
	e.res.Diagnostics = append(e.res.Diagnostics, d)
	emb.Diagnostics = append(emb.Diagnostics, d)
}

func (e *extractor) appendDiag(d diag.Diagnostic) {
	if e.limitHit {
		return
	}
	span := syntax.Span{Start: d.Range.StartOffset, End: d.Range.EndOffset}
	if len(e.res.Diagnostics) >= e.maxDiag-1 || len(e.res.Diagnostics) >= e.maxErr-1 {
		e.ensureLimitDiag(span)
		return
	}
	e.res.Diagnostics = append(e.res.Diagnostics, d)
	if len(e.res.Diagnostics) >= e.maxErr {
		e.ensureLimitDiag(span)
	}
}

func (e *extractor) addDiag(code string, span syntax.Span, msg string) {
	if code == "rbs/limit-exceeded" {
		e.ensureLimitDiag(span)
		return
	}
	e.appendDiag(diag.Diagnostic{
		Path: e.opts.Path, Range: e.lineIdx.Range(span.Start, span.End),
		Severity: diag.SeverityError, Code: code, Message: msg, Provider: "rbs",
	})
}

func (e *extractor) addInlineDiag(span syntax.Span, msg string) {
	e.addDiag("rbs/invalid-inline-annotation", span, msg)
}

func (e *extractor) cancelled() error {
	if e.cancelErr != nil {
		return e.cancelErr
	}
	if err := e.ctx.Err(); err != nil {
		e.cancelErr = err
		return err
	}
	return nil
}

func isContextErr(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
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
	if len(e.res.Diagnostics) > e.maxDiag {
		e.res.Diagnostics = e.res.Diagnostics[:e.maxDiag]
	}
	e.res.FullyParsed = len(e.res.Diagnostics) == 0 && !e.limitHit
	e.res.LimitExceeded = e.res.LimitExceeded || e.limitHit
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
		for _, d := range parsed[1:] {
			e.addDiag("rbs/invalid-inline-directive", d.Span, "duplicate # rbs_inline directive")
			dirErrors = append(dirErrors, d.Span)
		}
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
	s = strings.TrimLeft(s, " \t")
	if !strings.HasPrefix(s, "rbs_inline") {
		return false
	}
	rest := s[len("rbs_inline"):]
	return rest == "" || strings.HasPrefix(rest, ":") || strings.HasPrefix(rest, " ") || strings.HasPrefix(rest, "\t")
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
			if strings.HasPrefix(raw, ":") || strings.HasPrefix(raw, "[") || hasRBSAnnotationPrefix(raw) {
				e.consumed[b] = true
				return b
			}
		}
	}
	return nil
}

func hasArbitraryAnnotationPrefix(s string) bool {
	if len(s) < 2 || s[0] != '%' || s[1] != 'a' {
		return false
	}
	if len(s) == 2 {
		return true // bare `%a` is a malformed annotation form
	}
	return strings.ContainsRune("{([|<", rune(s[2])) || s[2] == ' ' || s[2] == '\t'
}

func hasRBSAnnotationPrefix(s string) bool {
	if !strings.HasPrefix(s, "@rbs") {
		return false
	}
	return len(s) == 4 || s[4] == ' ' || s[4] == '\t'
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
	skip            bool
	override        bool
	inherits        *rbssyntax.Type
	uses            []*rbssyntax.UseDirective
	generics        []rbssyntax.TypeParam
	methodTypes     []*rbssyntax.MethodType
	returnType      *rbssyntax.Type
	returnDoc       bool
	typeAnn         *rbssyntax.Type
	params          []docParam
	ivars           []*rbssyntax.Member
	blockDecl       *rbssyntax.Declaration
	aliasKind       string
	aliasTarget     string
	aliasTargetSpan syntax.Span
	overloadInherit bool
	moduleSelf      []*rbssyntax.Type
	annotations     []rbssyntax.Annotation
	refs            []AnnotationRef
	hasContent      bool
	typeArgs        bool
	typeArgsSpan    syntax.Span
}

func (e *extractor) parseLeadingBlock(b *commentBlock, targetSpan syntax.Span) *parsedBlock {
	pb := &parsedBlock{}
	if b == nil {
		return pb
	}
	consumedEmbedded := false
	pendingEmbeddedIdx := -1
	for idx := 0; idx < len(b.comments); idx++ {
		ci := b.comments[idx]
		raw := e.text(ci.c.Span)
		content := e.commentContent(ci)
		trimmed := strings.TrimSpace(content)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "rbs_inline") {
			continue // directive lines already handled/diagnosed; kept for block adjacency
		}
		if strings.HasPrefix(trimmed, "@rbs!") {
			if consumedEmbedded {
				continue
			}
			consumedEmbedded = true
			pendingEmbeddedIdx = idx
			pb.refs = append(pb.refs, AnnotationRef{Kind: "embedded", Tag: "@rbs!", Raw: trimmed, Span: syntax.Span(ci.c.Span), TargetSpan: targetSpan})
			idx = len(b.comments) - 1
			continue
		}
		if hasRBSAnnotationPrefix(trimmed) {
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
		if hasArbitraryAnnotationPrefix(trimmed) {
			// bare %a annotation line
			payloadStart := ci.c.Span.Start + strings.Index(raw, "%a")
			pb.hasContent = true
			e.parseArbitraryAnnotation(pb, trimmed, payloadStart, syntax.Span(ci.c.Span), targetSpan)
			continue
		}
		if strings.HasPrefix(raw, "#:") {
			// leading `#: Type` annotation (raw comment must start with `#:` so
			// doc comments like `# :nodoc:` are not annotations)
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
	if pendingEmbeddedIdx >= 0 && !pb.skip {
		e.processEmbeddedBlock(b, pendingEmbeddedIdx, targetSpan, nil)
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
	} else if content := strings.TrimSpace(e.commentContent(ci)); hasRBSAnnotationPrefix(content) {
		idx := strings.Index(raw, "@rbs")
		payloadRel := idx + len("@rbs")
		for payloadRel < len(raw) && (raw[payloadRel] == ' ' || raw[payloadRel] == '\t') {
			payloadRel++
		}
		payload := strings.TrimSpace(raw[payloadRel:])
		pb.hasContent = true
		e.parseRBSAnnotationLine(pb, payload, ci.c.Span.Start+payloadRel, syntax.Span(ci.c.Span), targetSpan)
	} else if strings.HasPrefix(trimmedRaw, "#[") {
		// Mixin/superclass type arguments handled by caller from the raw comment.
		pb.hasContent = true
		pb.typeArgs = true
		pb.typeArgsSpan = syntax.Span(ci.c.Span)
		pb.refs = append(pb.refs, AnnotationRef{Kind: "trailing", Tag: "mixin-typeargs", Raw: trimmedRaw, Span: syntax.Span(ci.c.Span), TargetSpan: targetSpan})
	}
	return pb
}

func (e *extractor) parseTrailingAnnotation(pb *parsedBlock, payload string, payloadStart int, span syntax.Span, targetSpan syntax.Span, kind string) {
	fields := strings.Fields(payload)
	if len(fields) >= 1 && fields[0] == "module-self" {
		e.addInlineDiag(span, "module-self is not a #: annotation; use `@rbs module-self: Type`")
		return
	}
	if len(fields) >= 1 && (fields[0] == "class-alias" || fields[0] == "module-alias") {
		if len(fields) > 2 {
			e.addInlineDiag(span, "malformed alias annotation: unexpected extra fields")
			return
		}
		pb.aliasKind = fields[0]
		if len(fields) == 2 {
			pb.aliasTarget = fields[1]
			if idx := strings.Index(payload, fields[1]); idx >= 0 {
				st := payloadStart + idx
				pb.aliasTargetSpan = syntax.Span{Start: st, End: st + len(fields[1])}
			}
		}
		pb.refs = append(pb.refs, AnnotationRef{Kind: kind, Tag: fields[0], Raw: e.text(span), Span: span, TargetSpan: targetSpan})
		return
	}
	if payload == "" {
		e.addInlineDiag(span, "empty inline RBS annotation")
		return
	}
	if hasArbitraryAnnotationPrefix(payload) {
		e.parseArbitraryAnnotation(pb, payload, payloadStart, span, targetSpan)
		return
	}
	if looksLikeMethodType(payload) {
		mts, inherit, _ := e.parseMethodTypesFragment(payload, payloadStart, span)
		pb.methodTypes = append(pb.methodTypes, mts...)
		pb.overloadInherit = pb.overloadInherit || inherit
		pb.refs = append(pb.refs, AnnotationRef{Kind: kind, Tag: "method-type", Raw: payload, Span: span, TargetSpan: targetSpan})
		return
	}
	// Otherwise a type annotation (method return or attribute/constant type).
	t, ds := e.parseTypeFragmentCtx(payload, payloadStart, span, &inlinePermissiveTypeCtx)
	for _, d := range ds {
		e.appendDiag(d)
	}
	if t != nil && len(ds) == 0 {
		pb.typeAnn = t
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
		t, ds := e.parseTypeFragmentCtxArgs(rest, restStart, span, &inlineRestrictedTypeCtx, &inlineSuperArgsTypeCtx)
		for _, d := range ds {
			e.appendDiag(d)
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
			if isContextErr(err) {
				e.cancelErr = err
				return
			}
			e.addInlineDiag(span, "invalid @rbs use annotation: "+err.Error())
		} else if ures != nil {
			if e.cancelled() != nil {
				return
			}
			if !ures.FullyParsed || len(ures.Diagnostics) > 0 || ures.File == nil {
				if d, ok := e.pickFragmentDiag(ures, span); ok {
					if d.Code == "rbs/limit-exceeded" || ures.LimitExceeded() {
						e.res.LimitExceeded = true
						d.Code = "rbs/limit-exceeded"
						e.appendDiag(d)
					} else {
						e.addInlineDiag(span, "invalid @rbs use annotation: "+d.Message)
					}
				} else {
					e.addInlineDiag(span, "invalid @rbs use annotation")
				}
				pb.refs = append(pb.refs, AnnotationRef{Kind: "leading", Tag: "use", Raw: payload, Span: span, TargetSpan: targetSpan})
				return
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
		for _, d := range ds {
			e.appendDiag(d)
		}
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
			if isContextErr(err) {
				e.cancelErr = err
				return
			}
			e.addInlineDiag(span, "invalid @rbs declaration annotation: "+err.Error())
		} else if pres != nil {
			if e.cancelled() != nil {
				return
			}
			if d, ok := e.pickFragmentDiag(pres, span); ok {
				if d.Code == "rbs/limit-exceeded" || pres.LimitExceeded() {
					e.res.LimitExceeded = true
					d.Code = "rbs/limit-exceeded"
					e.appendDiag(d)
				} else {
					e.addInlineDiag(span, "invalid @rbs declaration annotation: "+d.Message)
				}
			} else if len(pres.Declarations) != 1 || pres.Declarations[0] == nil || (pres.File != nil && len(pres.File.Uses) > 0) {
				e.addInlineDiag(span, "invalid @rbs declaration annotation: header must contain exactly one declaration")
			} else {
				pb.blockDecl = pres.Declarations[0]
				pb.blockDecl.Span = rbssyntax.Span{Start: span.Start, End: span.End}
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
		t, ds := e.parseTypeFragmentCtx(rest, restStart, span, &inlineReturnTypeCtx)
		for _, d := range ds {
			e.appendDiag(d)
		}
		if t != nil {
			pb.returnType = t
			pb.returnDoc = true
		}
		pb.refs = append(pb.refs, AnnotationRef{Kind: "leading", Tag: "return", Raw: payload, Span: span, TargetSpan: targetSpan})
		return
	}
	if strings.HasPrefix(payload, "module-self:") {
		restStart := payloadStart + len("module-self:")
		for restStart < span.End && (e.src[restStart] == ' ' || e.src[restStart] == '\t') {
			restStart++
		}
		rest := stripRBSDescription(strings.TrimPrefix(payload, "module-self:"))
		for restStart < span.End && (e.src[restStart] == ' ' || e.src[restStart] == '\t') {
			restStart++
		}
		t, ds := e.parseTypeFragmentCtx(rest, restStart, span, &inlineRestrictedTypeCtx)
		for _, d := range ds {
			e.appendDiag(d)
		}
		if t != nil {
			pb.moduleSelf = append(pb.moduleSelf, t)
		}
		pb.refs = append(pb.refs, AnnotationRef{Kind: "leading", Tag: "module-self", Raw: payload, Span: span, TargetSpan: targetSpan})
		return
	}
	if isDocParamTag(payload) {
		e.parseDocParamAnnotation(pb, payload, payloadStart, span, targetSpan)
		return
	}
	// Method type annotation (including overloads/...)
	if looksLikeMethodType(payload) {
		mts, inherit, _ := e.parseMethodTypesFragment(payload, payloadStart, span)
		pb.methodTypes = append(pb.methodTypes, mts...)
		pb.overloadInherit = pb.overloadInherit || inherit
		pb.refs = append(pb.refs, AnnotationRef{Kind: "leading", Tag: "method-type", Raw: payload, Span: span, TargetSpan: targetSpan})
		return
	}
	e.addInlineDiag(span, "unknown inline RBS annotation `@rbs "+clipInline(payload, 60)+"`")
	pb.refs = append(pb.refs, AnnotationRef{Kind: "leading", Tag: "unknown", Raw: payload, Span: span, TargetSpan: targetSpan})
}

func looksLikeMethodType(payload string) bool {
	p := stripRBSDescription(payload)
	for {
		if p == "..." || strings.HasPrefix(p, "->") {
			return true
		}
		if strings.HasPrefix(p, "%a") && len(p) >= 4 {
			open := p[2]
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
				return false
			}
			idx := strings.IndexByte(p[3:], close)
			if idx < 0 {
				return false
			}
			p = strings.TrimSpace(p[3+idx+1:])
			continue
		}
		break
	}
	if p == "" {
		return false
	}
	switch p[0] {
	case '(':
		if hasTopLevelTypeArrow(p) {
			return true
		}
		return !parensBalanced(p) && hasArrowOutsideQuotes(p)
	case '[':
		end := matchingBracketEnd(p)
		if end < 0 {
			return false
		}
		rest := strings.TrimSpace(p[end+1:])
		if rest == "" {
			return false
		}
		if strings.HasPrefix(rest, "->") {
			return true
		}
		if rest[0] == '(' || rest[0] == '[' || strings.HasPrefix(rest, "%a") {
			return looksLikeMethodType(rest)
		}
		return false
	default:
		return false
	}
}

func matchingBracketEnd(s string) int {
	depth := 0
	quote := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func parensBalanced(s string) bool {
	depth := 0
	quote := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '(':
			depth++
		case ')':
			depth--
			if depth < 0 {
				return false
			}
		}
	}
	return depth == 0
}

func hasArrowOutsideQuotes(s string) bool {
	quote := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '-':
			if i+1 < len(s) && s[i+1] == '>' {
				return true
			}
		}
	}
	return false
}

func hasTopLevelTypeArrow(s string) bool {
	depth := 0
	quote := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '-':
			if i+1 < len(s) && s[i+1] == '>' {
				if depth == 0 {
					return true
				}
				i++
				continue
			}
		case '(', '[', '{', '<':
			depth++
		case ')', ']', '}', '>':
			if depth > 0 {
				depth--
			}
		}
	}
	return false
}

// stripRBSDescription removes a trailing top-level ` -- description` from an
// inline annotation payload without truncating quoted strings/symbols or types
// inside brackets/records/annotations.
func stripRBSDescription(s string) string {
	depth := 0
	quote := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == '\\' {
				i++
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '-':
			if i+1 < len(s) && s[i+1] == '>' {
				i++
				continue
			}
		case '(', '[', '{', '<':
			depth++
		case ')', ']', '}', '>':
			if depth > 0 {
				depth--
			}
		case ' ':
			if depth == 0 && strings.HasPrefix(s[i:], " --") {
				return strings.TrimSpace(s[:i])
			}
		}
	}
	return strings.TrimSpace(s)
}

func (e *extractor) parseMethodTypesFragment(payload string, start int, span syntax.Span) ([]*rbssyntax.MethodType, bool, bool) {
	payload = stripRBSDescription(payload)
	if payload == "" {
		e.addInlineDiag(span, "empty inline RBS method type annotation")
		return nil, false, true
	}
	for start < span.End && (e.src[start] == ' ' || e.src[start] == '\t') {
		start++
	}
	res, err := rbsparser.ParseMethodTypes(e.ctx, []byte(payload), rbsparser.Options{Path: e.opts.Path, ParentSource: e.src, BaseOffset: start})
	if err != nil {
		if isContextErr(err) {
			e.cancelErr = err
			return nil, false, false
		}
		e.addInlineDiag(span, "inline RBS method type parse error: "+err.Error())
		return nil, false, true
	}
	if res == nil {
		e.addInlineDiag(span, "inline RBS method type parse error")
		return nil, false, true
	}
	if e.cancelled() != nil {
		return nil, false, false
	}
	// Inline method-type diagnostics span the offending annotation line and are
	// reported once per annotation rather than once per parser recovery error.
	if d, ok := e.pickFragmentDiag(res, span); ok {
		if d.Code == "rbs/limit-exceeded" || res.LimitExceeded() {
			e.res.LimitExceeded = true
			d.Code = "rbs/limit-exceeded"
			d.Message = "inline RBS method type: " + d.Message
			e.appendDiag(d)
		} else {
			e.addInlineDiag(span, "invalid inline RBS method type: "+d.Message)
		}
		return nil, false, true
	}
	if !res.FullyParsed {
		e.addInlineDiag(span, "invalid inline RBS method type")
		return nil, false, true
	}
	return res.MethodTypes, res.OverloadInherit, false
}
func docParamPrefix(prefix string) (name, kind string, ok bool) {
	marker := ""
	rest := prefix
	for _, m := range []string{"**", "*", "&", "?"} {
		if strings.HasPrefix(prefix, m) {
			marker = m
			rest = prefix[len(m):]
			break
		}
	}
	if strings.ContainsAny(rest, "?*&") {
		return "", "", false
	}
	if marker == "?" && rest == "" {
		return "", "", false
	}
	if rest != "" {
		for i, r := range rest {
			if i == 0 {
				if !(r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')) {
					return "", "", false
				}
			} else if !(r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
				return "", "", false
			}
		}
	}
	switch marker {
	case "":
		if rest == "" {
			return "", "", false
		}
		return rest, "req-or-key", true
	case "?":
		return rest, "opt", true
	case "*":
		return rest, "rest", true
	case "**":
		return rest, "keyrest", true
	case "&":
		return rest, "block", true
	}
	return "", "", false
}

func isDocParamTag(payload string) bool {
	idx := strings.IndexByte(payload, ':')
	if idx <= 0 {
		return false
	}
	_, _, ok := docParamPrefix(payload[:idx])
	return ok
}

func (e *extractor) parseDocParamAnnotation(pb *parsedBlock, payload string, payloadStart int, span syntax.Span, targetSpan syntax.Span) {
	idx := strings.IndexByte(payload, ':')
	name, kind, ok := docParamPrefix(payload[:idx])
	if !ok {
		e.addInlineDiag(span, "malformed @rbs parameter annotation")
		return
	}
	rest := payload[idx+1:]
	restStart := payloadStart + idx + 1
	for restStart < span.End && (e.src[restStart] == ' ' || e.src[restStart] == '\t') {
		restStart++
	}
	rest = stripRBSDescription(rest)
	var t *rbssyntax.Type
	reported := false
	if kind == "block" && looksLikeMethodType(rest) {
		mts, inherit, diagReported := e.parseMethodTypesFragment(rest, restStart, span)
		reported = diagReported
		if len(mts) > 1 || (inherit && len(mts) > 0) {
			e.addInlineDiag(span, "block parameter annotation cannot declare multiple overloads")
			return
		}
		if len(mts) > 0 {
			t = &rbssyntax.Type{Kind: rbssyntax.TypeProc, Proc: mts[0], Span: mts[0].Span}
		} else if !reported {
			if inherit {
				e.addInlineDiag(span, "block parameter annotation requires a concrete proc/method type")
			} else {
				e.addInlineDiag(span, "invalid block parameter annotation")
			}
			reported = true
		}
	} else {
		var ds []diag.Diagnostic
		t, ds = e.parseTypeFragmentCtx(rest, restStart, span, &inlineMemberTypeCtx)
		for _, d := range ds {
			e.appendDiag(d)
		}
		if len(ds) > 0 || rest == "" {
			reported = true
		}
	}
	if t == nil {
		if kind == "block" && !reported {
			e.addInlineDiag(span, "invalid block parameter annotation")
		}
		return
	}
	if kind == "req-or-key" {
		kind = "auto"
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
	name := strings.TrimSpace(payload[:idx])
	if !validInlineVarName(name) {
		e.addInlineDiag(span, "malformed @ivar annotation name")
		return
	}
	rest := payload[idx+1:]
	restStart := payloadStart + idx + 1
	for restStart < span.End && (e.src[restStart] == ' ' || e.src[restStart] == '\t') {
		restStart++
	}
	rest = stripRBSDescription(rest)
	t, ds := e.parseTypeFragmentCtx(rest, restStart, span, &inlineMemberTypeCtx)
	for _, d := range ds {
		e.appendDiag(d)
	}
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

func validInlineVarName(name string) bool {
	trimmed := strings.TrimSpace(name)
	isSelf := strings.HasPrefix(trimmed, "self.")
	if isSelf {
		trimmed = strings.TrimPrefix(trimmed, "self.")
		if strings.HasPrefix(trimmed, "@@") {
			return false // self.@@cvar is not a legal RBS member
		}
	}
	prefix := "@"
	if strings.HasPrefix(trimmed, "@@") {
		prefix = "@@"
	}
	if !strings.HasPrefix(trimmed, prefix) || len(trimmed) <= len(prefix) {
		return false
	}
	rest := trimmed[len(prefix):]
	for i, r := range rest {
		if i == 0 && r >= '0' && r <= '9' {
			return false
		}
		if r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r >= 0x80 {
			continue
		}
		return false
	}
	return true
}

func payloadEnd(src []byte, start int, text string) int {
	end := start + len(text)
	if end > len(src) {
		end = len(src)
	}
	return end
}

func (e *extractor) parseArbitraryAnnotation(pb *parsedBlock, payload string, payloadStart int, span syntax.Span, targetSpan syntax.Span) {
	if !strings.HasPrefix(payload, "%a") || len(payload) < 4 {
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

var (
	inlineRestrictedTypeCtx = rbsparser.TypeContext{}
	inlineMemberTypeCtx     = rbsparser.TypeContext{SelfAllowed: true, ClassishAllowed: true}
	inlineReturnTypeCtx     = rbsparser.TypeContext{VoidAllowed: true, SelfAllowed: true, ClassishAllowed: true}
	inlinePermissiveTypeCtx = rbsparser.TypeContext{VoidAllowed: true, SelfAllowed: true, ClassishAllowed: true}
	inlineSuperArgsTypeCtx  = rbsparser.TypeContext{VoidAllowed: true}
	inlineMixinArgsTypeCtx  = rbsparser.TypeContext{VoidAllowed: true, ClassishAllowed: true}
)

func validateInlineTypeContext(t *rbssyntax.Type, ctx rbsparser.TypeContext) string {
	if t == nil {
		return ""
	}
	switch t.Kind {
	case rbssyntax.TypeBase:
		switch t.Base {
		case "void":
			if !ctx.VoidAllowed {
				return "void type is not allowed here"
			}
		case "self":
			if !ctx.SelfAllowed {
				return "self type is not allowed here"
			}
		case "instance", "class":
			if !ctx.ClassishAllowed {
				return t.Base + " type is not allowed here"
			}
		}
	case rbssyntax.TypeUnion, rbssyntax.TypeIntersection:
		child := ctx
		child.VoidAllowed = false
		if msg := validateInlineTypeContext(t.Left, child); msg != "" {
			return msg
		}
		return validateInlineTypeContext(t.Right, child)
	case rbssyntax.TypeOptional:
		if t.Inner != nil && t.Inner.Kind == rbssyntax.TypeBase && t.Inner.Base == "void" {
			return "void type is not allowed here"
		}
		return validateInlineTypeContext(t.Inner, ctx)
	case rbssyntax.TypeClass, rbssyntax.TypeInterface, rbssyntax.TypeAlias:
		permissive := rbsparser.TypeContext{VoidAllowed: true, SelfAllowed: true, ClassishAllowed: true}
		for _, a := range t.Args {
			if msg := validateInlineTypeContext(a, permissive); msg != "" {
				return msg
			}
		}
	case rbssyntax.TypeSingleton:
		argsCtx := ctx
		argsCtx.VoidAllowed = true
		for _, a := range t.Args {
			if msg := validateInlineTypeContext(a, argsCtx); msg != "" {
				return msg
			}
		}
	case rbssyntax.TypeTuple:
		child := ctx
		child.VoidAllowed = false
		for _, e := range t.Elements {
			if msg := validateInlineTypeContext(e, child); msg != "" {
				return msg
			}
		}
	case rbssyntax.TypeRecord:
		child := ctx
		child.VoidAllowed = false
		for i := range t.Fields {
			if msg := validateInlineTypeContext(t.Fields[i].Type, child); msg != "" {
				return msg
			}
		}
	case rbssyntax.TypeProc:
		if t.Proc != nil {
			paramCtx := ctx
			paramCtx.VoidAllowed = false
			for i := range t.Proc.Params {
				if msg := validateInlineTypeContext(t.Proc.Params[i].Type, paramCtx); msg != "" {
					return msg
				}
			}
			if msg := validateInlineTypeContext(t.Proc.SelfBinding, paramCtx); msg != "" {
				return msg
			}
			returnCtx := ctx
			returnCtx.VoidAllowed = true
			if t.Proc.Block != nil {
				for i := range t.Proc.Block.Params {
					if msg := validateInlineTypeContext(t.Proc.Block.Params[i].Type, paramCtx); msg != "" {
						return msg
					}
				}
				if msg := validateInlineTypeContext(t.Proc.Block.SelfBinding, paramCtx); msg != "" {
					return msg
				}
				if msg := validateInlineTypeContext(t.Proc.Block.Return, returnCtx); msg != "" {
					return msg
				}
			}
			return validateInlineTypeContext(t.Proc.Return, returnCtx)
		}
	}
	return ""
}

func (e *extractor) parseTypeFragment(payload string, start int, span syntax.Span) (*rbssyntax.Type, []diag.Diagnostic) {
	return e.parseTypeFragmentCtx(payload, start, span, &inlineRestrictedTypeCtx)
}

func (e *extractor) parseTypeFragmentCtx(payload string, start int, span syntax.Span, ctx *rbsparser.TypeContext) (*rbssyntax.Type, []diag.Diagnostic) {
	return e.parseTypeFragmentCtxArgs(payload, start, span, ctx, nil)
}

func (e *extractor) parseTypeFragmentCtxArgs(payload string, start int, span syntax.Span, ctx, argsCtx *rbsparser.TypeContext) (*rbssyntax.Type, []diag.Diagnostic) {
	payload = stripRBSDescription(payload)
	if payload == "" {
		e.addInlineDiag(span, "empty inline RBS type annotation")
		return nil, nil
	}
	// Adjust start to first non-space in source.
	for start < span.End && (e.src[start] == ' ' || e.src[start] == '\t') {
		start++
	}
	res, err := rbsparser.ParseType(e.ctx, []byte(payload), rbsparser.Options{Path: e.opts.Path, ParentSource: e.src, BaseOffset: start, TypeContext: ctx, TypeArgsContext: argsCtx})
	if err != nil {
		if isContextErr(err) {
			e.cancelErr = err
			return nil, nil
		}
		e.addInlineDiag(span, "inline RBS type parse error: "+err.Error())
		return nil, nil
	}
	if res == nil {
		e.addInlineDiag(span, "inline RBS type parse error")
		return nil, nil
	}
	var ds []diag.Diagnostic
	if d, ok := e.pickFragmentDiag(res, span); ok {
		if d.Code == "rbs/limit-exceeded" || res.LimitExceeded() {
			e.res.LimitExceeded = true
			d.Code = "rbs/limit-exceeded"
			d.Message = "inline RBS type: " + d.Message
		} else {
			d.Code = "rbs/invalid-inline-annotation"
			d.Message = "invalid inline RBS type: " + d.Message
		}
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
		if isContextErr(err) {
			e.cancelErr = err
			return nil, nil
		}
		e.addInlineDiag(span, "inline generic parse error: "+err.Error())
		return nil, nil
	}
	if res == nil {
		e.addInlineDiag(span, "inline generic parse error")
		return nil, nil
	}
	var ds []diag.Diagnostic
	if d, ok := e.pickFragmentDiag(res, span); ok {
		if d.Code == "rbs/limit-exceeded" || res.LimitExceeded() {
			e.res.LimitExceeded = true
			d.Code = "rbs/limit-exceeded"
			d.Message = "inline generic type parameter: " + d.Message
		} else {
			d.Code = "rbs/invalid-inline-annotation"
			d.Message = "invalid inline generic type parameter: " + d.Message
		}
		ds = append(ds, d)
		return nil, ds
	}
	if !res.FullyParsed {
		e.addInlineDiag(span, "invalid inline generic type parameter")
		return nil, nil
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

func (e *extractor) processEmbeddedBlock(b *commentBlock, startIdx int, targetSpan syntax.Span, sc *scope) {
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
		if isContextErr(err) {
			e.cancelErr = err
			return
		}
		e.addInlineDiag(syntax.Span{Start: blockSpanStart, End: b.comments[startIdx].c.Span.End}, "embedded @rbs! RBS parse error: "+err.Error())
		return
	}
	if pres == nil {
		return
	}
	if pres.LimitExceeded() {
		e.res.LimitExceeded = true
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
		e.appendEmbeddedDiag(&emb, nd)
	}
	emb.Diagnostics = diag.Normalize(emb.Diagnostics)
	if pres.File != nil {
		for _, u := range pres.File.Uses {
			if u == nil {
				continue
			}
			remapUseDirective(u, fb.mapOffset)
			e.res.Uses = append(e.res.Uses, u)
		}
	}
	for _, d := range pres.Declarations {
		if d == nil {
			continue
		}
		remapDeclaration(d, fb.mapOffset)
		if sc == nil && len(e.scopeStack) > 0 {
			sc = e.scopeStack[len(e.scopeStack)-1]
		}
		parent := ""
		if sc != nil {
			parent = sc.path
		}
		rs := syntax.Span(d.Span)
		if rs.End <= rs.Start {
			rs = syntax.Span{Start: blockSpanStart, End: blockEnd}
		}
		wrapper := &Declaration{
			Decl: d, RubySpan: rs,
			NameSpan: syntax.Span(d.NameSpan), Parent: parent, Feature: "embedded",
			AnnotationSpans: []syntax.Span{{Start: blockSpanStart, End: blockEnd}},
		}
		e.decls = append(e.decls, wrapper)
	}
	e.res.Embedded = append(e.res.Embedded, emb)
}

func (e *extractor) diagnoseAnnotationsInSpan(span syntax.Span, msg string) {
	for _, b := range e.blocks {
		if b.trailing || len(b.comments) == 0 {
			continue
		}
		first := b.comments[0].c.Span
		last := b.comments[len(b.comments)-1].c.Span
		if first.Start < span.Start || last.End > span.End {
			continue
		}
		for _, ci := range b.comments {
			raw := e.text(ci.c.Span)
			trimmed := strings.TrimSpace(e.commentContent(ci))
			if trimmed == "" || strings.HasPrefix(trimmed, "rbs_inline") {
				continue
			}
			if hasRBSAnnotationPrefix(trimmed) || strings.HasPrefix(trimmed, "@rbs!") || hasArbitraryAnnotationPrefix(trimmed) || strings.HasPrefix(raw, "#:") {
				e.addInlineDiag(syntax.Span(ci.c.Span), msg)
			}
		}
	}
}

func (e *extractor) diagnoseUnattachedAnnotations() {
	for _, b := range e.blocks {
		if e.consumed[b] || b.trailing || len(b.comments) == 0 {
			continue
		}
		first := b.comments[0].c.Span
		last := b.comments[len(b.comments)-1].c.Span
		blocked := false
		for _, ms := range e.methodSpans {
			if first.Start >= ms.Start && last.End <= ms.End {
				blocked = true
				break
			}
		}
		if !blocked {
			for _, ss := range e.skippedSpans {
				if first.Start >= ss.Start && last.End <= ss.End {
					blocked = true
					break
				}
			}
		}
		if blocked {
			continue
		}
		hasEmbedded := false
		for _, ci := range b.comments {
			if strings.HasPrefix(strings.TrimSpace(e.commentContent(ci)), "@rbs!") {
				hasEmbedded = true
				break
			}
		}
		if hasEmbedded {
			continue
		}
		for _, ci := range b.comments {
			raw := e.text(ci.c.Span)
			trimmed := strings.TrimSpace(e.commentContent(ci))
			if trimmed == "" || strings.HasPrefix(trimmed, "rbs_inline") {
				continue
			}
			if hasRBSAnnotationPrefix(trimmed) || hasArbitraryAnnotationPrefix(trimmed) || strings.HasPrefix(raw, "#:") {
				e.addInlineDiag(syntax.Span(ci.c.Span), "inline RBS annotation is not attached to a supported declaration")
			}
		}
	}
}

func (e *extractor) processStandaloneEmbedded(sc *scope, span syntax.Span) {
	for _, b := range e.blocks {
		if e.consumed[b] || b.trailing || len(b.comments) == 0 {
			continue
		}
		first := b.comments[0].c.Span
		last := b.comments[len(b.comments)-1].c.Span
		if first.Start < span.Start || last.End > span.End {
			continue
		}
		embeddedIdx := -1
		for i, ci := range b.comments {
			if strings.HasPrefix(strings.TrimSpace(e.commentContent(ci)), "@rbs!") {
				embeddedIdx = i
				break
			}
		}
		if embeddedIdx < 0 {
			continue
		}
		blocked := false
		for _, ms := range e.methodSpans {
			if first.Start >= ms.Start && last.End <= ms.End {
				blocked = true
				break
			}
		}
		if !blocked {
			for _, ss := range e.skippedSpans {
				if first.Start >= ss.Start && last.End <= ss.End {
					blocked = true
					break
				}
			}
		}
		if blocked {
			continue
		}
		e.consumed[b] = true
		e.processEmbeddedBlock(b, embeddedIdx, b.comments[embeddedIdx].c.Span, sc)
	}
}

func remapSpan(span rbssyntax.Span, m func(int) int) rbssyntax.Span {
	if span.Start == 0 && span.End == 0 {
		return span
	}
	return rbssyntax.Span{Start: m(span.Start), End: m(span.End)}
}

func remapAnnotations(anns []rbssyntax.Annotation, m func(int) int) {
	for i := range anns {
		anns[i].Span = remapSpan(anns[i].Span, m)
	}
}

func remapUseDirective(u *rbssyntax.UseDirective, m func(int) int) {
	if u == nil {
		return
	}
	u.Span = remapSpan(u.Span, m)
	remapAnnotations(u.Annotations, m)
	for i := range u.Clauses {
		u.Clauses[i].Span = remapSpan(u.Clauses[i].Span, m)
	}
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
	remapAnnotations(mt.Annotations, m)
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
	remapAnnotations(d.Annotations, m)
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
		remapAnnotations(mem.Annotations, m)
		remapType(mem.Type, m)
		for _, mt := range mem.MethodTypes {
			remapMethodType(mt, m)
		}
	}
	for _, nested := range d.Nested {
		if nested != nil {
			remapDeclaration(nested, m)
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
	base := ""
	if sc := e.currentScope(); sc != nil {
		base = sc.path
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
	if node == nil || e.cancelled() != nil {
		return
	}
	switch node.Kind {
	case syntax.NodeProgram, syntax.NodeStatementList, syntax.NodeBody, syntax.NodeDoBlock, syntax.NodeBlock, syntax.NodeLambda:
		// Recurse into structural containers, but not into method bodies.
		for _, c := range node.Children {
			if c == nil || e.cancelled() != nil {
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

func isControlFlowKind(k syntax.NodeKind) bool {
	switch k {
	case syntax.NodeIfExpression, syntax.NodeUnlessExpression, syntax.NodeWhileLoop, syntax.NodeUntilLoop,
		syntax.NodeForLoop, syntax.NodeCaseExpression, syntax.NodeBeginRescue, syntax.NodeWhenClause,
		syntax.NodeElseClause, syntax.NodeRescueClause, syntax.NodeEnsureClause, syntax.NodeStatementModifier,
		syntax.NodeTernaryExpression, syntax.NodeConditionalExpression:
		return true
	}
	return false
}

func isStatementExpression(k syntax.NodeKind) bool {
	switch k {
	case syntax.NodeClassDefinition, syntax.NodeModuleDefinition, syntax.NodeMethodDefinition, syntax.NodeSingletonMethodDefinition,
		syntax.NodeCallExpression, syntax.NodeCommandCall, syntax.NodeMethodCall, syntax.NodeSafeNavigationCall, syntax.NodeRequireCall,
		syntax.NodeAssignment, syntax.NodeAliasStatement, syntax.NodeUndefStatement, syntax.NodeVariableReference:
		return true
	}
	return isControlFlowKind(k)
}

func (e *extractor) processStatements(list *syntax.Node, sc *scope) {
	if list == nil {
		return
	}
	for _, c := range list.Children {
		if c == nil || e.cancelled() != nil {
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
	if stmt == nil || e.cancelled() != nil {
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

func (e *extractor) processControlFlow(node *syntax.Node, sc *scope) {
	if node == nil || e.cancelled() != nil {
		return
	}
	for _, c := range node.Children {
		if c == nil || e.cancelled() != nil {
			continue
		}
		switch c.Kind {
		case syntax.NodeStatement:
			e.processStatement(c, sc)
		case syntax.NodeStatementList:
			e.processStatements(c, sc)
		case syntax.NodeBody:
			for _, st := range bodyStatements(c) {
				e.processStatementExpr(st, sc)
			}
		default:
			if isStatementExpression(c.Kind) {
				e.processStatementExpr(c, sc)
			} else {
				e.processControlFlow(c, sc)
			}
		}
	}
}

func (e *extractor) handleUnsupportedStatement(node *syntax.Node) {
	if node == nil {
		return
	}
	indent := e.indentAt(node.Span.Start)
	pb := e.parseLeadingBlock(e.leadingBlockFor(node.Span, indent), node.Span)
	tp := e.parseTrailingBlock(e.trailingBlockFor(node.Span, indent), node.Span)
	mergeParsedBlocks(pb, tp)
	e.res.Annotations = append(e.res.Annotations, pb.refs...)
	emitted := e.validateAnnotationsFor(pb, "assignment", node.Span)
	if pb.hasContent && !emitted {
		e.addInlineDiag(pb.firstSpan(node.Span), "inline RBS annotation is not valid on this expression")
	}
}

func (e *extractor) processStatementExpr(node *syntax.Node, sc *scope) {
	if node == nil || e.cancelled() != nil {
		return
	}
	switch node.Kind {
	case syntax.NodeClassDefinition:
		if node.Extra == "singleton" {
			indent := e.indentAt(node.Span.Start)
			pb := e.parseLeadingBlock(e.leadingBlockFor(node.Span, indent), node.Span)
			tp := e.parseTrailingBlock(e.trailingBlockFor(node.Span, indent), node.Span)
			mergeParsedBlocks(pb, tp)
			e.res.Annotations = append(e.res.Annotations, pb.refs...)
			recv := node.Child("receiver")
			if recv == nil || strings.TrimSpace(e.text(recv.Span)) != "self" {
				if pb.hasContent && !pb.skip {
					e.addInlineDiag(pb.firstSpan(node.Span), "class << non-self receivers are not supported")
				}
				if !pb.skip {
					e.diagnoseAnnotationsInSpan(node.Span, "annotations inside non-self singleton classes are not supported")
				}
				e.markSkippedCall(node)
				return
			}
			if sc == nil || sc.decl == nil {
				if pb.hasContent {
					e.addInlineDiag(pb.firstSpan(node.Span), "class << self at top level is not supported")
				}
				return
			}
			if pb.skip {
				e.skippedSpans = append(e.skippedSpans, node.Span)
				return
			}
			if pb.hasContent {
				e.addInlineDiag(pb.firstSpan(node.Span), "annotations on class << self are not supported")
			}
			sc.nestedSpans = append(sc.nestedSpans, node.Span)
			child := &scope{
				decl: sc.decl, path: sc.path, singleton: true, visibility: "public",
				visOverrides: map[string]string{}, mfOverrides: map[string]bool{}, span: node.Span,
			}
			for _, st := range bodyStatements(node) {
				e.processStatementExpr(st, child)
			}
			e.applyScopeOverrides(child)
			e.processStandaloneEmbedded(child, node.Span)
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
		word := strings.TrimSpace(e.text(node.Span))
		if word != "private" && word != "public" && word != "module_function" {
			indent := e.indentAt(node.Span.Start)
			pb := e.parseLeadingBlock(e.leadingBlockFor(node.Span, indent), node.Span)
			tp := e.parseTrailingBlock(e.trailingBlockFor(node.Span, indent), node.Span)
			mergeParsedBlocks(pb, tp)
			e.res.Annotations = append(e.res.Annotations, pb.refs...)
			emitted := e.validateAnnotationsFor(pb, "assignment", node.Span)
			if !emitted && !pb.skip && pb.hasContent {
				e.addInlineDiag(pb.firstSpan(node.Span), "inline RBS annotation is not valid on this expression")
			}
			return
		}
		indent := e.indentAt(node.Span.Start)
		pb := e.parseLeadingBlock(e.leadingBlockFor(node.Span, indent), node.Span)
		tp := e.parseTrailingBlock(e.trailingBlockFor(node.Span, indent), node.Span)
		mergeParsedBlocks(pb, tp)
		e.res.Annotations = append(e.res.Annotations, pb.refs...)
		emitted := e.validateAnnotationsFor(pb, "visibility", node.Span)
		if sc == nil || sc.decl == nil {
			if !emitted && pb.hasContent {
				e.addInlineDiag(pb.firstSpan(node.Span), "visibility statement at top level is not supported")
			}
			return
		}
		if pb.skip {
			e.markSkipped(node.Span)
			return
		}
		if word == "module_function" {
			sc.moduleFunction = true
		} else {
			sc.visibility = word
		}
		return
	}
	if isControlFlowKind(node.Kind) {
		indent := e.indentAt(node.Span.Start)
		pb := e.parseLeadingBlock(e.leadingBlockFor(node.Span, indent), node.Span)
		tp := e.parseTrailingBlock(e.trailingBlockFor(node.Span, indent), node.Span)
		mergeParsedBlocks(pb, tp)
		e.res.Annotations = append(e.res.Annotations, pb.refs...)
		emitted := e.validateAnnotationsFor(pb, "assignment", node.Span)
		if !emitted && !pb.skip && pb.hasContent {
			e.addInlineDiag(pb.firstSpan(node.Span), "inline RBS annotation is not valid on a control-flow statement")
		}
		if pb.skip {
			e.markSkippedCall(node)
			return
		}
		e.processControlFlow(node, sc)
		return
	}
	e.handleUnsupportedStatement(node)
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
		t, ds := e.parseTypeFragmentCtx(e.text(sn.Span), sn.Span.Start, sn.Span, &inlineRestrictedTypeCtx)
		for _, d := range ds {
			e.appendDiag(d)
		}
		super = t
		if t != nil && trailBlock != nil {
			raw := strings.TrimSpace(e.text(trailBlock.comments[0].c.Span))
			if strings.HasPrefix(raw, "#[") {
				payload := strings.TrimSpace(strings.TrimPrefix(raw, "#"))
				start := trailBlock.comments[0].c.Span.Start + strings.Index(e.text(trailBlock.comments[0].c.Span), "[")
				if tt, tds := e.parseTypeFragmentCtx(payload, start, trailBlock.comments[0].c.Span, &inlineSuperArgsTypeCtx); tt != nil {
					for _, d := range tds {
						e.appendDiag(d)
					}
					if tt.Kind == rbssyntax.TypeTuple {
						t.Args = append(t.Args, tt.Elements...)
					} else {
						t.Args = append(t.Args, tt)
					}
				}
			}
		}
	}
	return e.finishClass(node, sc, kind, feature, name, nameSpan, super, pb, &parsedBlock{})
}

func (e *extractor) finishClass(node *syntax.Node, sc *scope, kind rbssyntax.DeclKind, feature, name string, nameSpan syntax.Span, super *rbssyntax.Type, pb, tp *parsedBlock) *Declaration {
	e.res.Annotations = append(e.res.Annotations, pb.refs...)
	emitted := e.validateAnnotationsFor(pb, "class", node.Span)
	if pb.skip {
		e.skippedSpans = append(e.skippedSpans, node.Span)
		return nil
	}
	if pb.typeArgs && super == nil && !emitted {
		e.addInlineDiag(pb.typeArgsSpan, "type-argument annotation requires a superclass or mixin")
		emitted = true
	}
	if super != nil && !isInlineClassSuperType(super) {
		e.addInlineDiag(syntax.Span(super.Span), "superclass must be a class type")
	}
	decl := &rbssyntax.Declaration{
		Kind: kind, Span: rbssyntax.Span(node.Span), Name: name, NameSpan: rbssyntax.Span(nameSpan),
		Super: super, Annotations: append([]rbssyntax.Annotation(nil), pb.annotations...),
	}
	headerKindOK := true
	if pb.blockDecl != nil {
		if feature != "block" && pb.blockDecl.Kind != kind {
			e.addInlineDiag(pb.firstSpan(node.Span), "inline declaration header kind does not match Ruby declaration kind")
			headerKindOK = false
		}
		if decl.Name == "" || feature == "block" {
			decl.Name = pb.blockDecl.Name
			if decl.NameSpan.Empty() {
				decl.NameSpan = pb.blockDecl.NameSpan
			}
		}
		if headerKindOK {
			if len(pb.blockDecl.TypeParams) > 0 {
				decl.TypeParams = append([]rbssyntax.TypeParam(nil), pb.blockDecl.TypeParams...)
			}
			if pb.blockDecl.Super != nil {
				decl.Super = pb.blockDecl.Super
			}
			if len(pb.blockDecl.ModuleSelf) > 0 {
				decl.ModuleSelf = append([]*rbssyntax.Type(nil), pb.blockDecl.ModuleSelf...)
			}
		}
	}
	if pb.inherits != nil {
		if kind == rbssyntax.DeclModule {
			if !isInlineModuleSelfType(pb.inherits) {
				e.addInlineDiag(syntax.Span(pb.inherits.Span), "module self type must be a class, interface, or singleton class type")
			}
			decl.ModuleSelf = []*rbssyntax.Type{pb.inherits}
		} else {
			if !isInlineClassSuperType(pb.inherits) {
				e.addInlineDiag(syntax.Span(pb.inherits.Span), "superclass must be a class type")
			}
			decl.Super = pb.inherits
		}
	}
	if len(pb.generics) > 0 {
		decl.TypeParams = append(decl.TypeParams, pb.generics...)
	}
	if len(pb.moduleSelf) > 0 {
		if kind == rbssyntax.DeclModule {
			for _, ms := range pb.moduleSelf {
				if !isInlineModuleSelfType(ms) {
					e.addInlineDiag(syntax.Span(ms.Span), "module self type must be a class, interface, or singleton class type")
				}
			}
			decl.ModuleSelf = append(decl.ModuleSelf, pb.moduleSelf...)
		} else if !emitted {
			e.addInlineDiag(pb.firstSpan(node.Span), "module-self annotation is only valid on module declarations")
		}
	}
	validateInlineTypeParams(decl.TypeParams, pb.firstSpan(node.Span), e.addInlineDiag)
	decl.Members = append(decl.Members, pb.ivars...)
	parent := ""
	if sc != nil {
		parent = sc.path
	}
	childPath := decl.Name
	if parent != "" {
		childPath = parent + "::" + decl.Name
	}
	childScope := &scope{
		path: childPath, visibility: "public", visOverrides: map[string]string{}, mfOverrides: map[string]bool{},
		span: node.Span,
	}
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
	e.processStandaloneEmbedded(childScope, node.Span)
	e.scopeStack = e.scopeStack[:len(e.scopeStack)-1]
	e.applyScopeOverrides(childScope)
	if wrapper.RubySpan.End == 0 && wrapper.RubySpan.Start == 0 {
		wrapper.RubySpan = node.Span
	}
	e.decls = append(e.decls, wrapper)
	return wrapper
}

func (pb *parsedBlock) firstSpan(fallback syntax.Span) syntax.Span {
	for _, r := range pb.refs {
		if r.Span.End > r.Span.Start {
			return r.Span
		}
	}
	return fallback
}

func (e *extractor) validateAnnotationsFor(pb *parsedBlock, target string, fallback syntax.Span) bool {
	if pb == nil {
		return false
	}
	span := pb.firstSpan(fallback)
	emitted := false
	bad := func(msg string) {
		if !emitted {
			e.addInlineDiag(span, msg)
			emitted = true
		}
	}
	methodOnly := len(pb.methodTypes) > 0 || pb.overloadInherit || pb.returnDoc || len(pb.params) > 0 || pb.override
	switch target {
	case "class":
		if methodOnly {
			bad("method annotation is not valid on a class/module declaration")
		}
		if pb.typeAnn != nil {
			bad("type annotation is not valid on a class/module declaration")
		}
		if pb.aliasKind != "" {
			bad("alias annotation is not valid on a class/module declaration")
		}
	case "method":
		if pb.blockDecl != nil {
			bad("class/module declaration annotation is not valid on a method")
		}
		if pb.inherits != nil {
			bad("inherits annotation is not valid on a method")
		}
		if len(pb.generics) > 0 {
			bad("generic declaration annotation is not valid on a method; use method type parameters")
		}
		if pb.aliasKind != "" {
			bad("alias annotation is not valid on a method")
		}
		if len(pb.moduleSelf) > 0 {
			bad("module-self annotation is only valid on module declarations")
		}
		if pb.typeArgs {
			bad("type-argument annotation is not valid on a method")
		}
		if (len(pb.methodTypes) > 0 || pb.overloadInherit) && len(pb.params) > 0 {
			bad("conflicting method type and doc-style parameter annotations")
		}
		if len(pb.methodTypes) > 0 && (pb.returnDoc || pb.typeAnn != nil) {
			bad("conflicting method type and return annotations")
		}
		if pb.returnDoc && pb.typeAnn != nil {
			bad("conflicting return annotations")
		}
	case "attr":
		if methodOnly {
			bad("method annotation is not valid on an attribute")
		}
		if pb.blockDecl != nil || pb.inherits != nil || len(pb.generics) > 0 {
			bad("declaration annotation is not valid on an attribute")
		}
		if pb.aliasKind != "" {
			bad("alias annotation is not valid on an attribute")
		}
		if len(pb.moduleSelf) > 0 {
			bad("module-self annotation is only valid on module declarations")
		}
		if pb.typeArgs {
			bad("type-argument annotation is not valid on an attribute")
		}
	case "mixin":
		if pb.typeAnn != nil || methodOnly || pb.blockDecl != nil || pb.inherits != nil || len(pb.generics) > 0 || pb.aliasKind != "" || len(pb.ivars) > 0 || len(pb.moduleSelf) > 0 {
			bad("annotation is not valid on a mixin declaration")
		}
	case "alias":
		if pb.typeAnn != nil || methodOnly || pb.blockDecl != nil || pb.inherits != nil || len(pb.generics) > 0 || pb.aliasKind != "" || len(pb.ivars) > 0 || len(pb.moduleSelf) > 0 || pb.typeArgs {
			bad("annotation is not valid on this declaration")
		}
	case "visibility":
		if pb.typeAnn != nil || methodOnly || pb.blockDecl != nil || pb.inherits != nil || len(pb.generics) > 0 || pb.aliasKind != "" || len(pb.ivars) > 0 || len(pb.moduleSelf) > 0 || pb.typeArgs || len(pb.annotations) > 0 {
			bad("annotation is not valid on this declaration")
		}
	case "data":
		if methodOnly || pb.blockDecl != nil || pb.inherits != nil || len(pb.generics) > 0 || pb.aliasKind != "" || len(pb.moduleSelf) > 0 || pb.typeArgs {
			bad("annotation is not valid on a Data/Struct declaration")
		}
	case "assignment":
		if pb.typeAnn != nil || methodOnly || pb.blockDecl != nil || pb.inherits != nil || len(pb.generics) > 0 || len(pb.ivars) > 0 || pb.aliasKind != "" || len(pb.moduleSelf) > 0 || pb.typeArgs {
			bad("annotation is not valid on this assignment/expression")
		}
	case "constant":
		if methodOnly || pb.blockDecl != nil || pb.inherits != nil || len(pb.generics) > 0 || len(pb.ivars) > 0 || len(pb.moduleSelf) > 0 || pb.typeArgs {
			bad("annotation is not valid on a constant declaration")
		}
	case "block":
		if pb.typeAnn != nil || pb.returnDoc || len(pb.params) > 0 || len(pb.methodTypes) > 0 || pb.overloadInherit || len(pb.ivars) > 0 || pb.inherits != nil || pb.aliasKind != "" || pb.override || len(pb.moduleSelf) > 0 || pb.typeArgs {
			bad("annotation is not valid on this block declaration")
		}
		if pb.blockDecl == nil && len(pb.generics) > 0 {
			bad("generic declaration annotation requires @rbs class or @rbs module on a block")
		}
		if pb.blockDecl == nil && len(pb.annotations) > 0 {
			bad("annotation requires @rbs class or @rbs module on a block")
		}
	}
	return emitted
}

func isInlineClassSuperType(t *rbssyntax.Type) bool {
	return t != nil && t.Kind == rbssyntax.TypeClass
}

func isInlineModuleSelfType(t *rbssyntax.Type) bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case rbssyntax.TypeClass, rbssyntax.TypeInterface:
		return true
	case rbssyntax.TypeSingleton:
		return len(t.Args) == 0
	}
	return false
}
func validateInlineTypeParams(params []rbssyntax.TypeParam, span syntax.Span, add func(syntax.Span, string)) {
	seen := map[string]bool{}
	seenDefault := false
	for _, tp := range params {
		sp := syntax.Span(tp.Span)
		if sp.Start == 0 && sp.End == 0 {
			sp = span
		}
		if tp.Name != "" {
			if seen[tp.Name] {
				add(sp, "duplicate inline generic type parameter `"+tp.Name+"`")
			}
			seen[tp.Name] = true
		}
		if tp.Default != nil {
			seenDefault = true
		} else if seenDefault && tp.Name != "" {
			add(sp, "inline generic type parameters without defaults cannot follow defaulted parameters")
		}
	}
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
	dst.returnDoc = dst.returnDoc || src.returnDoc
	if src.typeAnn != nil && dst.typeAnn == nil {
		dst.typeAnn = src.typeAnn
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
		dst.aliasTargetSpan = src.aliasTargetSpan
	}
	dst.overloadInherit = dst.overloadInherit || src.overloadInherit
	dst.moduleSelf = append(dst.moduleSelf, src.moduleSelf...)
	dst.annotations = append(dst.annotations, src.annotations...)
	dst.refs = append(dst.refs, src.refs...)
	dst.hasContent = dst.hasContent || src.hasContent
	if src.typeArgs && !dst.typeArgs {
		dst.typeArgs = true
		dst.typeArgsSpan = src.typeArgsSpan
	}
}

func (e *extractor) markSkipped(span syntax.Span) {
	e.skippedSpans = append(e.skippedSpans, span)
}

func (e *extractor) markSkippedCall(node *syntax.Node) {
	if node == nil {
		return
	}
	e.markSkipped(node.Span)
	if b := callBlockNode(node); b != nil {
		e.markSkipped(b.Span)
	}
}

func (e *extractor) extractMethod(node *syntax.Node, sc *scope) {
	indent := e.indentAt(node.Span.Start)
	leadBlock := e.leadingBlockFor(node.Span, indent)
	trailBlock := e.trailingBlockFor(node.Span, indent)
	pb := e.parseLeadingBlock(leadBlock, node.Span)
	tp := e.parseTrailingBlock(trailBlock, node.Span)
	mergeParsedBlocks(pb, tp)
	e.extractMethodWithBlocks(node, sc, pb, tp)
}

func (e *extractor) extractMethodWithBlocks(node *syntax.Node, sc *scope, pb, tp *parsedBlock) {
	e.methodSpans = append(e.methodSpans, node.Span)
	if sc == nil || sc.decl == nil {
		e.res.Annotations = append(e.res.Annotations, pb.refs...)
		if pb.hasContent {
			e.addInlineDiag(pb.firstSpan(node.Span), "top-level method inline RBS declarations are not supported")
		}
		return
	}
	e.res.Annotations = append(e.res.Annotations, pb.refs...)
	// Non-self singleton receivers (def obj.foo / def A.bar) are not supported.
	if node.Kind == syntax.NodeSingletonMethodDefinition {
		recv := node.Child("receiver")
		recvText := ""
		if recv != nil {
			recvText = strings.TrimSpace(e.text(recv.Span))
		}
		if recvText != "self" {
			if pb.hasContent {
				e.addInlineDiag(pb.firstSpan(node.Span), "inline RBS annotations on non-self singleton receivers are not supported")
			}
			return
		}
	}
	e.validateAnnotationsFor(pb, "method", node.Span)
	if pb.skip {
		e.markSkipped(node.Span)
		return
	}
	if pb.typeAnn != nil {
		if msg := validateInlineTypeContext(pb.typeAnn, inlineReturnTypeCtx); msg != "" {
			e.addInlineDiag(pb.firstSpan(node.Span), msg)
		}
	}
	if len(pb.ivars) > 0 {
		for _, iv := range pb.ivars {
			sc.decl.Decl.Members = append(sc.decl.Decl.Members, iv)
		}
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
	ret := pb.returnType
	if ret == nil {
		ret = pb.typeAnn
	}
	annotated := len(pb.methodTypes) > 0 || pb.overloadInherit || pb.returnDoc || ret != nil || len(pb.params) > 0
	m := &rbssyntax.Member{
		Kind: rbssyntax.MemberMethod, Name: name, NameSpan: rbssyntax.Span(nameSpan),
		Visibility: vis, MethodKind: kind, Span: rbssyntax.Span(node.Span),
		Override: pb.override, OverloadInherit: pb.overloadInherit, Unannotated: !annotated,
	}
	if len(pb.methodTypes) > 0 {
		for _, mt := range pb.methodTypes {
			m.MethodTypes = append(m.MethodTypes, cloneMethodType(mt))
		}
	} else if ret != nil || len(pb.params) > 0 {
		mt := &rbssyntax.MethodType{Span: rbssyntax.Span(node.Span), Return: cloneType(ret)}
		rubyKinds := e.rubyParamKinds(node)
		for _, dp := range pb.params {
			pkind, keyword := classifyDocParam(dp, rubyKinds[dp.name])
			mt.Params = append(mt.Params, rbssyntax.Param{
				Kind: pkind, Name: dp.name, Keyword: keyword, Type: cloneType(dp.typ), Span: rbssyntax.Span(node.Span),
			})
		}
		m.MethodTypes = append(m.MethodTypes, mt)
	}
	m.Annotations = append([]rbssyntax.Annotation(nil), pb.annotations...)
	sc.decl.Decl.Members = append(sc.decl.Decl.Members, m)
}

func (e *extractor) rubyParamKinds(node *syntax.Node) map[string]string {
	out := map[string]string{}
	pl := node.Child("params")
	if pl == nil {
		return out
	}
	for _, p := range pl.Children {
		if p == nil || p.Kind != syntax.NodeParameter {
			continue
		}
		name := ""
		if n := p.Child("name"); n != nil {
			name = strings.TrimSpace(e.text(n.Span))
		} else {
			raw := strings.TrimSpace(e.text(p.Span))
			raw = strings.TrimLeft(raw, "?*&")
			if i := strings.IndexAny(raw, ": ="); i >= 0 {
				raw = raw[:i]
			}
			name = raw
		}
		if name != "" {
			out[name] = p.Extra
		}
	}
	return out
}

func classifyDocParam(dp docParam, rubyKind string) (kind, keyword string) {
	switch rubyKind {
	case "keyword":
		if dp.kind == "opt" {
			return "keyopt", dp.name
		}
		return "key", dp.name
	case "keyword-optional":
		return "keyopt", dp.name
	case "keyword-rest":
		return "keyrest", dp.name
	case "optional":
		return "opt", ""
	case "rest":
		return "rest", ""
	case "block":
		return "block", ""
	case "required":
		if dp.kind == "opt" {
			return "opt", ""
		}
		return "req", ""
	}
	kind = dp.kind
	if kind == "" || kind == "auto" {
		kind = "req"
	}
	return kind, ""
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
	indent := e.indentAt(node.Span.Start)
	pb := e.parseLeadingBlock(e.leadingBlockFor(node.Span, indent), node.Span)
	tp := e.parseTrailingBlock(e.trailingBlockFor(node.Span, indent), node.Span)
	mergeParsedBlocks(pb, tp)
	e.res.Annotations = append(e.res.Annotations, pb.refs...)
	emitted := e.validateAnnotationsFor(pb, "alias", node.Span)
	if pb.skip {
		e.markSkipped(node.Span)
		return
	}
	if sc == nil || sc.decl == nil {
		if !emitted && pb.hasContent {
			e.addInlineDiag(pb.firstSpan(node.Span), "top-level alias inline annotations are not supported")
		}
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
	if hasInterpolation(e.text(newNode.Span)) || hasInterpolation(e.text(oldNode.Span)) {
		e.addInlineDiag(node.Span, "alias target must be a literal method name")
		return
	}
	vis := sc.visibility
	if vis == "" {
		vis = "public"
	}
	sc.decl.Decl.Members = append(sc.decl.Decl.Members, &rbssyntax.Member{
		Kind: rbssyntax.MemberAlias, Name: newName, NameSpan: rbssyntax.Span(newNode.Span),
		Target: oldName, TargetSpan: rbssyntax.Span(oldNode.Span), Span: rbssyntax.Span(node.Span),
		Visibility: vis, Annotations: append([]rbssyntax.Annotation(nil), pb.annotations...),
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
	indent := e.indentAt(node.Span.Start)
	pb := e.parseLeadingBlock(e.leadingBlockFor(node.Span, indent), node.Span)
	tp := e.parseTrailingBlock(e.trailingBlockFor(node.Span, indent), node.Span)
	mergeParsedBlocks(pb, tp)
	e.res.Annotations = append(e.res.Annotations, pb.refs...)
	if left == nil || right == nil || left.Kind != syntax.NodeConstantReference {
		emitted := e.validateAnnotationsFor(pb, "assignment", node.Span)
		if !emitted && !pb.skip && pb.hasContent {
			e.addInlineDiag(pb.firstSpan(node.Span), "annotation is not valid on this assignment/expression")
		}
		return
	}
	name := strings.TrimSpace(e.text(left.Span))
	name = strings.TrimPrefix(name, "::")
	feature, opts, attrs, blockNode := e.dataOrStructCall(right)
	if feature != "" {
		e.validateAnnotationsFor(pb, "data", node.Span)
	} else {
		e.validateAnnotationsFor(pb, "constant", node.Span)
	}
	if pb.skip {
		e.skippedSpans = append(e.skippedSpans, node.Span)
		return
	}
	if pb.typeAnn != nil {
		ctx := inlineRestrictedTypeCtx
		if feature != "" {
			ctx = inlineMemberTypeCtx
		}
		if msg := validateInlineTypeContext(pb.typeAnn, ctx); msg != "" {
			e.addInlineDiag(pb.firstSpan(node.Span), msg)
		}
	}
	// Data.define / Struct.new
	if feature != "" {
		decl := &rbssyntax.Declaration{
			Kind: rbssyntax.DeclClass, Span: rbssyntax.Span(node.Span), Name: name,
			NameSpan:    rbssyntax.Span(left.Span),
			Annotations: append([]rbssyntax.Annotation(nil), pb.annotations...),
		}
		attrKind := "attr_reader"
		if feature == "struct" {
			attrKind = "attr_accessor"
		}
		typ := pb.typeAnn
		for _, attr := range attrs {
			m := &rbssyntax.Member{
				Kind: rbssyntax.MemberAttribute, Name: attr.name, NameSpan: rbssyntax.Span(attr.span),
				AttrKind: attrKind, IvarName: "@" + attr.name, Unannotated: typ == nil,
				Type: cloneType(typ), Span: rbssyntax.Span(attr.span), Visibility: "public",
				Annotations: append([]rbssyntax.Annotation(nil), pb.annotations...),
			}
			decl.Members = append(decl.Members, m)
		}
		decl.Members = append(decl.Members, pb.ivars...)
		parent := ""
		if sc != nil {
			parent = sc.path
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
		child := &scope{decl: wrapper, path: path, visibility: "public", visOverrides: map[string]string{}, mfOverrides: map[string]bool{}, span: node.Span}
		e.scopeStack = append(e.scopeStack, child)
		if blockNode != nil {
			for _, st := range bodyStatements(blockNode) {
				e.processStatementExpr(st, child)
			}
			e.processStandaloneEmbedded(child, blockNode.Span)
		}
		e.scopeStack = e.scopeStack[:len(e.scopeStack)-1]
		e.applyScopeOverrides(child)
		e.decls = append(e.decls, wrapper)
		return
	}
	// Class/module aliases via trailing/leading #: class-alias / module-alias
	if pb.aliasKind == "class-alias" || pb.aliasKind == "module-alias" {
		target := pb.aliasTarget
		if target == "" && right.Kind == syntax.NodeConstantReference {
			target = strings.TrimSpace(e.text(right.Span))
		}
		if target == "" {
			e.addInlineDiag(pb.firstSpan(node.Span), "class/module alias target cannot be inferred from this expression")
			return
		}
		if !isInlineConstantPath(target) {
			e.addInlineDiag(pb.firstSpan(node.Span), "invalid class/module alias target `"+clipInline(target, 40)+"`")
			return
		}
		kind := rbssyntax.DeclClassAlias
		if pb.aliasKind == "module-alias" {
			kind = rbssyntax.DeclModuleAlias
		}
		parent := ""
		if sc != nil {
			parent = sc.path
		}
		aliasSpan := rbssyntax.Span(right.Span)
		if pb.aliasTargetSpan.End > pb.aliasTargetSpan.Start {
			aliasSpan = rbssyntax.Span(pb.aliasTargetSpan)
		}
		wrapper := &Declaration{
			Decl: &rbssyntax.Declaration{
				Kind: kind, Name: name, NameSpan: rbssyntax.Span(left.Span),
				AliasTarget: target, AliasSpan: aliasSpan,
				Span:        rbssyntax.Span(node.Span),
				Annotations: append([]rbssyntax.Annotation(nil), pb.annotations...),
			},
			RubySpan: node.Span, NameSpan: left.Span, Parent: parent,
			AnnotationSpans: blockSpans(pb, tp),
		}
		e.decls = append(e.decls, wrapper)
		return
	}
	// Constant declaration with optional type annotation.
	typ := pb.typeAnn
	m := &rbssyntax.Member{
		Kind: rbssyntax.MemberConstant, Name: name, NameSpan: rbssyntax.Span(left.Span),
		Type: cloneType(typ), Span: rbssyntax.Span(node.Span), Unannotated: typ == nil,
		Annotations: append([]rbssyntax.Annotation(nil), pb.annotations...),
	}
	if sc != nil && sc.decl != nil {
		m.Visibility = sc.visibility
		if m.Visibility == "" {
			m.Visibility = "public"
		}
		sc.decl.Decl.Members = append(sc.decl.Decl.Members, m)
	} else {
		e.res.TopLevelMembers = append(e.res.TopLevelMembers, m)
	}
}

func isInlineConstantPath(name string) bool {
	name = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(name), "::"))
	if name == "" {
		return false
	}
	for _, seg := range strings.Split(name, "::") {
		if seg == "" || seg[0] < 'A' || seg[0] > 'Z' {
			return false
		}
		for _, r := range seg {
			if !(r == '_' || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r >= 0x80) {
				return false
			}
		}
	}
	return true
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
			case syntax.NodeSymbolLiteral, syntax.NodeStringLiteral, syntax.NodePercentLiteral:
				if nm, ok := e.literalName(a); ok {
					attrs = append(attrs, attrSpec{name: nm, span: a.Span})
				}
			case syntax.NodeHashPair:
				if k := a.Child("key"); k != nil {
					key := strings.Trim(strings.TrimSpace(e.text(k.Span)), "\"'")
					opt := key
					if v := a.Child("value"); v != nil {
						val := strings.TrimSpace(e.text(v.Span))
						if val != "" && !strings.Contains(val, "\n") {
							opt += "=" + val
						}
					}
					if opt != "" {
						options = append(options, opt)
					}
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
	indent := e.indentAt(node.Span.Start)
	leadBlock := e.leadingBlockFor(node.Span, indent)
	trailBlock := e.trailingBlockFor(node.Span, indent)
	pb := e.parseLeadingBlock(leadBlock, node.Span)
	tp := e.parseTrailingBlock(trailBlock, node.Span)
	mergeParsedBlocks(pb, tp)
	// Data/Struct blocks stand alone only as assignments; calls on explicit
	// receivers are not declaration DSL calls for inline extraction. Consume
	// and validate annotations so unsupported targets are diagnosed, not lost.
	if receiver != "" {
		e.res.Annotations = append(e.res.Annotations, pb.refs...)
		emitted := e.validateAnnotationsFor(pb, "assignment", node.Span)
		if !emitted && !pb.skip && pb.hasContent {
			e.addInlineDiag(pb.firstSpan(node.Span), "inline RBS annotation is not valid on a receiver call")
		}
		if pb.skip {
			e.markSkippedCall(node)
		}
		return
	}
	args := node.Child("args")
	switch callee {
	case "attr_reader", "attr_writer", "attr_accessor":
		e.extractAttributes(node, args, sc, pb, tp, callee)
		return
	case "include", "extend", "prepend":
		e.res.Annotations = append(e.res.Annotations, pb.refs...)
		emitted := e.validateAnnotationsFor(pb, "mixin", node.Span)
		if pb.skip {
			e.markSkippedCall(node)
			return
		}
		if sc == nil || sc.decl == nil {
			if !emitted && pb.hasContent {
				e.addInlineDiag(pb.firstSpan(node.Span), "top-level mixin inline annotations are not supported")
			}
			return
		}
		var argsList []*syntax.Node
		if args != nil {
			argsList = args.Children
		}
		if len(argsList) != 1 || argsList[0] == nil || argsList[0].Kind != syntax.NodeConstantReference {
			e.addInlineDiag(node.Span, "only a single constant mixin argument is supported")
			return
		}
		a := argsList[0]
		name := strings.TrimSpace(e.text(a.Span))
		var targs []*rbssyntax.Type
		if trailBlock != nil {
			raw := strings.TrimSpace(e.text(trailBlock.comments[0].c.Span))
			if strings.HasPrefix(raw, "#[") {
				payload := strings.TrimSpace(strings.TrimPrefix(raw, "#"))
				start := trailBlock.comments[0].c.Span.Start + strings.Index(e.text(trailBlock.comments[0].c.Span), "[")
				if tt, ds := e.parseTypeFragmentCtx(payload, start, trailBlock.comments[0].c.Span, &inlineMixinArgsTypeCtx); tt != nil {
					for _, d := range ds {
						e.appendDiag(d)
					}
					if tt.Kind == rbssyntax.TypeTuple {
						targs = tt.Elements
					} else {
						targs = []*rbssyntax.Type{tt}
					}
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
		vis := sc.visibility
		if vis == "" {
			vis = "public"
		}
		sc.decl.Decl.Members = append(sc.decl.Decl.Members, &rbssyntax.Member{
			Kind: rbssyntax.MemberMixin, MixinKind: callee, MixinTarget: name, Name: name,
			NameSpan: rbssyntax.Span(a.Span), Type: t, Span: rbssyntax.Span(node.Span),
			Visibility: vis, Annotations: append([]rbssyntax.Annotation(nil), pb.annotations...),
		})
		return
	case "alias_method":
		e.res.Annotations = append(e.res.Annotations, pb.refs...)
		emitted := e.validateAnnotationsFor(pb, "alias", node.Span)
		if pb.skip {
			e.markSkippedCall(node)
			return
		}
		if sc == nil || sc.decl == nil {
			if !emitted && pb.hasContent {
				e.addInlineDiag(pb.firstSpan(node.Span), "top-level alias_method inline annotations are not supported")
			}
			return
		}
		names := e.literalArgs(args)
		if len(names) < 2 {
			if args != nil && len(args.Children) > 0 {
				e.addInlineDiag(node.Span, "alias_method requires two literal symbol or string names")
			}
			return
		}
		vis := sc.visibility
		if vis == "" {
			vis = "public"
		}
		sc.decl.Decl.Members = append(sc.decl.Decl.Members, &rbssyntax.Member{
			Kind: rbssyntax.MemberAlias, Name: names[0].name, NameSpan: rbssyntax.Span(names[0].span),
			Target: names[1].name, TargetSpan: rbssyntax.Span(names[1].span),
			Span: rbssyntax.Span(node.Span), Visibility: vis,
			Annotations: append([]rbssyntax.Annotation(nil), pb.annotations...),
		})
		return
	case "private", "public", "module_function":
		if pb.skip {
			e.res.Annotations = append(e.res.Annotations, pb.refs...)
			e.markSkippedCall(node)
			return
		}
		if sc == nil || sc.decl == nil {
			e.res.Annotations = append(e.res.Annotations, pb.refs...)
			emitted := e.validateAnnotationsFor(pb, "visibility", node.Span)
			if !emitted && !pb.skip && pb.hasContent {
				e.addInlineDiag(pb.firstSpan(node.Span), "top-level visibility inline annotations are not supported")
			}
			if pb.skip {
				e.markSkippedCall(node)
			}
			return
		}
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
				e.extractMethodWithBlocks(a, &child, pb, tp)
				return
			}
			for _, a := range args.Children {
				if a == nil {
					continue
				}
				innerCallee, innerReceiver := e.callInfo(a)
				if innerReceiver == "" && (innerCallee == "attr_reader" || innerCallee == "attr_writer" || innerCallee == "attr_accessor") {
					if callee == "module_function" {
						e.addInlineDiag(node.Span, "module_function cannot be used with attributes")
						return
					}
					child := *sc
					child.visibility = callee
					child.visOverrides = cloneStringMap(sc.visOverrides)
					child.mfOverrides = cloneBoolMap(sc.mfOverrides)
					e.extractAttributes(a, a.Child("args"), &child, pb, tp, innerCallee)
					return
				}
			}
		}
		e.res.Annotations = append(e.res.Annotations, pb.refs...)
		e.validateAnnotationsFor(pb, "visibility", node.Span)
		if pb.skip {
			e.markSkippedCall(node)
			return
		}
		names := e.literalArgs(args)
		if args == nil || len(args.Children) == 0 {
			if callee == "module_function" {
				sc.moduleFunction = true
			} else {
				sc.visibility = callee
			}
			return
		}
		if len(names) == 0 {
			return // dynamic visibility targets stay unknown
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
	}
	// Block handling: annotated block declarations or transparent blocks.
	if block := callBlockNode(node); block != nil {
		e.res.Annotations = append(e.res.Annotations, pb.refs...)
		if pb.skip {
			e.markSkippedCall(node)
			return
		}
		if pb.blockDecl != nil {
			e.validateAnnotationsFor(pb, "block", node.Span)
			decl := pb.blockDecl
			kind := decl.Kind
			if kind != rbssyntax.DeclClass && kind != rbssyntax.DeclModule {
				kind = rbssyntax.DeclClass
				decl.Kind = kind
			}
			decl.Span = rbssyntax.Span(node.Span)
			decl.Members = append(decl.Members, pb.ivars...)
			decl.Annotations = append([]rbssyntax.Annotation(nil), pb.annotations...)
			parent := ""
			if sc != nil {
				parent = sc.path
			}
			path := decl.Name
			if parent != "" {
				path = parent + "::" + decl.Name
			}
			wrapper := &Declaration{
				Decl: decl, RubySpan: node.Span, NameSpan: syntax.Span(decl.NameSpan),
				Parent: parent, Feature: "block", AnnotationSpans: blockSpans(pb, tp),
			}
			child := &scope{decl: wrapper, path: path, visibility: "public", visOverrides: map[string]string{}, mfOverrides: map[string]bool{}, span: block.Span}
			e.scopeStack = append(e.scopeStack, child)
			for _, st := range bodyStatements(block) {
				e.processStatementExpr(st, child)
			}
			e.processStandaloneEmbedded(child, block.Span)
			e.scopeStack = e.scopeStack[:len(e.scopeStack)-1]
			if len(pb.generics) > 0 {
				wrapper.Decl.TypeParams = append(wrapper.Decl.TypeParams, pb.generics...)
			}
			validateInlineTypeParams(wrapper.Decl.TypeParams, pb.firstSpan(node.Span), e.addInlineDiag)
			e.applyScopeOverrides(child)
			e.decls = append(e.decls, wrapper)
			return
		}
		if pb.hasContent {
			if sc == nil || sc.decl == nil {
				e.addInlineDiag(pb.firstSpan(node.Span), "block annotations at top level are not supported")
				return
			}
			e.validateAnnotationsFor(pb, "block", node.Span)
		}
		// Unannotated blocks are transparent inside an enclosing declaration and
		// produce no top-level declaration.
		if sc != nil && sc.decl != nil {
			for _, st := range bodyStatements(block) {
				e.processStatementExpr(st, sc)
			}
		}
		return
	}
	if pb.hasContent {
		e.res.Annotations = append(e.res.Annotations, pb.refs...)
		e.addInlineDiag(pb.firstSpan(node.Span), "inline RBS annotation is not attached to a supported declaration")
	}
}

func (e *extractor) extractAttributes(node, args *syntax.Node, sc *scope, pb, tp *parsedBlock, attrKind string) {
	e.res.Annotations = append(e.res.Annotations, pb.refs...)
	emitted := e.validateAnnotationsFor(pb, "attr", node.Span)
	if pb.skip {
		e.markSkipped(node.Span)
		return
	}
	if sc == nil || sc.decl == nil {
		if !emitted && pb.hasContent {
			e.addInlineDiag(pb.firstSpan(node.Span), "top-level attribute inline annotations are not supported")
		}
		return
	}
	if pb.typeAnn != nil {
		if msg := validateInlineTypeContext(pb.typeAnn, inlineMemberTypeCtx); msg != "" {
			e.addInlineDiag(pb.firstSpan(node.Span), msg)
		}
	}
	names := e.literalArgs(args)
	if len(names) == 0 {
		// Dynamic attribute names are not guessed, but attached annotations must
		// not be silently dropped when no literal target exists.
		if pb.hasContent && !emitted {
			e.addInlineDiag(pb.firstSpan(node.Span), "attribute annotations require literal attribute names")
		}
		return
	}
	for _, iv := range pb.ivars {
		sc.decl.Decl.Members = append(sc.decl.Decl.Members, iv)
	}
	typ := pb.typeAnn
	vis := sc.visibility
	if vis == "" {
		vis = "public"
	}
	for _, a := range names {
		sc.decl.Decl.Members = append(sc.decl.Decl.Members, &rbssyntax.Member{
			Kind: rbssyntax.MemberAttribute, Name: a.name, NameSpan: rbssyntax.Span(a.span),
			AttrKind: attrKind, IvarName: "@" + a.name, SingletonAttr: sc.singleton,
			Type: cloneType(typ), Unannotated: typ == nil,
			Span: rbssyntax.Span(node.Span), Visibility: vis,
			Annotations: append([]rbssyntax.Annotation(nil), pb.annotations...),
		})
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

func hasInterpolation(raw string) bool {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, ":") {
		s = strings.TrimSpace(s[1:])
	}
	if strings.HasPrefix(s, "'") || strings.HasPrefix(s, "%q") {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' {
			i++
			continue
		}
		if s[i] == '#' && i+1 < len(s) {
			switch s[i+1] {
			case '{', '@', '$':
				return true
			}
		}
	}
	return false
}

func decodeDoubleQuotedBody(body string) string {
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
		case 'x':
			n := 0
			val := 0
			for n < 2 && i+1 < len(body) {
				c := body[i+1]
				if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
					break
				}
				v := int(c - '0')
				if c >= 'a' && c <= 'f' {
					v = int(c-'a') + 10
				} else if c >= 'A' && c <= 'F' {
					v = int(c-'A') + 10
				}
				val = val*16 + v
				i++
				n++
			}
			if n > 0 {
				b.WriteByte(byte(val))
			}
		case '0', '1', '2', '3', '4', '5', '6', '7':
			val := int(body[i] - '0')
			n := 1
			for n < 3 && i+1 < len(body) && body[i+1] >= '0' && body[i+1] <= '7' {
				val = val*8 + int(body[i+1]-'0')
				i++
				n++
			}
			b.WriteByte(byte(val))
		default:
			b.WriteByte(body[i])
		}
	}
	return b.String()
}

func decodeSingleQuotedBody(body string, close byte) string {
	var b strings.Builder
	for i := 0; i < len(body); i++ {
		if body[i] == '\\' && i+1 < len(body) && (body[i+1] == close || body[i+1] == '\\') {
			b.WriteByte(body[i+1])
			i++
			continue
		}
		b.WriteByte(body[i])
	}
	return b.String()
}

func validLiteralName(nm string) (string, bool) {
	if nm == "" || strings.ContainsAny(nm, "\r\n") {
		return "", false
	}
	return nm, true
}

func (e *extractor) literalName(a *syntax.Node) (string, bool) {
	if a == nil {
		return "", false
	}
	raw := strings.TrimSpace(e.text(a.Span))
	switch a.Kind {
	case syntax.NodeSymbolLiteral:
		inner := strings.TrimSpace(strings.TrimPrefix(raw, ":"))
		if strings.HasPrefix(inner, "'") {
			if len(inner) >= 2 && strings.HasSuffix(inner, "'") {
				return validLiteralName(decodeSingleQuotedBody(inner[1:len(inner)-1], '\''))
			}
			return "", false
		}
		if strings.HasPrefix(inner, "\"") {
			if hasInterpolation(inner) || len(inner) < 2 || !strings.HasSuffix(inner, "\"") {
				return "", false
			}
			return validLiteralName(decodeDoubleQuotedBody(inner[1 : len(inner)-1]))
		}
		if hasInterpolation(inner) {
			return "", false
		}
		return validLiteralName(inner)
	case syntax.NodeStringLiteral, syntax.NodePercentLiteral:
		if strings.HasPrefix(raw, "'") {
			if len(raw) >= 2 && strings.HasSuffix(raw, "'") {
				return validLiteralName(decodeSingleQuotedBody(raw[1:len(raw)-1], '\''))
			}
			return "", false
		}
		if strings.HasPrefix(raw, "%q") && len(raw) >= 4 {
			open := raw[2]
			close := open
			switch open {
			case '(':
				close = ')'
			case '[':
				close = ']'
			case '{':
				close = '}'
			case '<':
				close = '>'
			}
			if raw[len(raw)-1] != close {
				return "", false
			}
			return validLiteralName(decodeSingleQuotedBody(raw[3:len(raw)-1], close))
		}
		if strings.HasPrefix(raw, "%") || strings.HasPrefix(raw, "<<") || hasInterpolation(raw) {
			return "", false
		}
		if len(raw) >= 2 && strings.HasPrefix(raw, "\"") && strings.HasSuffix(raw, "\"") {
			return validLiteralName(decodeDoubleQuotedBody(raw[1 : len(raw)-1]))
		}
		return "", false
	}
	return "", false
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
		if a.Kind != syntax.NodeSymbolLiteral && a.Kind != syntax.NodeStringLiteral && a.Kind != syntax.NodePercentLiteral {
			continue
		}
		nm, ok := e.literalName(a)
		if !ok {
			continue
		}
		out = append(out, litArg{name: nm, span: a.Span})
	}
	return out
}

func (e *extractor) applyScopeOverrides(sc *scope) {
	if sc == nil || sc.decl == nil {
		return
	}
	for _, m := range sc.decl.Decl.Members {
		if sc.span.End > sc.span.Start && (m.Span.Start < sc.span.Start || m.Span.End > sc.span.End) {
			continue
		}
		skipNested := false
		for _, ns := range sc.nestedSpans {
			if m.Span.Start >= ns.Start && m.Span.End <= ns.End {
				skipNested = true
				break
			}
		}
		if skipNested {
			continue
		}
		if m.Kind != rbssyntax.MemberMethod && m.Kind != rbssyntax.MemberAttribute {
			continue
		}
		if v, ok := sc.visOverrides[m.Name]; ok {
			m.Visibility = v
		}
		if m.Kind == rbssyntax.MemberMethod && sc.mfOverrides[m.Name] && m.MethodKind == "instance" {
			m.MethodKind = "module_function"
		}
	}
}

func (e *extractor) parseRange(span syntax.Span) (int, int) {
	return span.Start, span.End
}

func clipInline(s string, max int) string {
	s = strings.ReplaceAll(s, "\n", "\\n")
	s = strings.ReplaceAll(s, "\r", "\\r")
	s = strings.ReplaceAll(s, "\t", "\\t")
	if len(s) <= max {
		return s
	}
	if max <= 3 {
		return s[:max]
	}
	return s[:max-3] + "..."
}
