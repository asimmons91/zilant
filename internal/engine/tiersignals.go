package engine

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/asimmons91/zilant/internal/metadata"
	"github.com/asimmons91/zilant/internal/workspace"
	"github.com/pelletier/go-toml/v2"
)

type TierResolution struct {
	Tier     string // standard | indie | pro | unknown
	Source   string // cli | config | sdk-signal | unknown
	Status   string
	Evidence []string
}

// ResolveTier applies F07-R6 precedence: CLI > config > verified static SDK
// signal > unknown. It never infers tier from a Pro SDK or repository layout.
func ResolveTier(fsys workspace.FileSystem, reg *metadata.Registry, effTier string, effTierSource string, sdk SDKInfo) TierResolution {
	switch effTierSource {
	case "cli":
		if effTier == "standard" || effTier == "indie" || effTier == "pro" {
			return TierResolution{Tier: effTier, Source: "cli", Status: "explicit"}
		}
	case "config":
		if effTier == "standard" || effTier == "indie" || effTier == "pro" {
			return TierResolution{Tier: effTier, Source: "config", Status: "explicit"}
		}
	case "client-fallback":
		if effTier == "standard" || effTier == "indie" || effTier == "pro" {
			return TierResolution{Tier: effTier, Source: "config", Status: "client-fallback"}
		}
	}
	if reg == nil {
		return TierResolution{Tier: "unknown", Source: "unknown", Status: "sdk-signal-unavailable"}
	}
	descriptors := reg.TierSignals()
	if len(descriptors) == 0 {
		return TierResolution{Tier: "unknown", Source: "unknown", Status: "sdk-signal-unavailable"}
	}
	if sdk.Status != SDKStatusValid || sdk.Root == "" {
		return TierResolution{Tier: "unknown", Source: "unknown", Status: "sdk-absent"}
	}
	if fsys == nil {
		fsys = workspace.OSFS{}
	}
	found := map[string]bool{}
	var evidence []string
	verifiedCount := 0
	for _, d := range descriptors {
		if d.Status != "verified" {
			continue
		}
		verifiedCount++
		tier, err := evaluateSignal(fsys, sdk.Root, d)
		if err != nil {
			return TierResolution{Tier: "unknown", Source: "unknown", Status: "sdk-signal-invalid: " + err.Error()}
		}
		found[tier] = true
		evidence = append(evidence, d.ID)
	}
	if verifiedCount == 0 {
		return TierResolution{Tier: "unknown", Source: "unknown", Status: "sdk-signal-unavailable"}
	}
	if len(found) > 1 {
		return TierResolution{Tier: "unknown", Source: "unknown", Status: "sdk-signal-conflicting", Evidence: evidence}
	}
	for tier := range found {
		return TierResolution{Tier: tier, Source: "sdk-signal", Status: "verified", Evidence: evidence}
	}
	return TierResolution{Tier: "unknown", Source: "unknown", Status: "sdk-signal-invalid"}
}

func evaluateSignal(fsys workspace.FileSystem, sdkRoot string, d metadata.TierSignalDescriptor) (string, error) {
	if d.Path == "" || strings.HasPrefix(d.Path, "/") || strings.Contains(d.Path, "..") || filepath.IsAbs(filepath.FromSlash(d.Path)) {
		return "", fmt.Errorf("invalid signal path")
	}
	p := workspace.CanonicalAbsolute(filepath.Join(filepath.FromSlash(sdkRoot), filepath.FromSlash(d.Path)))
	if !workspace.IsWithin(sdkRoot, p) {
		return "", fmt.Errorf("signal path escapes SDK root")
	}
	b, err := readPrefix(fsys, p, maxTierSignalBytes)
	if err != nil {
		return "", fmt.Errorf("signal file unreadable")
	}
	text := strings.TrimPrefix(string(b), "\ufeff")
	var raw string
	switch d.Format {
	case "text":
		if strings.TrimSpace(d.Key) == "" {
			raw = strings.TrimSpace(text)
		} else {
			v, err := lookupKeyValue(text, d.Key)
			if err != nil {
				return "", err
			}
			raw = v
		}
	case "key-value":
		v, err := lookupKeyValue(text, d.Key)
		if err != nil {
			return "", err
		}
		raw = v
	case "json":
		var m map[string]any
		if err := json.Unmarshal([]byte(text), &m); err != nil {
			return "", fmt.Errorf("invalid json signal")
		}
		v, ok := lookupGeneric(m, d.Key)
		if !ok {
			return "", fmt.Errorf("signal key missing")
		}
		raw = scalarString(v)
	case "toml":
		var m map[string]any
		if err := toml.Unmarshal([]byte(text), &m); err != nil {
			return "", fmt.Errorf("invalid toml signal")
		}
		v, ok := lookupGeneric(m, d.Key)
		if !ok {
			return "", fmt.Errorf("signal key missing")
		}
		raw = scalarString(v)
	default:
		return "", fmt.Errorf("unsupported signal format")
	}
	if raw == "" {
		return "", fmt.Errorf("signal value empty")
	}
	if tier, ok := d.Values[raw]; ok {
		if tier == "standard" || tier == "indie" || tier == "pro" {
			return tier, nil
		}
	}
	return "", fmt.Errorf("signal value not mapped")
}

func lookupKeyValue(text, key string) (string, error) {
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		sep := strings.IndexAny(line, "=:")
		if sep < 0 {
			continue
		}
		k := strings.TrimSpace(line[:sep])
		v := strings.TrimSpace(line[sep+1:])
		v = strings.Trim(v, `"'`)
		if k == key {
			return v, nil
		}
	}
	return "", fmt.Errorf("signal key missing")
}

func lookupGeneric(m map[string]any, key string) (any, bool) {
	if key == "" {
		return nil, false
	}
	var cur any = m
	for _, part := range strings.Split(key, ".") {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		cur, ok = mm[part]
		if !ok {
			return nil, false
		}
	}
	return cur, true
}

func scalarString(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case bool:
		return strconv.FormatBool(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case int:
		return strconv.Itoa(x)
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return ""
	}
}
