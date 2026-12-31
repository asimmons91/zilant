// Package rbssyntaxgen validates Zilant's strict JSON RBS syntax schema and
// generates deterministic Go token/node/diagnostic definitions and visitors.
// It is maintainer-only and never compiled into the shipped zilant binary.
package rbssyntaxgen

import (
	"bytes"
	"crypto/sha256"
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
	providers = map[string]bool{"rbs": true}
	reserved  = map[string]bool{
		"TokenKind": true, "NodeKind": true, "DiagnosticSpec": true, "DiagnosticSpecs": true,
		"AllTokenKinds": true, "AllNodeKinds": true, "AllDiagnosticSpecs": true,
		"Walk": true, "Visitor": true, "EnterLeaveVisitor": true, "WalkEnterLeave": true,
		"SerializerSchemaVersion": true, "SnapshotOptions": true, "DefaultSnapshotOptions": true,
		"SerializeResult": true, "SerializeJSON": true, "Token": true, "Node": true,
		"Span": true, "TokenFlags": true, "NodeFlags": true, "SerializeMeta": true,
	}
)

func Load(dir string) (*Schema, error) {
	if dir == "" {
		dir = "internal/rbssyntax/schema"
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
	unique := func(seen map[string]bool, name, kind, label string) error {
		if !identRe.MatchString(name) {
			return fmt.Errorf("invalid Go identifier %q", name)
		}
		if !kindRe.MatchString(kind) {
			return fmt.Errorf("%s: invalid kind %q", name, kind)
		}
		genPrefix := "Token"
		if label == "node" {
			genPrefix = "Node"
		}
		if reserved[genPrefix+name] {
			return fmt.Errorf("reserved schema identifier %q", genPrefix+name)
		}
		if seen[name] {
			return fmt.Errorf("duplicate schema identifier %q", name)
		}
		seen[name] = true
		return nil
	}
	seenTokens, tokValues := map[string]bool{}, map[string]bool{}
	for _, t := range s.Tokens {
		if err := unique(seenTokens, t.Name, t.Kind, "token"); err != nil {
			return err
		}
		if tokValues[t.Kind] {
			return fmt.Errorf("duplicate token kind %q", t.Kind)
		}
		tokValues[t.Kind] = true
	}
	seenNodes, nodeValues := map[string]bool{}, map[string]bool{}
	for _, n := range s.Nodes {
		if err := unique(seenNodes, n.Name, n.Kind, "node"); err != nil {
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
		if !strings.HasPrefix(d.Code, d.Provider+"/") {
			return fmt.Errorf("diagnostic %q code/provider mismatch (provider %q)", d.Code, d.Provider)
		}
		if d.Provider == "rbs" && d.DefaultSeverity != "error" {
			return fmt.Errorf("diagnostic %q must have error severity for provider rbs", d.Code)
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
	b.WriteString("// Code generated by zilant-rbs-syntax-gen; DO NOT EDIT.\n\npackage rbssyntax\n\n")
	b.WriteString("import \"github.com/asimmons91/zilant/internal/diag\"\n\n")
	b.WriteString("// TokenKind is a generated lexical RBS token kind.\ntype TokenKind string\n\nconst (\n")
	for _, t := range tokens {
		fmt.Fprintf(&b, "\tToken%s TokenKind = %q\n", t.Name, t.Kind)
	}
	b.WriteString(")\n\nvar AllTokenKinds = []TokenKind{\n")
	for _, t := range tokens {
		fmt.Fprintf(&b, "\tToken%s,\n", t.Name)
	}
	b.WriteString("}\n\n// NodeKind is a generated RBS concrete/semantic node kind.\ntype NodeKind string\n\nconst (\n")
	for _, n := range nodes {
		fmt.Fprintf(&b, "\tNode%s NodeKind = %q\n", n.Name, n.Kind)
	}
	b.WriteString(")\n\nvar AllNodeKinds = []NodeKind{\n")
	for _, n := range nodes {
		fmt.Fprintf(&b, "\tNode%s,\n", n.Name)
	}
	b.WriteString("}\n\n// DiagnosticSpec is a generated RBS diagnostic catalog entry.\ntype DiagnosticSpec struct {\n\tCode string\n\tTitle string\n\tSummary string\n\tDefaultSeverity string\n\tProvider string\n\tPreset string\n}\n\n")
	b.WriteString("var DiagnosticSpecs = map[string]DiagnosticSpec{\n")
	for _, d := range diags {
		fmt.Fprintf(&b, "\t%q: {Code: %q, Title: %q, Summary: %q, DefaultSeverity: %q, Provider: %q, Preset: %q},\n", d.Code, d.Code, d.Title, d.Summary, d.DefaultSeverity, d.Provider, d.Preset)
	}
	b.WriteString("}\n\nvar AllDiagnosticSpecs = []DiagnosticSpec{\n")
	for _, d := range diags {
		fmt.Fprintf(&b, "\tDiagnosticSpecs[%q],\n", d.Code)
	}
	b.WriteString("}\n\n")
	b.WriteString(`// Visitor is the generated generic RBS tree visitor interface.
type Visitor interface {
	VisitNode(*Node) bool
	VisitToken(*Token) bool
}

// Walk traverses an RBS tree depth-first in source order.
func Walk(root *Node, v Visitor) {
	if root == nil || v == nil || !v.VisitNode(root) {
		return
	}
	if root.Token != nil {
		v.VisitToken(root.Token)
	}
	for _, child := range root.Children {
		Walk(child, v)
	}
}

// EnterLeaveVisitor receives enter/leave callbacks during traversal.
type EnterLeaveVisitor interface {
	EnterNode(*Node) bool
	LeaveNode(*Node)
}

// WalkEnterLeave traverses an RBS tree depth-first with enter/leave callbacks.
func WalkEnterLeave(root *Node, v EnterLeaveVisitor) {
	if root == nil || v == nil || !v.EnterNode(root) {
		return
	}
	for _, child := range root.Children {
		WalkEnterLeave(child, v)
	}
	v.LeaveNode(root)
}

// SerializerSchemaVersion is the deterministic RBS serializer schema version.
const SerializerSchemaVersion = 1

// SerializeResult emits deterministic versioned JSON for an RBS parse result.
func SerializeResult(meta SerializeMeta, treeRoot, programRoot *Node, tokens []Token, diags []diag.Diagnostic, pretty bool, opts SnapshotOptions) ([]byte, error) {
	return serializeResult(meta, treeRoot, programRoot, tokens, diags, pretty, opts)
}
`)
	out, err := format.Source(b.Bytes())
	if err != nil {
		return nil, fmt.Errorf("format generated RBS code: %w", err)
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
		return fmt.Errorf("%s is out of date (want sha256 %s); run cmd/zilant-rbs-syntax-gen", outFile, hex.EncodeToString(sum[:]))
	}
	return nil
}

func Write(schemaDir, outFile string) error {
	s, err := Load(schemaDir)
	if err != nil {
		return err
	}
	want, err := Generate(s)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(outFile), 0o755); err != nil {
		return err
	}
	return os.WriteFile(outFile, want, 0o644)
}
