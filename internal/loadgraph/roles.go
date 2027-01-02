package loadgraph

import (
	"strings"

	"github.com/asimmons91/zilant/internal/workspace"
)

// ClassifyFileRole maps one F06 FileRecord to its Ruby load-graph role while
// preserving non-Ruby F06 roles. It never re-walks the filesystem; records with
// an empty role are classified with the supplied F06 layout classifier.
func ClassifyFileRole(rec workspace.FileRecord, layout workspace.Layout) workspace.Role {
	if rec.Role != "" {
		return rec.Role
	}
	rel := rec.ID.Path
	if rel == "" {
		rel = rec.RawPath
	}
	role, _, _, _ := workspace.ClassifyWithLayout(rel, layout)
	return role
}

func nodeFromRecord(rec workspace.FileRecord, layout workspace.Layout) FileNode {
	role := ClassifyFileRole(rec, layout)
	language := rec.Language
	category := rec.Category
	assetKind := rec.AssetKind
	if language == "" || category == "" {
		r2, l2, c2, a2 := workspace.ClassifyWithLayout(rec.ID.Path, layout)
		if language == "" {
			language = l2
		}
		if category == "" {
			category = c2
		}
		if assetKind == "" {
			assetKind = a2
		}
		if role == "" {
			role = r2
		}
	}
	rawPath := rec.RawPath
	if rawPath == "" {
		rawPath = rec.ID.Path
	}
	compiled := language == workspace.LangRBC || strings.HasSuffix(rec.ID.Path, ".rbc")
	rubySource := language == workspace.LangRuby || role == workspace.RoleBootEntry ||
		role == workspace.RoleConditionalSpecial || role == workspace.RoleAutoTest ||
		role == workspace.RoleOrdinary
	if compiled {
		rubySource = false
	}
	return FileNode{
		ID:         rec.ID,
		RawPath:    rawPath,
		Role:       role,
		Language:   language,
		Category:   category,
		AssetKind:  assetKind,
		RubySource: rubySource,
		Compiled:   compiled,
	}
}
