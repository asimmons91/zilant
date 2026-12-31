// Package rbsparser implements Zilant's pure-Go RBS 4.4.1 parser and fragment
// parser. It produces lossless tokens/CST, normalized semantic AST nodes, typed
// RBS declaration/type models, deterministic rbs/* diagnostics, and bounded
// recovery/shared positions.
package rbsparser

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/encoding"
	"github.com/asimmons91/zilant/internal/rbssyntax"
)

const (
	DefaultMaxInputBytes   = 16 << 20
	DefaultMaxNestingDepth = 256
	DefaultMaxTokens       = 1000000
	DefaultMaxDiagnostics  = 100
	DefaultMaxErrors       = 100
)

// TypeContext controls contextual base-type validation for fragment types.
// Nil uses the pinned default for the selected parse mode.
type TypeContext struct {
	VoidAllowed     bool
	SelfAllowed     bool
	ClassishAllowed bool
}

// Options configures one stateless parse call; zero values select defaults.
type Options struct {
	Path string
	// ParentSource and BaseOffset map fragment spans/ranges into an enclosing
	// source file (used by inline RBS extraction).
	ParentSource    []byte
	BaseOffset      int
	MaxInputBytes   int
	MaxNestingDepth int
	MaxTokens       int
	MaxDiagnostics  int
	MaxErrors       int
	TypeContext     *TypeContext
	TypeArgsContext *TypeContext
}

func (o Options) normalized() (Options, error) {
	for _, lim := range []struct {
		name string
		v    int
	}{
		{"MaxInputBytes", o.MaxInputBytes}, {"MaxNestingDepth", o.MaxNestingDepth},
		{"MaxTokens", o.MaxTokens}, {"MaxDiagnostics", o.MaxDiagnostics}, {"MaxErrors", o.MaxErrors},
	} {
		if lim.v < 0 {
			return o, fmt.Errorf("rbsparser: invalid %s (%d): must be >= 0", lim.name, lim.v)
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
	if o.BaseOffset < 0 {
		o.BaseOffset = 0
	}
	o.ParentSource = append([]byte(nil), o.ParentSource...)
	return o, nil
}

type parseMode int

const (
	modeFile parseMode = iota
	modeType
	modeMethodType
	modeDeclarations
	modeTypeParams
	modeMethodTypeParams
	modeUseClauses
	modeMethodTypes
)

// Result is the immutable owned RBS parser result. Errors are diagnostics; Go
// errors are reserved for cancellation, invalid options, and internal faults.
type Result struct {
	Source          []byte
	SourceSHA256    string
	Tree            *rbssyntax.Tree
	Program         *rbssyntax.Program
	Tokens          []rbssyntax.Token
	Diagnostics     []diag.Diagnostic
	FullyParsed     bool
	CanFormat       bool
	File            *rbssyntax.File
	Declarations    []*rbssyntax.Declaration
	Type            *rbssyntax.Type
	MethodType      *rbssyntax.MethodType
	MethodTypes     []*rbssyntax.MethodType
	OverloadInherit bool
	TypeParams      []rbssyntax.TypeParam

	limitExceeded bool
	lineIndex     *encoding.LineIndex
}

func (r *Result) LimitExceeded() bool { return r != nil && r.limitExceeded }

func (r *Result) Range(span rbssyntax.Span) diag.Range {
	if r == nil || r.lineIndex == nil {
		return diag.Range{}
	}
	return r.lineIndex.Range(span.Start, span.End)
}

func (r *Result) TokenAt(offset int) *rbssyntax.Token {
	if r == nil {
		return nil
	}
	for i := range r.Tokens {
		if r.Tokens[i].Span.Contains(offset) {
			t := r.Tokens[i]
			return &t
		}
	}
	return nil
}

// NodeAt returns the deepest normalized AST node containing offset, or the
// deepest lossless CST node when no semantic node matches.
func (r *Result) NodeAt(offset int) *rbssyntax.Node {
	if r == nil {
		return nil
	}
	var find func(n *rbssyntax.Node) *rbssyntax.Node
	find = func(n *rbssyntax.Node) *rbssyntax.Node {
		if n == nil {
			return nil
		}
		if n.Span.Empty() {
			if offset != n.Span.Start {
				return nil
			}
		} else if offset < n.Span.Start || offset >= n.Span.End {
			return nil
		}
		for _, c := range n.Children {
			if got := find(c); got != nil {
				return got
			}
		}
		return n
	}
	if r.Program != nil && r.Program.Root != nil {
		for _, c := range r.Program.Root.Children {
			if got := find(c); got != nil {
				return got
			}
		}
	}
	if r.Tree != nil {
		if got := find(r.Tree.Root); got != nil {
			return got
		}
	}
	if r.Program != nil {
		return find(r.Program.Root)
	}
	return nil
}

func (r *Result) Comments() []rbssyntax.Comment {
	if r == nil || r.Tree == nil {
		return nil
	}
	return r.Tree.Comments()
}

func (r *Result) SerializeJSON(pretty bool) ([]byte, error) {
	return r.SerializeJSONOptions(pretty, rbssyntax.DefaultSnapshotOptions())
}

func (r *Result) SerializeJSONOptions(pretty bool, opts rbssyntax.SnapshotOptions) ([]byte, error) {
	if r == nil {
		return nil, fmt.Errorf("rbsparser: nil result")
	}
	fully := r.FullyParsed
	var treeRoot, progRoot *rbssyntax.Node
	if r.Tree != nil {
		treeRoot = r.Tree.Root
	}
	if r.Program != nil {
		progRoot = r.Program.Root
	}
	canFormat := r.CanFormat
	meta := rbssyntax.SerializeMeta{
		SourceSHA256: r.SourceSHA256, FullyParsed: &fully, CanFormat: &canFormat,
		LimitExceeded: r.limitExceeded, File: r.File, Declarations: r.Declarations,
		Type: r.Type, MethodType: r.MethodType, MethodTypes: r.MethodTypes,
		OverloadInherit: r.OverloadInherit, TypeParams: r.TypeParams,
	}
	return rbssyntax.SerializeResult(meta, treeRoot, progRoot, r.Tokens, r.Diagnostics, pretty, opts)
}

// Parse parses a full RBS signature file.
func Parse(ctx context.Context, src []byte, opts Options) (*Result, error) {
	return parseWithMode(ctx, src, opts, modeFile)
}

// ParseType parses a single RBS type expression fragment.
func ParseType(ctx context.Context, src []byte, opts Options) (*Result, error) {
	return parseWithMode(ctx, src, opts, modeType)
}

// ParseMethodType parses a single RBS method type fragment.
func ParseMethodType(ctx context.Context, src []byte, opts Options) (*Result, error) {
	return parseWithMode(ctx, src, opts, modeMethodType)
}

// ParseMethodTypes parses an RBS method type list fragment supporting overloads
// separated by `|` and overload inheritance `...`.
func ParseMethodTypes(ctx context.Context, src []byte, opts Options) (*Result, error) {
	return parseWithMode(ctx, src, opts, modeMethodTypes)
}

// ParseDeclarations parses an RBS declaration/use-directive fragment (e.g.
// embedded @rbs! content).
func ParseDeclarations(ctx context.Context, src []byte, opts Options) (*Result, error) {
	return parseWithMode(ctx, src, opts, modeDeclarations)
}

// ParseTypeParams parses a generic type-parameter list fragment (with or
// without enclosing brackets).
func ParseTypeParams(ctx context.Context, src []byte, opts Options) (*Result, error) {
	return parseWithMode(ctx, src, opts, modeTypeParams)
}

// ParseMethodTypeParams parses a method type-parameter list fragment.
func ParseMethodTypeParams(ctx context.Context, src []byte, opts Options) (*Result, error) {
	return parseWithMode(ctx, src, opts, modeMethodTypeParams)
}

// ParseUseClauses parses use-directive clauses without the leading `use`
// keyword (the fragment form embedded in inline annotations).
func ParseUseClauses(ctx context.Context, src []byte, opts Options) (*Result, error) {
	return parseWithMode(ctx, src, opts, modeUseClauses)
}

func parseWithMode(ctx context.Context, src []byte, opts Options, mode parseMode) (*Result, error) {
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
	rangeSrc := owned
	lineIdx := encoding.NewLineIndex(owned)
	if norm.ParentSource != nil {
		rangeSrc = norm.ParentSource
		lineIdx = encoding.NewLineIndex(norm.ParentSource)
	} else if norm.BaseOffset > 0 {
		padded := make([]byte, norm.BaseOffset+len(owned))
		for i := 0; i < norm.BaseOffset; i++ {
			padded[i] = ' '
		}
		copy(padded[norm.BaseOffset:], owned)
		rangeSrc = padded
		lineIdx = encoding.NewLineIndex(padded)
	}
	if _, _, off, ok := encoding.FirstInvalidUTF8(owned); !ok {
		end := off + 1
		if end > len(owned) {
			end = len(owned)
		}
		span := rbssyntax.Span{Start: norm.BaseOffset + off, End: norm.BaseOffset + end}
		d := diag.Diagnostic{
			Path: norm.Path, Range: lineIdx.Range(span.Start, span.End),
			Severity: diag.SeverityError, Code: "syntax/invalid-utf8",
			Message: "invalid UTF-8 source encoding", Provider: "syntax",
		}
		tok := rbssyntax.Token{Kind: rbssyntax.TokenError, Lexeme: string(owned), Span: rbssyntax.Span{Start: norm.BaseOffset, End: norm.BaseOffset + len(owned)}, Flags: rbssyntax.TokenFlagError, Message: "invalid UTF-8 source encoding"}
		root := &rbssyntax.Node{Kind: rbssyntax.NodeProgram, Span: rbssyntax.Span{Start: norm.BaseOffset, End: norm.BaseOffset + len(owned)}}
		tree := &rbssyntax.Tree{Root: root, Tokens: []rbssyntax.Token{tok}}
		prog := &rbssyntax.Program{Root: &rbssyntax.Node{Kind: rbssyntax.NodeProgram, Span: root.Span}}
		sum := sha256.Sum256(owned)
		return &Result{
			Source: owned, SourceSHA256: hex.EncodeToString(sum[:]), Tree: tree, Program: prog,
			Tokens: []rbssyntax.Token{tok}, Diagnostics: []diag.Diagnostic{d},
			FullyParsed: false, CanFormat: false, lineIndex: lineIdx,
		}, nil
	}
	_ = rangeSrc
	lexMaxDiags := norm.MaxDiagnostics
	if norm.MaxErrors < lexMaxDiags {
		lexMaxDiags = norm.MaxErrors
	}
	lexRes := lexRBS(ctx, owned, lexOptions{
		maxInputBytes: norm.MaxInputBytes, maxTokens: norm.MaxTokens, maxDiagnostics: lexMaxDiags,
	})
	if lexRes.Canceled != nil {
		return nil, lexRes.Canceled
	}
	if lexRes.LimitExceeded && len(lexRes.Tokens) == 1 {
		// Input-size limit raw result.
		tok := lexRes.Tokens[0]
		outTok := shiftToken(tok, norm.BaseOffset)
		root := &rbssyntax.Node{Kind: rbssyntax.NodeProgram, Span: outTok.Span}
		leaf := &rbssyntax.Node{Kind: rbssyntax.NodeErrorNode, Span: outTok.Span, Flags: rbssyntax.NodeFlagError, Token: &outTok, Message: tok.Message, Field: "error"}
		root.AddChild(leaf)
		tree := &rbssyntax.Tree{Root: root, Tokens: []rbssyntax.Token{outTok}}
		prog := &rbssyntax.Program{Root: copyNode(root)}
		ds := make([]diag.Diagnostic, 0, len(lexRes.Diagnostics))
		for _, rd := range lexRes.Diagnostics {
			ds = append(ds, toDiag(norm, lineIdx, rd))
		}
		ds = diag.Normalize(ds)
		sum := sha256.Sum256(owned)
		return &Result{
			Source: owned, SourceSHA256: hex.EncodeToString(sum[:]), Tree: tree, Program: prog,
			Tokens: tree.Tokens, Diagnostics: ds, FullyParsed: false, CanFormat: false,
			limitExceeded: true, lineIndex: lineIdx,
		}, nil
	}
	p := &parser{
		ctx: ctx, src: owned, opts: norm, allTokens: append([]rbssyntax.Token(nil), lexRes.Tokens...),
		lexDiags: append([]rawDiagnostic(nil), lexRes.Diagnostics...), limitExceeded: lexRes.LimitExceeded,
	}
	if mode == modeMethodType || mode == modeMethodTypes {
		p.typeCtx = typeContext{selfAllowed: true, classishAllowed: true}
	}
	if norm.TypeContext != nil {
		p.typeCtx = typeContext{voidAllowed: norm.TypeContext.VoidAllowed, selfAllowed: norm.TypeContext.SelfAllowed, classishAllowed: norm.TypeContext.ClassishAllowed}
	}
	if norm.TypeArgsContext != nil {
		override := typeContext{voidAllowed: norm.TypeArgsContext.VoidAllowed, selfAllowed: norm.TypeArgsContext.SelfAllowed, classishAllowed: norm.TypeArgsContext.ClassishAllowed}
		p.nextTypeArgsOverride = &override
	}
	p.buildSignificant()
	switch mode {
	case modeType:
		p.res.Type = p.parseType(false)
		if p.res.Type == nil && !p.limit {
			p.expectedToken("RBS type")
		}
		p.expectEOF()
	case modeMethodType:
		p.res.MethodType = p.parseMethodType()
		if p.res.MethodType == nil && !p.limit {
			p.expectedToken("method type")
		}
		p.expectEOF()
	case modeMethodTypes:
		p.res.MethodTypes, p.res.OverloadInherit = p.parseMethodTypeSeq()
		if len(p.res.MethodTypes) == 0 && !p.res.OverloadInherit && !p.limit {
			p.expectedToken("method type")
		}
		p.expectEOF()
	case modeDeclarations:
		p.res.File = p.parseFileBody()
		p.expectEOF()
	case modeTypeParams:
		if p.atOp("[") {
			p.res.TypeParams = p.parseTypeParams(true)
		} else {
			p.res.TypeParams = p.parseTypeParamList(true, false)
		}
		p.expectEOF()
	case modeMethodTypeParams:
		if p.atOp("[") {
			p.res.TypeParams = p.parseTypeParams(false)
		} else {
			p.res.TypeParams = p.parseTypeParamList(false, false)
		}
		p.expectEOF()
	case modeUseClauses:
		u := p.parseUseClauses(nil, false)
		if u != nil {
			p.res.File = &rbssyntax.File{Uses: []*rbssyntax.UseDirective{u}, Span: u.Span}
		}
		p.expectEOF()
	default:
		p.res.File = p.parseFileBody()
		p.expectEOF()
	}
	if p.canceled != nil {
		return nil, p.canceled
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Synthesize diagnostics for non-trivia error tokens that did not already
	// receive a lexer diagnostic, bounded by parser diagnostic/error caps.
	for _, tok := range p.allTokens {
		if p.limitDiagAdded || p.limit {
			break
		}
		if p.checkCanceled() {
			break
		}
		if tok.Kind == rbssyntax.TokenError && tok.Flags&rbssyntax.TokenFlagUnterminated == 0 {
			found := false
			for _, rd := range p.lexDiags {
				if rd.Span.Start >= tok.Span.Start && rd.Span.End <= tok.Span.End {
					found = true
					break
				}
			}
			if !found {
				for _, rd := range p.diags {
					if rd.Span.Start <= tok.Span.Start && tok.Span.End <= rd.Span.End {
						found = true
						break
					}
				}
			}
			if !found {
				effective := tok.Message
				if effective == "" || effective == "invalid RBS global variable name" {
					effective = "unexpected RBS token"
				}
				p.addDiag("rbs/unexpected-token", tok.Span, effective)
			}
		}
	}
	if p.canceled != nil {
		return nil, p.canceled
	}
	// Diagnostics are collected in local fragment spans and mapped with the
	// configured base offset before shifting tokens for output.
	allRaw := append([]rawDiagnostic(nil), p.diags...)
	allRaw = append(allRaw, p.lexDiags...)
	ds := make([]diag.Diagnostic, 0, len(allRaw))
	for _, rd := range allRaw {
		ds = append(ds, toDiag(p.opts, lineIdx, rd))
	}
	ds = diag.Normalize(ds)
	maxCap := p.opts.MaxDiagnostics
	if p.opts.MaxErrors < maxCap {
		maxCap = p.opts.MaxErrors
	}
	limitNeeded := p.limitExceeded || p.limitDiagAdded || p.depthExceeded || len(ds) > maxCap
	if limitNeeded || len(ds) > maxCap {
		var limitD *diag.Diagnostic
		others := make([]diag.Diagnostic, 0, len(ds))
		for _, d := range ds {
			if d.Code == "rbs/limit-exceeded" {
				dd := d
				if limitD == nil {
					limitD = &dd
				}
				continue
			}
			others = append(others, d)
		}
		if limitD == nil {
			limitD = &diag.Diagnostic{
				Path: p.opts.Path, Range: diag.Range{},
				Severity: diag.SeverityError, Code: "rbs/limit-exceeded",
				Message: "RBS diagnostic/error limit exceeded", Provider: "rbs",
			}
			if len(ds) > 0 {
				limitD.Range = ds[0].Range
			}
			if lineIdx != nil {
				// Zero-width at start if no prior diagnostic had a range.
				if limitD.Range == (diag.Range{}) {
					limitD.Range = lineIdx.Range(norm.BaseOffset, norm.BaseOffset)
				}
			}
		}
		maxOthers := maxCap - 1
		if maxOthers < 0 {
			maxOthers = 0
		}
		if len(others) > maxOthers {
			others = others[:maxOthers]
		}
		ds = append(others, *limitD)
		ds = diag.Normalize(ds)
		p.limitExceeded = true
	}
	p.shiftOutSpans()
	progRoot := p.buildProgram()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	p.res.Program = &rbssyntax.Program{Root: progRoot}
	// Build lossless CST over shifted tokens and AST nodes.
	cstRoot := buildCST(ctx, progRoot, p.allTokens)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cstRoot == nil {
		cstRoot = &rbssyntax.Node{Kind: rbssyntax.NodeProgram, Span: rbssyntax.Span{Start: p.opts.BaseOffset, End: p.opts.BaseOffset + len(p.src)}}
	}
	p.res.Tree = &rbssyntax.Tree{Root: cstRoot, Tokens: append([]rbssyntax.Token(nil), p.allTokens...)}
	p.res.Diagnostics = ds
	if p.res.File != nil {
		p.res.File.Comments = p.res.Tree.Comments()
	}
	p.res.Tokens = append([]rbssyntax.Token(nil), p.allTokens...)
	p.res.Source = owned
	sum := sha256.Sum256(owned)
	p.res.SourceSHA256 = hex.EncodeToString(sum[:])
	hasError := p.limitExceeded || p.limit || p.depthExceeded
	for _, d := range ds {
		if d.Severity == diag.SeverityError && d.Provider == "rbs" {
			hasError = true
			break
		}
	}
	if progRoot != nil && progRoot.HasErrors() {
		hasError = true
	}
	p.res.FullyParsed = !hasError
	p.res.CanFormat = p.res.FullyParsed
	p.res.limitExceeded = p.limitExceeded || p.limit || p.depthExceeded
	p.res.lineIndex = lineIdx
	if p.res.File != nil {
		p.res.Declarations = append([]*rbssyntax.Declaration(nil), p.res.File.Declarations...)
	}
	return &p.res, nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func toDiag(opts Options, lineIdx *encoding.LineIndex, rd rawDiagnostic) diag.Diagnostic {
	span := rbssyntax.Span{Start: rd.Span.Start + opts.BaseOffset, End: rd.Span.End + opts.BaseOffset}
	return diag.Diagnostic{
		Path: opts.Path, Range: lineIdx.Range(span.Start, span.End),
		Severity: diag.Severity(rd.Severity), Code: rd.Code, Message: rd.Message, Provider: "rbs",
	}
}

func (p *parser) shiftOutSpans() {
	if p.opts.BaseOffset == 0 {
		return
	}
	for i := range p.allTokens {
		p.allTokens[i].Span = rbssyntax.Span{Start: p.allTokens[i].Span.Start + p.opts.BaseOffset, End: p.allTokens[i].Span.End + p.opts.BaseOffset}
	}
}

func shiftToken(tok rbssyntax.Token, base int) rbssyntax.Token {
	tok.Span = rbssyntax.Span{Start: tok.Span.Start + base, End: tok.Span.End + base}
	return tok
}

func shiftNodeSpans(n *rbssyntax.Node, base int) {
	if n == nil || base == 0 {
		return
	}
	n.Span = rbssyntax.Span{Start: n.Span.Start + base, End: n.Span.End + base}
	if n.Token != nil {
		t := shiftToken(*n.Token, base)
		n.Token = &t
	}
	for _, c := range n.Children {
		shiftNodeSpans(c, base)
	}
}

func copyNode(n *rbssyntax.Node) *rbssyntax.Node {
	if n == nil {
		return nil
	}
	cp := &rbssyntax.Node{Kind: n.Kind, Span: n.Span, Flags: n.Flags, Field: n.Field, Message: n.Message, Extra: n.Extra}
	if n.Token != nil {
		t := *n.Token
		cp.Token = &t
	}
	for _, c := range n.Children {
		cp.AddChild(copyNode(c))
	}
	return cp
}

// buildCST weaves trivia/token leaves and semantic nodes into a lossless CST.
func buildCST(ctx context.Context, ast *rbssyntax.Node, tokens []rbssyntax.Token) *rbssyntax.Node {
	if ctx == nil {
		ctx = context.Background()
	}
	if ast == nil || ctx.Err() != nil {
		return nil
	}
	eofIdx := -1
	nonEOF := make([]rbssyntax.Token, 0, len(tokens))
	for i, t := range tokens {
		if t.Kind == rbssyntax.TokenEOF {
			eofIdx = i
			continue
		}
		nonEOF = append(nonEOF, t)
	}
	root := buildCSTNode(ctx, ast, nonEOF)
	if eofIdx >= 0 {
		t := tokens[eofIdx]
		leaf := &rbssyntax.Node{Kind: rbssyntax.NodeToken, Span: t.Span, Token: &t}
		root.AddChild(leaf)
	}
	return root
}

func buildCSTNode(ctx context.Context, ast *rbssyntax.Node, tokens []rbssyntax.Token) *rbssyntax.Node {
	if ctx.Err() != nil {
		return nil
	}
	cst := &rbssyntax.Node{Kind: ast.Kind, Span: ast.Span, Flags: ast.Flags, Field: ast.Field, Message: ast.Message, Extra: ast.Extra}
	children := append([]*rbssyntax.Node(nil), ast.Children...)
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
	tokenLeaf := func(t rbssyntax.Token) *rbssyntax.Node {
		kind := rbssyntax.NodeToken
		if t.Flags&rbssyntax.TokenFlagComment != 0 {
			kind = rbssyntax.NodeComment
		} else if t.Flags&rbssyntax.TokenFlagTrivia != 0 {
			kind = rbssyntax.NodeTrivia
		}
		if t.Flags&rbssyntax.TokenFlagError != 0 || t.Kind == rbssyntax.TokenError || t.Kind == rbssyntax.TokenInvalidLiteral {
			kind = rbssyntax.NodeErrorNode
		}
		tt := t
		return &rbssyntax.Node{Kind: kind, Span: t.Span, Token: &tt}
	}
	// Collect tokens in this node's span (including leading trivia within parent
	// boundaries; callers pass absolute spans).
	lo := sort.Search(len(tokens), func(i int) bool { return tokens[i].Span.Start >= ast.Span.Start })
	hi := lo
	for hi < len(tokens) {
		t := tokens[hi]
		if t.Span.Start > ast.Span.End || t.Span.End > ast.Span.End {
			break
		}
		if t.Span.Start == ast.Span.End && !t.Span.Empty() {
			break
		}
		hi++
	}
	type item struct {
		start, end, order int
		node              *rbssyntax.Node
	}
	var items []item
	ti := lo
	for _, child := range children {
		if child == nil {
			continue
		}
		if child.Token == nil && child.Span.Empty() && len(child.Children) == 0 {
			items = append(items, item{start: child.Span.Start, end: child.Span.End, order: len(items), node: copyNode(child)})
			continue
		}
		for ti < hi && tokens[ti].Span.Start < child.Span.Start {
			items = append(items, item{start: tokens[ti].Span.Start, end: tokens[ti].Span.End, order: len(items), node: tokenLeaf(tokens[ti])})
			ti++
		}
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
		childTokens := tokens[ti:cj]
		childCST := buildCSTNode(ctx, child, childTokens)
		items = append(items, item{start: child.Span.Start, end: child.Span.End, order: len(items), node: childCST})
		ti = cj
	}
	for ti < hi {
		items = append(items, item{start: tokens[ti].Span.Start, end: tokens[ti].Span.End, order: len(items), node: tokenLeaf(tokens[ti])})
		ti++
	}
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
