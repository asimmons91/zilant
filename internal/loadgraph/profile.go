package loadgraph

import (
	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/syntax"
)

type profileInfo struct {
	profile          syntax.Profile
	id               string
	version          string
	confidence       string
	exact            bool
	versionSensitive bool
}

func resolveProfile(opts Options) profileInfo {
	var profile syntax.Profile
	id, version, confidence := "", "", "fallback"
	exact, versionSensitive := false, false
	packID := ""
	if opts.Engine != nil {
		id = opts.Engine.ProfileID
		version = opts.Engine.ProfileVersion
		confidence = opts.Engine.Confidence
		if confidence == "" {
			if opts.Engine.MatchKind == "exact" {
				confidence = "exact"
			} else {
				confidence = "fallback"
			}
		}
		exact = confidence == "exact"
		versionSensitive = exact && opts.Engine.VersionSensitiveDiagnosticsEnabled
		packID = opts.Engine.ProfileID
	} else if opts.Parser.Profile.ID != "" {
		id = opts.Parser.Profile.ID
		version = opts.Parser.Profile.ReleaseVersion
		confidence = opts.Parser.Profile.Confidence
		if confidence == "" {
			if opts.Parser.Profile.Exact {
				confidence = "exact"
			} else {
				confidence = "fallback"
			}
		}
		exact = opts.Parser.Profile.Exact || confidence == "exact"
		versionSensitive = opts.Parser.Profile.VersionSensitive
		packID = opts.Parser.Profile.ID
	} else if opts.Registry != nil && opts.Registry.Newest() != nil {
		pack := opts.Registry.Newest()
		id = pack.ProfileID
		version = pack.ReleaseVersion
		packID = pack.ProfileID
	}
	profile = opts.Parser.Profile.Clone()
	if id != "" {
		profile.ID = id
	}
	if version != "" {
		profile.ReleaseVersion = version
	}
	profile.Confidence = confidence
	profile.Exact = exact
	profile.VersionSensitive = versionSensitive
	if opts.Registry != nil {
		var pack *metadata.Pack
		if packID != "" {
			if p, ok := opts.Registry.ProfileByID(packID); ok {
				pack = p
			}
		}
		if pack == nil {
			pack = opts.Registry.Newest()
		}
		if pack != nil {
			profile.ContentSHA256 = pack.ContentSHA256
			lang := pack.Language
			if profile.ID == "" && lang.ProfileID != "" {
				profile.ID = lang.ProfileID
			}
			if profile.ReleaseVersion == "" && lang.ReleaseVersion != "" {
				profile.ReleaseVersion = lang.ReleaseVersion
			}
			if profile.ID == pack.ProfileID || profile.ID == lang.ProfileID || profile.ID == "" {
				profile.MRubyVersion = lang.MRubyVersion
				profile.GrammarVersion = lang.GrammarVersion
				if len(profile.DivergentSyntax) == 0 {
					for _, d := range lang.DivergentSyntax {
						profile.DivergentSyntax = append(profile.DivergentSyntax, syntax.DivergentConstruct{
							ID: d.ID, Construct: d.Construct, Description: d.Description,
							Diagnostic: d.Diagnostic, Severity: d.Severity, ExactProfileOnly: d.ExactProfileOnly,
						})
					}
				}
				if len(profile.GrammarDeltas) == 0 {
					for _, d := range lang.GrammarDeltas {
						profile.GrammarDeltas = append(profile.GrammarDeltas, d.ID)
					}
				}
				if len(profile.UnresolvedFacts) == 0 {
					profile.UnresolvedFacts = append(profile.UnresolvedFacts, lang.Unresolved...)
				}
			}
		}
	}
	profile = profile.Clone()
	return profileInfo{
		profile: profile, id: profile.ID, version: profile.ReleaseVersion,
		confidence: profile.ConfidenceString(), exact: profile.Exact,
		versionSensitive: profile.VersionSensitive,
	}
}
