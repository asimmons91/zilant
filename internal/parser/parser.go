// Package parser implements Zilant's pure-Go, hand-written recursive-descent /
// Pratt parser for the DragonRuby/mRuby language profile. It produces an
// authoritative lossless concrete syntax tree, an eager normalized semantic AST
// view sharing CST spans, deterministic syntax diagnostics, and syntactic
// query hooks (comments, requires, tokens/ranges).
package parser

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/encoding"
	"github.com/asimmons91/zilant/internal/lexer"
	"github.com/asimmons91/zilant/internal/syntax"
)

const (
	DefaultMaxInputBytes   = 16 << 20
	DefaultMaxNestingDepth = 256
	DefaultMaxTokens       = 1000000
	DefaultMaxDiagnostics  = 100
	DefaultMaxErrors       = 100
)

// Options configures one stateless Parse call. Zero values select documented
// defaults; all options are per-call and immutable during parsing.
type Options struct {
	Profile         syntax.Profile
	MaxInputBytes   int
	MaxNestingDepth int
	MaxTokens       int
	MaxDiagnostics  int
	MaxErrors       int
}

func (o Options) normalized() (Options, error) {
	limits := []struct {
		name string
		v    int
	}{
		{"MaxInputBytes", o.MaxInputBytes}, {"MaxNestingDepth", o.MaxNestingDepth},
		{"MaxTokens", o.MaxTokens}, {"MaxDiagnostics", o.MaxDiagnostics}, {"MaxErrors", o.MaxErrors},
	}
	for _, limit := range limits {
		if limit.v < 0 {
			return o, fmt.Errorf("parser: invalid %s (%d): must be >= 0", limit.name, limit.v)
		}
	}
	if o.MaxInputBytes == 0 {
		o.MaxInputBytes = DefaultMaxInputBytes
	}
	if o.MaxNestingDepth == 0 {
		o.MaxNestingDepth = DefaultMaxNestingDepth
	}
	if o.MaxTokens == 0 {
		o.MaxTokens = DefaultMaxTokens
	}
	if o.MaxDiagnostics == 0 {
		o.MaxDiagnostics = DefaultMaxDiagnostics
	}
	if o.MaxErrors == 0 {
		o.MaxErrors = DefaultMaxErrors
	}
	o.Profile = o.Profile.Clone()
	return o, nil
}

// RequireCall describes one syntactic require/require_relative call fact. No
// path, FileID, require-stack, extension, or reachability resolution is done.
type RequireCall struct {
	Callee        string      `json:"callee"`
	Receiver      string      `json:"receiver,omitempty"`
	HasReceiver   bool        `json:"hasReceiver,omitempty"`
	ArgCount      int         `json:"argCount"`
	FirstArgKind  string      `json:"firstArgKind"` // literal | dynamic | missing
	FirstArgValue string      `json:"firstArgValue,omitempty"`
	FirstArgSpan  syntax.Span `json:"firstArgSpan"`
	Span          syntax.Span `json:"span"`
}

// Result is the immutable owned parser result. Syntax/encoding/limit errors are
// diagnostics, not Go errors; Go errors are reserved for cancellation and
// invalid options/internal invariants.
type Result struct {
	Source       []byte
	SourceSHA256 string
	Tree         *syntax.Tree
	Program      *syntax.Program
	Tokens       []syntax.Token
	Diagnostics  []diag.Diagnostic
	Profile      syntax.Profile
	FullyParsed  bool
	CanFormat    bool

	limitExceeded bool
	lineIndex     *encoding.LineIndex
	requireCalls  []RequireCall
	attachments   []syntax.CommentAttachment
}

// Parse parses src under opts. It never reads configuration, engine, workspace,
// metadata, or filesystem state; callers inject the resolved language profile.
func Parse(ctx context.Context, src []byte, opts Options) (*Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	norm, err := opts.normalized()
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	owned := append([]byte(nil), src...)
	lineIdx := encoding.NewLineIndex(owned)

	lexRes := lexer.LexContext(ctx, owned, norm.Profile, lexer.Options{
		Context: ctx, MaxInputBytes: norm.MaxInputBytes,
		MaxTokens: norm.MaxTokens, MaxDiagnostics: norm.MaxDiagnostics,
	})
	if lexRes.Err != nil {
		return nil, lexRes.Err
	}
	if lexRes.LimitExceeded {
		// Input/token/diagnostic limits wrap the source/remainder in a minimal
		// raw-error-root while preserving lossless token coverage.
		return rawErrorResult(owned, lineIdx, norm.Profile, lexRes, nil), nil
	}
	for _, d := range lexRes.Diagnostics {
		if d.Code == "syntax/invalid-utf8" {
			// Minimal raw-error-root result: do not lex/parse invalid bytes.
			return rawErrorResult(owned, lineIdx, norm.Profile, lexRes, nil), nil
		}
	}

	p := &parser{
		ctx: ctx, src: owned, opts: norm, lineIdx: lineIdx,
		lexResult: lexRes, allTokens: append([]syntax.Token(nil), lexRes.Tokens...),
		diagKeys: map[string]bool{}, lastEnd: 0,
	}
	if err := p.initLexDiagnostics(); err != nil {
		return nil, err
	}
	p.buildSignificantTokens()
	astRoot := p.parseProgram()
	if p.canceled != nil {
		return nil, p.canceled
	}
	adjustNodeSpans(astRoot)
	p.ensureEOFToken()
	augmentLexicalErrorNodes(astRoot, p.allTokens)
	treeRoot := buildCST(astRoot, p.allTokens)
	if treeRoot == nil {
		treeRoot = &syntax.Node{Kind: syntax.NodeProgram, Span: syntax.Span{Start: 0, End: len(owned)}}
	}
	tree := &syntax.Tree{Root: treeRoot, Tokens: append([]syntax.Token(nil), p.allTokens...)}
	program := &syntax.Program{Root: astRoot}

	diags := append([]diag.Diagnostic(nil), p.diags...)
	diags = diag.Normalize(diags)
	hasErrorNode := astRoot.HasErrors()
	hasErrorDiag := false
	for _, d := range diags {
		if d.Severity == diag.SeverityError {
			hasErrorDiag = true
			break
		}
	}
	fully := !p.limit && !hasErrorNode && !hasErrorDiag && !lexRes.LimitExceeded && !p.unclosedEOF
	sum := sha256.Sum256(owned)
	res := &Result{
		Source: owned, SourceSHA256: hex.EncodeToString(sum[:]),
		Tree: tree, Program: program, Tokens: append([]syntax.Token(nil), p.allTokens...),
		Diagnostics: diags, Profile: norm.Profile.Clone(),
		FullyParsed: fully, CanFormat: fully, limitExceeded: p.limit || lexRes.LimitExceeded,
		lineIndex: lineIdx,
	}
	res.requireCalls = p.requireCalls
	sort.SliceStable(res.requireCalls, func(i, j int) bool {
		if res.requireCalls[i].Span.Start != res.requireCalls[j].Span.Start {
			return res.requireCalls[i].Span.Start < res.requireCalls[j].Span.Start
		}
		return res.requireCalls[i].Span.End < res.requireCalls[j].Span.End
	})
	res.attachments = computeAttachments(astRoot, tree.Comments(), owned)
	return res, nil
}

// adjustNodeSpans enforces parent-span containment for zero-width missing nodes
// and lexical-error recovery regions added at EOF or around skipped trivia.
func adjustNodeSpans(n *syntax.Node) syntax.Span {
	if n == nil {
		return syntax.Span{}
	}
	start, end := n.Span.Start, n.Span.End
	for _, c := range n.Children {
		cs := adjustNodeSpans(c)
		if cs.Start < start {
			start = cs.Start
		}
		if cs.End > end {
			end = cs.End
		}
	}
	if start < 0 {
		start = 0
	}
	n.Span = syntax.Span{Start: start, End: end}
	return n.Span
}

// augmentLexicalErrorNodes ensures lexical error tokens that were skipped as
// trivia (unterminated embdoc/heredoc bodies etc.) still appear as explicit
// AST error nodes, without overlapping existing error/unsupported/missing
// semantic regions.
func augmentLexicalErrorNodes(root *syntax.Node, tokens []syntax.Token) {
	if root == nil {
		return
	}
	for _, tok := range tokens {
		if tok.Kind == syntax.TokenEOF || tok.Flags&syntax.TokenFlagError == 0 {
			continue
		}
		if astCoversErrorSpan(root, tok.Span) {
			continue
		}
		node := &syntax.Node{Kind: syntax.NodeErrorNode, Span: tok.Span, Flags: syntax.NodeFlagError, Message: tok.Message}
		parent := deepestContainingNode(root, tok.Span)
		if parent == nil {
			parent = root
		}
		node.Field = "error"
		parent.AddChild(node)
	}
}

func spanContains(outer, inner syntax.Span) bool {
	if inner.Empty() {
		return outer.Start <= inner.Start && inner.Start <= outer.End
	}
	return outer.Start <= inner.Start && inner.End <= outer.End
}

func astCoversErrorSpan(n *syntax.Node, span syntax.Span) bool {
	if n == nil {
		return false
	}
	if n.Flags&(syntax.NodeFlagError|syntax.NodeFlagUnsupported|syntax.NodeFlagMissing) != 0 {
		if spanContains(n.Span, span) || spanContains(span, n.Span) {
			return true
		}
	}
	if n.Kind == syntax.NodeErrorNode && (spanContains(n.Span, span) || spanContains(span, n.Span)) {
		return true
	}
	for _, c := range n.Children {
		if astCoversErrorSpan(c, span) {
			return true
		}
	}
	return false
}

func deepestContainingNode(root *syntax.Node, span syntax.Span) *syntax.Node {
	var best *syntax.Node
	var walk func(*syntax.Node)
	walk = func(n *syntax.Node) {
		if n == nil {
			return
		}
		if n != root && spanContains(n.Span, span) {
			best = n
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(root)
	return best
}

func rawErrorResult(src []byte, lineIdx *encoding.LineIndex, profile syntax.Profile, lexRes lexer.Result, extra []diag.Diagnostic) *Result {
	tokens := append([]syntax.Token(nil), lexRes.Tokens...)
	// Guarantee EOF zero-width token representation.
	hasEOF := false
	for _, t := range tokens {
		if t.Kind == syntax.TokenEOF {
			hasEOF = true
			break
		}
	}
	if !hasEOF {
		tokens = append(tokens, syntax.Token{Kind: syntax.TokenEOF, Span: syntax.Span{Start: len(src), End: len(src)}})
	}
	span := syntax.Span{Start: 0, End: len(src)}
	errNode := &syntax.Node{Kind: syntax.NodeErrorNode, Span: span, Flags: syntax.NodeFlagError, Message: "raw error root"}
	root := &syntax.Node{Kind: syntax.NodeProgram, Span: span, Children: []*syntax.Node{errNode}}
	program := &syntax.Program{Root: root}
	cst := buildCST(root, tokens)
	var ds []diag.Diagnostic
	for _, d := range lexRes.Diagnostics {
		ds = append(ds, lexerDiag(lineIdx, d))
	}
	ds = append(ds, extra...)
	ds = diag.Normalize(ds)
	sum := sha256.Sum256(src)
	return &Result{
		Source: append([]byte(nil), src...), SourceSHA256: hex.EncodeToString(sum[:]),
		Tree: &syntax.Tree{Root: cst, Tokens: tokens}, Program: program, Tokens: tokens,
		Diagnostics: ds, Profile: profile.Clone(), FullyParsed: false, CanFormat: false,
		limitExceeded: lexRes.LimitExceeded, lineIndex: lineIdx,
	}
}

// ProfileID returns the selected language profile ID.
func (r *Result) ProfileID() string {
	if r == nil {
		return ""
	}
	return r.Profile.ID
}

// ProfileVersion returns the selected release version.
func (r *Result) ProfileVersion() string {
	if r == nil {
		return ""
	}
	return r.Profile.ReleaseVersion
}

// ProfileConfidence returns the normalized exact/fallback confidence label.
func (r *Result) ProfileConfidence() string {
	if r == nil {
		return ""
	}
	return r.Profile.ConfidenceString()
}

// VersionSensitive reports whether profile-specific diagnostics were enabled.
func (r *Result) VersionSensitive() bool {
	return r != nil && r.Profile.VersionSensitive
}

// LimitExceeded reports whether a parser/lexer resource limit was reached.
func (r *Result) LimitExceeded() bool { return r != nil && r.limitExceeded }

// Range converts a half-open byte span into the shared diag.Range using the
// result's BOM/CRLF/tab-aware line index.
func (r *Result) Range(span syntax.Span) diag.Range {
	if r == nil || r.lineIndex == nil {
		return diag.Range{}
	}
	return r.lineIndex.Range(span.Start, span.End)
}

// Comments returns ordered raw comment views (lexical classification only).
func (r *Result) Comments() []syntax.Comment {
	if r == nil || r.Tree == nil {
		return nil
	}
	return r.Tree.Comments()
}

// CommentAttachments returns derived leading/trailing/dangling metadata for
// every raw comment without moving or duplicating source tokens.
func (r *Result) CommentAttachments() []syntax.CommentAttachment {
	if r == nil {
		return nil
	}
	return append([]syntax.CommentAttachment(nil), r.attachments...)
}

// LeadingComments returns comments derived as leading for the node span.
func (r *Result) LeadingComments(nodeSpan syntax.Span) []syntax.Comment {
	return r.filterAttachments("leading", nodeSpan)
}

// TrailingComments returns comments derived as trailing for the node span.
func (r *Result) TrailingComments(nodeSpan syntax.Span) []syntax.Comment {
	return r.filterAttachments("trailing", nodeSpan)
}

// DanglingComments returns dangling comments (no following semantic node).
func (r *Result) DanglingComments() []syntax.Comment {
	return r.filterAttachments("dangling", syntax.Span{})
}

func (r *Result) filterAttachments(kind string, nodeSpan syntax.Span) []syntax.Comment {
	if r == nil {
		return nil
	}
	var out []syntax.Comment
	for _, a := range r.attachments {
		if a.Kind != kind {
			continue
		}
		if kind != "dangling" && (a.NodeSpan == nil || *a.NodeSpan != nodeSpan) {
			continue
		}
		out = append(out, a.Comment)
	}
	return out
}

// TokenAt returns the token covering offset (or nearest EOF/start token).
func (r *Result) TokenAt(offset int) *syntax.Token {
	if r == nil || len(r.Tokens) == 0 {
		return nil
	}
	if offset < 0 {
		offset = 0
	}
	for i := range r.Tokens {
		if r.Tokens[i].Span.Contains(offset) {
			return &r.Tokens[i]
		}
	}
	if offset >= r.Tokens[len(r.Tokens)-1].Span.End {
		return &r.Tokens[len(r.Tokens)-1]
	}
	return &r.Tokens[0]
}

// NodeAt returns the deepest normalized AST node covering offset (or root for
// offsets at EOF).
func (r *Result) NodeAt(offset int) *syntax.Node {
	if r == nil || r.Program == nil {
		return nil
	}
	return syntax.DeepestNodeAt(r.Program.Root, offset)
}

// RequireCalls returns syntactic require/require_relative call facts in source
// order. No load-graph/path resolution is performed.
func (r *Result) RequireCalls() []RequireCall {
	if r == nil {
		return nil
	}
	return append([]RequireCall(nil), r.requireCalls...)
}

// SignificantTokens returns non-trivia tokens excluding newline separators and
// the EOF marker.
func (r *Result) SignificantTokens() []syntax.Token {
	if r == nil {
		return nil
	}
	var out []syntax.Token
	for _, t := range r.Tokens {
		if t.Kind == syntax.TokenEOF || t.Kind == syntax.TokenNewline {
			continue
		}
		if t.Flags&syntax.TokenFlagTrivia != 0 {
			continue
		}
		out = append(out, t)
	}
	return out
}

// SerializeJSON emits the generated deterministic versioned pretty/compact
// JSON snapshot (tree, program, tokens, diagnostics).
func (r *Result) SerializeJSON(pretty bool) ([]byte, error) {
	if r == nil {
		return nil, errors.New("parser: nil result")
	}
	var treeRoot *syntax.Node
	if r.Tree != nil {
		treeRoot = r.Tree.Root
	}
	var progRoot *syntax.Node
	if r.Program != nil {
		progRoot = r.Program.Root
	}
	fully := r.FullyParsed
	return syntax.SerializeResult(r.Profile, treeRoot, progRoot, r.Tokens, r.Diagnostics, &fully, r.SourceSHA256, pretty, syntax.DefaultSnapshotOptions())
}

// SerializeJSONOptions emits a selected deterministic snapshot view.
func (r *Result) SerializeJSONOptions(pretty bool, opts syntax.SnapshotOptions) ([]byte, error) {
	if r == nil {
		return nil, errors.New("parser: nil result")
	}
	var treeRoot, progRoot *syntax.Node
	if r.Tree != nil {
		treeRoot = r.Tree.Root
	}
	if r.Program != nil {
		progRoot = r.Program.Root
	}
	fully := r.FullyParsed
	return syntax.SerializeResult(r.Profile, treeRoot, progRoot, r.Tokens, r.Diagnostics, &fully, r.SourceSHA256, pretty, opts)
}

// --- parser core ---

type parser struct {
	ctx       context.Context
	src       []byte
	opts      Options
	lineIdx   *encoding.LineIndex
	lexResult lexer.Result
	allTokens []syntax.Token

	sig     []syntax.Token
	pos     int
	lastEnd int
	eofTok  syntax.Token

	diags       []diag.Diagnostic
	diagKeys    map[string]bool
	errorCount  int
	limitDiag   bool
	limit       bool
	stopped     bool
	unclosedEOF bool
	canceled    error
	depth       int
	groupDepth  int
	blockDepth  int

	suppressStart int
	suppressEnd   int

	requireCalls []RequireCall
}

func (p *parser) initLexDiagnostics() error {
	for _, d := range p.lexResult.Diagnostics {
		dg := lexerDiag(p.lineIdx, d)
		if d.Code == "syntax/limit-exceeded" {
			p.limit = true
			p.limitDiag = true
		}
		p.appendDiag(dg)
	}
	if p.lexResult.LimitExceeded {
		p.limit = true
	}
	return nil
}

func lexerDiag(idx *encoding.LineIndex, d lexer.Diagnostic) diag.Diagnostic {
	sev := diag.SeverityError
	if d.Severity == "warning" {
		sev = diag.SeverityWarning
	}
	return diag.Diagnostic{
		Range: idx.Range(d.Span.Start, d.Span.End), Severity: sev,
		Code: d.Code, Message: d.Message, Provider: "syntax",
	}
}

func (p *parser) buildSignificantTokens() {
	for _, t := range p.allTokens {
		if t.Kind == syntax.TokenEOF {
			p.eofTok = t
			continue
		}
		if t.Flags&syntax.TokenFlagTrivia != 0 && t.Kind != syntax.TokenNewline {
			continue
		}
		p.sig = append(p.sig, t)
	}
	if p.eofTok.Kind == "" {
		p.eofTok = syntax.Token{Kind: syntax.TokenEOF, Span: syntax.Span{Start: len(p.src), End: len(p.src)}}
	}
}

func (p *parser) ensureEOFToken() {
	for _, t := range p.allTokens {
		if t.Kind == syntax.TokenEOF {
			return
		}
	}
	p.allTokens = append(p.allTokens, syntax.Token{Kind: syntax.TokenEOF, Span: syntax.Span{Start: len(p.src), End: len(p.src)}})
}

func (p *parser) cur() syntax.Token {
	if p.pos < len(p.sig) {
		return p.sig[p.pos]
	}
	return p.eofTok
}

func (p *parser) peek(n int) syntax.Token {
	i := p.pos + n
	if i >= 0 && i < len(p.sig) {
		return p.sig[i]
	}
	return p.eofTok
}

func (p *parser) atEOF() bool { return p.pos >= len(p.sig) || p.cur().Kind == syntax.TokenEOF }

func (p *parser) advance() syntax.Token {
	tok := p.cur()
	if p.pos < len(p.sig) {
		p.pos++
		if tok.Span.End > p.lastEnd {
			p.lastEnd = tok.Span.End
		}
	}
	return tok
}

func (p *parser) atKind(k syntax.TokenKind) bool { return p.cur().Kind == k }

func (p *parser) atOp(op string) bool {
	t := p.cur()
	return (t.Kind == syntax.TokenOperator || t.Kind == syntax.TokenError) && t.Lexeme == op
}

func (p *parser) atKw(kw string) bool {
	t := p.cur()
	return t.Kind == syntax.TokenKeyword && t.Lexeme == kw
}

func (p *parser) matchOp(op string) bool {
	if p.atOp(op) {
		p.advance()
		return true
	}
	return false
}

func (p *parser) matchKw(kw string) bool {
	if p.atKw(kw) {
		p.advance()
		return true
	}
	return false
}

func (p *parser) skipNewlines() {
	for p.cur().Kind == syntax.TokenNewline {
		p.advance()
	}
}

func (p *parser) skipGroupNewlines() {
	if p.groupDepth > 0 {
		p.skipNewlines()
	}
}

func (p *parser) skipSeparators() {
	for p.cur().Kind == syntax.TokenNewline || p.atOp(";") {
		p.advance()
	}
}

func (p *parser) spanFrom(start int) syntax.Span {
	end := p.lastEnd
	if end < start {
		end = start
	}
	if end > len(p.src) {
		end = len(p.src)
	}
	if start < 0 {
		start = 0
	}
	if start > end {
		start = end
	}
	return syntax.Span{Start: start, End: end}
}

func (p *parser) pointSpan() syntax.Span {
	off := p.cur().Span.Start
	if off > len(p.src) {
		off = len(p.src)
	}
	return syntax.Span{Start: off, End: off}
}

func (p *parser) checkCanceled() bool {
	if p.canceled != nil {
		return true
	}
	if err := p.ctx.Err(); err != nil {
		p.canceled = err
		return true
	}
	return false
}

func (p *parser) enterDepth() bool {
	if p.depth >= p.opts.MaxNestingDepth {
		p.triggerLimit(p.pointSpan(), "maximum nesting depth exceeded")
		return false
	}
	p.depth++
	return true
}

func (p *parser) leaveDepth() { p.depth-- }

// addDiag appends a catalog syntax diagnostic, respecting error/diagnostic
// bounds, deduplication, and recovery-region cascade suppression.
func (p *parser) addDiag(code string, span syntax.Span, msg string) {
	if p.canceled != nil {
		return
	}
	if code == "syntax/limit-exceeded" {
		p.emitLimit(span, msg)
		return
	}
	if p.limit || p.stopped {
		return
	}
	if p.suppressEnd > p.suppressStart {
		if span.Start >= p.suppressStart && span.Start < p.suppressEnd {
			return
		}
		if p.suppressEnd == len(p.src) && span.Start >= p.suppressStart {
			return
		}
	}
	spec, ok := syntax.DiagnosticSpecs[code]
	if !ok {
		code = "syntax/unexpected-token"
		spec = syntax.DiagnosticSpecs[code]
	}
	sev := diag.SeverityError
	if spec.DefaultSeverity == string(diag.SeverityWarning) {
		sev = diag.SeverityWarning
	}
	if code == "syntax/expected-token" {
		for _, d := range p.diags {
			if d.Code == code && d.Range.StartOffset == span.Start && d.Range.EndOffset == span.End {
				return
			}
		}
	}
	exact := diag.Diagnostic{
		Range: p.lineIdx.Range(span.Start, span.End), Severity: sev, Code: code,
		Message: msg, Provider: "syntax",
	}
	key := diagKey(exact)
	if p.diagKeys[key] {
		return
	}
	if sev == diag.SeverityError && p.errorCount+1 >= p.opts.MaxErrors {
		p.emitLimit(span, "maximum error count exceeded")
		return
	}
	// Reserve one slot for an explicit limit diagnostic.
	if len(p.diags)+1 >= p.opts.MaxDiagnostics {
		p.emitLimit(span, "maximum diagnostic count exceeded")
		return
	}
	p.appendDiag(exact)
	if sev == diag.SeverityError {
		p.errorCount++
	}
}

func (p *parser) appendDiag(d diag.Diagnostic) {
	key := diagKey(d)
	if p.diagKeys[key] {
		return
	}
	p.diagKeys[key] = true
	p.diags = append(p.diags, d)
}

func diagKey(d diag.Diagnostic) string {
	return fmt.Sprintf("%d:%d:%d:%d:%s:%s:%s", d.Range.StartOffset, d.Range.EndOffset, d.Range.Start.Line, d.Range.Start.Column, d.Code, d.Severity, d.Message)
}

func (p *parser) emitLimit(span syntax.Span, msg string) {
	if p.limitDiag {
		p.limit = true
		p.stopped = true
		return
	}
	if len(p.diags) >= p.opts.MaxDiagnostics {
		// Reserve a slot for the explicit limit diagnostic.
		if p.opts.MaxDiagnostics > 1 {
			p.diags = p.diags[:p.opts.MaxDiagnostics-1]
		} else {
			p.diags = p.diags[:0]
		}
		// Rebuild key set to stay consistent after truncation.
		p.diagKeys = map[string]bool{}
		for _, d := range p.diags {
			p.diagKeys[diagKey(d)] = true
		}
	}
	spec := syntax.DiagnosticSpecs["syntax/limit-exceeded"]
	d := diag.Diagnostic{
		Range: p.lineIdx.Range(span.Start, span.End), Severity: diag.SeverityError,
		Code: "syntax/limit-exceeded", Message: msg, Provider: "syntax",
	}
	_ = spec
	p.appendDiag(d)
	p.limit = true
	p.limitDiag = true
	p.stopped = true
}

func (p *parser) triggerLimit(span syntax.Span, msg string) {
	p.emitLimit(span, msg)
}

// hasDiagCovering reports whether an existing diagnostic overlaps span (used
// to avoid cascading generic errors for lexical errors/targeted constructs).
func (p *parser) hasDiagCovering(span syntax.Span) bool {
	for _, d := range p.diags {
		ds, de := d.Range.StartOffset, d.Range.EndOffset
		if de < ds {
			de = ds
		}
		if span.Start < de && span.End > ds {
			return true
		}
		if span.Start == span.End && ds <= span.Start && span.Start <= de {
			return true
		}
	}
	return false
}

func (p *parser) errorNode(span syntax.Span, msg string) *syntax.Node {
	return &syntax.Node{Kind: syntax.NodeErrorNode, Span: span, Flags: syntax.NodeFlagError, Message: msg}
}

func (p *parser) missingNode(span syntax.Span, msg string) *syntax.Node {
	return &syntax.Node{Kind: syntax.NodeMissingToken, Span: span, Flags: syntax.NodeFlagMissing | syntax.NodeFlagSynthetic, Message: msg}
}

func (p *parser) expectedToken(what string) *syntax.Node {
	span := p.pointSpan()
	p.addDiag("syntax/expected-token", span, "expected "+what)
	return p.missingNode(span, "expected "+what)
}

func (p *parser) expectOp(op, what string) *syntax.Node {
	if p.atOp(op) {
		p.advance()
		return nil
	}
	return p.expectedToken(what)
}

func (p *parser) expectKw(kw string) *syntax.Node {
	if p.atKw(kw) {
		p.advance()
		return nil
	}
	if p.atEOF() {
		p.unclosedEOF = true
	}
	return p.expectedToken(kw)
}

func (p *parser) expectKind(k syntax.TokenKind, what string) *syntax.Node {
	if p.cur().Kind == k {
		p.advance()
		return nil
	}
	return p.expectedToken(what)
}

// recoverStatement consumes tokens until a statement boundary / construct
// terminator, wrapping them in a single error node and recording one
// unexpected-token diagnostic at the start of the recovered region.
func (p *parser) recoverStatement(startTok syntax.Token, msg string) *syntax.Node {
	start := startTok.Span.Start
	if !p.hasDiagCovering(startTok.Span) {
		p.addDiag("syntax/unexpected-token", startTok.Span, msg)
	}
	// Consume at least the offending token to guarantee progress.
	if !p.atEOF() {
		p.advance()
	}
	for !p.atEOF() && !p.isRecoveryBoundary() {
		t := p.advance()
		if sid := syntax.TokenFlagError; t.Flags&sid != 0 {
			// Keep consuming through lexical error regions.
		}
	}
	span := p.spanFrom(start)
	p.suppressStart, p.suppressEnd = span.Start, span.End
	return p.errorNode(span, msg)
}

func (p *parser) isRecoveryBoundary() bool {
	t := p.cur()
	if t.Kind == syntax.TokenNewline || (t.Kind == syntax.TokenOperator && t.Lexeme == ";") {
		return true
	}
	if t.Kind == syntax.TokenKeyword {
		switch t.Lexeme {
		case "end", "else", "elsif", "when", "rescue", "ensure":
			return true
		}
	}
	return false
}

func (p *parser) isStopKeyword() bool {
	t := p.cur()
	if t.Kind != syntax.TokenKeyword {
		return false
	}
	switch t.Lexeme {
	case "end", "else", "elsif", "when", "rescue", "ensure":
		return true
	}
	return false
}

func (p *parser) atStatementBoundary() bool {
	return p.atEOF() || p.cur().Kind == syntax.TokenNewline || p.atOp(";") || p.atOp("}") || p.atOp(")") || p.atOp("]") || p.isStopKeyword()
}

// --- lossless CST construction ---

func buildCST(ast *syntax.Node, tokens []syntax.Token) *syntax.Node {
	if ast == nil {
		return nil
	}
	// Exclude EOF from recursive partition so it always appears at root end.
	eofIdx := -1
	nonEOF := make([]syntax.Token, 0, len(tokens))
	for _, t := range tokens {
		if t.Kind == syntax.TokenEOF {
			if eofIdx < 0 {
				eofIdx = len(nonEOF)
			}
			continue
		}
		nonEOF = append(nonEOF, t)
	}
	root := buildCSTNode(ast, nonEOF)
	if eofIdx >= 0 {
		var eofTok *syntax.Token
		for i := range tokens {
			if tokens[i].Kind == syntax.TokenEOF {
				t := tokens[i]
				eofTok = &t
				break
			}
		}
		leaf := &syntax.Node{Kind: syntax.NodeToken, Span: eofTok.Span, Token: eofTok}
		root.AddChild(leaf)
	}
	return root
}

func buildCSTNode(ast *syntax.Node, tokens []syntax.Token) *syntax.Node {
	cst := &syntax.Node{
		Kind: ast.Kind, Span: ast.Span, Flags: ast.Flags, Field: ast.Field,
		Message: ast.Message, Extra: ast.Extra,
	}
	children := append([]*syntax.Node(nil), ast.Children...)
	sort.SliceStable(children, func(i, j int) bool {
		a, b := children[i], children[j]
		if a.Span.Start != b.Span.Start {
			return a.Span.Start < b.Span.Start
		}
		if a.Span.End != b.Span.End {
			return a.Span.End < b.Span.End
		}
		return a.Field < b.Field
	})
	// Select all tokens whose spans are inside ast.Span (for zero-width EOF
	// excluded above; missing nodes have no tokens).
	lo := sort.Search(len(tokens), func(i int) bool { return tokens[i].Span.Start >= ast.Span.Start })
	hi := lo
	for hi < len(tokens) {
		t := tokens[hi]
		if t.Span.Start > ast.Span.End || t.Span.End > ast.Span.End {
			break
		}
		if t.Span.Start == ast.Span.End && t.Span.End > t.Span.Start {
			break
		}
		hi++
	}
	// Also include tokens that start before ast.Span.Start but end inside? Not
	// expected for well-formed AST spans; trivia at boundaries belongs to parent.
	_ = lo
	type item struct {
		start int
		end   int
		order int
		node  *syntax.Node
	}
	var items []item
	// Partition tokens among direct semantic children.
	ti := lo
	for _, child := range children {
		// Missing/zero-width synthetic nodes have no tokens; insert at position.
		if child.Token == nil && child.Span.Empty() && len(child.Children) == 0 {
			items = append(items, item{start: child.Span.Start, end: child.Span.End, order: len(items), node: copySemanticNode(child)})
			continue
		}
		// Tokens strictly before child span belong to this node.
		for ti < hi && tokens[ti].Span.Start < child.Span.Start {
			items = append(items, item{start: tokens[ti].Span.Start, end: tokens[ti].Span.End, order: len(items), node: tokenLeaf(tokens[ti])})
			ti++
		}
		// Tokens inside child span (including zero-width at child start).
		cj := ti
		for cj < hi {
			t := tokens[cj]
			if t.Span.Start >= child.Span.Start && t.Span.End <= child.Span.End && t.Span.Start < child.Span.End {
				cj++
				continue
			}
			if t.Span.Empty() && t.Span.Start >= child.Span.Start && t.Span.Start <= child.Span.End {
				cj++
				continue
			}
			break
		}
		// Tokens ending exactly at child start were handled above only when
		// Start < child.Start; a zero-width token at boundary stays here.
		childTokens := tokens[ti:cj]
		childCST := buildCSTFromSlice(child, childTokens)
		items = append(items, item{start: child.Span.Start, end: child.Span.End, order: len(items), node: childCST})
		ti = cj
	}
	for ti < hi {
		items = append(items, item{start: tokens[ti].Span.Start, end: tokens[ti].Span.End, order: len(items), node: tokenLeaf(tokens[ti])})
		ti++
	}
	// Ensure items are in source order; stable order keeps missing nodes
	// relative to adjacent tokens.
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].start != items[j].start {
			return items[i].start < items[j].start
		}
		if items[i].end != items[j].end {
			return items[i].end < items[j].end
		}
		return items[i].order < items[j].order
	})
	for _, it := range items {
		cst.AddChild(it.node)
	}
	return cst
}

func buildCSTFromSlice(ast *syntax.Node, tokens []syntax.Token) *syntax.Node {
	// Build a sub-CST restricted to the tokens within this child span by
	// reusing the main algorithm; token spans are absolute so start at zero.
	return buildCSTNodeRecursive(ast, tokens)
}

func buildCSTNodeRecursive(ast *syntax.Node, tokens []syntax.Token) *syntax.Node {
	// The recursive builder computes lo by searching the provided slice using
	// absolute offsets, which works directly for sorted sub-slices.
	return buildCSTNode(ast, tokens)
}

func copySemanticNode(n *syntax.Node) *syntax.Node {
	if n == nil {
		return nil
	}
	cp := &syntax.Node{Kind: n.Kind, Span: n.Span, Flags: n.Flags, Field: n.Field, Message: n.Message, Extra: n.Extra, Token: n.Token}
	for _, c := range n.Children {
		cp.AddChild(copySemanticNode(c))
	}
	return cp
}

func tokenLeaf(tok syntax.Token) *syntax.Node {
	t := tok
	kind := syntax.NodeToken
	if t.Flags&syntax.TokenFlagComment != 0 {
		kind = syntax.NodeComment
	} else if t.Flags&syntax.TokenFlagTrivia != 0 {
		kind = syntax.NodeTrivia
	}
	if t.Flags&syntax.TokenFlagError != 0 || t.Kind == syntax.TokenError || t.Kind == syntax.TokenInvalidLiteral {
		kind = syntax.NodeErrorNode
	}
	return &syntax.Node{Kind: kind, Span: t.Span, Token: &t}
}

func computeAttachments(root *syntax.Node, comments []syntax.Comment, src []byte) []syntax.CommentAttachment {
	if len(comments) == 0 {
		return nil
	}
	var stmts []syntax.StatementInfo
	collectStatements(root, &stmts)
	sort.SliceStable(stmts, func(i, j int) bool {
		if stmts[i].Span.Start != stmts[j].Span.Start {
			return stmts[i].Span.Start < stmts[j].Span.Start
		}
		return stmts[i].Span.End < stmts[j].Span.End
	})
	out := make([]syntax.CommentAttachment, 0, len(comments))
	for _, c := range comments {
		att := syntax.CommentAttachment{Comment: c}
		var prev, next *syntax.StatementInfo
		for i := range stmts {
			s := &stmts[i]
			if s.Span.End <= c.Span.Start {
				if prev == nil || s.Span.End > prev.Span.End {
					prev = s
				}
			}
			if s.Span.Start >= c.Span.End {
				if next == nil || s.Span.Start < next.Span.Start {
					next = s
				}
			}
		}
		switch {
		case prev != nil && next != nil && c.Span.Start >= prev.Span.End && c.Span.End <= next.Span.Start:
			if noNewlineBetween(src, prev.Span.End, c.Span.Start) {
				sp := prev.Span
				att.Kind = "trailing"
				att.NodeKind = string(prev.Kind)
				att.NodeSpan = &sp
				att.NodeField = prev.Field
			} else {
				sp := next.Span
				att.Kind = "leading"
				att.NodeKind = string(next.Kind)
				att.NodeSpan = &sp
				att.NodeField = next.Field
			}
		case prev != nil && noNewlineBetween(src, prev.Span.End, c.Span.Start):
			sp := prev.Span
			att.Kind = "trailing"
			att.NodeKind = string(prev.Kind)
			att.NodeSpan = &sp
			att.NodeField = prev.Field
		case next != nil:
			sp := next.Span
			att.Kind = "leading"
			att.NodeKind = string(next.Kind)
			att.NodeSpan = &sp
			att.NodeField = next.Field
		default:
			att.Kind = "dangling"
		}
		out = append(out, att)
	}
	return out
}

func noNewlineBetween(src []byte, start, end int) bool {
	if start < 0 {
		start = 0
	}
	if end > len(src) {
		end = len(src)
	}
	for i := start; i < end; i++ {
		if src[i] == '\n' || src[i] == '\r' {
			return false
		}
	}
	return true
}

// StatementInfo is exported minimally for tests and attachment consumers.
type StatementInfo = syntax.StatementInfo

func collectStatements(n *syntax.Node, out *[]syntax.StatementInfo) {
	if n == nil {
		return
	}
	if n.Kind == syntax.NodeStatement {
		*out = append(*out, syntax.StatementInfo{Span: n.Span, Kind: n.Kind, Field: n.Field})
		// Continue into nested bodies so comments inside blocks can attach to
		// nested statements too.
	}
	for _, c := range n.Children {
		collectStatements(c, out)
	}
}

// CheckSpanInvariants validates deterministic AST/CST span containment and
// non-overlapping sibling spans (zero-width synthetic missing nodes may sit at
// boundaries inside a later error node).
func CheckSpanInvariants(root *syntax.Node) error {
	return checkSpanInvariants(root, nil)
}

func checkSpanInvariants(n, parent *syntax.Node) error {
	if n == nil {
		return nil
	}
	if parent != nil && (n.Span.Start < parent.Span.Start || n.Span.End > parent.Span.End) {
		return fmt.Errorf("span %v for %s escapes parent %s span %v", n.Span, n.Kind, parent.Kind, parent.Span)
	}
	var prev *syntax.Node
	for _, c := range n.Children {
		if c == nil {
			continue
		}
		if err := checkSpanInvariants(c, n); err != nil {
			return err
		}
		if prev != nil && !c.Span.Empty() && !prev.Span.Empty() && c.Span.Start < prev.Span.End && prev.Span.Start < c.Span.End {
			return fmt.Errorf("overlapping sibling spans %s%v and %s%v under %s", prev.Kind, prev.Span, c.Kind, c.Span, n.Kind)
		}
		prev = c
	}
	return nil
}

// CheckCSTTokens verifies that the CST contains every lexer token leaf exactly
// once in source order (synthetic missing nodes carry no token and are ignored).
func CheckCSTTokens(root *syntax.Node, tokens []syntax.Token) error {
	var leaves []syntax.Token
	var walk func(*syntax.Node)
	walk = func(n *syntax.Node) {
		if n == nil {
			return
		}
		if n.Token != nil {
			leaves = append(leaves, *n.Token)
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(root)
	if len(leaves) != len(tokens) {
		return fmt.Errorf("CST token leaves=%d want %d", len(leaves), len(tokens))
	}
	for i := range tokens {
		a, b := leaves[i], tokens[i]
		if a.Kind != b.Kind || a.Span != b.Span || a.Lexeme != b.Lexeme {
			return fmt.Errorf("CST token leaf[%d] = %s%v %q want %s%v %q", i, a.Kind, a.Span, a.Lexeme, b.Kind, b.Span, b.Lexeme)
		}
	}
	return nil
}
