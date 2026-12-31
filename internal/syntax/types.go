// Package syntax defines Zilant's lossless concrete syntax tree, normalized
// semantic AST views, tokens/trivia/comments, spans, diagnostics descriptors,
// and deterministic serialization.
package syntax

import (
	"strings"
)

// Span is a half-open byte range [Start, End) within the owned source bytes.
// Physical offsets include any leading UTF-8 BOM.
type Span struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

func (s Span) Empty() bool { return s.Start >= s.End }
func (s Span) Contains(offset int) bool {
	return offset >= s.Start && offset < s.End
}

type TokenFlags uint32

const (
	TokenFlagTrivia TokenFlags = 1 << iota
	TokenFlagComment
	TokenFlagShebang
	TokenFlagMagicEncoding
	TokenFlagBOM
	TokenFlagError
	TokenFlagMissing
	TokenFlagSynthetic
	TokenFlagHeredocBody
)

type Token struct {
	Kind    TokenKind  `json:"kind"`
	Lexeme  string     `json:"lexeme,omitempty"`
	Span    Span       `json:"span"`
	Flags   TokenFlags `json:"-"`
	Comment string     `json:"commentKind,omitempty"`
	Message string     `json:"message,omitempty"`
}

func (t Token) IsTrivia() bool  { return t.Flags&TokenFlagTrivia != 0 }
func (t Token) IsComment() bool { return t.Flags&TokenFlagComment != 0 }
func (t Token) IsError() bool   { return t.Flags&TokenFlagError != 0 }

type NodeFlags uint32

const (
	NodeFlagError NodeFlags = 1 << iota
	NodeFlagUnsupported
	NodeFlagMissing
	NodeFlagSynthetic
)

type Node struct {
	Kind     NodeKind  `json:"kind"`
	Span     Span      `json:"span"`
	Flags    NodeFlags `json:"-"`
	Token    *Token    `json:"token,omitempty"`
	Children []*Node   `json:"children,omitempty"`
	Parent   *Node     `json:"-"`
	Field    string    `json:"field,omitempty"`
	Message  string    `json:"message,omitempty"`
	Extra    string    `json:"extra,omitempty"`
}

func (n *Node) IsTrivia() bool {
	return n != nil && n.Token != nil && n.Token.IsTrivia()
}
func (n *Node) IsTokenLeaf() bool { return n != nil && n.Token != nil }
func (n *Node) HasErrors() bool {
	if n == nil {
		return false
	}
	if n.Flags&(NodeFlagError|NodeFlagUnsupported|NodeFlagMissing) != 0 {
		return true
	}
	if n.Token != nil && n.Token.Flags&(TokenFlagError|TokenFlagMissing|TokenFlagSynthetic) != 0 {
		return true
	}
	for _, c := range n.Children {
		if c.HasErrors() {
			return true
		}
	}
	return false
}
func (n *Node) AddChild(c *Node) {
	if n == nil || c == nil {
		return
	}
	c.Parent = n
	n.Children = append(n.Children, c)
}
func (n *Node) Child(role string) *Node {
	if n == nil {
		return nil
	}
	for _, c := range n.Children {
		if c.Field == role {
			return c
		}
	}
	return nil
}

// Tree is the lossless concrete syntax tree. Tokens contains every source token
// and trivia token in source order; concatenating Lexemes reproduces Source.
type Tree struct {
	Root   *Node   `json:"root"`
	Tokens []Token `json:"tokens"`
}

// Program is the normalized semantic AST view sharing the lossless tree spans
// and CST nodes; Token leaves remain accessible for context but semantic
// consumers normally filter token/trivia leaves.
type Program struct {
	Root *Node `json:"root"`
}

// Comment is a raw comment/trivia view preserving exact source text and span.
type Comment struct {
	Kind       string `json:"kind"`
	Text       string `json:"text"`
	Span       Span   `json:"span"`
	TokenIndex int    `json:"-"`
	Shebang    bool   `json:"shebang,omitempty"`
	Magic      bool   `json:"magicEncoding,omitempty"`
}

// DivergentConstruct is one profile-specific CRuby-only/divergent syntax entry.
type DivergentConstruct struct {
	ID               string
	Construct        string
	Description      string
	Diagnostic       string
	Severity         string
	ExactProfileOnly bool
}

// Profile is the minimal immutable language profile passed to lexer/parser by
// callers; it is populated from F05/F07 metadata outside parser core.
type Profile struct {
	ID               string
	ReleaseVersion   string
	MRubyVersion     string
	GrammarVersion   string
	Confidence       string // exact | fallback (empty derives from Exact)
	ContentSHA256    string // metadata pack content hash (optional)
	Exact            bool   // exact profile confidence (F07)
	VersionSensitive bool   // whether profile-specific diagnostics are enabled
	DivergentSyntax  []DivergentConstruct
	GrammarDeltas    []string // delta IDs covered by this profile
	UnresolvedFacts  []string
}

// ConfidenceString returns the normalized confidence label for the profile.
func (p Profile) ConfidenceString() string {
	if p.Confidence != "" {
		return p.Confidence
	}
	if p.Exact {
		return "exact"
	}
	return "fallback"
}

// Clone returns an immutable copy with defensively copied slices.
func (p Profile) Clone() Profile {
	cp := p
	cp.DivergentSyntax = append([]DivergentConstruct(nil), p.DivergentSyntax...)
	cp.GrammarDeltas = append([]string(nil), p.GrammarDeltas...)
	cp.UnresolvedFacts = append([]string(nil), p.UnresolvedFacts...)
	return cp
}

func (p Profile) Divergent(id string) (DivergentConstruct, bool) {
	for _, d := range p.DivergentSyntax {
		if d.ID == id || d.Construct == id {
			return d, true
		}
	}
	return DivergentConstruct{}, false
}

// TokenFlagsString returns deterministic flag names for serialization/debug.
func TokenFlagsString(f TokenFlags) []string {
	var out []string
	names := []struct {
		f TokenFlags
		n string
	}{
		{TokenFlagTrivia, "trivia"}, {TokenFlagComment, "comment"},
		{TokenFlagShebang, "shebang"}, {TokenFlagMagicEncoding, "magic-encoding"},
		{TokenFlagBOM, "bom"}, {TokenFlagError, "error"}, {TokenFlagMissing, "missing"},
		{TokenFlagSynthetic, "synthetic"}, {TokenFlagHeredocBody, "heredoc-body"},
	}
	for _, x := range names {
		if f&x.f != 0 {
			out = append(out, x.n)
		}
	}
	return out
}
func NodeFlagsString(f NodeFlags) []string {
	var out []string
	names := []struct {
		f NodeFlags
		n string
	}{
		{NodeFlagError, "error"}, {NodeFlagUnsupported, "unsupported"},
		{NodeFlagMissing, "missing"}, {NodeFlagSynthetic, "synthetic"},
	}
	for _, x := range names {
		if f&x.f != 0 {
			out = append(out, x.n)
		}
	}
	return out
}

// RangeText returns the exact raw source bytes covered by span (helper).
func RangeText(source []byte, span Span) string {
	if span.Start < 0 {
		span.Start = 0
	}
	if span.End > len(source) {
		span.End = len(source)
	}
	if span.Start > span.End {
		return ""
	}
	return string(source[span.Start:span.End])
}

// Reconstruct concatenates token lexemes in source order.
func (t *Tree) Reconstruct() string {
	var b strings.Builder
	size := 0
	for _, tok := range t.Tokens {
		size += len(tok.Lexeme)
	}
	b.Grow(size)
	for _, tok := range t.Tokens {
		b.WriteString(tok.Lexeme)
	}
	return b.String()
}

func (t *Tree) Comments() []Comment {
	if t == nil {
		return nil
	}
	var out []Comment
	for i, tok := range t.Tokens {
		if tok.Flags&TokenFlagComment == 0 {
			continue
		}
		kind := tok.Comment
		if kind == "" {
			kind = "line"
		}
		out = append(out, Comment{Kind: kind, Text: tok.Lexeme, Span: tok.Span, TokenIndex: i,
			Shebang: tok.Flags&TokenFlagShebang != 0, Magic: tok.Flags&TokenFlagMagicEncoding != 0})
	}
	return out
}

// TokenAt returns the token covering offset (or nearest boundary token).
func (t *Tree) TokenAt(offset int) *Token {
	if t == nil || len(t.Tokens) == 0 {
		return nil
	}
	if offset < 0 {
		offset = 0
	}
	for i := range t.Tokens {
		if t.Tokens[i].Span.Contains(offset) {
			return &t.Tokens[i]
		}
	}
	if offset >= t.Tokens[len(t.Tokens)-1].Span.End {
		return &t.Tokens[len(t.Tokens)-1]
	}
	return &t.Tokens[0]
}

// DeepestNodeAt returns the deepest CST node covering offset.
func DeepestNodeAt(root *Node, offset int) *Node {
	if root == nil || !root.Span.Contains(offset) && !(root.Span.Start == root.Span.End && root.Span.Start == offset) {
		// tolerate offset at EOF of root
		if root == nil || offset < root.Span.Start || offset > root.Span.End {
			return nil
		}
	}
	best := root
	for _, c := range root.Children {
		if c.Token != nil {
			continue
		}
		if c.Span.Contains(offset) || (offset == root.Span.End && c.Span.End == offset) {
			if d := DeepestNodeAt(c, offset); d != nil {
				best = d
			}
		}
	}
	return best
}

// CommentAttachment describes derived comment attachment metadata relative to
// semantic/CST nodes without moving or duplicating tokens.
type CommentAttachment struct {
	Comment   Comment `json:"comment"`
	Kind      string  `json:"kind"` // leading | trailing | dangling
	NodeKind  string  `json:"nodeKind,omitempty"`
	NodeSpan  *Span   `json:"nodeSpan,omitempty"`
	NodeField string  `json:"nodeField,omitempty"`
}

// DiagnosticSpecFor returns generated metadata for a stable diagnostic code.
func DiagnosticSpecFor(code string) (DiagnosticSpec, bool) {
	s, ok := DiagnosticSpecs[code]
	return s, ok
}
