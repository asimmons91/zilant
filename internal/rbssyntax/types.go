// Package rbssyntax defines Zilant's lossless RBS concrete syntax tree,
// normalized semantic AST node model, generated token/node/diagnostic
// definitions, visitors, and deterministic versioned JSON serialization.
package rbssyntax

import (
	"strings"
)

// Span is a half-open byte range [Start, End) within the source bytes.
type Span struct {
	Start int `json:"start"`
	End   int `json:"end"`
}

func (s Span) Empty() bool { return s.Start >= s.End }
func (s Span) Contains(off int) bool {
	return off >= s.Start && off < s.End
}
func (s Span) Union(o Span) Span {
	if s.Empty() && o.Empty() {
		if o.Start < s.Start {
			return o
		}
		return s
	}
	if s.Empty() {
		return o
	}
	if o.Empty() {
		return s
	}
	start, end := s.Start, s.End
	if o.Start < start {
		start = o.Start
	}
	if o.End > end {
		end = o.End
	}
	return Span{Start: start, End: end}
}

type TokenFlags uint32

const (
	TokenFlagTrivia TokenFlags = 1 << iota
	TokenFlagComment
	TokenFlagBOM
	TokenFlagError
	TokenFlagMissing
	TokenFlagSynthetic
	TokenFlagUnterminated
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

func TokenFlagsString(f TokenFlags) []string {
	var out []string
	for _, x := range []struct {
		f TokenFlags
		n string
	}{
		{TokenFlagTrivia, "trivia"}, {TokenFlagComment, "comment"}, {TokenFlagBOM, "bom"},
		{TokenFlagError, "error"}, {TokenFlagMissing, "missing"}, {TokenFlagSynthetic, "synthetic"},
		{TokenFlagUnterminated, "unterminated"},
	} {
		if f&x.f != 0 {
			out = append(out, x.n)
		}
	}
	return out
}

type NodeFlags uint32

const (
	NodeFlagError NodeFlags = 1 << iota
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
func (n *Node) HasErrors() bool {
	if n == nil {
		return false
	}
	if n.Flags&(NodeFlagError|NodeFlagMissing) != 0 {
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

func NodeFlagsString(f NodeFlags) []string {
	var out []string
	for _, x := range []struct {
		f NodeFlags
		n string
	}{{NodeFlagError, "error"}, {NodeFlagMissing, "missing"}, {NodeFlagSynthetic, "synthetic"}} {
		if f&x.f != 0 {
			out = append(out, x.n)
		}
	}
	return out
}

// Tree is the lossless concrete syntax tree; concatenating token lexemes
// reproduces the source bytes.
type Tree struct {
	Root   *Node   `json:"root"`
	Tokens []Token `json:"tokens"`
}

// Reconstruct concatenates all token bytes in source order.
func (t *Tree) Reconstruct() string {
	if t == nil {
		return ""
	}
	var b strings.Builder
	for _, tok := range t.Tokens {
		if tok.Flags&(TokenFlagSynthetic|TokenFlagMissing) != 0 {
			continue
		}
		if tok.Lexeme != "" {
			b.WriteString(tok.Lexeme)
		} else if tok.Span.End > tok.Span.Start {
			// Lexeme is authoritative; empty lexeme for synthetic/error only.
			_ = tok.Span
		}
	}
	return b.String()
}

// Comment is an ordered raw RBS comment view with exact source text/span.
type Comment struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
	Span Span   `json:"span"`
}

// Comments returns comment/trivia tokens in source order.
func (t *Tree) Comments() []Comment {
	if t == nil {
		return nil
	}
	var out []Comment
	for _, tok := range t.Tokens {
		if tok.Flags&TokenFlagComment == 0 {
			continue
		}
		out = append(out, Comment{Kind: "line", Text: tok.Lexeme, Span: tok.Span})
	}
	return out
}

// Program is the normalized semantic AST node view sharing lossless spans.
type Program struct {
	Root *Node `json:"root"`
}

// SnapshotOptions controls which views a serialized result includes.
type SnapshotOptions struct {
	IncludeTree        bool
	IncludeProgram     bool
	IncludeTokens      bool
	IncludeDiagnostics bool
}

// DefaultSnapshotOptions includes all views.
func DefaultSnapshotOptions() SnapshotOptions {
	return SnapshotOptions{IncludeTree: true, IncludeProgram: true, IncludeTokens: true, IncludeDiagnostics: true}
}
