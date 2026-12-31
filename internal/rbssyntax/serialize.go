package rbssyntax

import (
	"bytes"
	"encoding/json"
	"sort"

	"github.com/asimmons91/zilant/internal/diag"
)

type serializedToken struct {
	Kind    string   `json:"kind"`
	Span    Span     `json:"span"`
	Flags   []string `json:"flags,omitempty"`
	Comment string   `json:"commentKind,omitempty"`
	Text    string   `json:"lexeme,omitempty"`
	Message string   `json:"message,omitempty"`
}
type serializedNode struct {
	Kind     string            `json:"kind"`
	Span     Span              `json:"span"`
	Flags    []string          `json:"flags,omitempty"`
	Field    string            `json:"field,omitempty"`
	Token    *serializedToken  `json:"token,omitempty"`
	Message  string            `json:"message,omitempty"`
	Extra    string            `json:"extra,omitempty"`
	Children []*serializedNode `json:"children,omitempty"`
}
type serializedPosition struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}
type serializedRange struct {
	Start       serializedPosition `json:"start"`
	End         serializedPosition `json:"end"`
	StartOffset int                `json:"startOffset"`
	EndOffset   int                `json:"endOffset"`
}
type serializedDiagnostic struct {
	Code     string          `json:"code"`
	Severity string          `json:"severity"`
	Provider string          `json:"provider"`
	Range    serializedRange `json:"range"`
	Message  string          `json:"message"`
}
type serializedFile struct {
	SchemaVersion     int                    `json:"schemaVersion"`
	SerializerVersion int                    `json:"serializerVersion"`
	FullyParsed       *bool                  `json:"fullyParsed,omitempty"`
	CanFormat         *bool                  `json:"canFormat,omitempty"`
	LimitExceeded     bool                   `json:"limitExceeded,omitempty"`
	ContentSHA256     string                 `json:"contentSha256,omitempty"`
	Root              *serializedNode        `json:"root,omitempty"`
	Program           *serializedNode        `json:"program,omitempty"`
	Tokens            []serializedToken      `json:"tokens,omitempty"`
	Diagnostics       []serializedDiagnostic `json:"diagnostics,omitempty"`
	File              *File                  `json:"file,omitempty"`
	Declarations      []*Declaration         `json:"declarations,omitempty"`
	Type              *Type                  `json:"type,omitempty"`
	MethodType        *MethodType            `json:"methodType,omitempty"`
	MethodTypes       []*MethodType          `json:"methodTypes,omitempty"`
	OverloadInherit   bool                   `json:"overloadInherit,omitempty"`
	TypeParams        []TypeParam            `json:"typeParams,omitempty"`
}

// SerializeMeta carries result flags and typed model views into the generated
// deterministic serializer.
type SerializeMeta struct {
	SourceSHA256    string
	FullyParsed     *bool
	CanFormat       *bool
	LimitExceeded   bool
	File            *File
	Declarations    []*Declaration
	Type            *Type
	MethodType      *MethodType
	MethodTypes     []*MethodType
	OverloadInherit bool
	TypeParams      []TypeParam
}

func serializeTok(t Token) serializedToken {
	return serializedToken{Kind: string(t.Kind), Span: t.Span, Flags: TokenFlagsString(t.Flags), Comment: t.Comment, Text: t.Lexeme, Message: t.Message}
}

func serializeNode(n *Node) *serializedNode {
	if n == nil {
		return nil
	}
	sn := &serializedNode{Kind: string(n.Kind), Span: n.Span, Flags: NodeFlagsString(n.Flags), Field: n.Field, Message: n.Message, Extra: n.Extra}
	if n.Token != nil {
		st := serializeTok(*n.Token)
		sn.Token = &st
	}
	for _, c := range n.Children {
		if c != nil {
			sn.Children = append(sn.Children, serializeNode(c))
		}
	}
	return sn
}

func serializeResult(meta SerializeMeta, treeRoot, programRoot *Node, tokens []Token, diags []diag.Diagnostic, pretty bool, opts SnapshotOptions) ([]byte, error) {
	sf := serializedFile{
		SchemaVersion: 1, SerializerVersion: SerializerSchemaVersion,
		FullyParsed: meta.FullyParsed, CanFormat: meta.CanFormat,
		LimitExceeded: meta.LimitExceeded, ContentSHA256: meta.SourceSHA256,
		File: meta.File, Declarations: meta.Declarations, Type: meta.Type,
		MethodType: meta.MethodType, MethodTypes: meta.MethodTypes,
		OverloadInherit: meta.OverloadInherit, TypeParams: meta.TypeParams,
	}
	if opts.IncludeTree {
		sf.Root = serializeNode(treeRoot)
	}
	if opts.IncludeProgram {
		sf.Program = serializeNode(programRoot)
	}
	if opts.IncludeTokens {
		sf.Tokens = make([]serializedToken, 0, len(tokens))
		for _, t := range tokens {
			sf.Tokens = append(sf.Tokens, serializeTok(t))
		}
	}
	if opts.IncludeDiagnostics {
		ds := append([]diag.Diagnostic(nil), diags...)
		ds = diag.Normalize(ds)
		sf.Diagnostics = make([]serializedDiagnostic, 0, len(ds))
		for _, d := range ds {
			sf.Diagnostics = append(sf.Diagnostics, serializedDiagnostic{
				Code: d.Code, Severity: string(d.Severity), Provider: d.Provider,
				Range: serializedRange{
					Start:       serializedPosition{Line: d.Range.Start.Line, Column: d.Range.Start.Column},
					End:         serializedPosition{Line: d.Range.End.Line, Column: d.Range.End.Column},
					StartOffset: d.Range.StartOffset, EndOffset: d.Range.EndOffset,
				},
				Message: d.Message,
			})
		}
	}
	var out []byte
	var err error
	if pretty {
		out, err = json.MarshalIndent(sf, "", "  ")
	} else {
		out, err = json.Marshal(sf)
	}
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

// SerializeJSON emits a deterministic snapshot for an RBS result.
func SerializeJSON(treeRoot *Node, tokens []Token, pretty bool) ([]byte, error) {
	return serializeResult(SerializeMeta{}, treeRoot, nil, tokens, nil, pretty, SnapshotOptions{IncludeTree: treeRoot != nil, IncludeTokens: tokens != nil})
}

// SortDiagnostics is a small helper used by callers before serializer output.
func SortDiagnostics(ds []diag.Diagnostic) []diag.Diagnostic {
	out := append([]diag.Diagnostic(nil), ds...)
	sort.SliceStable(out, func(i, j int) bool {
		if c := out[i].Range.Compare(out[j].Range); c != 0 {
			return c < 0
		}
		if out[i].Code != out[j].Code {
			return out[i].Code < out[j].Code
		}
		return out[i].Message < out[j].Message
	})
	return out
}

var _ = bytes.Equal
