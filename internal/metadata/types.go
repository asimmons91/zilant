// Package metadata defines Zilant's versioned metadata pack schema, strict
// loader, validation, canonical serialization, and read-only query APIs.
package metadata

const (
	SchemaVersion = 1
	ProfileID725  = "dragonruby-7.25"
)

type BuildProvenance struct {
	ReleaseVersion string            `json:"releaseVersion"`
	BuildDate      string            `json:"buildDate,omitempty"`
	GitSHA         string            `json:"gitSha,omitempty"`
	Platform       string            `json:"platform,omitempty"`
	TierObserved   string            `json:"tierObserved,omitempty"`
	SourceHashes   map[string]string `json:"sourceHashes,omitempty"`
	Provenance     string            `json:"provenance,omitempty"`
}

type TierCapability struct {
	ID           string            `json:"id"`
	Kind         string            `json:"kind"`
	Availability map[string]string `json:"availability"`
	Status       string            `json:"status,omitempty"`
	Provenance   string            `json:"provenance,omitempty"`
	Reviewer     string            `json:"reviewer,omitempty"`
}

type ConfigKey struct {
	Name        string            `json:"name"`
	Type        string            `json:"type"`
	Allowed     []string          `json:"allowed,omitempty"`
	Default     any               `json:"default,omitempty"`
	Tier        map[string]string `json:"tier,omitempty"`
	Status      string            `json:"status,omitempty"`
	Settable    *bool             `json:"settable,omitempty"`
	Provenance  []string          `json:"provenance,omitempty"`
	Description string            `json:"description,omitempty"`
}

type ConfigSchema struct {
	ID         string      `json:"id"`
	File       string      `json:"file"`
	Coverage   string      `json:"coverage"` // complete | partial
	Keys       []ConfigKey `json:"keys"`
	Provenance []string    `json:"provenance,omitempty"`
	Reviewer   string      `json:"reviewer,omitempty"`
}

type AssetKindRule struct {
	Kind       string   `json:"kind"`
	Extensions []string `json:"extensions"`
	Status     string   `json:"status"`
	Provenance []string `json:"provenance,omitempty"`
	Reviewer   string   `json:"reviewer,omitempty"`
}

type AssetRegistry struct {
	Kinds      []AssetKindRule `json:"kinds"`
	DataPolicy string          `json:"dataPolicy"`
	PathPolicy map[string]any  `json:"pathPolicy,omitempty"`
	Provenance []string        `json:"provenance,omitempty"`
	Reviewer   string          `json:"reviewer,omitempty"`
}

type FeatureStatus struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Provenance string `json:"provenance,omitempty"`
}

type ToolchainFingerprint struct {
	ShadercrossVersion string `json:"shadercrossVersion"`
	DXCVersion         string `json:"dxcVersion"`
	SPIRVCross         string `json:"spirvCross"`
	Provenance         string `json:"provenance,omitempty"`
}

type HLSLProfile struct {
	Stages         []FeatureStatus      `json:"stages"`
	EntryPoint     string               `json:"entryPoint"`
	FixedInterface map[string]any       `json:"fixedInterface"`
	Uniforms       map[string]any       `json:"uniforms"`
	Textures       map[string]any       `json:"textures"`
	Features       []FeatureStatus      `json:"features"`
	Builtins       []FeatureStatus      `json:"builtins,omitempty"`
	Language       map[string]any       `json:"language,omitempty"`
	Preprocessor   map[string]any       `json:"preprocessor,omitempty"`
	RenderTargets  map[string]any       `json:"renderTargets,omitempty"`
	Parity         []FeatureStatus      `json:"parity,omitempty"`
	Toolchain      ToolchainFingerprint `json:"toolchain"`
	Provenance     []string             `json:"provenance,omitempty"`
	Reviewer       string               `json:"reviewer,omitempty"`
}

type LayoutProfile struct {
	Layouts            []string            `json:"layouts"`
	GameRootMarkers    []string            `json:"gameRootMarkers"`
	CandidateMarkers   []string            `json:"candidateMarkers"`
	BuiltinExclusions  []string            `json:"builtinExclusions"`
	FileRoles          map[string]string   `json:"fileRoles"`
	NativeExtensions   []string            `json:"nativeExtensions"`
	LanguageExtensions map[string][]string `json:"languageExtensions,omitempty"`
	SpecialFiles       map[string]string   `json:"specialFiles,omitempty"`
	Markers            []string            `json:"markers,omitempty"`
	ConfigPlacement    map[string]any      `json:"configPlacement,omitempty"`
	Provenance         []string            `json:"provenance,omitempty"`
	Reviewer           string              `json:"reviewer,omitempty"`
}

type APIEntity struct {
	ID          string            `json:"id"`
	Kind        string            `json:"kind"`
	Aliases     []string          `json:"aliases,omitempty"`
	Provider    string            `json:"provider,omitempty"`
	Confidence  string            `json:"confidence"`
	Contract    map[string]any    `json:"contract,omitempty"`
	Annotations []map[string]any  `json:"annotations,omitempty"`
	Provenance  []string          `json:"provenance,omitempty"`
	Summary     string            `json:"summary,omitempty"`
	Tier        map[string]string `json:"tier,omitempty"`
	Lifecycle   string            `json:"lifecycle,omitempty"`
	Native      bool              `json:"native,omitempty"`
	Deprecated  bool              `json:"deprecated,omitempty"`
	Reviewer    string            `json:"reviewer,omitempty"`
}

type DocsMapping struct {
	Ref        string   `json:"ref"`
	Targets    []string `json:"targets,omitempty"`
	Status     string   `json:"status"`
	Provenance string   `json:"provenance,omitempty"`
	Reviewer   string   `json:"reviewer,omitempty"`
}

type NativeOverlay struct {
	EntityID   string   `json:"entityId"`
	Sources    []string `json:"sources"`
	Confidence string   `json:"confidence"`
	Status     string   `json:"status"`
	Reviewer   string   `json:"reviewer"`
	Provenance []string `json:"provenance,omitempty"`
}

type AssetAnnotation struct {
	EntityID   string   `json:"entityId"`
	Target     string   `json:"target"`
	AssetKind  string   `json:"assetKind"`
	Direction  string   `json:"direction"`
	Resolver   string   `json:"resolver"`
	Status     string   `json:"status"`
	Provenance []string `json:"provenance,omitempty"`
	Reviewer   string   `json:"reviewer,omitempty"`
}

type GapRecord struct {
	ID         string `json:"id"`
	Area       string `json:"area"`
	Status     string `json:"status"`
	Summary    string `json:"summary,omitempty"`
	Provenance string `json:"provenance,omitempty"`
}

type APICatalog struct {
	Entities         []APIEntity       `json:"entities"`
	Mappings         []DocsMapping     `json:"mappings"`
	NativeOverlays   []NativeOverlay   `json:"nativeOverlays,omitempty"`
	AssetAnnotations []AssetAnnotation `json:"assetAnnotations,omitempty"`
	Gaps             []GapRecord       `json:"gaps,omitempty"`
	Coverage         map[string]any    `json:"coverage,omitempty"`
}

type OptionSchema struct {
	Type        string   `json:"type"`
	Allowed     []string `json:"allowed,omitempty"`
	Minimum     *int     `json:"minimum,omitempty"`
	Maximum     *int     `json:"maximum,omitempty"`
	Description string   `json:"description,omitempty"`
}

type RuleMetadata struct {
	ID              string                  `json:"id"`
	Title           string                  `json:"title"`
	Provider        string                  `json:"provider"`
	DefaultSeverity string                  `json:"defaultSeverity"`
	Preset          string                  `json:"preset,omitempty"`
	OptionSchemas   map[string]OptionSchema `json:"optionSchemas,omitempty"`
	HelpURI         string                  `json:"helpUri,omitempty"`
	Summary         string                  `json:"summary,omitempty"`
	Provenance      []string                `json:"provenance,omitempty"`
	Reviewer        string                  `json:"reviewer,omitempty"`
}

type TierSignalDescriptor struct {
	ID         string            `json:"id"`
	Path       string            `json:"path"`
	Format     string            `json:"format"`
	Key        string            `json:"key"`
	Values     map[string]string `json:"values"`
	Status     string            `json:"status"`
	Provenance string            `json:"provenance,omitempty"`
	Reviewer   string            `json:"reviewer,omitempty"`
}

type InlineRBSMetadata struct {
	Enabled            bool     `json:"enabled"`
	Identity           string   `json:"identity"`
	Version            string   `json:"version"`
	BaseLanguage       string   `json:"baseLanguage"`
	Spec               string   `json:"spec"`
	Sources            []string `json:"sources,omitempty"`
	DiagnosticProvider string   `json:"diagnosticProvider"`
	DiagnosticCodes    []string `json:"diagnosticCodes"`
	Provenance         []string `json:"provenance,omitempty"`
}

type CoreProvenance struct {
	Kind string `json:"kind"`
	Ref  string `json:"ref"`
	Note string `json:"note,omitempty"`
}

type CoreProfileEntity struct {
	ID         string           `json:"id"`
	Kind       string           `json:"kind"`
	Status     string           `json:"status"`
	Aliases    []string         `json:"aliases,omitempty"`
	Provenance []CoreProvenance `json:"provenance"`
	PatchRefs  []string         `json:"patchRefs,omitempty"`
	Notes      string           `json:"notes,omitempty"`
	Reviewer   string           `json:"reviewer,omitempty"`
}

type CoreProfileGroup struct {
	Kind     string              `json:"kind"`
	Entities []CoreProfileEntity `json:"entities"`
}

type CoreStatusCounts struct {
	Available int `json:"available"`
	Absent    int `json:"absent"`
	Uncertain int `json:"uncertain"`
}

type CoreProfileCoverage struct {
	Total        int                         `json:"total"`
	Available    int                         `json:"available"`
	Absent       int                         `json:"absent"`
	Uncertain    int                         `json:"uncertain"`
	ByKind       map[string]CoreStatusCounts `json:"byKind"`
	PatchChanged int                         `json:"patchChanged"`
}

type PatchChangedAPI struct {
	EntityID  string   `json:"entityId"`
	PatchRefs []string `json:"patchRefs"`
	Status    string   `json:"status"`
}

type CoreProfileMetadata struct {
	ID                       string              `json:"id"`
	SchemaVersion            int                 `json:"schemaVersion"`
	Version                  string              `json:"version"`
	EngineProfileID          string              `json:"engineProfileId"`
	ReleaseVersion           string              `json:"releaseVersion"`
	MRubyVersion             string              `json:"mrubyVersion"`
	MRubyCommit              string              `json:"mrubyCommit"`
	UpstreamArchiveSHA256    string              `json:"upstreamArchiveSha256"`
	UpstreamSourceTreeSHA256 string              `json:"upstreamSourceTreeSha256"`
	PatchedSourceTreeSHA256  string              `json:"patchedSourceTreeSha256"`
	PatchedSourceTreeFiles   int                 `json:"patchedSourceTreeFiles"`
	PatchSeries              []LanguagePatchRef  `json:"patchSeries"`
	Inventory                []CoreProfileGroup  `json:"inventory"`
	PatchChanged             []PatchChangedAPI   `json:"patchChanged,omitempty"`
	Coverage                 CoreProfileCoverage `json:"coverage"`
	Provenance               []string            `json:"provenance,omitempty"`
	Reviewer                 string              `json:"reviewer,omitempty"`
}

type RBSFileHash struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

type RBSAttribution struct {
	Subject   string `json:"subject"`
	License   string `json:"license"`
	Copyright string `json:"copyright"`
	Source    string `json:"source"`
	Notice    string `json:"notice,omitempty"`
}

type RBSSignatureCounts struct {
	Declarations int `json:"declarations"`
	Methods      int `json:"methods"`
	Signed       int `json:"signed"`
	Untyped      int `json:"untyped"`
	Deferred     int `json:"deferred"`
}

type RBSSignatureDeclaration struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"`
	Owner   string   `json:"owner,omitempty"`
	Status  string   `json:"status"`
	Aliases []string `json:"aliases,omitempty"`
}

type RBSSignatureLayer struct {
	ID            string                    `json:"id"`
	Order         int                       `json:"order"`
	SourceFiles   []RBSFileHash             `json:"sourceFiles"`
	ContentSHA256 string                    `json:"contentSha256"`
	Declarations  []RBSSignatureDeclaration `json:"declarations"`
	Counts        RBSSignatureCounts        `json:"counts"`
	Provenance    []string                  `json:"provenance,omitempty"`
}

type RBSSignaturePack struct {
	SchemaVersion         int                 `json:"schemaVersion"`
	ID                    string              `json:"id"`
	Version               string              `json:"version"`
	EngineProfileID       string              `json:"engineProfileId"`
	ReleaseVersion        string              `json:"releaseVersion"`
	ParserLanguage        string              `json:"parserLanguage"`
	ParserSchemaVersion   int                 `json:"parserSchemaVersion"`
	Capabilities          []string            `json:"capabilities,omitempty"`
	Layers                []RBSSignatureLayer `json:"layers"`
	CombinedContentSHA256 string              `json:"combinedContentSha256"`
	EmbeddedAsset         string              `json:"embeddedAsset"`
	Attribution           []RBSAttribution    `json:"attribution"`
	Counts                RBSSignatureCounts  `json:"counts"`
	Provenance            []string            `json:"provenance,omitempty"`
	Reviewer              string              `json:"reviewer,omitempty"`
}

type RBSOwnerJoin struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Kind            string   `json:"kind"`
	SignatureID     string   `json:"signatureId"`
	SignatureLayer  string   `json:"signatureLayer"`
	Availability    string   `json:"availability"`
	SignatureStatus string   `json:"signatureStatus"`
	Provenance      []string `json:"provenance"`
	Reviewer        string   `json:"reviewer"`
}

type RBSJoinRow struct {
	ID              string   `json:"id"`
	SourceKind      string   `json:"sourceKind"`
	SourceID        string   `json:"sourceId"`
	TargetKind      string   `json:"targetKind"`
	TargetLayer     string   `json:"targetLayer"`
	TargetID        string   `json:"targetId"`
	SignatureStatus string   `json:"signatureStatus"`
	Availability    string   `json:"availability"`
	Rationale       string   `json:"rationale,omitempty"`
	Provenance      []string `json:"provenance"`
	Reviewer        string   `json:"reviewer"`
}

type RBSJoinStatusCounts struct {
	Total    int `json:"total"`
	Joined   int `json:"joined"`
	Missing  int `json:"missing"`
	Signed   int `json:"signed"`
	Untyped  int `json:"untyped"`
	Deferred int `json:"deferred"`
}

type RBSJoinCoverage struct {
	Total        int                            `json:"total"`
	Joined       int                            `json:"joined"`
	Missing      int                            `json:"missing"`
	Signed       int                            `json:"signed"`
	Untyped      int                            `json:"untyped"`
	Deferred     int                            `json:"deferred"`
	BySourceKind map[string]RBSJoinStatusCounts `json:"bySourceKind"`
}

type RBSJoins struct {
	Owners     []RBSOwnerJoin  `json:"owners"`
	Rows       []RBSJoinRow    `json:"rows"`
	Coverage   RBSJoinCoverage `json:"coverage"`
	Provenance []string        `json:"provenance,omitempty"`
	Reviewer   string          `json:"reviewer,omitempty"`
}

type RBSCatalog struct {
	InlineRBS      InlineRBSMetadata   `json:"inlineRbs"`
	CoreProfile    CoreProfileMetadata `json:"coreProfile"`
	SignaturePacks []RBSSignaturePack  `json:"signaturePacks"`
	Joins          RBSJoins            `json:"joins"`
	Provenance     []string            `json:"provenance,omitempty"`
	Reviewer       string              `json:"reviewer,omitempty"`
}

type LanguagePatchRef struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
}

type LanguageDelta struct {
	ID             string   `json:"id"`
	Summary        string   `json:"summary,omitempty"`
	Classification string   `json:"classification"` // accepted | rejected | divergent | uncertain
	PatchRefs      []string `json:"patchRefs,omitempty"`
	Provenance     []string `json:"provenance,omitempty"`
}

type DivergentSyntax struct {
	ID               string   `json:"id"`
	Construct        string   `json:"construct"`
	Description      string   `json:"description,omitempty"`
	Diagnostic       string   `json:"diagnostic,omitempty"`
	Severity         string   `json:"severity,omitempty"`
	ExactProfileOnly bool     `json:"exactProfileOnly,omitempty"`
	Provenance       []string `json:"provenance,omitempty"`
}

type LanguageProfile struct {
	ProfileID            string             `json:"profileId"`
	ReleaseVersion       string             `json:"releaseVersion"`
	MRubyVersion         string             `json:"mrubyVersion"`
	GrammarVersion       string             `json:"grammarVersion"`
	AcceptedSyntaxStatus string             `json:"acceptedSyntaxStatus,omitempty"`
	PatchSeries          []LanguagePatchRef `json:"patchSeries,omitempty"`
	GrammarDeltas        []LanguageDelta    `json:"grammarDeltas,omitempty"`
	DivergentSyntax      []DivergentSyntax  `json:"divergentSyntax,omitempty"`
	Unresolved           []string           `json:"unresolved,omitempty"`
	Provenance           []string           `json:"provenance,omitempty"`
	Reviewer             string             `json:"reviewer,omitempty"`
}

type CoverageReport struct {
	Area   string         `json:"area"`
	Counts map[string]int `json:"counts"`
	Notes  []string       `json:"notes,omitempty"`
}

type Pack struct {
	MetadataSchemaVersion int                    `json:"metadataSchemaVersion"`
	ProfileID             string                 `json:"profileId"`
	ReleaseVersion        string                 `json:"releaseVersion"`
	Build                 BuildProvenance        `json:"build"`
	Tiers                 []TierCapability       `json:"tiers"`
	ConfigSchemas         []ConfigSchema         `json:"configSchemas"`
	AssetRegistry         AssetRegistry          `json:"assetRegistry"`
	HLSL                  HLSLProfile            `json:"hlsl"`
	Layout                LayoutProfile          `json:"layout"`
	API                   APICatalog             `json:"api"`
	RBS                   RBSCatalog             `json:"rbs"`
	Language              LanguageProfile        `json:"language"`
	Rules                 []RuleMetadata         `json:"rules"`
	TierSignals           []TierSignalDescriptor `json:"tierSignals"`
	Coverage              []CoverageReport       `json:"coverage"`
	ContentSHA256         string                 `json:"contentSha256"`
}

// Overlay is one strict-JSON curated layer. Each overlay file is split by
// domain and must identify its reviewer and source provenance.
type Overlay struct {
	Layer         string                  `json:"layer"`
	Reviewer      string                  `json:"reviewer"`
	Source        string                  `json:"source"`
	Tiers         []TierCapability        `json:"tiers,omitempty"`
	ConfigSchemas []ConfigSchema          `json:"configSchemas,omitempty"`
	AssetRegistry *AssetRegistry          `json:"assetRegistry,omitempty"`
	HLSL          *HLSLProfile            `json:"hlsl,omitempty"`
	Layout        *LayoutProfile          `json:"layout,omitempty"`
	API           *APICatalog             `json:"api,omitempty"`
	RBS           *RBSCatalog             `json:"rbs,omitempty"`
	Language      *LanguageProfile        `json:"language,omitempty"`
	Rules         []RuleMetadata          `json:"rules,omitempty"`
	TierSignals   *[]TierSignalDescriptor `json:"tierSignals,omitempty"`
}
