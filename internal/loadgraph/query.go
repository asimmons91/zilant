package loadgraph

import (
	"github.com/asimmons91/zilant/internal/syntax"
	"github.com/asimmons91/zilant/internal/workspace"
)

// CallsByTargetStatus returns extracted calls whose resolution has targetStatus.
func (g *LoadGraph) CallsByTargetStatus(targetStatus TargetStatus) []CallRecord {
	if g == nil {
		return nil
	}
	var out []CallRecord
	for _, c := range g.calls {
		if c.Status == CallExtracted && c.Resolution != nil && c.Resolution.Status == targetStatus {
			out = append(out, c.clone())
		}
	}
	return out
}

// MissingTargetCalls returns extracted calls whose static target was missing
// or unindexed (status-only, never diagnostics/edges).
func (g *LoadGraph) MissingTargetCalls() []CallRecord {
	return g.CallsByTargetStatus(TargetMissingTarget)
}

// EdgesForFileRole returns edges originating in files matching a role.
func (g *LoadGraph) EdgesForFileRole(role workspace.Role) []Edge {
	if g == nil {
		return nil
	}
	var out []Edge
	for _, node := range g.files {
		if role == workspace.RoleExplicitTest {
			if !node.ExplicitTest {
				continue
			}
		} else if node.Role != role {
			continue
		}
		for _, e := range g.edgesBySource[fileIDKey(node.ID)] {
			out = append(out, e.clone())
		}
	}
	return out
}

// EdgesAtSpan returns confirmed/candidate edges whose call-site span matches.
func (g *LoadGraph) EdgesAtSpan(source workspace.FileID, span syntax.Span) []Edge {
	if g == nil {
		return nil
	}
	var out []Edge
	for _, e := range g.edgesBySource[fileIDKey(source)] {
		if e.Span.Start == span.Start && e.Span.End == span.End {
			out = append(out, e.clone())
		}
	}
	return out
}
