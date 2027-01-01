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
	TargetID     string            `json:"targetId,omitempty"`
	Availability map[string]string `json:"availability"`
	Status       string            `json:"status,omitempty"`
	Provenance   string            `json:"provenance,omitempty"`
	Reviewer     string            `json:"reviewer,omitempty"`
}

type ConfigRange struct {
	Minimum *int `json:"minimum,omitempty"`
	Maximum *int `json:"maximum,omitempty"`
}

type ConfigKey struct {
	Name        string            `json:"name"`
	Type        string            `json:"type"`
	Allowed     []string          `json:"allowed,omitempty"`
	Default     any               `json:"default,omitempty"`
	Range       *ConfigRange      `json:"range,omitempty"`
	Tier        map[string]string `json:"tier,omitempty"`
	TierNotes   map[string]string `json:"tierNotes,omitempty"`
	Status      string            `json:"status,omitempty"`
	Settable    *bool             `json:"settable,omitempty"`
	Sensitive   bool              `json:"sensitive,omitempty"`
	Provenance  []string          `json:"provenance,omitempty"`
	Description string            `json:"description,omitempty"`
}

type ConfigSuggestion struct {
	From       string   `json:"from"`
	To         string   `json:"to"`
	Status     string   `json:"status"`
	Provenance []string `json:"provenance,omitempty"`
	Reviewer   string   `json:"reviewer,omitempty"`
	Notes      string   `json:"notes,omitempty"`
}

type DerivedConfigKey struct {
	Name        string   `json:"name"`
	Settable    bool     `json:"settable"`
	Explanation string   `json:"explanation"`
	Status      string   `json:"status"`
	Provenance  []string `json:"provenance,omitempty"`
	Reviewer    string   `json:"reviewer,omitempty"`
}

type ConfigSchema struct {
	ID          string             `json:"id"`
	File        string             `json:"file"`
	Coverage    string             `json:"coverage"` // complete | partial
	Keys        []ConfigKey        `json:"keys"`
	Suggestions []ConfigSuggestion `json:"suggestions,omitempty"`
	DerivedKeys []DerivedConfigKey `json:"derivedKeys,omitempty"`
	TierNotes   map[string]string  `json:"tierNotes,omitempty"`
	Ambiguities []string           `json:"ambiguities,omitempty"`
	Provenance  []string           `json:"provenance,omitempty"`
	Reviewer    string             `json:"reviewer,omitempty"`
}

type AssetSuffix struct {
	Suffix       string   `json:"suffix"`
	Status       string   `json:"status"`
	Capabilities []string `json:"capabilities,omitempty"`
	Provenance   []string `json:"provenance,omitempty"`
	Reviewer     string   `json:"reviewer,omitempty"`
}

type AssetKindRule struct {
	Kind         string        `json:"kind"`
	Extensions   []string      `json:"extensions"`
	Suffixes     []AssetSuffix `json:"suffixes,omitempty"`
	Capabilities []string      `json:"capabilities,omitempty"`
	Status       string        `json:"status"`
	Provenance   []string      `json:"provenance,omitempty"`
	Reviewer     string        `json:"reviewer,omitempty"`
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
	ShadercrossVersion         string            `json:"shadercrossVersion"`
	ShadercrossStatus          string            `json:"shadercrossStatus,omitempty"`
	DXCVersion                 string            `json:"dxcVersion"`
	DXCStatus                  string            `json:"dxcStatus,omitempty"`
	SPIRVCross                 string            `json:"spirvCross"`
	SPIRVCrossStatus           string            `json:"spirvCrossStatus,omitempty"`
	SPIRVCrossPkgconfigVersion string            `json:"spirvCrossPkgconfigVersion,omitempty"`
	KnownHashes                map[string]string `json:"knownHashes,omitempty"`
	VerificationStatus         string            `json:"verificationStatus,omitempty"`
	UnknownFields              []string          `json:"unknownFields,omitempty"`
	Provenance                 string            `json:"provenance,omitempty"`
	Reviewer                   string            `json:"reviewer,omitempty"`
}

type HLSLFixedInterface struct {
	Inputs []string `json:"inputs"`
	Output string   `json:"output,omitempty"`
}

type HLSLUniformContract struct {
	DescriptorSchemaID      string   `json:"descriptorSchemaId,omitempty"`
	RequiredFields          []string `json:"requiredFields,omitempty"`
	AdditionalKeys          string   `json:"additionalKeys,omitempty"`
	ExcludedLegacyFields    []string `json:"excludedLegacyFields,omitempty"`
	CBufferBinding          string   `json:"cbufferBinding,omitempty"`
	PositionalMappingStatus string   `json:"positionalMappingStatus,omitempty"`
	Provenance              []string `json:"provenance,omitempty"`
	Reviewer                string   `json:"reviewer,omitempty"`
	Notes                   string   `json:"notes,omitempty"`
}

type HLSLUniforms struct {
	Binding  string               `json:"binding"`
	Types    map[string]string    `json:"types"`
	Contract *HLSLUniformContract `json:"contract,omitempty"`
}

type HLSLTextures struct {
	ReservedSlot  string   `json:"reservedSlot"`
	AdditionalMax int      `json:"additionalMax"`
	Order         string   `json:"order"`
	Status        string   `json:"status,omitempty"`
	Provenance    []string `json:"provenance,omitempty"`
	Reviewer      string   `json:"reviewer,omitempty"`
}

type HLSLRenderTargets struct {
	PrimaryTexture     string   `json:"primaryTexture,omitempty"`
	AdditionalTextures string   `json:"additionalTextures,omitempty"`
	MaxAdditional      int      `json:"maxAdditional"`
	OverflowDiagnostic string   `json:"overflowDiagnostic"`
	Resolution         string   `json:"resolution,omitempty"`
	Status             string   `json:"status,omitempty"`
	Provenance         []string `json:"provenance,omitempty"`
	Reviewer           string   `json:"reviewer,omitempty"`
}

type HLSLPreprocessor struct {
	Directives               []string `json:"directives"`
	PreserveDirectives       bool     `json:"preserveDirectives"`
	IncludeResolution        string   `json:"includeResolution"`
	MacroExpansion           string   `json:"macroExpansion"`
	PolicyStatus             string   `json:"policyStatus,omitempty"`
	SystemIncludeRoots       []string `json:"systemIncludeRoots,omitempty"`
	SystemIncludeRootsStatus string   `json:"systemIncludeRootsStatus,omitempty"`
	Provenance               []string `json:"provenance,omitempty"`
	Reviewer                 string   `json:"reviewer,omitempty"`
	Notes                    string   `json:"notes,omitempty"`
}

type HLSLRuleIDMapping struct {
	Legacy     string   `json:"legacy"`
	Canonical  string   `json:"canonical"`
	Provenance []string `json:"provenance,omitempty"`
	Reviewer   string   `json:"reviewer,omitempty"`
}

type HLSLProfile struct {
	Stages               []FeatureStatus      `json:"stages"`
	EntryPoint           string               `json:"entryPoint"`
	EntryPointStatus     string               `json:"entryPointStatus,omitempty"`
	EntryPointProvenance []string             `json:"entryPointProvenance,omitempty"`
	WrapperStatus        string               `json:"wrapperStatus,omitempty"`
	WrapperProvenance    []string             `json:"wrapperProvenance,omitempty"`
	FixedInterface       HLSLFixedInterface   `json:"fixedInterface"`
	Uniforms             HLSLUniforms         `json:"uniforms"`
	Textures             HLSLTextures         `json:"textures"`
	Features             []FeatureStatus      `json:"features"`
	Builtins             []FeatureStatus      `json:"builtins,omitempty"`
	Language             map[string]any       `json:"language,omitempty"`
	Preprocessor         HLSLPreprocessor     `json:"preprocessor,omitempty"`
	RenderTargets        HLSLRenderTargets    `json:"renderTargets,omitempty"`
	Parity               []FeatureStatus      `json:"parity,omitempty"`
	Toolchain            ToolchainFingerprint `json:"toolchain"`
	RuleIDMappings       []HLSLRuleIDMapping  `json:"ruleIdMappings,omitempty"`
	Provenance           []string             `json:"provenance,omitempty"`
	Reviewer             string               `json:"reviewer,omitempty"`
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

type AritySpec struct {
	Min *int `json:"min,omitempty"`
	Max *int `json:"max,omitempty"`
}

type CallableParameter struct {
	ID             string   `json:"id,omitempty"`
	Name           string   `json:"name,omitempty"`
	Type           string   `json:"type,omitempty"`
	Required       *bool    `json:"required,omitempty"`
	Default        any      `json:"default,omitempty"`
	Status         string   `json:"status,omitempty"`
	Confidence     string   `json:"confidence,omitempty"`
	Provenance     []string `json:"provenance,omitempty"`
	Reviewer       string   `json:"reviewer,omitempty"`
	Notes          string   `json:"notes,omitempty"`
	AssetKind      string   `json:"assetKind,omitempty"`
	Direction      string   `json:"direction,omitempty"`
	Resolver       string   `json:"resolver,omitempty"`
	ValuePolicy    string   `json:"valuePolicy,omitempty"`
	SymbolsAllowed *bool    `json:"symbolsAllowed,omitempty"`
	ProfileID      string   `json:"profileId,omitempty"`
	Version        string   `json:"version,omitempty"`
}

type CallableSignature struct {
	Arity              *AritySpec          `json:"arity,omitempty"`
	Parameters         []CallableParameter `json:"parameters,omitempty"`
	PositionalRequired []CallableParameter `json:"positionalRequired,omitempty"`
	PositionalOptional []CallableParameter `json:"positionalOptional,omitempty"`
	RestPositional     *CallableParameter  `json:"restPositional,omitempty"`
	KeywordRequired    []CallableParameter `json:"keywordRequired,omitempty"`
	KeywordOptional    []CallableParameter `json:"keywordOptional,omitempty"`
	RestKeyword        *CallableParameter  `json:"restKeyword,omitempty"`
	Block              *CallableParameter  `json:"block,omitempty"`
	Defaults           map[string]any      `json:"defaults,omitempty"`
	Status             string              `json:"status,omitempty"`
	Confidence         string              `json:"confidence,omitempty"`
	Provenance         []string            `json:"provenance,omitempty"`
	Reviewer           string              `json:"reviewer,omitempty"`
	Notes              string              `json:"notes,omitempty"`
}

type CallableContract struct {
	ID string `json:"id,omitempty"`
	CallableSignature
	Overloads []CallableSignature `json:"overloads,omitempty"`
	Variants  []CallableSignature `json:"variants,omitempty"`
}

type LifecycleInfo struct {
	Status           string   `json:"status"` // deprecated | removed
	ProfileID        string   `json:"profileId"`
	ReleaseVersion   string   `json:"releaseVersion"`
	DeprecatedIn     string   `json:"deprecatedIn,omitempty"`
	RemovedIn        string   `json:"removedIn,omitempty"`
	Replacement      string   `json:"replacement,omitempty"`
	ReplacementNotes string   `json:"replacementNotes,omitempty"`
	Provenance       []string `json:"provenance,omitempty"`
	Reviewer         string   `json:"reviewer,omitempty"`
	Notes            string   `json:"notes,omitempty"`
}

type EnumValue struct {
	Value string `json:"value"`
	Kind  string `json:"kind,omitempty"` // symbol | string | int | bool
	Notes string `json:"notes,omitempty"`
}

type EnumDomain struct {
	ID         string      `json:"id"`
	Kind       string      `json:"kind"`   // symbol | string | int | bool
	Status     string      `json:"status"` // closed | unknown
	Values     []EnumValue `json:"values,omitempty"`
	Provenance []string    `json:"provenance,omitempty"`
	Reviewer   string      `json:"reviewer,omitempty"`
	Notes      string      `json:"notes,omitempty"`
}

type RangeSpec struct {
	Minimum *int `json:"minimum,omitempty"`
	Maximum *int `json:"maximum,omitempty"`
}

type SchemaField struct {
	ID             string     `json:"id"`
	Name           string     `json:"name,omitempty"`
	Index          *int       `json:"index,omitempty"`
	Type           string     `json:"type"`
	Required       bool       `json:"required,omitempty"`
	EnumID         string     `json:"enumId,omitempty"`
	Range          *RangeSpec `json:"range,omitempty"`
	Default        any        `json:"default,omitempty"`
	Aliases        []string   `json:"aliases,omitempty"`
	Deprecated     bool       `json:"deprecated,omitempty"`
	Status         string     `json:"status,omitempty"`
	Confidence     string     `json:"confidence,omitempty"`
	Provenance     []string   `json:"provenance,omitempty"`
	Reviewer       string     `json:"reviewer,omitempty"`
	Notes          string     `json:"notes,omitempty"`
	AssetKind      string     `json:"assetKind,omitempty"`
	Direction      string     `json:"direction,omitempty"`
	Resolver       string     `json:"resolver,omitempty"`
	ValuePolicy    string     `json:"valuePolicy,omitempty"`
	SymbolsAllowed *bool      `json:"symbolsAllowed,omitempty"`
	ProfileID      string     `json:"profileId,omitempty"`
	Version        string     `json:"version,omitempty"`
}

type ContractSchema struct {
	ID             string        `json:"id"`
	Kind           string        `json:"kind"` // hash | tuple | array
	OwnerID        string        `json:"ownerId"`
	ContractID     string        `json:"contractId,omitempty"`
	Slot           string        `json:"slot,omitempty"`
	Status         string        `json:"status"`
	Confidence     string        `json:"confidence,omitempty"`
	AdditionalKeys string        `json:"additionalKeys,omitempty"` // allowed | forbidden | unknown
	Fields         []SchemaField `json:"fields,omitempty"`
	Tuple          []SchemaField `json:"tuple,omitempty"`
	Items          *SchemaField  `json:"items,omitempty"`
	Provenance     []string      `json:"provenance,omitempty"`
	Reviewer       string        `json:"reviewer,omitempty"`
	Notes          string        `json:"notes,omitempty"`
}

type SourceResolver struct {
	ID          string   `json:"id"`
	EntityID    string   `json:"entityId"`
	Resolver    string   `json:"resolver"` // ruby-source | shader-source
	Base        string   `json:"base"`     // game-root | containing-file
	Extensions  []string `json:"extensions,omitempty"`
	ValuePolicy string   `json:"valuePolicy,omitempty"`
	ProfileID   string   `json:"profileId"`
	Version     string   `json:"version"`
	Status      string   `json:"status"`
	Confidence  string   `json:"confidence,omitempty"`
	Provenance  []string `json:"provenance,omitempty"`
	Reviewer    string   `json:"reviewer,omitempty"`
	Notes       string   `json:"notes,omitempty"`
}

type APIEntity struct {
	ID            string            `json:"id"`
	Kind          string            `json:"kind"`
	Aliases       []string          `json:"aliases,omitempty"`
	Provider      string            `json:"provider,omitempty"`
	Confidence    string            `json:"confidence"`
	Contract      *CallableContract `json:"contract,omitempty"`
	Annotations   []AssetAnnotation `json:"annotations,omitempty"`
	Provenance    []string          `json:"provenance,omitempty"`
	Summary       string            `json:"summary,omitempty"`
	Tier          map[string]string `json:"tier,omitempty"`
	Lifecycle     string            `json:"lifecycle,omitempty"`
	LifecycleInfo *LifecycleInfo    `json:"lifecycleInfo,omitempty"`
	Native        bool              `json:"native,omitempty"`
	Deprecated    bool              `json:"deprecated,omitempty"`
	Reviewer      string            `json:"reviewer,omitempty"`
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
	ID             string   `json:"id,omitempty"`
	EntityID       string   `json:"entityId,omitempty"`
	ContractID     string   `json:"contractId,omitempty"`
	FieldID        string   `json:"fieldId,omitempty"`
	Target         string   `json:"target"`
	AssetKind      string   `json:"assetKind"`
	Direction      string   `json:"direction"`
	Resolver       string   `json:"resolver"`
	ValuePolicy    string   `json:"valuePolicy,omitempty"`
	SymbolsAllowed *bool    `json:"symbolsAllowed,omitempty"`
	ProfileID      string   `json:"profileId,omitempty"`
	Version        string   `json:"version,omitempty"`
	Status         string   `json:"status,omitempty"`
	Confidence     string   `json:"confidence,omitempty"`
	Provenance     []string `json:"provenance,omitempty"`
	Reviewer       string   `json:"reviewer,omitempty"`
	Notes          string   `json:"notes,omitempty"`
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
	Schemas          []ContractSchema  `json:"schemas,omitempty"`
	Enums            []EnumDomain      `json:"enums,omitempty"`
	SourceResolvers  []SourceResolver  `json:"sourceResolvers,omitempty"`
	Gaps             []GapRecord       `json:"gaps,omitempty"`
	Coverage         map[string]any    `json:"coverage,omitempty"`
}

type CurationGap struct {
	ID                   string   `json:"id"`
	Area                 string   `json:"area"`
	Status               string   `json:"status"` // covered | silent-deferred
	Summary              string   `json:"summary,omitempty"`
	Consumers            []string `json:"consumers,omitempty"`
	ConservativeBehavior string   `json:"conservativeBehavior,omitempty"`
	Provenance           []string `json:"provenance,omitempty"`
	Reviewer             string   `json:"reviewer,omitempty"`
}

type RBSAbsenceJoin struct {
	ID           string   `json:"id"`
	CandidateID  string   `json:"candidateId"`
	CoreEntityID string   `json:"coreEntityId"`
	Kind         string   `json:"kind,omitempty"`
	Availability string   `json:"availability"` // absent
	Rationale    string   `json:"rationale,omitempty"`
	Provenance   []string `json:"provenance,omitempty"`
	Reviewer     string   `json:"reviewer,omitempty"`
}

type UnannotatedCandidate struct {
	EntityID   string   `json:"entityId"`
	Target     string   `json:"target"`
	AssetKind  string   `json:"assetKind,omitempty"`
	Status     string   `json:"status"` // advisory-lead
	Provenance []string `json:"provenance,omitempty"`
	Reviewer   string   `json:"reviewer,omitempty"`
	Notes      string   `json:"notes,omitempty"`
}

type StaleAnnotationLead struct {
	Ref        string   `json:"ref"`
	Status     string   `json:"status"` // stale
	Reason     string   `json:"reason"`
	Provenance []string `json:"provenance,omitempty"`
	Reviewer   string   `json:"reviewer,omitempty"`
}

type CurationMetadata struct {
	Gaps                  []CurationGap          `json:"gaps,omitempty"`
	AbsenceJoins          []RBSAbsenceJoin       `json:"absenceJoins,omitempty"`
	UnannotatedCandidates []UnannotatedCandidate `json:"unannotatedCandidates,omitempty"`
	StaleLeads            []StaleAnnotationLead  `json:"staleLeads,omitempty"`
	Notes                 []string               `json:"notes,omitempty"`
	Provenance            []string               `json:"provenance,omitempty"`
	Reviewer              string                 `json:"reviewer,omitempty"`
}

type OptionSchema struct {
	Type        string   `json:"type"`
	Allowed     []string `json:"allowed,omitempty"`
	Minimum     *int     `json:"minimum,omitempty"`
	Maximum     *int     `json:"maximum,omitempty"`
	Default     any      `json:"default,omitempty"`
	Description string   `json:"description,omitempty"`
}

type RuleMetadata struct {
	ID              string                  `json:"id"`
	Title           string                  `json:"title"`
	Provider        string                  `json:"provider"`
	Kind            string                  `json:"kind,omitempty"` // rule | infrastructure (lint)
	DefaultSeverity string                  `json:"defaultSeverity"`
	Preset          string                  `json:"preset,omitempty"`
	Capabilities    []string                `json:"capabilities,omitempty"`
	FixSafety       string                  `json:"fixSafety,omitempty"`
	DocsPath        string                  `json:"docsPath,omitempty"`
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
	Curation              CurationMetadata       `json:"curation"`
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
	Curation      *CurationMetadata       `json:"curation,omitempty"`
}
