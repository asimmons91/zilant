// Package index implements F19 immutable per-game-root semantic index
// snapshots, canonical qualified entity IDs, declarations/references, static
// render-target symbols, metadata/RBS/type/load-graph joins, stable query
// contracts, and in-memory incremental update primitives.
//
// It is pure static analysis: no project/engine/SDK code is executed, no files
// are written, no network/persistent cache is used, and no lint/LSP behavior is
// implemented.
package index

import (
	"context"
	"errors"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/engine"
	"github.com/asimmons91/zilant/internal/loadgraph"
	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/parser"
	"github.com/asimmons91/zilant/internal/rbssigs"
	"github.com/asimmons91/zilant/internal/syntax"
	"github.com/asimmons91/zilant/internal/typecheck"
	"github.com/asimmons91/zilant/internal/workspace"
)

const SchemaVersion = 1

// ErrStaleResult indicates a query/update result was produced by a superseded
// snapshot revision/generation.
var ErrStaleResult = errors.New("index: stale snapshot result")

const (
	DefaultMaxFiles         = 10000
	DefaultMaxTotalBytes    = 64 << 20
	DefaultMaxSymbols       = 200000
	DefaultMaxDeclarations  = 200000
	DefaultMaxReferences    = 300000
	DefaultMaxRelations     = 100000
	DefaultMaxDiagnostics   = 1000
	DefaultMaxNestingDepth  = 64
	DefaultMaxQueryResults  = 1000
	DefaultMaxRenderTargets = 10000
)

// ContextStatus distinguishes full project indexing from limited/immediate
// single-file or fallback contexts.
type ContextStatus string

const (
	ContextFullProject       ContextStatus = "full-project"
	ContextSyntaxOnly        ContextStatus = "syntax-only"
	ContextWorkspaceFallback ContextStatus = "workspace-fallback"
	ContextSingleFile        ContextStatus = "single-file"
	ContextStdinVirtual      ContextStatus = "stdin-virtual"
)

// SymbolKind identifies canonical entity symbol kinds.
type SymbolKind string

const (
	SymbolClass           SymbolKind = "class"
	SymbolModule          SymbolKind = "module"
	SymbolInterface       SymbolKind = "interface"
	SymbolTypeAlias       SymbolKind = "type-alias"
	SymbolConstant        SymbolKind = "constant"
	SymbolGlobal          SymbolKind = "global"
	SymbolInstanceMethod  SymbolKind = "instance-method"
	SymbolSingletonMethod SymbolKind = "singleton-method"
	SymbolModuleFunction  SymbolKind = "module-function"
	SymbolAttribute       SymbolKind = "attribute"
	SymbolAlias           SymbolKind = "alias"
	SymbolMixin           SymbolKind = "mixin"
	SymbolField           SymbolKind = "field"
)

func IsCallableKind(k SymbolKind) bool {
	switch k {
	case SymbolInstanceMethod, SymbolSingletonMethod, SymbolModuleFunction, SymbolAttribute, SymbolAlias:
		return true
	}
	return false
}

func IsTypeNamespaceKind(k SymbolKind) bool {
	switch k {
	case SymbolClass, SymbolModule, SymbolInterface, SymbolTypeAlias, SymbolConstant, SymbolGlobal:
		return true
	}
	return false
}

// SymbolStatus and query statuses preserve unknown/dynamic/ambiguous/partial
// distinctions; unavailable/absent values are never promoted to definitive.
type SymbolStatus string

const (
	StatusDefinitive     SymbolStatus = "definitive"
	StatusAmbiguous      SymbolStatus = "ambiguous"
	StatusDynamic        SymbolStatus = "dynamic"
	StatusUnknown        SymbolStatus = "unknown"
	StatusPartial        SymbolStatus = "partial"
	StatusUnavailable    SymbolStatus = "unavailable"
	StatusAbsent         SymbolStatus = "absent"
	StatusUncertain      SymbolStatus = "uncertain"
	StatusNotIndexed     SymbolStatus = "not-indexed"
	StatusFallbackGlobal SymbolStatus = "fallback-global"
	StatusConditional    SymbolStatus = "conditional"
	StatusUnreachable    SymbolStatus = "unreachable"
)

// SourceKind records which input layer produced a declaration/occurrence.
type SourceKind string

const (
	SourceRuby             SourceKind = "ruby"
	SourceInlineRBS        SourceKind = "inline-rbs"
	SourceProjectRBS       SourceKind = "project-rbs"
	SourceProfileSignature SourceKind = "profile-signature"
	SourceFallback         SourceKind = "fallback-global"
)

// Location uses canonical F06 FileID / relative path / shared spans/ranges.
// Bundled profile signature locations use a synthetic deterministic FileID
// with Scope.Kind="profile-signature" and Scope.Root=profileID.
type Location struct {
	FileID  workspace.FileID `json:"fileId"`
	Path    string           `json:"path"`
	RawPath string           `json:"rawPath,omitempty"`
	Span    syntax.Span      `json:"span"`
	Range   diag.Range       `json:"range"`
}

// Declaration is one declaration occurrence for a symbol or RBS declaration.
type Declaration struct {
	ID                 string         `json:"id"`
	SymbolID           string         `json:"symbolId"`
	Kind               SymbolKind     `json:"kind"`
	RawKind            string         `json:"rawKind,omitempty"`
	Source             SourceKind     `json:"source"`
	Layer              string         `json:"layer,omitempty"`
	Owner              string         `json:"owner,omitempty"`
	Name               string         `json:"name,omitempty"`
	Visibility         string         `json:"visibility,omitempty"`
	OriginalVisibility string         `json:"-"`
	Superclass         string         `json:"superclass,omitempty"`
	AliasTarget        string         `json:"aliasTarget,omitempty"`
	AttributeKind      string         `json:"attributeKind,omitempty"`
	Conditional        bool           `json:"conditional,omitempty"`
	TypeParams         []string       `json:"typeParams,omitempty"`
	Signature          *SignatureInfo `json:"signature,omitempty"`
	Location           Location       `json:"location"`
	Provenance         []string       `json:"provenance,omitempty"`
}

// SignatureInfo is a bounded semantic summary of an F13 RBS method
// declaration; it never duplicates the F13 parser/type checker.
type SignatureInfo struct {
	MethodKind string   `json:"methodKind,omitempty"`
	ParamCount int      `json:"paramCount,omitempty"`
	ParamNames []string `json:"paramNames,omitempty"`
	ReturnType string   `json:"returnType,omitempty"`
	Untyped    bool     `json:"untyped,omitempty"`
	Overloaded bool     `json:"overloaded,omitempty"`
}

func (d Declaration) clone() Declaration {
	cp := d
	cp.TypeParams = append([]string(nil), d.TypeParams...)
	if d.Signature != nil {
		s := *d.Signature
		s.ParamNames = append([]string(nil), d.Signature.ParamNames...)
		cp.Signature = &s
	}
	cp.Provenance = append([]string(nil), d.Provenance...)
	return cp
}

// Symbol aggregates all declaration locations for one canonical entity ID.
type Symbol struct {
	ID            string        `json:"id"`
	Name          string        `json:"name"`
	QualifiedName string        `json:"qualifiedName"`
	Kind          SymbolKind    `json:"kind"`
	Owner         string        `json:"owner,omitempty"`
	Status        SymbolStatus  `json:"status"`
	Confidence    string        `json:"confidence,omitempty"`
	Reopened      bool          `json:"reopened,omitempty"`
	Conflicting   bool          `json:"conflicting,omitempty"`
	Aliases       []string      `json:"aliases,omitempty"`
	TypeParams    []string      `json:"typeParams,omitempty"`
	Declarations  []Declaration `json:"declarations,omitempty"`
	Superclass    string        `json:"superclass,omitempty"`
	Includes      []string      `json:"includes,omitempty"`
	Extends       []string      `json:"extends,omitempty"`
	Prepends      []string      `json:"prepends,omitempty"`
	AliasTarget   string        `json:"aliasTarget,omitempty"`
	Sources       []SourceKind  `json:"sources,omitempty"`
	Provenance    []string      `json:"provenance,omitempty"`
}

func (s Symbol) clone() Symbol {
	cp := s
	cp.Aliases = append([]string(nil), s.Aliases...)
	cp.TypeParams = append([]string(nil), s.TypeParams...)
	cp.Declarations = make([]Declaration, len(s.Declarations))
	for i, d := range s.Declarations {
		cp.Declarations[i] = d.clone()
	}
	cp.Includes = append([]string(nil), s.Includes...)
	cp.Extends = append([]string(nil), s.Extends...)
	cp.Prepends = append([]string(nil), s.Prepends...)
	cp.Sources = append([]SourceKind(nil), s.Sources...)
	cp.Provenance = append([]string(nil), s.Provenance...)
	return cp
}

// AmbiguityRecord records dynamic/ambiguous metaprogrammed or unresolved
// declarations. They never fabricate definitive symbols/definitions.
type AmbiguityRecord struct {
	ID         string       `json:"id,omitempty"`
	Owner      string       `json:"owner,omitempty"`
	Name       string       `json:"name,omitempty"`
	Kind       string       `json:"kind"`
	Status     SymbolStatus `json:"status"`
	Reason     string       `json:"reason,omitempty"`
	Source     SourceKind   `json:"source"`
	Location   Location     `json:"location"`
	Provenance []string     `json:"provenance,omitempty"`
}

func (a AmbiguityRecord) clone() AmbiguityRecord {
	cp := a
	cp.Provenance = append([]string(nil), a.Provenance...)
	return cp
}

// ReferenceKind classifies statically identifiable reference occurrences.
type ReferenceKind string

const (
	ReferenceConstant   ReferenceKind = "constant"
	ReferenceMethodCall ReferenceKind = "method-call"
	ReferenceType       ReferenceKind = "type"
	ReferenceMixin      ReferenceKind = "mixin"
	ReferenceAlias      ReferenceKind = "alias"
	ReferenceRequire    ReferenceKind = "require"
)

type ReferenceStatus string

const (
	RefResolved       ReferenceStatus = "resolved"
	RefFallbackGlobal ReferenceStatus = "fallback-global"
	RefUnknown        ReferenceStatus = "unknown"
	RefAmbiguous      ReferenceStatus = "ambiguous"
	RefDynamic        ReferenceStatus = "dynamic"
	RefNotIndexed     ReferenceStatus = "not-indexed"
)

type Reference struct {
	ID              string           `json:"id"`
	Kind            ReferenceKind    `json:"kind"`
	Name            string           `json:"name"`
	Receiver        string           `json:"receiver,omitempty"`
	TargetID        string           `json:"targetId,omitempty"`
	TargetFile      workspace.FileID `json:"targetFile,omitempty"`
	HasTargetFile   bool             `json:"hasTargetFile,omitempty"`
	Status          ReferenceStatus  `json:"status"`
	Source          SourceKind       `json:"source"`
	Location        Location         `json:"location"`
	EnclosingSymbol string           `json:"enclosingSymbol,omitempty"`
	Provenance      []string         `json:"provenance,omitempty"`
}

func (r Reference) clone() Reference {
	cp := r
	cp.Provenance = append([]string(nil), r.Provenance...)
	return cp
}

type RelationKind string

const (
	RelationSuperclass RelationKind = "superclass"
	RelationInclude    RelationKind = "include"
	RelationExtend     RelationKind = "extend"
	RelationPrepend    RelationKind = "prepend"
	RelationAlias      RelationKind = "alias"
)

type Relation struct {
	ID         string          `json:"id"`
	Kind       RelationKind    `json:"kind"`
	SourceID   string          `json:"sourceId"`
	TargetID   string          `json:"targetId,omitempty"`
	TargetName string          `json:"targetName,omitempty"`
	Status     ReferenceStatus `json:"status"`
	Source     SourceKind      `json:"source"`
	Location   Location        `json:"location"`
	Provenance []string        `json:"provenance,omitempty"`
}

func (r Relation) clone() Relation {
	cp := r
	cp.Provenance = append([]string(nil), r.Provenance...)
	return cp
}

// Render-target symbols (outputs[:name] / args.outputs[:name]).
type RenderTargetOccurrenceKind string

const (
	RenderTargetDeclaration RenderTargetOccurrenceKind = "declaration"
	RenderTargetOccurrenceK RenderTargetOccurrenceKind = "occurrence"
)

type RenderTargetOccurrence struct {
	Symbol       string                     `json:"symbol"`
	ID           string                     `json:"id"`
	Kind         RenderTargetOccurrenceKind `json:"kind"`
	ReceiverForm string                     `json:"receiverForm"`
	Source       SourceKind                 `json:"source"`
	Location     Location                   `json:"location"`
	Provenance   []string                   `json:"provenance,omitempty"`
}

func (o RenderTargetOccurrence) clone() RenderTargetOccurrence {
	cp := o
	cp.Provenance = append([]string(nil), o.Provenance...)
	return cp
}

type RenderTargetSymbol struct {
	ID           string                   `json:"id"`
	Name         string                   `json:"name"`
	Status       SymbolStatus             `json:"status"`
	Declarations []RenderTargetOccurrence `json:"declarations,omitempty"`
	Occurrences  []RenderTargetOccurrence `json:"occurrences,omitempty"`
	Locations    []RenderTargetOccurrence `json:"locations,omitempty"`
	Provenance   []string                 `json:"provenance,omitempty"`
}

func (r RenderTargetSymbol) clone() RenderTargetSymbol {
	cp := r
	cp.Declarations = cloneRTocc(r.Declarations)
	cp.Occurrences = cloneRTocc(r.Occurrences)
	cp.Locations = cloneRTocc(r.Locations)
	cp.Provenance = append([]string(nil), r.Provenance...)
	return cp
}

func cloneRTocc(in []RenderTargetOccurrence) []RenderTargetOccurrence {
	if in == nil {
		return nil
	}
	out := make([]RenderTargetOccurrence, len(in))
	for i, o := range in {
		out[i] = o.clone()
	}
	return out
}

type RenderTargetSkipKind string

const (
	RenderTargetSkipDynamic     RenderTargetSkipKind = "dynamic-key"
	RenderTargetSkipNonSymbol   RenderTargetSkipKind = "non-symbol-key"
	RenderTargetSkipMultiArg    RenderTargetSkipKind = "multiple-arguments"
	RenderTargetSkipBadReceiver RenderTargetSkipKind = "unrecognized-receiver"
)

type RenderTargetSkip struct {
	Kind         RenderTargetSkipKind `json:"kind"`
	Reason       string               `json:"reason,omitempty"`
	Source       SourceKind           `json:"source"`
	Location     Location             `json:"location"`
	ReceiverForm string               `json:"receiverForm,omitempty"`
}

func (s RenderTargetSkip) clone() RenderTargetSkip { return s }

// Local lexical binding metadata (params/local variables/block params).
type LocalBinding struct {
	Name      string      `json:"name"`
	Kind      string      `json:"kind"` // param | block-param | local
	ScopeID   string      `json:"scopeId"`
	ScopeSpan syntax.Span `json:"scopeSpan,omitempty"`
	Source    SourceKind  `json:"source"`
	Location  Location    `json:"location"`
}

// FileStatus describes index completeness per file.
type FileStatus string

const (
	FileIndexed       FileStatus = "indexed"
	FileSyntaxOnly    FileStatus = "syntax-only"
	FileNotIndexed    FileStatus = "not-indexed"
	FileCompiled      FileStatus = "compiled-target"
	FileNotApplicable FileStatus = "not-applicable"
	FilePartial       FileStatus = "partial"
	FileError         FileStatus = "error"
)

type FileSummary struct {
	ID                    workspace.FileID             `json:"id"`
	Path                  string                       `json:"path"`
	RawPath               string                       `json:"rawPath,omitempty"`
	Role                  workspace.Role               `json:"role"`
	Language              workspace.Language           `json:"language"`
	Status                FileStatus                   `json:"status"`
	ParseStatus           string                       `json:"parseStatus,omitempty"`
	SourceSHA256          string                       `json:"sourceSha256,omitempty"`
	SourceBytes           int                          `json:"sourceBytes,omitempty"`
	SymbolCount           int                          `json:"symbolCount"`
	DeclarationCount      int                          `json:"declarationCount"`
	ReferenceCount        int                          `json:"referenceCount"`
	RenderTargetCount     int                          `json:"renderTargetCount"`
	RelationCount         int                          `json:"-"`
	DeclarationsObserved  int                          `json:"-"`
	ReferencesObserved    int                          `json:"-"`
	RelationsObserved     int                          `json:"-"`
	RenderTargetsObserved int                          `json:"-"`
	ConsumedFileBudget    bool                         `json:"-"`
	ParseLimitPhases      []string                     `json:"-"`
	NestingLimitPhases    []string                     `json:"-"`
	Diagnostics           []diag.Diagnostic            `json:"diagnostics,omitempty"`
	DiagnosticsObserved   int                          `json:"-"`
	Reachability          loadgraph.ReachabilityStatus `json:"reachability,omitempty"`
	BootReachable         bool                         `json:"bootReachable,omitempty"`
	ExplicitTestRoots     []string                     `json:"explicitTestRoots,omitempty"`
	ConditionalCandidate  bool                         `json:"conditionalCandidate,omitempty"`
}

func (f FileSummary) clone() FileSummary {
	cp := f
	cp.Diagnostics = diag.Normalize(append([]diag.Diagnostic(nil), f.Diagnostics...))
	cp.ExplicitTestRoots = append([]string(nil), f.ExplicitTestRoots...)
	cp.ParseLimitPhases = append([]string(nil), f.ParseLimitPhases...)
	cp.NestingLimitPhases = append([]string(nil), f.NestingLimitPhases...)
	return cp
}

// LimitStatus reports deterministic internal limit truncation.
type LimitStatus struct {
	Kind     string `json:"kind"`
	Limit    int    `json:"limit"`
	Observed int    `json:"observed"`
	Phase    string `json:"phase,omitempty"`
}

type Options struct {
	Context               context.Context
	Metadata              *metadata.Registry
	Signatures            *rbssigs.ProfileView
	TypeEnvironment       *typecheck.Environment
	Engine                *engine.ResolvedEngine
	Parser                parser.Options
	RBSFiles              []RBSInput
	ConfigRBSPaths        []string
	SkipBundledSignatures bool
	Discovery             workspace.DiscoveryOptions
	LoadGraphOptions      loadgraph.Options
	MaxFiles              int
	MaxTotalBytes         int
	MaxSymbols            int
	MaxDeclarations       int
	MaxReferences         int
	MaxRelations          int
	MaxDiagnostics        int
	MaxNestingDepth       int
	MaxQueryResults       int
	MaxRenderTargets      int
}

type RBSInput struct {
	// Root optionally scopes an explicit project RBS input to one canonical
	// game/fallback root. With multiple roots, explicit relative inputs are
	// ignored unless Root is set to prevent cross-root leakage.
	Root    string
	Path    string
	Content []byte
}

func (o Options) normalized() Options {
	if o.Context == nil {
		o.Context = context.Background()
	}
	if o.MaxFiles <= 0 {
		o.MaxFiles = DefaultMaxFiles
	}
	if o.MaxTotalBytes <= 0 {
		o.MaxTotalBytes = DefaultMaxTotalBytes
	}
	if o.MaxSymbols <= 0 {
		o.MaxSymbols = DefaultMaxSymbols
	}
	if o.MaxDeclarations <= 0 {
		o.MaxDeclarations = DefaultMaxDeclarations
	}
	if o.MaxReferences <= 0 {
		o.MaxReferences = DefaultMaxReferences
	}
	if o.MaxRelations <= 0 {
		o.MaxRelations = DefaultMaxRelations
	}
	if o.MaxDiagnostics <= 0 {
		o.MaxDiagnostics = DefaultMaxDiagnostics
	}
	if o.MaxNestingDepth <= 0 {
		o.MaxNestingDepth = DefaultMaxNestingDepth
	}
	if o.MaxQueryResults <= 0 {
		o.MaxQueryResults = DefaultMaxQueryResults
	}
	if o.MaxRenderTargets <= 0 {
		o.MaxRenderTargets = DefaultMaxRenderTargets
	}
	o.ConfigRBSPaths = append([]string(nil), o.ConfigRBSPaths...)
	o.RBSFiles = append([]RBSInput(nil), o.RBSFiles...)
	return o
}

func effectiveContext(ctx context.Context, opts Options) context.Context {
	if opts.Context != nil && opts.Context != context.Background() &&
		(ctx == nil || ctx == context.Background() || ctx == context.TODO()) {
		return opts.Context
	}
	if ctx != nil {
		return ctx
	}
	if opts.Context != nil {
		return opts.Context
	}
	return context.Background()
}
