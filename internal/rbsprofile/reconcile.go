package rbsprofile

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/asimmons91/zilant/internal/metadata"
)

// ProbeReport is a sanitized, maintainer-supplied derived probe summary. It
// contains only entity IDs/statuses (no SDK paths, prose, samples, secrets, or
// license data) and is strictly decoded by callers.
type ProbeReport struct {
	SchemaVersion int           `json:"schemaVersion"`
	ProfileID     string        `json:"profileId"`
	ProbeKind     string        `json:"probeKind"`
	Reviewer      string        `json:"reviewer"`
	Entities      []ProbeEntity `json:"entities"`
}

type ProbeEntity struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

type ReconciliationDiff struct {
	EntityID      string `json:"entityId"`
	ProfileStatus string `json:"profileStatus"`
	ProbeStatus   string `json:"probeStatus"`
}

// Reconciliation is an advisory report only; it never mutates metadata/profiles.
type Reconciliation struct {
	SchemaVersion int                  `json:"schemaVersion"`
	ProfileID     string               `json:"profileId"`
	Advisory      bool                 `json:"advisory"`
	Matched       int                  `json:"matched"`
	Differences   []ReconciliationDiff `json:"differences"`
	UnknownProbe  []string             `json:"unknownProbeEntities"`
	Provenance    []string             `json:"provenance"`
}

// ReconcileProbe compares a sanitized probe report against a core profile and
// emits an advisory report. Reviewed changes still go through profile/signature
// overlays and the normal --write/check workflow.
func ReconcileProbe(cp metadata.CoreProfileMetadata, probe ProbeReport) (*Reconciliation, error) {
	if probe.SchemaVersion != 1 {
		return nil, fmt.Errorf("unsupported probe schemaVersion %d", probe.SchemaVersion)
	}
	if probe.ProfileID != cp.EngineProfileID {
		return nil, fmt.Errorf("probe profileId %q does not match core profile %q", probe.ProfileID, cp.EngineProfileID)
	}
	if strings.TrimSpace(probe.ProbeKind) == "" || strings.TrimSpace(probe.Reviewer) == "" {
		return nil, fmt.Errorf("probeKind and reviewer are required")
	}
	if len(probe.Entities) == 0 {
		return nil, fmt.Errorf("probe entities must not be empty")
	}
	profileStatus := map[string]string{}
	for _, g := range cp.Inventory {
		for _, e := range g.Entities {
			profileStatus[e.ID] = e.Status
		}
	}
	seen := map[string]bool{}
	rec := &Reconciliation{SchemaVersion: 1, ProfileID: cp.EngineProfileID, Advisory: true, Provenance: []string{
		"advisory maintainer probe reconciliation; never a runtime authority",
		"profile changes require reviewed overlays and deterministic regeneration",
	}}
	for _, pe := range probe.Entities {
		if pe.ID == "" || seen[pe.ID] {
			return nil, fmt.Errorf("probe has invalid/duplicate entity id %q", pe.ID)
		}
		seen[pe.ID] = true
		if pe.Status != "available" && pe.Status != "absent" && pe.Status != "uncertain" {
			return nil, fmt.Errorf("probe entity %q invalid status %q", pe.ID, pe.Status)
		}
		cur, ok := profileStatus[pe.ID]
		if !ok {
			rec.UnknownProbe = append(rec.UnknownProbe, pe.ID)
			continue
		}
		if cur != pe.Status {
			rec.Differences = append(rec.Differences, ReconciliationDiff{EntityID: pe.ID, ProfileStatus: cur, ProbeStatus: pe.Status})
		} else {
			rec.Matched++
		}
	}
	sort.Strings(rec.UnknownProbe)
	sort.Slice(rec.Differences, func(i, j int) bool { return rec.Differences[i].EntityID < rec.Differences[j].EntityID })
	if rec.Differences == nil {
		rec.Differences = []ReconciliationDiff{}
	}
	if rec.UnknownProbe == nil {
		rec.UnknownProbe = []string{}
	}
	return rec, nil
}

// MarshalReconciliation serializes an advisory reconciliation deterministically.
func MarshalReconciliation(rec *Reconciliation) ([]byte, error) {
	b, err := metadata.CanonicalJSON(rec, true)
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// DecodeProbeReport decodes a strict sanitized probe report.
func DecodeProbeReport(raw []byte) (*ProbeReport, error) {
	var p ProbeReport
	if err := metadata.DecodeStrict(raw, &p, false); err != nil {
		return nil, err
	}
	return &p, nil
}

var _ = json.Marshal
