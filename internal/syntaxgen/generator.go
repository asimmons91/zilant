// Package syntaxgen validates Zilant's strict JSON syntax schema and generates
// deterministic Go token/node/diagnostic definitions. It is maintainer-only and
// never compiled into the shipped zilant binary.
package syntaxgen

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/asimmons91/zilant/internal/metadata"
)

//go:embed serializer.go.tmpl
var serializerTemplate string

type TokenDef struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Description string `json:"description,omitempty"`
}
type NodeDef struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}
type DiagnosticDef struct {
	Code            string `json:"code"`
	Title           string `json:"title"`
	Summary         string `json:"summary,omitempty"`
	DefaultSeverity string `json:"defaultSeverity"`
	Provider        string `json:"provider"`
	Preset          string `json:"preset,omitempty"`
}
type tokenFile struct {
	SchemaVersion int        `json:"schemaVersion"`
	Tokens        []TokenDef `json:"tokens"`
}
type nodeFile struct {
	SchemaVersion int       `json:"schemaVersion"`
	Nodes         []NodeDef `json:"nodes"`
}
type diagFile struct {
	SchemaVersion int             `json:"schemaVersion"`
	Diagnostics   []DiagnosticDef `json:"diagnostics"`
}

type Schema struct {
	Tokens      []TokenDef
	Nodes       []NodeDef
	Diagnostics []DiagnosticDef
}

var (
	identRe   = regexp.MustCompile(`^[A-Z][A-Za-z0-9]*$`)
	kindRe    = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	diagRe    = regexp.MustCompile(`^[a-z][a-z0-9-]*/[a-z0-9][a-z0-9-]*$`)
	severity  = map[string]bool{"error": true, "warning": true, "info": true, "hint": true}
	providers = map[string]bool{"syntax": true}
)

func Load(dir string) (*Schema, error) {
	if dir == "" {
		dir = "internal/syntax/schema"
	}
	var tf tokenFile
	if err := decode(filepath.Join(dir, "tokens.json"), &tf); err != nil {
		return nil, err
	}
	var nf nodeFile
	if err := decode(filepath.Join(dir, "nodes.json"), &nf); err != nil {
		return nil, err
	}
	var df diagFile
	if err := decode(filepath.Join(dir, "diagnostics.json"), &df); err != nil {
		return nil, err
	}
	for name, v := range map[string]int{"tokens.json": tf.SchemaVersion, "nodes.json": nf.SchemaVersion, "diagnostics.json": df.SchemaVersion} {
		if v != 1 {
			return nil, fmt.Errorf("%s: unsupported schemaVersion %d (want 1)", name, v)
		}
	}
	s := &Schema{Tokens: tf.Tokens, Nodes: nf.Nodes, Diagnostics: df.Diagnostics}
	if err := s.Validate(); err != nil {
		return nil, err
	}
	return s, nil
}

func decode(path string, dst any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", filepath.Base(path), err)
	}
	if err := metadata.DecodeStrict(b, dst, false); err != nil {
		return fmt.Errorf("decode %s: %w", filepath.Base(path), err)
	}
	return nil
}

func (s *Schema) Validate() error {
	if len(s.Tokens) == 0 || len(s.Nodes) == 0 || len(s.Diagnostics) == 0 {
		return fmt.Errorf("schema must define tokens, nodes, and diagnostics")
	}
	checkUnique := func(seen map[string]bool, name, value string) error {
		if !identRe.MatchString(name) {
			return fmt.Errorf("invalid Go identifier %q", name)
		}
		if !kindRe.MatchString(value) {
			return fmt.Errorf("%s: invalid kind %q", name, value)
		}
		switch name {
		case "TokenKind", "NodeKind", "DiagnosticSpec", "DiagnosticSpecs", "AllTokenKinds", "AllNodeKinds",
			"AllDiagnosticSpecs", "Walk", "Visitor", "EnterLeaveVisitor", "WalkEnterLeave",
			"SerializerSchemaVersion", "SnapshotOptions", "DefaultSnapshotOptions", "SerializeResult", "SerializeJSON":
			return fmt.Errorf("reserved schema identifier %q", name)
		}
		if seen[name] {
			return fmt.Errorf("duplicate schema identifier %q", name)
		}
		seen[name] = true
		return nil
	}
	seenTokens := map[string]bool{}
	tokValues := map[string]bool{}
	for _, t := range s.Tokens {
		if err := checkUnique(seenTokens, t.Name, t.Kind); err != nil {
			return err
		}
		if tokValues[t.Kind] {
			return fmt.Errorf("duplicate token kind %q", t.Kind)
		}
		tokValues[t.Kind] = true
	}
	seenNodes := map[string]bool{}
	nodeValues := map[string]bool{}
	for _, n := range s.Nodes {
		if err := checkUnique(seenNodes, n.Name, n.Kind); err != nil {
			return err
		}
		if nodeValues[n.Kind] {
			return fmt.Errorf("duplicate node kind %q", n.Kind)
		}
		nodeValues[n.Kind] = true
	}
	seenCodes := map[string]bool{}
	for _, d := range s.Diagnostics {
		if !diagRe.MatchString(d.Code) {
			return fmt.Errorf("invalid diagnostic code %q", d.Code)
		}
		if seenCodes[d.Code] {
			return fmt.Errorf("duplicate diagnostic code %q", d.Code)
		}
		seenCodes[d.Code] = true
		if strings.TrimSpace(d.Title) == "" || strings.TrimSpace(d.Summary) == "" {
			return fmt.Errorf("diagnostic %q missing title/summary", d.Code)
		}
		if !severity[d.DefaultSeverity] || !providers[d.Provider] {
			return fmt.Errorf("diagnostic %q invalid severity/provider", d.Code)
		}
		if d.Preset != "" && d.Preset != "recommended" && d.Preset != "none" {
			return fmt.Errorf("diagnostic %q invalid preset %q", d.Code, d.Preset)
		}
	}
	return nil
}

func Generate(s *Schema) ([]byte, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	tokens := append([]TokenDef(nil), s.Tokens...)
	sort.Slice(tokens, func(i, j int) bool { return tokens[i].Name < tokens[j].Name })
	nodes := append([]NodeDef(nil), s.Nodes...)
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].Name < nodes[j].Name })
	diags := append([]DiagnosticDef(nil), s.Diagnostics...)
	sort.Slice(diags, func(i, j int) bool { return diags[i].Code < diags[j].Code })
	var b bytes.Buffer
	b.WriteString("// Code generated by zilant-syntax-gen; DO NOT EDIT.\n\n")
	b.WriteString("package syntax\n\n")
	b.WriteString("import (\n\t\"encoding/json\"\n\t\"sort\"\n\n\t\"github.com/asimmons91/zilant/internal/diag\"\n)\n\n")
	b.WriteString("// TokenKind is a generated lexical token kind.\n")
	b.WriteString("type TokenKind string\n\n")
	b.WriteString("const (\n")
	for _, t := range tokens {
		fmt.Fprintf(&b, "\tToken%s TokenKind = %q\n", t.Name, t.Kind)
	}
	b.WriteString(")\n\n")
	b.WriteString("var AllTokenKinds = []TokenKind{\n")
	for _, t := range tokens {
		fmt.Fprintf(&b, "\tToken%s,\n", t.Name)
	}
	b.WriteString("}\n\n")
	b.WriteString("// NodeKind is a generated concrete/semantic syntax node kind.\n")
	b.WriteString("type NodeKind string\n\n")
	b.WriteString("const (\n")
	for _, n := range nodes {
		fmt.Fprintf(&b, "\tNode%s NodeKind = %q\n", n.Name, n.Kind)
	}
	b.WriteString(")\n\n")
	b.WriteString("var AllNodeKinds = []NodeKind{\n")
	for _, n := range nodes {
		fmt.Fprintf(&b, "\tNode%s,\n", n.Name)
	}
	b.WriteString("}\n\n")
	b.WriteString("// DiagnosticSpec is a generated diagnostic catalog entry.\n")
	b.WriteString("type DiagnosticSpec struct {\n\tCode string\n\tTitle string\n\tSummary string\n\tDefaultSeverity string\n\tProvider string\n\tPreset string\n}\n\n")
	b.WriteString("var DiagnosticSpecs = map[string]DiagnosticSpec{\n")
	for _, d := range diags {
		fmt.Fprintf(&b, "\t%q: {Code: %q, Title: %q, Summary: %q, DefaultSeverity: %q, Provider: %q, Preset: %q},\n", d.Code, d.Code, d.Title, d.Summary, d.DefaultSeverity, d.Provider, d.Preset)
	}
	b.WriteString("}\n\n")
	b.WriteString("var AllDiagnosticSpecs = []DiagnosticSpec{\n")
	for _, d := range diags {
		fmt.Fprintf(&b, "\tDiagnosticSpecs[%q],\n", d.Code)
	}
	b.WriteString("}\n\n")
	b.WriteString("// Visitor is the generated generic syntax tree visitor interface.\n")
	b.WriteString("type Visitor interface {\n\tVisitNode(*Node) bool\n\tVisitToken(*Token) bool\n}\n\n")
	b.WriteString("// Walk traverses a syntax tree depth-first in source order using the generated visitor interface.\n")
	b.WriteString("func Walk(root *Node, v Visitor) {\n\tif root == nil || v == nil {\n\t\treturn\n\t}\n\tif !v.VisitNode(root) {\n\t\treturn\n\t}\n\tif root.Token != nil {\n\t\tv.VisitToken(root.Token)\n\t}\n\tfor _, child := range root.Children {\n\t\tWalk(child, v)\n\t}\n}\n\n")
	b.WriteString("// EnterLeaveVisitor is the generated enter/leave traversal interface.\n")
	b.WriteString("type EnterLeaveVisitor interface {\n\tEnterNode(*Node) bool\n\tLeaveNode(*Node)\n}\n\n")
	b.WriteString("// WalkEnterLeave traverses a syntax tree depth-first with enter/leave callbacks.\n")
	b.WriteString("func WalkEnterLeave(root *Node, v EnterLeaveVisitor) {\n\tif root == nil || v == nil || !v.EnterNode(root) {\n\t\treturn\n\t}\n\tfor _, child := range root.Children {\n\t\tWalkEnterLeave(child, v)\n\t}\n\tv.LeaveNode(root)\n}\n\n")
	b.WriteString(serializerTemplate)
	out, err := format.Source(b.Bytes())
	if err != nil {
		return nil, fmt.Errorf("format generated code: %w", err)
	}
	return out, nil
}

func Check(schemaDir, outFile string) error {
	s, err := Load(schemaDir)
	if err != nil {
		return err
	}
	want, err := Generate(s)
	if err != nil {
		return err
	}
	got, err := os.ReadFile(outFile)
	if err != nil {
		return fmt.Errorf("read generated file %s: %w", outFile, err)
	}
	if !bytes.Equal(got, want) {
		sum := sha256.Sum256(want)
		return fmt.Errorf("%s is out of date (want sha256 %s); run cmd/zilant-syntax-gen", outFile, hex.EncodeToString(sum[:]))
	}
	return nil
}

func Write(schemaDir, outFile string) error {
	s, err := Load(schemaDir)
	if err != nil {
		return err
	}
	out, err := Generate(s)
	if err != nil {
		return err
	}
	if err := os.WriteFile(outFile, out, 0o644); err != nil {
		return err
	}
	return nil
}
