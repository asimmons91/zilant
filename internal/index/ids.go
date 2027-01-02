package index

import (
	"fmt"
	"strings"
)

// CanonicalNamespace normalizes an absolute/relative namespace spelling.
func CanonicalNamespace(ns string) string {
	ns = strings.TrimSpace(ns)
	ns = strings.TrimPrefix(ns, "::")
	for strings.Contains(ns, "::::") {
		ns = strings.ReplaceAll(ns, "::::", "::")
	}
	return strings.Trim(ns, ":")
}

func validEntitySegment(s string) bool {
	if s == "" {
		return false
	}
	return !strings.ContainsAny(s, " \t\r\n#.")
}

// CanonicalNamespaceID returns the canonical class/module/interface/type-alias
// namespace ID. Nested simple names are qualified under owner.
func CanonicalNamespaceID(owner, raw string, absolute bool) string {
	raw = strings.TrimSpace(raw)
	abs := absolute || strings.HasPrefix(raw, "::")
	raw = CanonicalNamespace(raw)
	if raw == "" {
		return ""
	}
	if abs || owner == "" || strings.Contains(raw, "::") {
		return raw
	}
	return CanonicalNamespace(owner) + "::" + raw
}

// CanonicalConstantID returns canonical constant/global IDs.
func CanonicalConstantID(owner, raw string, absolute bool) string {
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "$") {
		return strings.TrimSpace(strings.TrimPrefix(raw, "::"))
	}
	abs := absolute || strings.HasPrefix(raw, "::")
	raw = CanonicalNamespace(raw)
	if raw == "" {
		return ""
	}
	if abs || owner == "" || strings.Contains(raw, "::") {
		return raw
	}
	return CanonicalNamespace(owner) + "::" + raw
}

// CanonicalMethodID returns canonical Owner#instance, Owner.singleton, or
// Owner#module-function (matching F14 module-function IDs) identifiers.
func CanonicalMethodID(owner string, kind SymbolKind, name string) string {
	owner = CanonicalNamespace(owner)
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	if owner == "" {
		owner = "Object"
	}
	switch kind {
	case SymbolSingletonMethod:
		return owner + "." + name
	default:
		return owner + "#" + name
	}
}

func CanonicalAliasID(owner string, kind SymbolKind, name string) string {
	return CanonicalMethodID(owner, kind, name)
}

func CanonicalRenderTargetID(name string) string {
	return "render-target:" + name
}

// SplitMethodID splits Owner#name or Owner.name method IDs.
func SplitMethodID(id string) (owner, name string, singleton bool, ok bool) {
	if i := strings.LastIndex(id, "#"); i > 0 {
		return id[:i], id[i+1:], false, true
	}
	if i := strings.LastIndex(id, "."); i > 0 {
		// Avoid treating namespaced constants as methods; callers use
		// IsMethodID/canonical kinds to disambiguate.
		return id[:i], id[i+1:], true, true
	}
	return "", "", false, false
}

// IsMethodID reports whether id uses a method separator and has a non-empty
// owner/name segment.
func IsMethodID(id string) bool {
	_, _, _, ok := SplitMethodID(id)
	return ok
}

// OwnerOf returns the owning namespace for a canonical ID.
func OwnerOf(id string) string {
	if strings.HasPrefix(id, "render-target:") {
		return ""
	}
	if owner, _, _, ok := SplitMethodID(id); ok {
		return owner
	}
	if i := strings.Index(id, "@"); i > 0 {
		return id[:i]
	}
	if i := strings.LastIndex(id, "::"); i > 0 {
		return id[:i]
	}
	return ""
}

// SimpleName returns the unqualified entity name.
func SimpleName(id string) string {
	if owner, name, _, ok := SplitMethodID(id); ok {
		_ = owner
		return name
	}
	if strings.HasPrefix(id, "render-target:") {
		return strings.TrimPrefix(id, "render-target:")
	}
	if i := strings.Index(id, "@"); i > 0 {
		return id[i:]
	}
	if i := strings.LastIndex(id, "::"); i >= 0 {
		return id[i+2:]
	}
	return strings.TrimPrefix(id, "$")
}

// MethodAlternateID returns the module-function/singleton alternate spelling
// for lookup convenience. It does not imply the alternate is defined.
func MethodAlternateID(id string) string {
	if owner, name, singleton, ok := SplitMethodID(id); ok {
		if singleton {
			return owner + "#" + name
		}
		return owner + "." + name
	}
	return ""
}

// ValidateSymbolID verifies a canonical entity ID has deterministic safe form.
func ValidateSymbolID(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("empty canonical entity id")
	}
	if strings.ContainsAny(id, " \t\r\n") {
		return fmt.Errorf("canonical entity id contains whitespace")
	}
	if strings.Contains(id, ":::") || strings.HasPrefix(id, "::") || strings.HasSuffix(id, "::") {
		return fmt.Errorf("canonical entity id has invalid namespace separator")
	}
	if strings.Contains(id, "##") || strings.HasPrefix(id, "#") || strings.HasSuffix(id, "#") {
		return fmt.Errorf("canonical entity id has invalid method separator")
	}
	return nil
}

// DetermineMethodKind infers canonical method kind from an ID shape.
func DetermineMethodKind(id string, fallback SymbolKind) SymbolKind {
	if _, _, singleton, ok := SplitMethodID(id); ok {
		if fallback == SymbolModuleFunction {
			return SymbolModuleFunction
		}
		if singleton {
			return SymbolSingletonMethod
		}
		return SymbolInstanceMethod
	}
	return fallback
}
