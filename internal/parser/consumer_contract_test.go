package parser

import (
	"context"
	"strings"
	"testing"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/syntax"
)

// These tests act as compile/run-time mocks for later F13/F20/F27 consumers,
// verifying that the documented parser/syntax query surface is sufficient
// without implementing downstream features.

type inlineRBSConsumer struct {
	comments []string
	spans    []syntax.Span
}

func (c *inlineRBSConsumer) consume(res *Result) {
	for _, cm := range res.Comments() {
		if strings.HasPrefix(cm.Text, "# @rbs") || strings.HasPrefix(cm.Text, "#:") {
			c.comments = append(c.comments, cm.Text)
			c.spans = append(c.spans, cm.Span)
		}
	}
}

func TestConsumerContractF13InlineRBSComments(t *testing.T) {
	src := "# @rbs return: String\n#: (Integer) -> String\ndef name(x)\n  x.to_s\nend\n"
	res := parseOK(t, src, exactProfile())
	var mock inlineRBSConsumer
	mock.consume(res)
	if len(mock.comments) != 2 || !strings.Contains(mock.comments[0], "@rbs return") || !strings.Contains(mock.comments[1], "#:") {
		t.Fatalf("F13 mock comments = %+v", mock.comments)
	}
	for _, sp := range mock.spans {
		if r := res.Range(sp); r.Start.Line < 1 || r.EndOffset <= r.StartOffset {
			t.Fatalf("F13 mock comment range = %+v", r)
		}
	}
}

type lspPositionMock struct {
	kind   syntax.NodeKind
	rangeR diag.Range
	token  syntax.Token
}

func TestConsumerContractF20PositionAndNodeLookups(t *testing.T) {
	src := "obj = Foo.new\nobj.call(1)\n"
	res := parseOK(t, src, exactProfile())
	off := strings.Index(src, "call")
	node := res.NodeAt(off)
	if node == nil {
		t.Fatal("NodeAt returned nil")
	}
	mock := lspPositionMock{kind: node.Kind, rangeR: res.Range(node.Span), token: *res.TokenAt(off)}
	if mock.kind == "" || mock.rangeR.Start.Line != 2 || mock.rangeR.Start.Column < 1 || mock.token.Lexeme != "call" {
		t.Fatalf("F20 mock lookup = %+v", mock)
	}
	// UTF-16 conversion boundary can be applied by consumers without parser changes.
	utf16 := diag.ConvertRangeToUTF16(mock.rangeR, []byte(src))
	if utf16.Start.Line != 2 || utf16.End.Line != 2 {
		t.Fatalf("F20 UTF-16 range = %+v", utf16)
	}
}

type lintConsumerMock struct {
	rawDirective []string
	unsupported  int
	requireSpans []syntax.Span
}

func (m *lintConsumerMock) consume(res *Result) {
	for _, c := range res.Comments() {
		if strings.Contains(c.Text, "zilant:disable") {
			m.rawDirective = append(m.rawDirective, c.Text)
		}
	}
	for _, d := range res.Diagnostics {
		if d.Code == "mruby/unsupported-syntax" && d.Provider == "syntax" {
			m.unsupported++
		}
	}
	for _, r := range res.RequireCalls() {
		m.requireSpans = append(m.requireSpans, r.Span)
	}
}

func TestConsumerContractF27LintRawDirectivesAndRequireHooks(t *testing.T) {
	src := "# zilant:disable syntax\nrequire 'app/a'\nx = { key: }\n"
	res, err := Parse(context.Background(), []byte(src), Options{Profile: exactProfile()})
	if err != nil {
		t.Fatal(err)
	}
	var mock lintConsumerMock
	mock.consume(res)
	if len(mock.rawDirective) != 1 || mock.rawDirective[0] != "# zilant:disable syntax" {
		t.Fatalf("F27 raw directive mock = %+v", mock.rawDirective)
	}
	if mock.unsupported != 1 {
		t.Fatalf("F27 unsupported diagnostics = %d: %+v", mock.unsupported, res.Diagnostics)
	}
	if len(mock.requireSpans) != 1 || res.FullyParsed {
		t.Fatalf("F27 require/partial-tree mock = %+v parsed=%v", mock.requireSpans, res.FullyParsed)
	}
}
