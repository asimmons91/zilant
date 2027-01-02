// Package loadgraph implements F18 static Ruby file-role classification,
// require/require_relative extraction/resolution, confirmed/conditional load
// graph construction, immutable snapshots, and reachability queries.
//
// It is pure static analysis: it never executes project/engine code, never
// writes files, never accesses the network or SDK, and emits no diagnostics.
package loadgraph

import (
	"context"

	"github.com/asimmons91/zilant/internal/engine"
	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/parser"
	"github.com/asimmons91/zilant/internal/syntax"
	"github.com/asimmons91/zilant/internal/workspace"
)

const (
	DefaultMaxFiles             = 100000
	DefaultMaxCalls             = 200000
	DefaultMaxEdges             = 200000
	DefaultMaxReachabilityDepth = 4096
	DefaultMaxParseErrors       = 1000
)

// Options configures one load-graph build. Zero values select deterministic
// documented defaults. Options are per-build and immutable while building.
type Options struct {
	Context              context.Context
	Layout               *workspace.Layout
	Registry             *metadata.Registry
	Engine               *engine.ResolvedEngine
	Parser               parser.Options
	ExplicitTests        []string
	Discovery            workspace.DiscoveryOptions
	MaxFiles             int
	MaxCalls             int
	MaxEdges             int
	MaxReachabilityDepth int
	MaxParseErrors       int
}

func (o Options) normalized() Options {
	if o.Context == nil {
		o.Context = context.Background()
	}
	if o.MaxFiles <= 0 {
		o.MaxFiles = DefaultMaxFiles
	}
	if o.MaxCalls <= 0 {
		o.MaxCalls = DefaultMaxCalls
	}
	if o.MaxEdges <= 0 {
		o.MaxEdges = DefaultMaxEdges
	}
	if o.MaxReachabilityDepth <= 0 {
		o.MaxReachabilityDepth = DefaultMaxReachabilityDepth
	}
	if o.MaxParseErrors <= 0 {
		o.MaxParseErrors = DefaultMaxParseErrors
	}
	o.ExplicitTests = append([]string(nil), o.ExplicitTests...)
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

// Callee names recognized for static load edges (F16 M3-LG-001..004).
const (
	CalleeRequire         = "require"
	CalleeRequireRelative = "require_relative"
)

// Receiver form labels stored in CallRecord (raw receiver source is not
// retained to avoid leaking arbitrary source expressions).
const (
	ReceiverImplicit    = ""
	ReceiverSelf        = "self"
	ReceiverGTK         = "$gtk"
	ReceiverUnsupported = "unsupported"
)

// TargetStatus is the F16-pinned resolution outcome. Unknown/dynamic path
// expressions never produce a Resolution record.
type TargetStatus string

const (
	TargetResolved       TargetStatus = "resolved"
	TargetCompiledTarget TargetStatus = "compiled-target"
	TargetMissingTarget  TargetStatus = "missing-target"
	TargetOutOfRoot      TargetStatus = "out-of-root"
	TargetAbsolute       TargetStatus = "absolute"
	TargetUnsupported    TargetStatus = "unsupported-target"
	TargetUnknown        TargetStatus = "unknown"
)

func allTargetStatuses() []TargetStatus {
	return []TargetStatus{
		TargetResolved, TargetCompiledTarget, TargetMissingTarget,
		TargetOutOfRoot, TargetAbsolute, TargetUnsupported, TargetUnknown,
	}
}

// ArgForm records the folded argument expression shape.
type ArgForm string

const (
	ArgStringLiteral ArgForm = "string-literal"
	ArgParenthesized ArgForm = "parenthesized"
	ArgConcat        ArgForm = "concat"
	ArgUnknown       ArgForm = "unknown"
)

// CallStatus records extraction outcome for one syntactic require call.
type CallStatus string

const (
	CallExtracted            CallStatus = "extracted"
	CallUnknown              CallStatus = "unknown"
	CallUnrecognizedReceiver CallStatus = "unrecognized-receiver"
	CallInvalidArguments     CallStatus = "invalid-arguments"
)

func allCallStatuses() []CallStatus {
	return []CallStatus{CallExtracted, CallUnknown, CallUnrecognizedReceiver, CallInvalidArguments}
}

// Conditional-context reason labels (F16 M3-LG-030).
const (
	ContextConditional = "conditional"
	ContextMethod      = "method"
	ContextLoop        = "loop"
	ContextBlock       = "block"
	ContextRescue      = "rescue"
	ContextEnsure      = "ensure"
)

// ParseStatus describes M1 parse/extraction availability for a file node.
type ParseStatus string

const (
	ParseNotApplicable    ParseStatus = "not-applicable"
	ParseParsed           ParseStatus = "parsed"
	ParseMalformed        ParseStatus = "malformed"
	ParseInvalidUTF8      ParseStatus = "invalid-utf8"
	ParseLimitExceeded    ParseStatus = "limit-exceeded"
	ParseCompiledTarget   ParseStatus = "compiled-target"
	ParseReadError        ParseStatus = "read-error"
	ParseSkippedLimit     ParseStatus = "skipped-limit"
	ParseNotIndexedNoRoot ParseStatus = "no-game-root"
	ParseOutOfScope       ParseStatus = "out-of-scope"
)

func allParseStatuses() []ParseStatus {
	return []ParseStatus{
		ParseNotApplicable, ParseParsed, ParseMalformed, ParseInvalidUTF8,
		ParseLimitExceeded, ParseCompiledTarget, ParseReadError,
		ParseSkippedLimit, ParseNotIndexedNoRoot, ParseOutOfScope,
	}
}

// Boot root statuses.
type BootRootStatus string

const (
	BootRootConfirmed             BootRootStatus = "confirmed"
	BootRootCandidateMissingEntry BootRootStatus = "candidate-missing-boot-entry"
	BootRootMissing               BootRootStatus = "missing-boot-entry"
	BootRootUnindexed             BootRootStatus = "boot-entry-unindexed"
	BootRootNoGameRoot            BootRootStatus = "no-game-root"
	BootRootSingleFile            BootRootStatus = "single-file"
)

// EdgeKind classifies graph edges.
type EdgeKind string

const (
	EdgeConfirmedBoot         EdgeKind = "confirmed-boot"
	EdgeConfirmedExplicitTest EdgeKind = "confirmed-explicit-test"
	EdgeConditionalCandidate  EdgeKind = "conditional-candidate"
)

// ReachabilityStatus distinguishes guaranteed reachability from conditional,
// unknown, not-reachable, and unindexed states.
type ReachabilityStatus string

const (
	ReachabilityReachable            ReachabilityStatus = "reachable"
	ReachabilityConditionalCandidate ReachabilityStatus = "conditional-candidate"
	ReachabilityNotReachable         ReachabilityStatus = "not-reachable"
	ReachabilityUnknown              ReachabilityStatus = "unknown"
	ReachabilityUnindexed            ReachabilityStatus = "unindexed"
	ReachabilityNotApplicable        ReachabilityStatus = "not-applicable"
)

// FileNode is the immutable per-file role/parse record derived from an F06
// FileRecord. Non-Ruby F06 roles/languages are preserved.
type FileNode struct {
	ID           workspace.FileID
	RawPath      string
	Role         workspace.Role
	Language     workspace.Language
	Category     string
	AssetKind    string
	RubySource   bool
	Compiled     bool
	ExplicitTest bool
	ParseStatus  ParseStatus
	ParseErrors  int
	SourceSHA256 string
}

// EffectiveRole returns explicit-test for caller-supplied test roots and the
// preserved F06 role otherwise.
func (n FileNode) EffectiveRole() workspace.Role {
	if n.ExplicitTest {
		return workspace.RoleExplicitTest
	}
	return n.Role
}

// Resolution is one static path-resolution outcome for a folded require path.
type Resolution struct {
	Status         TargetStatus
	RawPath        string
	Base           string // game-root | containing-file | fallback-app-main
	JoinedPath     string
	CanonicalPath  string
	Candidates     []string
	TargetPath     string
	TargetID       workspace.FileID
	HasTarget      bool
	TargetRole     workspace.Role
	TargetLanguage workspace.Language
	ShaderTarget   bool
	Reason         string
	Provenance     []string
}

func (r Resolution) clone() Resolution {
	cp := r
	cp.Candidates = append([]string(nil), r.Candidates...)
	cp.Provenance = append([]string(nil), r.Provenance...)
	return cp
}

// CallRecord records one syntactic require/require_relative call and its
// extraction/resolution outcome. Unknown/dynamic calls produce no edge and no
// diagnostic.
type CallRecord struct {
	ID             string
	Source         workspace.FileID
	Callee         string
	Receiver       string
	Span           syntax.Span
	ArgForm        ArgForm
	Status         CallStatus
	SkipReason     string
	ContextReasons []string
	Unconditional  bool
	RawPath        string
	Resolution     *Resolution
}

func (c CallRecord) clone() CallRecord {
	cp := c
	cp.ContextReasons = append([]string(nil), c.ContextReasons...)
	if c.Resolution != nil {
		r := c.Resolution.clone()
		cp.Resolution = &r
	}
	return cp
}

// Edge represents a confirmed or conditional-candidate load edge. Edges are
// only created for resolved/compiled Ruby targets; missing/unknown targets
// remain CallRecord statuses without edges.
type Edge struct {
	ID             string
	Kind           EdgeKind
	RootContext    string   // confirmed edge root: "boot" or "explicit-test:<path>"
	RootContexts   []string // root contexts for conditional candidates where source is reachable
	Source         workspace.FileID
	Target         workspace.FileID
	CallID         string
	Span           syntax.Span
	Callee         string
	TargetStatus   TargetStatus
	Reason         string
	ContextReasons []string
}

func (e Edge) clone() Edge {
	cp := e
	cp.RootContexts = append([]string(nil), e.RootContexts...)
	cp.ContextReasons = append([]string(nil), e.ContextReasons...)
	return cp
}

// BootRoot describes the selected boot entry and candidate status.
type BootRoot struct {
	Status      BootRootStatus
	Selected    workspace.FileID
	HasSelected bool
	Compiled    bool
	DualPresent bool
	Candidates  []string
	Reason      string
}

func (b BootRoot) clone() BootRoot {
	cp := b
	cp.Candidates = append([]string(nil), b.Candidates...)
	return cp
}

// ExplicitTestRoot is one caller-supplied explicit-test reachability root.
type ExplicitTestRoot struct {
	ContextID string
	RawPath   string
	RawPaths  []string
	Status    TargetStatus
	Target    workspace.FileID
	HasTarget bool
	Reason    string
	Reachable []workspace.FileID
}

func (e ExplicitTestRoot) clone() ExplicitTestRoot {
	cp := e
	cp.RawPaths = append([]string(nil), e.RawPaths...)
	cp.Reachable = append([]workspace.FileID(nil), e.Reachable...)
	return cp
}

// LimitStatus records a deterministic internal/parser limit hit.
type LimitStatus struct {
	Kind     string
	Limit    int
	Observed int
	Phase    string
}

// ReachabilityInfo is the per-file reachability/gating answer.
type ReachabilityInfo struct {
	FileID        workspace.FileID
	Status        ReachabilityStatus
	BootReachable bool
	ExplicitRoots []string
	Conditional   bool
	ParseStatus   ParseStatus
	EffectiveRole workspace.Role
}

func (r ReachabilityInfo) clone() ReachabilityInfo {
	cp := r
	cp.ExplicitRoots = append([]string(nil), r.ExplicitRoots...)
	return cp
}

// CoverageReport is deterministic role/graph/status coverage.
type CoverageReport struct {
	Root                      string
	RootStatus                string
	ProfileID                 string
	ProfileVersion            string
	ProfileConfidence         string
	ExactProfile              bool
	VersionSensitive          bool
	NoGameRoot                bool
	Partial                   bool
	Files                     int
	RubyFiles                 int
	Roles                     map[string]int
	ParseStatuses             map[string]int
	Calls                     int
	CallsByStatus             map[string]int
	CallsByCallee             map[string]int
	UnconditionalCalls        int
	ConditionalCalls          int
	Resolutions               map[string]int
	Edges                     int
	EdgesByKind               map[string]int
	BootReachable             int
	ExplicitTestReachable     int
	CombinedReachable         int
	ConditionalCandidateFiles int
	Limits                    []LimitStatus
}

func (c CoverageReport) clone() CoverageReport {
	cp := c
	cp.Roles = cloneIntMap(c.Roles)
	cp.ParseStatuses = cloneIntMap(c.ParseStatuses)
	cp.CallsByStatus = cloneIntMap(c.CallsByStatus)
	cp.CallsByCallee = cloneIntMap(c.CallsByCallee)
	cp.Resolutions = cloneIntMap(c.Resolutions)
	cp.EdgesByKind = cloneIntMap(c.EdgesByKind)
	cp.Limits = append([]LimitStatus(nil), c.Limits...)
	return cp
}

func cloneIntMap(in map[string]int) map[string]int {
	if in == nil {
		return nil
	}
	out := make(map[string]int, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
