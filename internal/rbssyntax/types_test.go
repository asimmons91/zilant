package rbssyntax

import (
	"strings"
	"testing"
)

func TestSpanUnionEmptyBehavior(t *testing.T) {
	if got := (Span{Start: 10, End: 10}).Union(Span{Start: 0, End: 5}); got != (Span{Start: 0, End: 5}) {
		t.Fatalf("empty union non-empty = %+v", got)
	}
	if got := (Span{}).Union(Span{Start: 5, End: 8}); got != (Span{Start: 5, End: 8}) {
		t.Fatalf("zero union = %+v", got)
	}
	if got := (Span{Start: 0, End: 5}).Union(Span{Start: 10, End: 10}); got != (Span{Start: 0, End: 5}) {
		t.Fatalf("non-empty union empty = %+v", got)
	}
	if got := (Span{Start: 4, End: 4}).Union(Span{Start: 2, End: 2}); got != (Span{Start: 2, End: 2}) {
		t.Fatalf("both empty = %+v", got)
	}
	if got := (Span{Start: 2, End: 4}).Union(Span{Start: 1, End: 6}); got != (Span{Start: 1, End: 6}) {
		t.Fatalf("overlap union = %+v", got)
	}
}

func TestTreeReconstructCommentsAndFlags(t *testing.T) {
	src := "# c\nclass A\nend\n"
	toks := []Token{
		{Kind: TokenComment, Lexeme: "# c", Span: Span{Start: 0, End: 3}, Flags: TokenFlagTrivia | TokenFlagComment},
		{Kind: TokenNewline, Lexeme: "\n", Span: Span{Start: 3, End: 4}, Flags: TokenFlagTrivia},
		{Kind: TokenKeyword, Lexeme: "class", Span: Span{Start: 4, End: 9}},
		{Kind: TokenWhitespace, Lexeme: " ", Span: Span{Start: 9, End: 10}, Flags: TokenFlagTrivia},
		{Kind: TokenConstant, Lexeme: "A", Span: Span{Start: 10, End: 11}},
		{Kind: TokenNewline, Lexeme: "\n", Span: Span{Start: 11, End: 12}, Flags: TokenFlagTrivia},
		{Kind: TokenKeyword, Lexeme: "end", Span: Span{Start: 12, End: 15}},
		{Kind: TokenNewline, Lexeme: "\n", Span: Span{Start: 15, End: 16}, Flags: TokenFlagTrivia},
		{Kind: TokenEOF, Span: Span{Start: 16, End: 16}},
	}
	tree := &Tree{Root: &Node{Kind: NodeProgram, Span: Span{Start: 0, End: 16}}, Tokens: toks}
	if got := tree.Reconstruct(); got != src {
		t.Fatalf("reconstruct = %q", got)
	}
	cs := tree.Comments()
	if len(cs) != 1 || cs[0].Text != "# c" || cs[0].Span != (Span{Start: 0, End: 3}) {
		t.Fatalf("comments = %+v", cs)
	}
	n := &Node{Kind: NodeErrorNode, Flags: NodeFlagError, Children: []*Node{{Kind: NodeMissingToken, Flags: NodeFlagMissing}}}
	if !n.HasErrors() {
		t.Fatal("HasErrors missed child flags")
	}
	if strings.Join(TokenFlagsString(TokenFlagTrivia|TokenFlagComment), ",") != "trivia,comment" {
		t.Fatal("TokenFlagsString order")
	}
	if strings.Join(NodeFlagsString(NodeFlagError|NodeFlagMissing), ",") != "error,missing" {
		t.Fatal("NodeFlagsString order")
	}
}
