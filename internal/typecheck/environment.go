// Package typecheck implements F15's immutable per-scope type environment and
// conservative local Ruby type checker over Milestone 1 parser results.
package typecheck

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/encoding"
	"github.com/asimmons91/zilant/internal/inlinerbs"
	"github.com/asimmons91/zilant/internal/parser"
	"github.com/asimmons91/zilant/internal/rbsparser"
	"github.com/asimmons91/zilant/internal/rbssigs"
	"github.com/asimmons91/zilant/internal/rbssyntax"
	"github.com/asimmons91/zilant/internal/rbstypes"
	"github.com/asimmons91/zilant/internal/syntax"
)

const (
	DefaultMaxFiles        = 4096
	DefaultMaxTotalBytes   = 64 << 20
	DefaultMaxDeclarations = 200000
	DefaultMaxNestingDepth = 64
)

type File struct {
	Path    string
	Content []byte
}

type Options struct {
	ProfileID         string
	SyntaxProfile     syntax.Profile
	MaxFiles          int
	MaxTotalBytes     int
	MaxDeclarations   int
	MaxNestingDepth   int
	MaxDiagnostics    int
	RBSFiles          []File
	RubyFiles         []File
	ProjectRBSRoot    string
	ConfigRBSPaths    []string
	ScopeRoot         string
	SkipEmbeddedPacks bool
}

type SourceCount struct {
	Files int      `json:"files"`
	Bytes int      `json:"bytes"`
	Paths []string `json:"paths"`
}

type SourceInfo struct {
	Path   string `json:"path"`
	Layer  string `json:"layer"`
	Role   string `json:"role"`
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256"`
}

type Coverage struct {
	ProfileID       string                 `json:"profileId"`
	CoreProfileID   string                 `json:"coreProfileId,omitempty"`
	PackHash        string                 `json:"packHash,omitempty"`
	ScopeRoot       string                 `json:"scopeRoot,omitempty"`
	Available       int                    `json:"available,omitempty"`
	Absent          int                    `json:"absent,omitempty"`
	Uncertain       int                    `json:"uncertain,omitempty"`
	Classes         int                    `json:"classes"`
	Methods         int                    `json:"methods"`
	TypeAliases     int                    `json:"typeAliases"`
	Constants       int                    `json:"constants"`
	UnresolvedNames int                    `json:"unresolvedNames"`
	ByLayer         map[string]SourceCount `json:"byLayer"`
	ByKind          map[string]int         `json:"byKind"`
	Sources         []SourceInfo           `json:"sources,omitempty"`
	Diagnostics     int                    `json:"diagnostics"`
	LimitExceeded   bool                   `json:"limitExceeded,omitempty"`
	Fingerprint     string                 `json:"fingerprint,omitempty"`
}

type Method struct {
	Owner            string
	Name             string
	Kind             string // instance-method | singleton-method | module-function
	Sig              rbstypes.Method
	SourcePath       string
	Span             rbssyntax.Span
	Layer            string
	Order            int
	Unityped         bool
	InheritOverloads bool
	OverrideInherit  bool
}

type ClassInfo struct {
	Name          string
	Kind          string // class | module | interface
	Super         string
	Prepends      []string
	Mixins        []string // includes, declaration order
	Extends       []string
	Methods       map[string]*Method // key: kind+"|"+name
	InstVars      map[string]rbstypes.Type
	SingletonVars map[string]rbstypes.Type
	Constants     map[string]rbstypes.Type
	SourcePath    string
	Layer         string
	Order         int
	Declared      bool

	// Declaration metadata used for same-layer conflict diagnostics.
	declSeen        bool
	declLayer       string
	typeParamsSig   string
	moduleSelfSig   string
	superAmbiguous  bool
	typeParams      []rbstypes.TypeParamInfo
	superNamespace  string
	superUses       useSet
	superCandidates []superCandidate
	conflicted      bool
	ivarLayer       map[string]string
	declDiagPath    string
	declSpan        rbssyntax.Span
}

type superCandidate struct {
	raw      string
	ns       string
	uses     useSet
	layer    string
	span     rbssyntax.Span
	diagPath string
}

type aliasMeta struct {
	path             string
	span             rbssyntax.Span
	layer            string
	params           []string
	variances        []string
	classAliasTarget string
	classAliasNS     string
	classAliasUses   useSet
	typeAliasNS      string
	typeAliasUses    useSet
	typeParamInfos   []rbstypes.TypeParamInfo
}

type Environment struct {
	profileID   string
	packHash    string
	classes     map[string]*ClassInfo
	typeAliases map[string]rbstypes.Type
	aliasMeta   map[string]aliasMeta
	constants   map[string]rbstypes.Type
	diagnostics []diag.Diagnostic
	coverage    Coverage
	sources     map[string][]byte
	limitHit    bool
}

func (e *Environment) ProfileID() string { return e.profileID }
func (e *Environment) PackHash() string  { return e.packHash }
func (e *Environment) Diagnostics() []diag.Diagnostic {
	out := make([]diag.Diagnostic, len(e.diagnostics))
	copy(out, e.diagnostics)
	return out
}
func (e *Environment) Coverage() Coverage {
	cp := e.coverage
	cp.ByLayer = map[string]SourceCount{}
	for k, v := range e.coverage.ByLayer {
		v.Paths = append([]string(nil), v.Paths...)
		cp.ByLayer[k] = v
	}
	cp.ByKind = map[string]int{}
	for k, v := range e.coverage.ByKind {
		cp.ByKind[k] = v
	}
	cp.Sources = append([]SourceInfo(nil), e.coverage.Sources...)
	return cp
}
func (e *Environment) LimitExceeded() bool { return e.limitHit }

func (e *Environment) HasClass(name string) bool {
	if e == nil {
		return false
	}
	c, ok := e.classes[name]
	return ok && !c.conflicted
}

func (e *Environment) HasType(name string) bool {
	if e == nil {
		return false
	}
	if _, ok := e.classes[name]; ok {
		return true
	}
	_, ok := e.typeAliases[name]
	return ok
}

func (e *Environment) ClassNames() []string {
	out := make([]string, 0, len(e.classes))
	for k := range e.classes {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Ancestry implements rbstypes.Ancestry from environment declarations.
func (e *Environment) Superclass(name string) (string, bool) {
	c, ok := e.classes[name]
	if !ok || c.conflicted || c.superAmbiguous || c.Super == "" {
		return "", false
	}
	return c.Super, true
}
func (e *Environment) Includes(name string) []string {
	c, ok := e.classes[name]
	if !ok || c.conflicted {
		return nil
	}
	out := make([]string, 0, len(c.Prepends)+len(c.Mixins))
	out = append(out, c.Prepends...)
	out = append(out, c.Mixins...)
	return out
}
func (e *Environment) Declared(name string) bool {
	c, ok := e.classes[name]
	return ok && !c.conflicted
}

// GenericParams exposes declared generic parameter variance metadata for
// rbstypes variance-aware compatibility. Classes or aliases with no declared
// type parameters return ok=false (variance unknown/conservative).
func (e *Environment) GenericParams(name string) ([]rbstypes.TypeParamInfo, bool) {
	if e == nil {
		return nil, false
	}
	n := strings.TrimPrefix(strings.TrimSpace(name), "::")
	if n == "" {
		return nil, false
	}
	if c, ok := e.classes[n]; ok && len(c.typeParams) > 0 && !c.conflicted {
		return cloneTypeParamInfos(c.typeParams), true
	}
	if key := e.findAliasKey(n); key != "" {
		if meta, ok := e.aliasMeta[key]; ok && len(meta.params) > 0 {
			if len(meta.typeParamInfos) > 0 {
				return cloneTypeParamInfos(meta.typeParamInfos), true
			}
			out := make([]rbstypes.TypeParamInfo, 0, len(meta.params))
			for i, p := range meta.params {
				v := ""
				if i < len(meta.variances) {
					v = meta.variances[i]
				}
				out = append(out, rbstypes.TypeParamInfo{Name: p, Variance: v})
			}
			return out, true
		}
	}
	return nil, false
}

// LookupMethod finds a method with cross-layer override and explicit class
// ancestry/mixin resolution. Returns nil when unresolved/unknown. The returned
// value is a copy so callers cannot mutate environment state.
func (e *Environment) LookupMethod(owner, name, kind string) *Method {
	if e == nil {
		return nil
	}
	if kind == "" {
		kind = "instance-method"
	}
	raw := e.lookupMethodRaw(owner, name, kind, map[string]bool{})
	if raw == nil {
		return nil
	}
	if raw.InheritOverloads && !raw.Unityped && !raw.Sig.UntypedArgs {
		// An overload-inheriting declaration combines its explicit overloads
		// with the inherited method's overloads. If the inherited signature is
		// not safely representable as identical here, fall back to a
		// conservative untyped signature rather than reporting false errors.
		if parent := e.lookupInheritedMethod(raw.Owner, raw.Name, raw.Kind, map[string]bool{raw.Owner: true}); parent != nil {
			keyer := &builder{env: e}
			if parent.Sig.UntypedArgs || keyer.canonicalMethodKey(parent.Sig) != keyer.canonicalMethodKey(raw.Sig) {
				m := cloneMethod(raw)
				m.Sig = rbstypes.Method{UntypedArgs: true, Return: rbstypes.UnknownType()}
				m.Unityped = true
				return m
			}
		}
	}
	return cloneMethod(raw)
}

func (e *Environment) lookupMethodRaw(owner, name, kind string, seen map[string]bool) *Method {
	if owner == "" || seen[owner] {
		return nil
	}
	seen[owner] = true
	if c, ok := e.classes[owner]; ok {
		if c.conflicted {
			return nil
		}
		if kind == "instance-method" {
			for i := len(c.Prepends) - 1; i >= 0; i-- {
				if m := e.lookupMethodRaw(c.Prepends[i], name, kind, seen); m != nil {
					return m
				}
			}
		}
		if m := lookupClassMethod(c, name, kind); m != nil {
			return m
		}
		// module_function methods are available as both instance and singleton.
		if m := lookupClassMethod(c, name, "module-function"); m != nil {
			return m
		}
		if m := lookupClassMethod(c, name, "instance-method"); m != nil && m.Kind == "module-function" {
			return m
		}
		if m := lookupClassMethod(c, name, "singleton-method"); m != nil && m.Kind == "module-function" {
			return m
		}
		if kind == "singleton-method" {
			for i := len(c.Extends) - 1; i >= 0; i-- {
				if m := e.lookupMethodRaw(c.Extends[i], name, "instance-method", seen); m != nil {
					return m
				}
			}
		}
		if kind == "instance-method" {
			for i := len(c.Mixins) - 1; i >= 0; i-- {
				if m := e.lookupMethodRaw(c.Mixins[i], name, kind, seen); m != nil {
					return m
				}
			}
		}
		if c.Super != "" {
			if m := e.lookupMethodRaw(c.Super, name, kind, seen); m != nil {
				return m
			}
		}
	}
	return nil
}

func (e *Environment) lookupInheritedMethod(owner, name, kind string, seen map[string]bool) *Method {
	c, ok := e.classes[owner]
	if !ok {
		return nil
	}
	walk := func(target string) *Method {
		if target == "" || seen[target] {
			return nil
		}
		seen[target] = true
		return e.lookupMethodRaw(target, name, kind, map[string]bool{})
	}
	if kind == "singleton-method" {
		for i := len(c.Extends) - 1; i >= 0; i-- {
			target := c.Extends[i]
			if target == "" || seen[target] {
				continue
			}
			seen[target] = true
			if m := e.lookupMethodRaw(target, name, "instance-method", map[string]bool{}); m != nil {
				return m
			}
		}
	} else {
		for i := len(c.Prepends) - 1; i >= 0; i-- {
			if m := walk(c.Prepends[i]); m != nil {
				return m
			}
		}
		for i := len(c.Mixins) - 1; i >= 0; i-- {
			if m := walk(c.Mixins[i]); m != nil {
				return m
			}
		}
	}
	if c.Super != "" {
		if m := walk(c.Super); m != nil {
			return m
		}
	}
	return nil
}

func cloneMethod(m *Method) *Method {
	if m == nil {
		return nil
	}
	cp := *m
	cp.Sig = cloneMethodSig(m.Sig)
	return &cp
}

func cloneTypeValue(t rbstypes.Type) rbstypes.Type {
	return substituteAliasType(t, nil, map[string]bool{}, 0)
}

func cloneTypeParamInfos(in []rbstypes.TypeParamInfo) []rbstypes.TypeParamInfo {
	if len(in) == 0 {
		return nil
	}
	out := make([]rbstypes.TypeParamInfo, len(in))
	for i, tp := range in {
		cp := tp
		if tp.Upper != nil {
			t := cloneTypeValue(*tp.Upper)
			cp.Upper = &t
		}
		if tp.Lower != nil {
			t := cloneTypeValue(*tp.Lower)
			cp.Lower = &t
		}
		if tp.Default != nil {
			t := cloneTypeValue(*tp.Default)
			cp.Default = &t
		}
		out[i] = cp
	}
	return out
}

func cloneMethodSig(m rbstypes.Method) rbstypes.Method {
	out := m
	out.TypeParams = cloneTypeParamInfos(m.TypeParams)
	if m.SelfBinding != nil {
		sb := cloneTypeValue(*m.SelfBinding)
		out.SelfBinding = &sb
	}
	out.Return = cloneTypeValue(m.Return)
	out.Params = append([]rbstypes.Param(nil), m.Params...)
	for i := range out.Params {
		out.Params[i].Type = cloneTypeValue(out.Params[i].Type)
	}
	if m.Block != nil {
		b := *m.Block
		if m.Block.SelfBinding != nil {
			sb := cloneTypeValue(*m.Block.SelfBinding)
			b.SelfBinding = &sb
		}
		b.Return = cloneTypeValue(m.Block.Return)
		b.Params = append([]rbstypes.Param(nil), m.Block.Params...)
		for i := range b.Params {
			b.Params[i].Type = cloneTypeValue(b.Params[i].Type)
		}
		out.Block = &b
	}
	return out
}

func lookupClassMethod(c *ClassInfo, name, kind string) *Method {
	if c == nil {
		return nil
	}
	if m := c.Methods[kind+"|"+name]; m != nil {
		return m
	}
	return nil
}

func (e *Environment) lookupScopedConstant(owner, name string) (rbstypes.Type, bool) {
	if owner == "" {
		return rbstypes.Type{}, false
	}
	if c, ok := e.classes[owner]; ok {
		if t, ok := c.Constants[name]; ok {
			return cloneTypeValue(t), true
		}
	}
	if t, ok := e.constants[owner+"::"+name]; ok {
		return cloneTypeValue(t), true
	}
	return rbstypes.Type{}, false
}

func (e *Environment) lookupGlobalConstant(name string) (rbstypes.Type, bool) {
	if e == nil {
		return rbstypes.Type{}, false
	}
	t, ok := e.constants[name]
	if !ok {
		return rbstypes.Type{}, false
	}
	return cloneTypeValue(t), true
}

func (e *Environment) LookupConstant(owner, name string) (rbstypes.Type, bool) {
	if e == nil {
		return rbstypes.Type{}, false
	}
	if owner != "" {
		if t, ok := e.lookupScopedConstant(owner, name); ok {
			return t, true
		}
	}
	return e.lookupGlobalConstant(name)
}

func (e *Environment) LookupIvar(owner, ivar string, singleton ...bool) (rbstypes.Type, bool) {
	if e == nil {
		return rbstypes.Type{}, false
	}
	if c, ok := e.classes[owner]; ok {
		isSingleton := len(singleton) > 0 && singleton[0]
		if isSingleton {
			if t, ok := c.SingletonVars[ivar]; ok {
				return cloneTypeValue(t), true
			}
		} else if t, ok := c.InstVars[ivar]; ok {
			return cloneTypeValue(t), true
		}
	}
	return rbstypes.Type{}, false
}

// ResolveClassReference resolves a class/alias constant reference lexically
// from currentOwner outward (or absolutely when raw starts with ::) and
// follows class aliases to a concrete class when possible.
func (e *Environment) ResolveClassReference(currentOwner, raw string) (string, bool) {
	if e == nil {
		return "", false
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	absolute := strings.HasPrefix(raw, "::")
	n := strings.TrimPrefix(raw, "::")
	if n == "" {
		return "", false
	}
	try := func(key string) (string, bool) {
		if c, ok := e.classes[key]; ok && !c.conflicted {
			return key, true
		}
		if _, ok := e.typeAliases[key]; ok {
			return e.derefClassAlias(key)
		}
		return "", false
	}
	if absolute {
		return try(n)
	}
	ns := strings.TrimPrefix(strings.TrimSpace(currentOwner), "::")
	for ns != "" {
		if key, ok := try(ns + "::" + n); ok {
			return key, true
		}
		if idx := strings.LastIndex(ns, "::"); idx >= 0 {
			ns = ns[:idx]
		} else {
			ns = ""
		}
	}
	return try(n)
}

func (e *Environment) derefClassAlias(key string) (string, bool) {
	cur := strings.TrimPrefix(key, "::")
	seen := map[string]bool{}
	for depth := 0; depth < 32 && cur != ""; depth++ {
		if c, ok := e.classes[cur]; ok && !c.conflicted {
			return cur, true
		}
		if seen[cur] {
			return "", false
		}
		seen[cur] = true
		t, ok := e.typeAliases[cur]
		if !ok || (t.Kind != rbstypes.Class && t.Kind != rbstypes.Alias) || t.Name == "" {
			return "", false
		}
		cur = strings.TrimPrefix(t.Name, "::")
	}
	return "", false
}

// ResolveConstantReference resolves a constant reference lexically from
// currentOwner outward (or absolutely when raw starts with ::).
func (e *Environment) ResolveConstantReference(currentOwner, raw string) (rbstypes.Type, bool) {
	if e == nil {
		return rbstypes.Type{}, false
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return rbstypes.Type{}, false
	}
	absolute := strings.HasPrefix(raw, "::")
	n := strings.TrimPrefix(raw, "::")
	if n == "" {
		return rbstypes.Type{}, false
	}
	if absolute {
		return e.lookupGlobalConstant(n)
	}
	ns := strings.TrimPrefix(strings.TrimSpace(currentOwner), "::")
	for ns != "" {
		if t, ok := e.lookupScopedConstant(ns, n); ok {
			return t, true
		}
		if idx := strings.LastIndex(ns, "::"); idx >= 0 {
			ns = ns[:idx]
		} else {
			ns = ""
		}
	}
	return e.lookupGlobalConstant(n)
}

// ResolveAlias resolves an RBS type alias (with optional generic arguments)
// for rbstypes compatibility. Ambiguous unqualified alias names are treated as
// unresolved/unknown rather than guessed.
func (e *Environment) ResolveAlias(name string, args []rbstypes.Type) (rbstypes.Type, bool) {
	if e == nil {
		return rbstypes.Type{}, false
	}
	n := strings.TrimPrefix(strings.TrimSpace(name), "::")
	if n == "" {
		return rbstypes.Type{}, false
	}
	key := e.findAliasKey(n)
	if key == "" {
		return rbstypes.Type{}, false
	}
	def, ok := e.typeAliases[key]
	if !ok {
		return rbstypes.Type{}, false
	}
	params := e.aliasMeta[key].params
	if len(params) == 0 {
		return substituteAliasType(def, nil, map[string]bool{}, 0), true
	}
	subst := make(map[string]rbstypes.Type, len(params))
	for i, p := range params {
		if i < len(args) {
			subst[p] = args[i]
		} else {
			subst[p] = rbstypes.UnknownType()
		}
	}
	return substituteAliasType(def, subst, map[string]bool{}, 0), true
}

func (e *Environment) findAliasKey(n string) string {
	if _, ok := e.typeAliases[n]; ok {
		return n
	}
	return ""
}

func substituteAliasType(t rbstypes.Type, subst map[string]rbstypes.Type, stack map[string]bool, depth int) rbstypes.Type {
	if depth > 64 {
		return rbstypes.UnknownType()
	}
	if t.Kind == rbstypes.Variable && subst != nil {
		if repl, ok := subst[t.Name]; ok {
			if stack[t.Name] {
				return rbstypes.UnknownType()
			}
			stack[t.Name] = true
			out := substituteAliasType(repl, subst, stack, depth+1)
			delete(stack, t.Name)
			return out
		}
	}
	out := t
	if len(t.Args) > 0 {
		out.Args = make([]rbstypes.Type, len(t.Args))
		for i, a := range t.Args {
			out.Args[i] = substituteAliasType(a, subst, stack, depth+1)
		}
	}
	if t.Left != nil {
		l := substituteAliasType(*t.Left, subst, stack, depth+1)
		out.Left = &l
	}
	if t.Right != nil {
		r := substituteAliasType(*t.Right, subst, stack, depth+1)
		out.Right = &r
	}
	if t.Inner != nil {
		in := substituteAliasType(*t.Inner, subst, stack, depth+1)
		out.Inner = &in
	}
	if len(t.Elements) > 0 {
		out.Elements = make([]rbstypes.Type, len(t.Elements))
		for i, e := range t.Elements {
			out.Elements[i] = substituteAliasType(e, subst, stack, depth+1)
		}
	}
	if len(t.Fields) > 0 {
		out.Fields = make([]rbstypes.RecordField, len(t.Fields))
		for i, f := range t.Fields {
			out.Fields[i] = rbstypes.RecordField{Name: f.Name, Optional: f.Optional, Type: substituteAliasType(f.Type, subst, stack, depth+1)}
		}
	}
	if t.Proc != nil {
		p := substituteAliasMethod(*t.Proc, subst, stack, depth+1)
		out.Proc = &p
	}
	return out
}

func substituteTypeParamInfos(in []rbstypes.TypeParamInfo, subst map[string]rbstypes.Type, stack map[string]bool, depth int) []rbstypes.TypeParamInfo {
	if len(in) == 0 {
		return nil
	}
	out := make([]rbstypes.TypeParamInfo, len(in))
	for i, tp := range in {
		cp := tp
		if tp.Upper != nil {
			t := substituteAliasType(*tp.Upper, subst, stack, depth+1)
			cp.Upper = &t
		}
		if tp.Lower != nil {
			t := substituteAliasType(*tp.Lower, subst, stack, depth+1)
			cp.Lower = &t
		}
		if tp.Default != nil {
			t := substituteAliasType(*tp.Default, subst, stack, depth+1)
			cp.Default = &t
		}
		out[i] = cp
	}
	return out
}

func substituteTypePtr(t *rbstypes.Type, subst map[string]rbstypes.Type, stack map[string]bool, depth int) *rbstypes.Type {
	if t == nil {
		return nil
	}
	cp := substituteAliasType(*t, subst, stack, depth+1)
	return &cp
}

func filterMethodTypeSubst(subst map[string]rbstypes.Type, params []rbstypes.TypeParamInfo) map[string]rbstypes.Type {
	if len(subst) == 0 || len(params) == 0 {
		return subst
	}
	var filtered map[string]rbstypes.Type
	for _, tp := range params {
		if tp.Name == "" {
			continue
		}
		if _, shadowed := subst[tp.Name]; !shadowed {
			continue
		}
		if filtered == nil {
			filtered = make(map[string]rbstypes.Type, len(subst))
			for name, typ := range subst {
				filtered[name] = typ
			}
		}
		delete(filtered, tp.Name)
	}
	if filtered != nil {
		return filtered
	}
	return subst
}

func substituteAliasMethod(m rbstypes.Method, subst map[string]rbstypes.Type, stack map[string]bool, depth int) rbstypes.Method {
	out := m
	localSubst := filterMethodTypeSubst(subst, m.TypeParams)
	out.TypeParams = substituteTypeParamInfos(m.TypeParams, localSubst, stack, depth)
	out.SelfBinding = substituteTypePtr(m.SelfBinding, localSubst, stack, depth)
	if len(m.Params) > 0 {
		out.Params = make([]rbstypes.Param, len(m.Params))
		for i, p := range m.Params {
			p.Type = substituteAliasType(p.Type, localSubst, stack, depth+1)
			out.Params[i] = p
		}
	}
	if m.Block != nil {
		b := *m.Block
		b.SelfBinding = substituteTypePtr(m.Block.SelfBinding, localSubst, stack, depth)
		if len(m.Block.Params) > 0 {
			b.Params = make([]rbstypes.Param, len(m.Block.Params))
			for i, p := range m.Block.Params {
				p.Type = substituteAliasType(p.Type, localSubst, stack, depth+1)
				b.Params[i] = p
			}
		}
		b.Return = substituteAliasType(m.Block.Return, localSubst, stack, depth+1)
		out.Block = &b
	}
	out.Return = substituteAliasType(m.Return, localSubst, stack, depth+1)
	return out
}

// Build constructs one immutable environment per scope/input set.
func Build(ctx context.Context, opts Options) (*Environment, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if opts.MaxFiles <= 0 {
		opts.MaxFiles = DefaultMaxFiles
	}
	if opts.MaxTotalBytes <= 0 {
		opts.MaxTotalBytes = DefaultMaxTotalBytes
	}
	if opts.MaxDeclarations <= 0 {
		opts.MaxDeclarations = DefaultMaxDeclarations
	}
	if opts.MaxNestingDepth <= 0 {
		opts.MaxNestingDepth = DefaultMaxNestingDepth
	}
	if opts.MaxDiagnostics <= 0 {
		opts.MaxDiagnostics = parser.DefaultMaxDiagnostics
	}
	if opts.ProfileID == "" {
		opts.ProfileID = "dragonruby-7.25"
	}
	env := &Environment{
		profileID:   opts.ProfileID,
		classes:     map[string]*ClassInfo{},
		typeAliases: map[string]rbstypes.Type{},
		aliasMeta:   map[string]aliasMeta{},
		constants:   map[string]rbstypes.Type{},
		sources:     map[string][]byte{},
		coverage:    Coverage{ProfileID: opts.ProfileID, ScopeRoot: opts.ScopeRoot, ByLayer: map[string]SourceCount{}, ByKind: map[string]int{}},
	}
	b := &builder{ctx: ctx, opts: opts, env: env, refs: []typeRef{}, seenDiag: map[string]bool{}, declaredNames: map[string]bool{}}
	// Bundled F14 layers first (core < dragonruby).
	if !opts.SkipEmbeddedPacks {
		if err := b.loadEmbedded(); err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if b.cancelErr != nil {
		return nil, b.cancelErr
	}
	var parsedProj []parsedProjectRBS
	var parsedRuby []parsedRubyFile
	if !env.limitHit {
		var err error
		parsedProj, err = b.parseProjectRBS()
		if err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if b.cancelErr != nil {
		return nil, b.cancelErr
	}
	if !env.limitHit {
		var err error
		parsedRuby, err = b.parseRubySources()
		if err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if b.cancelErr != nil {
		return nil, b.cancelErr
	}
	if len(parsedProj) > 0 {
		if err := b.preindexProjectRBS(parsedProj); err != nil {
			return nil, err
		}
	}
	if len(parsedRuby) > 0 {
		if err := b.preindexRubySources(parsedRuby); err != nil {
			return nil, err
		}
	}
	if len(parsedProj) > 0 {
		if err := b.processProjectRBS(parsedProj); err != nil {
			return nil, err
		}
	}
	if len(parsedRuby) > 0 {
		if err := b.processRubySources(parsedRuby); err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if b.cancelErr != nil {
		return nil, b.cancelErr
	}
	if len(b.diags) > opts.MaxDiagnostics {
		b.env.limitHit = true
	}
	if !b.env.limitHit {
		if err := b.resolveClassSupers(); err != nil {
			return nil, err
		}
		if err := b.resolveMemberAliases(); err != nil {
			return nil, err
		}
		if err := b.resolveOverrideMethods(); err != nil {
			return nil, err
		}
		if err := b.checkAliasCycles(); err != nil {
			return nil, err
		}
		if err := b.resolveUseTargets(); err != nil {
			return nil, err
		}
		if err := b.resolveUnknownNames(); err != nil {
			return nil, err
		}
	}
	limitPath := b.opts.ScopeRoot
	if b.env.limitHit && !diagnosticsHaveCode(b.diags, "rbs/limit-exceeded") {
		// A cap was hit during loading/resolution: cross-file resolution would
		// diagnose references to intentionally truncated declarations. Emit
		// only the deterministic limit diagnostic plus already-recorded parse
		// diagnostics from processed files.
		b.addDiag(limitPath, "rbs/limit-exceeded", "rbs", "type environment limit exceeded", diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: 1}})
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if b.cancelErr != nil {
		return nil, b.cancelErr
	}
	b.finishCoverage()
	env.diagnostics = diag.Normalize(b.diags)
	// Trim diagnostics deterministically while preserving the single limit
	// diagnostic for capped environments.
	if len(env.diagnostics) > opts.MaxDiagnostics {
		limitCap := opts.MaxDiagnostics
		if limitCap < 1 {
			limitCap = 1
		}
		if env.limitHit {
			var limitDiag *diag.Diagnostic
			others := make([]diag.Diagnostic, 0, len(env.diagnostics))
			for i := range env.diagnostics {
				d := env.diagnostics[i]
				if d.Code == "rbs/limit-exceeded" {
					if limitDiag == nil {
						cp := d
						limitDiag = &cp
					}
					continue
				}
				others = append(others, d)
			}
			if limitDiag == nil {
				cp := diag.Diagnostic{
					Path: limitPath, Severity: diag.SeverityError, Code: "rbs/limit-exceeded",
					Message: "type environment limit exceeded", Provider: "rbs",
					Range: diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: 1}},
				}
				limitDiag = &cp
			}
			kept := make([]diag.Diagnostic, 0, limitCap)
			for _, d := range others {
				if len(kept) >= limitCap-1 {
					break
				}
				kept = append(kept, d)
			}
			kept = append(kept, *limitDiag)
			env.diagnostics = diag.Normalize(kept)
			if len(env.diagnostics) > limitCap {
				env.diagnostics = env.diagnostics[:limitCap]
			}
		} else {
			env.diagnostics = env.diagnostics[:limitCap]
		}
	}
	env.coverage.LimitExceeded = env.limitHit
	env.coverage.Diagnostics = len(env.diagnostics)
	env.coverage.UnresolvedNames = b.unresolved
	env.coverage.Fingerprint = env.computeFingerprint()
	return env, nil
}

type typeRef struct {
	Path      string
	Span      rbssyntax.Span
	Name      string
	Layer     string
	Namespace string
	TypeVars  map[string]bool
	Uses      useSet
	ArgCount  int
}

type useRef struct {
	Path     string
	Span     rbssyntax.Span
	Target   string
	Wildcard bool
}

type useSet struct {
	Aliases   map[string]string
	Wildcards []string
}

type builder struct {
	ctx          context.Context
	opts         Options
	env          *Environment
	diags        []diag.Diagnostic
	seenDiag     map[string]bool
	refs         []typeRef
	unresolved   int
	declCount    int
	totalBytes   int
	fileCount    int
	layerSources map[string]map[string]bool
	// layer merge state: method origin per class/method key
	methodLayer   map[string]string
	methodOrder   map[string]int
	classLayer    map[string]string
	aliasLayer    map[string]string
	constLayer    map[string]string
	sigProfile    *rbssigs.ProfileView
	aliasDecls    []memberAliasDecl
	useRefs       []useRef
	mixinRefs     []mixinRef
	cancelErr     error
	declaredNames map[string]bool
	errorSpans    []rbssyntax.Span
	declCapHit    bool
}

type mixinRef struct {
	owner      string
	kind       string
	target     string
	namespace  string
	uses       useSet
	layer      string
	order      int
	span       rbssyntax.Span
	diagPath   string
	sourcePath string
}

type memberAliasDecl struct {
	owner      string
	name       string
	target     string
	kind       string
	layer      string
	order      int
	span       rbssyntax.Span
	diagPath   string
	sourcePath string
	pathOrder  int
}

func (b *builder) addDiag(path, code, provider, msg string, r diag.Range) {
	if len(b.diags) >= b.opts.MaxDiagnostics && code != "rbs/limit-exceeded" {
		b.env.limitHit = true
		return
	}
	key := path + "|" + code + "|" + msg + fmt.Sprintf("|%d:%d:%d:%d", r.Start.Line, r.Start.Column, r.End.Line, r.End.Column)
	if b.seenDiag[key] {
		return
	}
	b.seenDiag[key] = true
	b.diags = append(b.diags, diag.Diagnostic{
		Path: path, Range: r, Severity: diag.SeverityError,
		Code: code, Message: msg, Provider: provider,
	})
}

func (b *builder) rangeFor(path string, src []byte, span rbssyntax.Span) diag.Range {
	if len(src) == 0 {
		src = b.env.sources[path]
	}
	if len(src) == 0 {
		return diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: 1}}
	}
	li := encoding.NewLineIndex(src)
	return li.Range(span.Start, span.End)
}

func (b *builder) consumeFile(content []byte) bool {
	if b.env.limitHit {
		return false
	}
	b.fileCount++
	b.totalBytes += len(content)
	if b.fileCount > b.opts.MaxFiles || b.totalBytes > b.opts.MaxTotalBytes {
		b.env.limitHit = true
		return false
	}
	return true
}

func (b *builder) consumeDeclaration() bool {
	if b.declCapHit {
		return false
	}
	b.declCount++
	if b.declCount > b.opts.MaxDeclarations {
		b.env.limitHit = true
		b.declCapHit = true
		return false
	}
	return true
}

func (b *builder) loadEmbedded() error {
	view, err := rbssigs.Load(b.opts.ProfileID)
	if err != nil {
		return fmt.Errorf("load F14 signature profile %q: %w", b.opts.ProfileID, err)
	}
	b.sigProfile = view
	sp := view.SignaturePack()
	b.env.packHash = sp.CombinedContentSHA256
	b.env.coverage.PackHash = sp.CombinedContentSHA256
	cp := view.CoreProfile()
	b.env.coverage.CoreProfileID = cp.ID
	b.env.coverage.Available = cp.Coverage.Available
	b.env.coverage.Absent = cp.Coverage.Absent
	b.env.coverage.Uncertain = cp.Coverage.Uncertain
	for _, layerID := range []string{"core", "dragonruby"} {
		lv, ok := view.Layer(layerID)
		if !ok {
			return fmt.Errorf("signature profile %q missing %s layer", b.opts.ProfileID, layerID)
		}
		order := 0
		if layerID == "dragonruby" {
			order = 1
		}
		for _, res := range lv.ParsedResults() {
			if err := b.ctx.Err(); err != nil {
				return err
			}
			if b.env.limitHit {
				break
			}
			path := layerID + ".rbs"
			if res.LimitExceeded() || diagnosticsHaveCode(res.Diagnostics, "rbs/limit-exceeded") {
				b.env.limitHit = true
			}
			b.addRBSResult(res, path, lv.SourceFiles()[0].Path, layerID, order, false, useSet{})
			if b.cancelErr != nil {
				return b.cancelErr
			}
			b.addCoverage(layerID, path, res.Source)
		}
		if b.env.limitHit {
			break
		}
	}
	return nil
}

type parsedProjectRBS struct {
	file File
	res  *rbsparser.Result
	errs []rbssyntax.Span
}

func (b *builder) parseProjectRBS() ([]parsedProjectRBS, error) {
	files := append([]File(nil), b.opts.RBSFiles...)
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	var parsed []parsedProjectRBS
	for _, f := range files {
		if err := b.ctx.Err(); err != nil {
			return nil, err
		}
		if !b.consumeFile(f.Content) {
			break
		}
		b.env.sources[f.Path] = append([]byte(nil), f.Content...)
		res, err := rbsparser.Parse(b.ctx, f.Content, rbsparser.Options{Path: f.Path, MaxDiagnostics: b.opts.MaxDiagnostics})
		if err != nil {
			return nil, err
		}
		if res.LimitExceeded() || diagnosticsHaveCode(res.Diagnostics, "rbs/limit-exceeded") {
			b.env.limitHit = true
		}
		for _, d := range res.Diagnostics {
			if d.Path == "" {
				d.Path = f.Path
			}
			if d.Provider == "" {
				d.Provider = "rbs"
			}
			b.appendDiag(d)
		}
		parsed = append(parsed, parsedProjectRBS{file: f, res: res, errs: rbsErrorSpans(res)})
		if b.env.limitHit {
			break
		}
	}
	return parsed, nil
}

func (b *builder) preindexProjectRBS(parsed []parsedProjectRBS) error {
	for _, pf := range parsed {
		if err := b.ctx.Err(); err != nil {
			return err
		}
		if b.cancelErr != nil {
			return b.cancelErr
		}
		if pf.res == nil {
			continue
		}
		var decls []*rbssyntax.Declaration
		if pf.res.File != nil {
			decls = pf.res.File.Declarations
		} else {
			decls = pf.res.Declarations
		}
		for _, d := range decls {
			if err := b.ctx.Err(); err != nil {
				return err
			}
			b.preindexDeclaration(d, "", pf.errs)
		}
	}
	return nil
}

func (b *builder) processProjectRBS(parsed []parsedProjectRBS) error {
	for _, pf := range parsed {
		if err := b.ctx.Err(); err != nil {
			return err
		}
		if b.cancelErr != nil {
			return b.cancelErr
		}
		f := pf.file
		uses := useSet{Aliases: map[string]string{}}
		if pf.res != nil && pf.res.File != nil {
			b.collectUses(f.Path, pf.res.File.Uses, &uses)
		}
		b.addRBSResult(pf.res, f.Path, f.Path, "project", 2, true, uses)
		if b.cancelErr != nil {
			return b.cancelErr
		}
		b.addCoverage("project", f.Path, f.Content)
		if b.declCapHit {
			break
		}
	}
	return nil
}

func diagnosticsHaveCode(ds []diag.Diagnostic, code string) bool {
	for _, d := range ds {
		if d.Code == code {
			return true
		}
	}
	return false
}

func (b *builder) collectUses(path string, list []*rbssyntax.UseDirective, uses *useSet) {
	if uses.Aliases == nil {
		uses.Aliases = map[string]string{}
	}
	type aliasSeen struct {
		target string
	}
	seenAlias := map[string]aliasSeen{}
	seenWildcard := map[string]bool{}
	for _, u := range list {
		if u == nil {
			continue
		}
		for _, c := range u.Clauses {
			if c.Wildcard {
				target := strings.TrimPrefix(strings.TrimSuffix(c.Path, "::*"), "::")
				b.useRefs = append(b.useRefs, useRef{Path: path, Span: c.Span, Target: target, Wildcard: true})
				if seenWildcard[c.Path] {
					b.addDiag(path, "rbs/duplicate-declaration", "rbs", fmt.Sprintf("duplicate use wildcard %s", c.Path), b.spanRange(path, c.Span))
					continue
				}
				seenWildcard[c.Path] = true
				uses.Wildcards = append(uses.Wildcards, c.Path)
				continue
			}
			target := strings.TrimPrefix(c.Path, "::")
			alias := c.Alias
			if alias == "" {
				parts := strings.Split(target, "::")
				alias = parts[len(parts)-1]
			}
			b.useRefs = append(b.useRefs, useRef{Path: path, Span: c.Span, Target: target})
			if prev, ok := seenAlias[alias]; ok {
				if prev.target == target {
					b.addDiag(path, "rbs/duplicate-declaration", "rbs", fmt.Sprintf("duplicate use alias %s", alias), b.spanRange(path, c.Span))
				} else {
					b.addDiag(path, "rbs/conflicting-declaration", "rbs", fmt.Sprintf("conflicting use alias %s: %s vs %s", alias, prev.target, target), b.spanRange(path, c.Span))
				}
				continue
			}
			seenAlias[alias] = aliasSeen{target: target}
			uses.Aliases[alias] = target
		}
	}
}

func (b *builder) appendDiag(d diag.Diagnostic) {
	b.diags = append(b.diags, d)
}

func (b *builder) addCoverage(layer, path string, content []byte) {
	sc := b.env.coverage.ByLayer[layer]
	sc.Files++
	sc.Bytes += len(content)
	sc.Paths = append(sc.Paths, path)
	b.env.coverage.ByLayer[layer] = sc
	sum := sha256.Sum256(content)
	role := "source"
	switch layer {
	case "core", "dragonruby":
		role = "profile-signature"
	case "project":
		role = "project-rbs"
	case "inline":
		role = "ruby"
	}
	b.env.coverage.Sources = append(b.env.coverage.Sources, SourceInfo{
		Path: path, Layer: layer, Role: role, Bytes: len(content), SHA256: hex.EncodeToString(sum[:]),
	})
}

func (b *builder) addRBSResult(res *rbsparser.Result, diagPath, sourcePath, layer string, order int, collectRefs bool, uses useSet) {
	if res == nil {
		return
	}
	// Collect top-level and nested declarations deterministically.
	var decls []*rbssyntax.Declaration
	if res.File != nil {
		decls = append(decls, res.File.Declarations...)
	} else if len(res.Declarations) > 0 {
		decls = append(decls, res.Declarations...)
	}
	sort.SliceStable(decls, func(i, j int) bool {
		if decls[i].Name != decls[j].Name {
			return decls[i].Name < decls[j].Name
		}
		if decls[i].Span.Start != decls[j].Span.Start {
			return decls[i].Span.Start < decls[j].Span.Start
		}
		return decls[i].Kind < decls[j].Kind
	})
	var src []byte
	if layer == "project" {
		src = b.env.sources[diagPath]
	} else if res.Source != nil {
		src = res.Source
	}
	oldErrSpans := b.errorSpans
	b.errorSpans = rbsErrorSpans(res)
	defer func() { b.errorSpans = oldErrSpans }()
	for _, d := range decls {
		if d == nil {
			continue
		}
		if b.declCapHit || b.cancelErr != nil {
			break
		}
		b.addDeclaration(d, diagPath, sourcePath, layer, order, collectRefs, uses, src, "", false, d.Span, nil, 0)
	}
}

func (b *builder) addDeclaration(d *rbssyntax.Declaration, diagPath, sourcePath, layer string, order int, collectRefs bool, uses useSet, src []byte, parent string, singleton bool, spanOverride rbssyntax.Span, inlineDecl *inlinerbs.Declaration, depth int) {
	if d == nil {
		return
	}
	if err := b.ctx.Err(); err != nil {
		if b.cancelErr == nil {
			b.cancelErr = err
		}
		return
	}
	if b.cancelErr != nil {
		return
	}
	if depth > b.opts.MaxNestingDepth {
		b.env.limitHit = true
		b.declCapHit = true
		return
	}
	if !b.consumeDeclaration() {
		return
	}
	span := d.Span
	if spanOverride.End > spanOverride.Start {
		span = spanOverride
	}
	fullName := declarationFullName(d, parent)
	if fullName == "" {
		return
	}
	if b.declarationInError(d, span, b.errorSpans) {
		// Container declarations still recurse into nested declarations that
		// may lie outside the malformed region.
		if d.Kind == rbssyntax.DeclClass || d.Kind == rbssyntax.DeclModule || d.Kind == rbssyntax.DeclInterface {
			for _, nested := range d.Nested {
				b.addDeclaration(nested, diagPath, sourcePath, layer, order, collectRefs, uses, src, fullName, singleton, nested.Span, inlineDecl, depth+1)
			}
		}
		return
	}
	// Span for inline declarations can be absolute Ruby offsets; for project RBS
	// use declaration span directly.
	typeSpan := span
	if layer == "project" && inlineDecl == nil {
		typeSpan = d.NameSpan
	}
	switch d.Kind {
	case rbssyntax.DeclClass, rbssyntax.DeclModule, rbssyntax.DeclInterface:
		kind := "class"
		if d.Kind == rbssyntax.DeclModule {
			kind = "module"
		} else if d.Kind == rbssyntax.DeclInterface {
			kind = "interface"
		}
		ns := fullName
		tvars := map[string]bool{}
		for _, tp := range d.TypeParams {
			tvars[tp.Name] = true
		}
		super := ""
		if d.Super != nil {
			super = rawTypeClassName(d.Super)
		}
		tpSig := b.canonicalTypeParamsSignature(d.TypeParams, ns, uses, tvars)
		msSig := b.canonicalModuleSelfSignature(d.ModuleSelf, ns, uses, tvars)
		tparams := b.typeParamInfos(d.TypeParams, ns, uses, tvars)
		b.mergeClass(fullName, kind, super, layer, order, sourcePath, typeSpan, diagPath, src, tpSig, msSig, tparams, ns, uses)
		// Member types and references.
		if d.Super != nil && collectRefs {
			collectSuperRef := true
			if layer == "inline" {
				if inlineDecl == nil {
					collectSuperRef = false
				} else {
					collectSuperRef = rbsSpanInAnnotations(d.Super.Span, inlineDecl.AnnotationSpans)
				}
			}
			if collectSuperRef {
				b.collectTypeRefs(d.Super, diagPath, layer, ns, tvars, uses)
			}
		}
		for _, tp := range d.TypeParams {
			if collectRefs {
				b.collectTypeRefs(tp.Upper, diagPath, layer, ns, tvars, uses)
				b.collectTypeRefs(tp.Lower, diagPath, layer, ns, tvars, uses)
				b.collectTypeRefs(tp.Default, diagPath, layer, ns, tvars, uses)
			}
		}
		for _, ms := range d.ModuleSelf {
			if collectRefs {
				b.collectTypeRefs(ms, diagPath, layer, ns, tvars, uses)
			}
		}
		members := append([]*rbssyntax.Member(nil), d.Members...)
		sort.SliceStable(members, func(i, j int) bool {
			if members[i].Span.Start != members[j].Span.Start {
				return members[i].Span.Start < members[j].Span.Start
			}
			if members[i].Name != members[j].Name {
				return members[i].Name < members[j].Name
			}
			return string(members[i].Kind) < string(members[j].Kind)
		})
		for _, m := range members {
			if m == nil {
				continue
			}
			if err := b.ctx.Err(); err != nil {
				b.cancelErr = err
				break
			}
			if b.cancelErr != nil {
				break
			}
			mspan := m.Span
			if rbsSpanOverlapsErrors(mspan, b.errorSpans) {
				continue
			}
			if !b.consumeDeclaration() {
				break
			}
			switch m.Kind {
			case rbssyntax.MemberMethod:
				overrideInherit := m.Override && len(m.MethodTypes) == 0
				if layer == "inline" && m.Unannotated && !m.Override {
					// Unannotated inline fallback members are represented by the
					// lower-precedence syntactic Ruby layer; do not let them
					// override project RBS signatures.
					continue
				}
				kindName := "instance-method"
				if m.MethodKind == "singleton" {
					kindName = "singleton-method"
				} else if m.MethodKind == "module_function" {
					kindName = "module-function"
				}
				convertMethod := func(mt *rbssyntax.MethodType) rbstypes.Method {
					names := copyBoolMap(tvars)
					for _, tp := range mt.TypeParams {
						if tp.Name != "" {
							names[tp.Name] = true
						}
					}
					return bindMethodTypeVariables(b.methodFromRBS(mt, ns, uses, names), names)
				}
				var sig rbstypes.Method
				if len(m.MethodTypes) > 0 {
					sig = convertMethod(m.MethodTypes[0])
					if len(m.MethodTypes) > 1 {
						same := true
						first := b.canonicalMethodKey(sig)
						for _, mt := range m.MethodTypes[1:] {
							if b.canonicalMethodKey(convertMethod(mt)) != first {
								same = false
								break
							}
						}
						if !same {
							// Ambiguous/overloaded signatures are conservative unknown.
							sig = rbstypes.Method{UntypedArgs: true, Return: rbstypes.UnknownType()}
						}
					}
				} else {
					sig = rbstypes.Method{UntypedArgs: true, Return: rbstypes.UnknownType()}
				}
				if collectRefs {
					mTvars := copyBoolMap(tvars)
					if len(m.MethodTypes) > 0 {
						for _, mt := range m.MethodTypes {
							for _, tp := range mt.TypeParams {
								mTvars[tp.Name] = true
							}
						}
						for _, mt := range m.MethodTypes {
							b.collectMethodRefs(mt, diagPath, layer, ns, mTvars, uses)
						}
					}
				}
				b.mergeMethodFull(fullName, m.Name, kindName, sig, sourcePath, layer, order, mspan, diagPath, src, m.OverloadInherit, overrideInherit)
				if kindName == "module-function" {
					b.mergeMethodFull(fullName, m.Name, "singleton-method", sig, sourcePath, layer, order, mspan, diagPath, src, m.OverloadInherit, overrideInherit)
				}
			case rbssyntax.MemberAttribute:
				if layer == "inline" && m.Type == nil {
					continue
				}
				elemType := rbstypes.UnknownType()
				if m.Type != nil {
					elemType = bindTypeVariables(b.typeFromRBS(m.Type, ns, uses, tvars), tvars)
					if collectRefs {
						b.collectTypeRefs(m.Type, diagPath, layer, ns, tvars, uses)
					}
				}
				attrKind := "instance-method"
				if m.SingletonAttr {
					attrKind = "singleton-method"
				}
				if m.AttrKind == "attr_reader" || m.AttrKind == "attr_accessor" {
					b.mergeMethod(fullName, m.Name, attrKind, rbstypes.Method{Params: nil, Return: elemType}, sourcePath, layer, order, mspan, diagPath, src)
				}
				if m.AttrKind == "attr_writer" || m.AttrKind == "attr_accessor" {
					b.mergeMethod(fullName, m.Name+"=", attrKind, rbstypes.Method{Params: []rbstypes.Param{{Kind: "req", Type: elemType}}, Return: elemType}, sourcePath, layer, order, mspan, diagPath, src)
				}
			case rbssyntax.MemberConstant:
				if layer == "inline" && m.Type == nil {
					// Unannotated Ruby constants are provided by the syntactic
					// Ruby fallback layer as untyped declarations.
					continue
				}
				if collectRefs && m.Type != nil {
					b.collectTypeRefs(m.Type, diagPath, layer, ns, tvars, uses)
				}
				t := rbstypes.UnknownType()
				if m.Type != nil {
					t = bindTypeVariables(b.typeFromRBS(m.Type, ns, uses, tvars), tvars)
				}
				id := fullName + "::" + m.Name
				b.mergeOwnerConstant(fullName, m.Name, id, t, layer, order, diagPath, mspan, src)
			case rbssyntax.MemberIvar, rbssyntax.MemberCvar:
				if m.Type != nil {
					if collectRefs {
						b.collectTypeRefs(m.Type, diagPath, layer, ns, tvars, uses)
					}
					name := m.Name
					if m.IvarName != "" {
						name = m.IvarName
					}
					typ := bindTypeVariables(b.typeFromRBS(m.Type, ns, uses, tvars), tvars)
					b.mergeIvar(fullName, name, m.SingletonAttr, typ, layer, order, diagPath, mspan, src)
				}
			case rbssyntax.MemberMixin:
				if m.Type != nil {
					if collectRefs {
						if layer == "inline" {
							// Annotated/embedded RBS mixin targets are checked for
							// unknown-name; runtime Ruby mixin constants are unknown.
							embeddedOrAnnotated := inlineDecl != nil && rbsSpanInAnnotations(m.Type.Span, inlineDecl.AnnotationSpans)
							if embeddedOrAnnotated {
								b.collectTypeRefs(m.Type, diagPath, layer, ns, tvars, uses)
							} else {
								for _, a := range m.Type.Args {
									b.collectTypeRefs(a, diagPath, layer, ns, tvars, uses)
								}
							}
						} else {
							b.collectTypeRefs(m.Type, diagPath, layer, ns, tvars, uses)
						}
					}
					target := m.MixinTarget
					if target == "" && m.Type != nil {
						target = typeClassName(m.Type)
					}
					if target != "" && m.Type != nil && m.Type.Absolute && !strings.HasPrefix(target, "::") {
						target = "::" + target
					}
					if target != "" {
						b.addMixin(fullName, m.MixinKind, target, layer, order, sourcePath, typeSpan, diagPath, src, ns, uses)
					}
				}
			case rbssyntax.MemberAlias:
				// Resolve method aliases in a deterministic second pass after
				// all declarations/members have been merged.
				newName := strings.TrimPrefix(m.Name, "self.")
				targetName := strings.TrimPrefix(m.Target, "self.")
				kindName := "instance-method"
				if strings.HasPrefix(m.Name, "self.") || strings.HasPrefix(m.Target, "self.") {
					kindName = "singleton-method"
				}
				b.aliasDecls = append(b.aliasDecls, memberAliasDecl{
					owner: fullName, name: newName, target: targetName, kind: kindName,
					layer: layer, order: order, span: mspan, diagPath: diagPath, sourcePath: sourcePath,
				})
			}
		}
		for _, nested := range d.Nested {
			if b.cancelErr != nil || b.declCapHit {
				break
			}
			b.addDeclaration(nested, diagPath, sourcePath, layer, order, collectRefs, uses, src, fullName, singleton, nested.Span, inlineDecl, depth+1)
		}
	case rbssyntax.DeclTypeAlias:
		tvars := map[string]bool{}
		params := make([]string, 0, len(d.TypeParams))
		variances := make([]string, 0, len(d.TypeParams))
		for _, tp := range d.TypeParams {
			if tp.Name != "" {
				tvars[tp.Name] = true
				params = append(params, tp.Name)
				v := tp.Variance
				if tp.Unchecked {
					v = "unchecked"
				} else if v != "in" && v != "out" {
					v = ""
				}
				variances = append(variances, v)
			}
		}
		if collectRefs {
			for _, tp := range d.TypeParams {
				b.collectTypeRefs(tp.Upper, diagPath, layer, parent, tvars, uses)
				b.collectTypeRefs(tp.Lower, diagPath, layer, parent, tvars, uses)
				b.collectTypeRefs(tp.Default, diagPath, layer, parent, tvars, uses)
			}
			b.collectTypeRefs(d.Type, diagPath, layer, parent, tvars, uses)
		}
		aliasTVars := make(map[string]bool, len(params))
		for _, p := range params {
			aliasTVars[p] = true
		}
		t := b.typeFromRBS(d.Type, parent, uses, aliasTVars)
		if len(aliasTVars) > 0 {
			t = bindTypeVariables(t, aliasTVars)
		}
		aliasTypeParams := b.typeParamInfos(d.TypeParams, parent, uses, aliasTVars)
		if b.mergeTypeAlias(fullName, t, layer, order, diagPath, span, src, params, variances, aliasTypeParams) {
			meta := b.env.aliasMeta[fullName]
			meta.typeAliasNS = fullName
			meta.typeAliasUses = uses
			meta.typeParamInfos = aliasTypeParams
			b.env.aliasMeta[fullName] = meta
		}
	case rbssyntax.DeclConstant:
		if collectRefs {
			b.collectTypeRefs(d.Type, diagPath, layer, parent, map[string]bool{}, uses)
		}
		id := fullName
		if parent != "" && !strings.Contains(fullName, "::") {
			id = parent + "::" + fullName
		}
		t := b.typeFromRBS(d.Type, parent, uses, nil)
		if parent != "" {
			b.mergeOwnerConstant(parent, strings.TrimPrefix(id, parent+"::"), id, t, layer, order, diagPath, span, src)
		} else {
			b.mergeConstant(id, t, layer, order, diagPath, span, src)
		}
	case rbssyntax.DeclGlobal:
		if collectRefs {
			b.collectTypeRefs(d.Type, diagPath, layer, "", map[string]bool{}, uses)
		}
		if id := "global:" + d.Name; id != "" {
			b.mergeConstant(id, b.typeFromRBS(d.Type, "", uses, nil), layer, order, diagPath, span, src)
		}
	case rbssyntax.DeclClassAlias, rbssyntax.DeclModuleAlias:
		if collectRefs && d.AliasTarget != "" {
			aliasSpan := d.AliasSpan
			if aliasSpan.End <= aliasSpan.Start {
				aliasSpan = span
			}
			targetName := d.AliasTarget
			targetAbs := strings.HasPrefix(targetName, "::")
			targetName = strings.TrimPrefix(targetName, "::")
			b.collectTypeRefs(&rbssyntax.Type{Kind: rbssyntax.TypeClass, Name: targetName, Absolute: targetAbs, Span: aliasSpan}, diagPath, layer, fullName, map[string]bool{}, uses)
		}
		canonTarget := b.canonicalClassStoreName(b.canonicalTypeReferenceName(d.AliasTarget, fullName, uses))
		if b.mergeTypeAlias(fullName, rbstypes.Type{Kind: rbstypes.Class, Name: canonTarget}, layer, order, diagPath, span, src, nil, nil, nil) {
			meta := b.env.aliasMeta[fullName]
			meta.classAliasTarget = d.AliasTarget
			meta.classAliasNS = fullName
			meta.classAliasUses = uses
			b.env.aliasMeta[fullName] = meta
		}
	}
}

func (b *builder) canonicalTypeParamsSignature(params []rbssyntax.TypeParam, ns string, uses useSet, tvars map[string]bool) string {
	if len(params) == 0 {
		return ""
	}
	parts := make([]string, 0, len(params))
	varMap := map[string]int{}
	for _, tp := range params {
		var sb strings.Builder
		if tp.Unchecked {
			sb.WriteString("unchecked ")
		}
		sb.WriteString(tp.Variance)
		sb.WriteByte(' ')
		sb.WriteString(b.canonicalTypeKey(rbstypes.VariableType(tp.Name), varMap, map[string]bool{}, 0))
		if tp.Upper != nil {
			up := b.typeFromRBS(tp.Upper, ns, uses, tvars)
			sb.WriteString(" < ")
			sb.WriteString(b.canonicalTypeKey(up, varMap, map[string]bool{}, 0))
		}
		if tp.Lower != nil {
			lo := b.typeFromRBS(tp.Lower, ns, uses, tvars)
			sb.WriteString(" > ")
			sb.WriteString(b.canonicalTypeKey(lo, varMap, map[string]bool{}, 0))
		}
		if tp.Default != nil {
			def := b.typeFromRBS(tp.Default, ns, uses, tvars)
			sb.WriteString(" = ")
			sb.WriteString(b.canonicalTypeKey(def, varMap, map[string]bool{}, 0))
		}
		parts = append(parts, sb.String())
	}
	return strings.Join(parts, ", ")
}

func (b *builder) typeParamInfos(params []rbssyntax.TypeParam, ns string, uses useSet, tvars map[string]bool) []rbstypes.TypeParamInfo {
	if len(params) == 0 {
		return nil
	}
	out := make([]rbstypes.TypeParamInfo, 0, len(params))
	for _, tp := range params {
		v := tp.Variance
		if tp.Unchecked {
			v = "unchecked"
		} else if v != "in" && v != "out" {
			v = ""
		}
		info := rbstypes.TypeParamInfo{Name: tp.Name, Variance: v}
		if tp.Upper != nil {
			t := b.typeFromRBS(tp.Upper, ns, uses, tvars)
			info.Upper = &t
		}
		if tp.Lower != nil {
			t := b.typeFromRBS(tp.Lower, ns, uses, tvars)
			info.Lower = &t
		}
		if tp.Default != nil {
			t := b.typeFromRBS(tp.Default, ns, uses, tvars)
			info.Default = &t
		}
		out = append(out, info)
	}
	return out
}

func (b *builder) canonicalModuleSelfSignature(ms []*rbssyntax.Type, ns string, uses useSet, tvars map[string]bool) string {
	if len(ms) == 0 {
		return ""
	}
	parts := make([]string, 0, len(ms))
	varMap := map[string]int{}
	for _, t := range ms {
		typ := b.typeFromRBS(t, ns, uses, tvars)
		parts = append(parts, b.canonicalTypeKey(typ, varMap, map[string]bool{}, 0))
	}
	return strings.Join(parts, ", ")
}

func (b *builder) collectMethodRefs(mt *rbssyntax.MethodType, path, layer, ns string, tvars map[string]bool, uses useSet) {
	if mt == nil {
		return
	}
	localVars := copyBoolMap(tvars)
	for _, tp := range mt.TypeParams {
		if tp.Name != "" {
			localVars[tp.Name] = true
		}
	}
	for _, tp := range mt.TypeParams {
		b.collectTypeRefs(tp.Upper, path, layer, ns, localVars, uses)
		b.collectTypeRefs(tp.Lower, path, layer, ns, localVars, uses)
		b.collectTypeRefs(tp.Default, path, layer, ns, localVars, uses)
	}
	b.collectTypeRefs(mt.SelfBinding, path, layer, ns, localVars, uses)
	for _, p := range mt.Params {
		b.collectTypeRefs(p.Type, path, layer, ns, localVars, uses)
	}
	b.collectTypeRefs(mt.Return, path, layer, ns, localVars, uses)
	if mt.Block != nil {
		b.collectTypeRefs(mt.Block.SelfBinding, path, layer, ns, localVars, uses)
		for _, p := range mt.Block.Params {
			b.collectTypeRefs(p.Type, path, layer, ns, localVars, uses)
		}
		b.collectTypeRefs(mt.Block.Return, path, layer, ns, localVars, uses)
	}
}

func (b *builder) collectTypeRefs(t *rbssyntax.Type, path, layer, ns string, tvars map[string]bool, uses useSet) {
	if t == nil {
		return
	}
	switch t.Kind {
	case rbssyntax.TypeClass, rbssyntax.TypeInterface, rbssyntax.TypeAlias:
		if t.Name != "" {
			name := t.Name
			if t.Absolute && !strings.HasPrefix(name, "::") {
				name = "::" + name
			}
			b.refs = append(b.refs, typeRef{Path: path, Span: t.Span, Name: name, Layer: layer, Namespace: ns, TypeVars: copyBoolMap(tvars), Uses: uses, ArgCount: len(t.Args)})
		}
		for _, a := range t.Args {
			b.collectTypeRefs(a, path, layer, ns, tvars, uses)
		}
	case rbssyntax.TypeVariable:
		if t.Name != "" && !tvars[t.Name] {
			b.refs = append(b.refs, typeRef{Path: path, Span: t.Span, Name: t.Name, Layer: layer, Namespace: ns, TypeVars: copyBoolMap(tvars), Uses: uses})
		}
	case rbssyntax.TypeSingleton:
		if t.Name != "" {
			name := t.Name
			if t.Absolute && !strings.HasPrefix(name, "::") {
				name = "::" + name
			}
			b.refs = append(b.refs, typeRef{Path: path, Span: t.Span, Name: name, Layer: layer, Namespace: ns, TypeVars: copyBoolMap(tvars), Uses: uses, ArgCount: len(t.Args)})
		}
		for _, a := range t.Args {
			b.collectTypeRefs(a, path, layer, ns, tvars, uses)
		}
	case rbssyntax.TypeUnion, rbssyntax.TypeIntersection:
		b.collectTypeRefs(t.Left, path, layer, ns, tvars, uses)
		b.collectTypeRefs(t.Right, path, layer, ns, tvars, uses)
	case rbssyntax.TypeOptional:
		b.collectTypeRefs(t.Inner, path, layer, ns, tvars, uses)
	case rbssyntax.TypeTuple:
		for _, e := range t.Elements {
			b.collectTypeRefs(e, path, layer, ns, tvars, uses)
		}
	case rbssyntax.TypeRecord:
		for _, f := range t.Fields {
			b.collectTypeRefs(f.Type, path, layer, ns, tvars, uses)
		}
	case rbssyntax.TypeProc:
		if t.Proc != nil {
			b.collectMethodRefs(t.Proc, path, layer, ns, tvars, uses)
		}
	}
}

func rbsErrorSpans(res *rbsparser.Result) []rbssyntax.Span {
	if res == nil {
		return nil
	}
	var spans []rbssyntax.Span
	if res.Program != nil && res.Program.Root != nil {
		var walk func(*rbssyntax.Node)
		walk = func(n *rbssyntax.Node) {
			if n == nil {
				return
			}
			bad := n.Flags&(rbssyntax.NodeFlagError|rbssyntax.NodeFlagMissing) != 0
			if n.Token != nil && n.Token.Flags&(rbssyntax.TokenFlagError|rbssyntax.TokenFlagMissing|rbssyntax.TokenFlagSynthetic) != 0 {
				bad = true
			}
			if bad && (n.Span.Start != 0 || n.Span.End != 0) {
				spans = append(spans, n.Span)
			}
			for _, ch := range n.Children {
				walk(ch)
			}
		}
		walk(res.Program.Root)
	}
	for _, d := range res.Diagnostics {
		if d.Code == "rbs/limit-exceeded" || d.Severity != diag.SeverityError {
			continue
		}
		spans = append(spans, rbssyntax.Span{Start: d.Range.StartOffset, End: d.Range.EndOffset})
	}
	return spans
}

func rbsSpanOverlapsErrors(span rbssyntax.Span, errs []rbssyntax.Span) bool {
	if len(errs) == 0 {
		return false
	}
	for _, e := range errs {
		if span.Start == span.End {
			if e.Start <= span.Start && span.Start <= e.End {
				return true
			}
			continue
		}
		if e.Start == e.End {
			if span.Start <= e.Start && e.Start <= span.End {
				return true
			}
			continue
		}
		if span.Start < e.End && e.Start < span.End {
			return true
		}
	}
	return false
}

func declarationFullName(d *rbssyntax.Declaration, parent string) string {
	if d == nil {
		return ""
	}
	raw := strings.TrimSpace(d.Name)
	if raw == "" {
		return ""
	}
	absolute := strings.HasPrefix(raw, "::")
	name := strings.TrimPrefix(raw, "::")
	if name == "" {
		return ""
	}
	if parent != "" && !absolute && !strings.HasPrefix(name, parent+"::") && !strings.Contains(name, "::") {
		return parent + "::" + name
	}
	return name
}

func (b *builder) declarationInError(d *rbssyntax.Declaration, span rbssyntax.Span, errs []rbssyntax.Span) bool {
	if len(errs) == 0 || d == nil {
		return false
	}
	switch d.Kind {
	case rbssyntax.DeclClass, rbssyntax.DeclModule, rbssyntax.DeclInterface:
		if rbsSpanOverlapsErrors(d.NameSpan, errs) {
			return true
		}
		if d.Super != nil && rbsSpanOverlapsErrors(d.Super.Span, errs) {
			return true
		}
		for _, tp := range d.TypeParams {
			if rbsSpanOverlapsErrors(tp.Span, errs) {
				return true
			}
		}
		return false
	default:
		return rbsSpanOverlapsErrors(d.NameSpan, errs) || rbsSpanOverlapsErrors(span, errs)
	}
}

func (b *builder) preindexDeclaration(d *rbssyntax.Declaration, parent string, errs []rbssyntax.Span) {
	if d == nil {
		return
	}
	if err := b.ctx.Err(); err != nil {
		if b.cancelErr == nil {
			b.cancelErr = err
		}
		return
	}
	if b.cancelErr != nil {
		return
	}
	full := declarationFullName(d, parent)
	span := d.Span
	if b.declarationInError(d, span, errs) {
		// Still index valid nested declarations of a container whose members
		// may be outside error regions.
		if d.Kind == rbssyntax.DeclClass || d.Kind == rbssyntax.DeclModule || d.Kind == rbssyntax.DeclInterface {
			for _, nested := range d.Nested {
				b.preindexDeclaration(nested, full, errs)
			}
		}
		return
	}
	switch d.Kind {
	case rbssyntax.DeclClass, rbssyntax.DeclModule, rbssyntax.DeclInterface,
		rbssyntax.DeclTypeAlias, rbssyntax.DeclClassAlias, rbssyntax.DeclModuleAlias:
		if full != "" {
			b.declaredNames[full] = true
		}
	}
	for _, nested := range d.Nested {
		b.preindexDeclaration(nested, full, errs)
	}
}

func rbsSpanInAnnotations(span rbssyntax.Span, annotations []syntax.Span) bool {
	if span.End <= span.Start {
		return false
	}
	for _, a := range annotations {
		if a.Start <= span.Start && span.End <= a.End {
			return true
		}
	}
	return false
}

func (b *builder) canonicalTypeReferenceName(raw, ns string, uses useSet) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	key, ambiguous, _ := b.resolveRefName(raw, ns, uses)
	if key != "" && !ambiguous {
		return key
	}
	if !strings.HasPrefix(raw, "::") && uses.Aliases != nil {
		parts := strings.Split(raw, "::")
		if target, ok := uses.Aliases[parts[0]]; ok {
			n := strings.TrimPrefix(target, "::")
			if len(parts) > 1 {
				n += "::" + strings.Join(parts[1:], "::")
			}
			return n
		}
	}
	return strings.TrimPrefix(raw, "::")
}

func (b *builder) canonicalClassStoreName(key string) string {
	k := strings.TrimPrefix(strings.TrimSpace(key), "::")
	if k == "" {
		return ""
	}
	// Keep alias names as stored keys; alias targets are resolved after all
	// declarations are merged so file/declaration order cannot freeze a
	// stale target before a same-layer conflict invalidates the alias.
	return k
}

func (b *builder) canonicalizeRBSNames(t *rbssyntax.Type, ns string, uses useSet, tvars map[string]bool, depth int) *rbssyntax.Type {
	if t == nil || depth > 32 {
		return t
	}
	out := *t
	switch t.Kind {
	case rbssyntax.TypeClass, rbssyntax.TypeInterface, rbssyntax.TypeAlias, rbssyntax.TypeSingleton:
		if t.Kind != rbssyntax.TypeSingleton && !t.Absolute && len(t.Args) == 0 && tvars[t.Name] {
			out.Kind = rbssyntax.TypeVariable
			out.Name = t.Name
			out.Absolute = false
			return &out
		}
		raw := t.Name
		if t.Absolute && !strings.HasPrefix(raw, "::") {
			raw = "::" + raw
		}
		key := b.canonicalTypeReferenceName(raw, ns, uses)
		if t.Kind == rbssyntax.TypeClass || t.Kind == rbssyntax.TypeSingleton {
			key = b.canonicalClassStoreName(key)
		}
		out.Name = key
		out.Absolute = false
		if len(t.Args) > 0 {
			out.Args = make([]*rbssyntax.Type, len(t.Args))
			for i, a := range t.Args {
				out.Args[i] = b.canonicalizeRBSNames(a, ns, uses, tvars, depth+1)
			}
		}
		return &out
	case rbssyntax.TypeUnion, rbssyntax.TypeIntersection:
		out.Left = b.canonicalizeRBSNames(t.Left, ns, uses, tvars, depth+1)
		out.Right = b.canonicalizeRBSNames(t.Right, ns, uses, tvars, depth+1)
	case rbssyntax.TypeOptional:
		out.Inner = b.canonicalizeRBSNames(t.Inner, ns, uses, tvars, depth+1)
	case rbssyntax.TypeTuple:
		if len(t.Elements) > 0 {
			out.Elements = make([]*rbssyntax.Type, len(t.Elements))
			for i, e := range t.Elements {
				out.Elements[i] = b.canonicalizeRBSNames(e, ns, uses, tvars, depth+1)
			}
		}
	case rbssyntax.TypeRecord:
		if len(t.Fields) > 0 {
			out.Fields = make([]rbssyntax.RecordField, len(t.Fields))
			for i, f := range t.Fields {
				f.Type = b.canonicalizeRBSNames(f.Type, ns, uses, tvars, depth+1)
				out.Fields[i] = f
			}
		}
	case rbssyntax.TypeProc:
		if t.Proc != nil {
			out.Proc = b.canonicalizeMethodTypeNames(t.Proc, ns, uses, tvars, depth+1)
		}
	}
	return &out
}

func (b *builder) canonicalizeMethodTypeNames(mt *rbssyntax.MethodType, ns string, uses useSet, tvars map[string]bool, depth int) *rbssyntax.MethodType {
	if mt == nil || depth > 32 {
		return mt
	}
	localVars := copyBoolMap(tvars)
	for _, tp := range mt.TypeParams {
		if tp.Name != "" {
			localVars[tp.Name] = true
		}
	}
	p := *mt
	if len(mt.TypeParams) > 0 {
		p.TypeParams = make([]rbssyntax.TypeParam, len(mt.TypeParams))
		for i, tp := range mt.TypeParams {
			tp.Upper = b.canonicalizeRBSNames(tp.Upper, ns, uses, localVars, depth+1)
			tp.Lower = b.canonicalizeRBSNames(tp.Lower, ns, uses, localVars, depth+1)
			tp.Default = b.canonicalizeRBSNames(tp.Default, ns, uses, localVars, depth+1)
			p.TypeParams[i] = tp
		}
	}
	p.SelfBinding = b.canonicalizeRBSNames(mt.SelfBinding, ns, uses, localVars, depth+1)
	if len(mt.Params) > 0 {
		p.Params = append([]rbssyntax.Param(nil), mt.Params...)
		for i := range p.Params {
			p.Params[i].Type = b.canonicalizeRBSNames(p.Params[i].Type, ns, uses, localVars, depth+1)
		}
	}
	p.Return = b.canonicalizeRBSNames(mt.Return, ns, uses, localVars, depth+1)
	if mt.Block != nil {
		blk := *mt.Block
		blk.SelfBinding = b.canonicalizeRBSNames(mt.Block.SelfBinding, ns, uses, localVars, depth+1)
		if len(mt.Block.Params) > 0 {
			blk.Params = append([]rbssyntax.Param(nil), mt.Block.Params...)
			for i := range blk.Params {
				blk.Params[i].Type = b.canonicalizeRBSNames(blk.Params[i].Type, ns, uses, localVars, depth+1)
			}
		}
		blk.Return = b.canonicalizeRBSNames(mt.Block.Return, ns, uses, localVars, depth+1)
		p.Block = &blk
	}
	return &p
}

func (b *builder) typeFromRBS(t *rbssyntax.Type, ns string, uses useSet, tvars map[string]bool) rbstypes.Type {
	return rbstypes.FromRBS(b.canonicalizeRBSNames(t, ns, uses, tvars, 0))
}

func (b *builder) methodFromRBS(mt *rbssyntax.MethodType, ns string, uses useSet, tvars map[string]bool) rbstypes.Method {
	if mt == nil {
		return rbstypes.Method{Return: rbstypes.UnknownType(), UntypedArgs: true}
	}
	out := rbstypes.Method{UntypedArgs: mt.UntypedArgs, Return: b.typeFromRBS(mt.Return, ns, uses, tvars)}
	out.TypeParams = b.typeParamInfos(mt.TypeParams, ns, uses, tvars)
	if mt.SelfBinding != nil {
		sb := b.typeFromRBS(mt.SelfBinding, ns, uses, tvars)
		out.SelfBinding = &sb
	}
	for _, p := range mt.Params {
		kind := p.Kind
		if kind == "" {
			kind = "req"
		}
		var pt rbstypes.Type
		if p.NoType || p.Type == nil {
			pt = rbstypes.UnknownType()
		} else {
			pt = b.typeFromRBS(p.Type, ns, uses, tvars)
		}
		out.Params = append(out.Params, rbstypes.Param{Kind: kind, Name: p.Name, Keyword: p.Keyword, Type: pt})
	}
	if mt.Block != nil {
		blk := &rbstypes.Block{Optional: mt.Block.Optional, UntypedArgs: mt.Block.UntypedArgs, Return: b.typeFromRBS(mt.Block.Return, ns, uses, tvars)}
		if mt.Block.SelfBinding != nil {
			sb := b.typeFromRBS(mt.Block.SelfBinding, ns, uses, tvars)
			blk.SelfBinding = &sb
		}
		for _, p := range mt.Block.Params {
			kind := p.Kind
			if kind == "" {
				kind = "req"
			}
			var pt rbstypes.Type
			if p.NoType || p.Type == nil {
				pt = rbstypes.UnknownType()
			} else {
				pt = b.typeFromRBS(p.Type, ns, uses, tvars)
			}
			blk.Params = append(blk.Params, rbstypes.Param{Kind: kind, Name: p.Name, Keyword: p.Keyword, Type: pt})
		}
		out.Block = blk
	}
	return out
}

func bindTypeVariables(t rbstypes.Type, names map[string]bool) rbstypes.Type {
	if len(names) == 0 {
		return t
	}
	switch t.Kind {
	case rbstypes.Class, rbstypes.Interface, rbstypes.Alias:
		if len(t.Args) == 0 && names[t.Name] {
			return rbstypes.VariableType(t.Name)
		}
		out := t
		if len(t.Args) > 0 {
			out.Args = make([]rbstypes.Type, len(t.Args))
			for i, a := range t.Args {
				out.Args[i] = bindTypeVariables(a, names)
			}
		}
		return out
	}
	out := t
	if len(t.Args) > 0 {
		out.Args = make([]rbstypes.Type, len(t.Args))
		for i, a := range t.Args {
			out.Args[i] = bindTypeVariables(a, names)
		}
	}
	if t.Left != nil {
		l := bindTypeVariables(*t.Left, names)
		out.Left = &l
	}
	if t.Right != nil {
		r := bindTypeVariables(*t.Right, names)
		out.Right = &r
	}
	if t.Inner != nil {
		in := bindTypeVariables(*t.Inner, names)
		out.Inner = &in
	}
	if len(t.Elements) > 0 {
		out.Elements = make([]rbstypes.Type, len(t.Elements))
		for i, e := range t.Elements {
			out.Elements[i] = bindTypeVariables(e, names)
		}
	}
	if len(t.Fields) > 0 {
		out.Fields = make([]rbstypes.RecordField, len(t.Fields))
		for i, f := range t.Fields {
			out.Fields[i] = rbstypes.RecordField{Name: f.Name, Optional: f.Optional, Type: bindTypeVariables(f.Type, names)}
		}
	}
	if t.Proc != nil {
		p := *t.Proc
		p.TypeParams = bindTypeParamInfos(t.Proc.TypeParams, names)
		p.SelfBinding = bindTypePtr(t.Proc.SelfBinding, names)
		if len(t.Proc.Params) > 0 {
			p.Params = make([]rbstypes.Param, len(t.Proc.Params))
			for i, prm := range t.Proc.Params {
				prm.Type = bindTypeVariables(prm.Type, names)
				p.Params[i] = prm
			}
		}
		p.Return = bindTypeVariables(t.Proc.Return, names)
		if t.Proc.Block != nil {
			blk := *t.Proc.Block
			blk.SelfBinding = bindTypePtr(t.Proc.Block.SelfBinding, names)
			if len(t.Proc.Block.Params) > 0 {
				blk.Params = make([]rbstypes.Param, len(t.Proc.Block.Params))
				for i, prm := range t.Proc.Block.Params {
					prm.Type = bindTypeVariables(prm.Type, names)
					blk.Params[i] = prm
				}
			}
			blk.Return = bindTypeVariables(t.Proc.Block.Return, names)
			p.Block = &blk
		}
		out.Proc = &p
	}
	return out
}

func bindTypeParamInfos(in []rbstypes.TypeParamInfo, names map[string]bool) []rbstypes.TypeParamInfo {
	if len(in) == 0 {
		return nil
	}
	out := make([]rbstypes.TypeParamInfo, len(in))
	for i, tp := range in {
		cp := tp
		cp.Upper = bindTypePtr(tp.Upper, names)
		cp.Lower = bindTypePtr(tp.Lower, names)
		cp.Default = bindTypePtr(tp.Default, names)
		out[i] = cp
	}
	return out
}

func bindTypePtr(t *rbstypes.Type, names map[string]bool) *rbstypes.Type {
	if t == nil {
		return nil
	}
	cp := bindTypeVariables(*t, names)
	return &cp
}

func bindMethodTypeVariables(m rbstypes.Method, names map[string]bool) rbstypes.Method {
	out := m
	out.TypeParams = bindTypeParamInfos(m.TypeParams, names)
	out.SelfBinding = bindTypePtr(m.SelfBinding, names)
	out.Return = bindTypeVariables(m.Return, names)
	if len(m.Params) > 0 {
		out.Params = make([]rbstypes.Param, len(m.Params))
		for i, p := range m.Params {
			p.Type = bindTypeVariables(p.Type, names)
			out.Params[i] = p
		}
	}
	if m.Block != nil {
		b := *m.Block
		b.SelfBinding = bindTypePtr(m.Block.SelfBinding, names)
		if len(m.Block.Params) > 0 {
			b.Params = make([]rbstypes.Param, len(m.Block.Params))
			for i, p := range m.Block.Params {
				p.Type = bindTypeVariables(p.Type, names)
				b.Params[i] = p
			}
		}
		b.Return = bindTypeVariables(m.Block.Return, names)
		out.Block = &b
	}
	return out
}

func (b *builder) canonicalTypeKey(t rbstypes.Type, vars map[string]int, aliasStack map[string]bool, depth int) string {
	if depth > 32 {
		return "..."
	}
	var sb strings.Builder
	b.writeCanonicalType(&sb, t, vars, aliasStack, depth)
	return sb.String()
}

func (b *builder) writeCanonicalType(sb *strings.Builder, t rbstypes.Type, vars map[string]int, aliasStack map[string]bool, depth int) {
	if depth > 32 {
		sb.WriteString("...")
		return
	}
	switch t.Kind {
	case rbstypes.Unknown:
		sb.WriteString("untyped")
	case rbstypes.Variable:
		id, ok := vars[t.Name]
		if !ok {
			id = len(vars)
			vars[t.Name] = id
		}
		fmt.Fprintf(sb, "$%d", id)
	case rbstypes.Base:
		sb.WriteString("base:")
		sb.WriteString(t.Base)
	case rbstypes.Literal:
		sb.WriteString("lit:")
		sb.WriteString(t.LiteralKind)
		sb.WriteByte(':')
		sb.WriteString(sanitizeCanonicalLiteral(t.Value))
	case rbstypes.Class, rbstypes.Interface, rbstypes.Alias:
		name := strings.TrimPrefix(t.Name, "::")
		if (t.Kind == rbstypes.Alias || t.Kind == rbstypes.Class) && name != "" && b.env != nil {
			if !aliasStack[name] {
				if def, ok := b.env.ResolveAlias(name, t.Args); ok && def.Kind != rbstypes.Unknown {
					aliasStack[name] = true
					b.writeCanonicalType(sb, def, vars, aliasStack, depth+1)
					delete(aliasStack, name)
					return
				}
			}
		}
		if t.Kind == rbstypes.Class {
			sb.WriteString("class:")
		} else if t.Kind == rbstypes.Interface {
			sb.WriteString("iface:")
		} else {
			sb.WriteString("alias:")
		}
		sb.WriteString(name)
		if len(t.Args) > 0 {
			sb.WriteByte('[')
			for i, a := range t.Args {
				if i > 0 {
					sb.WriteByte(',')
				}
				b.writeCanonicalType(sb, a, vars, aliasStack, depth+1)
			}
			sb.WriteByte(']')
		}
	case rbstypes.Singleton:
		sb.WriteString("singleton:")
		if t.Inner != nil {
			b.writeCanonicalType(sb, *t.Inner, vars, aliasStack, depth+1)
		} else {
			sb.WriteString(t.Name)
		}
	case rbstypes.Union, rbstypes.Intersection:
		if t.Left != nil {
			b.writeCanonicalType(sb, *t.Left, vars, aliasStack, depth+1)
		}
		if t.Kind == rbstypes.Union {
			sb.WriteByte('|')
		} else {
			sb.WriteByte('&')
		}
		if t.Right != nil {
			b.writeCanonicalType(sb, *t.Right, vars, aliasStack, depth+1)
		}
	case rbstypes.Optional:
		if t.Inner != nil {
			b.writeCanonicalType(sb, *t.Inner, vars, aliasStack, depth+1)
		}
		sb.WriteByte('?')
	case rbstypes.Tuple:
		sb.WriteByte('[')
		for i, e := range t.Elements {
			if i > 0 {
				sb.WriteByte(',')
			}
			b.writeCanonicalType(sb, e, vars, aliasStack, depth+1)
		}
		sb.WriteByte(']')
	case rbstypes.Record:
		sb.WriteByte('{')
		for i, f := range t.Fields {
			if i > 0 {
				sb.WriteByte(',')
			}
			sb.WriteString(f.Name)
			if f.Optional {
				sb.WriteByte('?')
			}
			sb.WriteByte(':')
			b.writeCanonicalType(sb, f.Type, vars, aliasStack, depth+1)
		}
		sb.WriteByte('}')
	case rbstypes.Proc:
		sb.WriteString("proc:")
		if t.Proc != nil {
			b.writeCanonicalMethod(sb, *t.Proc, vars, aliasStack, depth+1)
		}
	default:
		sb.WriteString("?")
	}
}

func sanitizeCanonicalLiteral(v string) string {
	// Control-safe canonical form for comparing literal values.
	return fmt.Sprintf("%q", v)
}

func (b *builder) writeCanonicalMethod(sb *strings.Builder, m rbstypes.Method, vars map[string]int, aliasStack map[string]bool, depth int) {
	if len(m.TypeParams) > 0 {
		sb.WriteString("TP[")
		for i, tp := range m.TypeParams {
			if i > 0 {
				sb.WriteByte(',')
			}
			sb.WriteString(tp.Variance)
			sb.WriteByte(':')
			b.writeCanonicalType(sb, rbstypes.VariableType(tp.Name), vars, aliasStack, depth+1)
			if tp.Upper != nil {
				sb.WriteByte('<')
				b.writeCanonicalType(sb, *tp.Upper, vars, aliasStack, depth+1)
			}
			if tp.Lower != nil {
				sb.WriteByte('>')
				b.writeCanonicalType(sb, *tp.Lower, vars, aliasStack, depth+1)
			}
			if tp.Default != nil {
				sb.WriteByte('=')
				b.writeCanonicalType(sb, *tp.Default, vars, aliasStack, depth+1)
			}
		}
		sb.WriteByte(']')
	}
	if m.SelfBinding != nil {
		sb.WriteString("self:")
		b.writeCanonicalType(sb, *m.SelfBinding, vars, aliasStack, depth+1)
	}
	fmt.Fprintf(sb, "U%v(", m.UntypedArgs)
	for i, p := range m.Params {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(p.Kind)
		sb.WriteByte(':')
		sb.WriteString(p.Keyword)
		sb.WriteByte(':')
		b.writeCanonicalType(sb, p.Type, vars, aliasStack, depth+1)
	}
	sb.WriteString(")->")
	b.writeCanonicalType(sb, m.Return, vars, aliasStack, depth+1)
	if m.Block != nil {
		fmt.Fprintf(sb, "{B%v%v", m.Block.Optional, m.Block.UntypedArgs)
		if m.Block.SelfBinding != nil {
			sb.WriteString("self:")
			b.writeCanonicalType(sb, *m.Block.SelfBinding, vars, aliasStack, depth+1)
		}
		sb.WriteByte('(')
		for i, p := range m.Block.Params {
			if i > 0 {
				sb.WriteByte(',')
			}
			sb.WriteString(p.Kind)
			sb.WriteByte(':')
			sb.WriteString(p.Keyword)
			sb.WriteByte(':')
			b.writeCanonicalType(sb, p.Type, vars, aliasStack, depth+1)
		}
		sb.WriteString(")->")
		b.writeCanonicalType(sb, m.Block.Return, vars, aliasStack, depth+1)
		sb.WriteByte('}')
	}
}

func (b *builder) canonicalMethodKey(m rbstypes.Method) string {
	var sb strings.Builder
	b.writeCanonicalMethod(&sb, m, map[string]int{}, map[string]bool{}, 0)
	return sb.String()
}

func (b *builder) canonicalTypeKeyStandalone(t rbstypes.Type) string {
	return b.canonicalTypeKey(t, map[string]int{}, map[string]bool{}, 0)
}

func rawTypeClassName(t *rbssyntax.Type) string {
	if t == nil {
		return ""
	}
	name := strings.TrimSpace(t.Name)
	if name == "" {
		return ""
	}
	if t.Absolute && !strings.HasPrefix(name, "::") {
		return "::" + name
	}
	return strings.TrimPrefix(name, "::")
}

func typeClassName(t *rbssyntax.Type) string {
	if t == nil {
		return ""
	}
	switch t.Kind {
	case rbssyntax.TypeClass, rbssyntax.TypeInterface, rbssyntax.TypeAlias:
		return strings.TrimPrefix(t.Name, "::")
	case rbssyntax.TypeSingleton:
		return strings.TrimPrefix(t.Name, "::")
	}
	return ""
}

func classDeclarationOrder(c *ClassInfo) int {
	if c == nil {
		return 0
	}
	layer := c.declLayer
	if layer == "" {
		layer = c.Layer
	}
	return aliasOrder(layer)
}

func (b *builder) invalidateAlias(name string) {
	if b == nil || b.env == nil {
		return
	}
	if _, ok := b.env.typeAliases[name]; ok {
		b.env.typeAliases[name] = rbstypes.UnknownType()
	}
	if meta, ok := b.env.aliasMeta[name]; ok {
		meta.params = nil
		meta.variances = nil
		meta.typeParamInfos = nil
		meta.classAliasTarget = ""
		meta.classAliasNS = ""
		meta.classAliasUses = useSet{}
		b.env.aliasMeta[name] = meta
	}
}

func (b *builder) invalidateAliasRecord(name, layer, diagPath string, span rbssyntax.Span) {
	if b == nil || b.env == nil {
		return
	}
	if b.aliasLayer == nil {
		b.aliasLayer = map[string]string{}
	}
	b.aliasLayer[name] = layer
	b.env.typeAliases[name] = rbstypes.UnknownType()
	b.env.aliasMeta[name] = aliasMeta{path: diagPath, span: span, layer: layer}
}

func earlierConflictLocation(p1 string, s1 rbssyntax.Span, p2 string, s2 rbssyntax.Span) (string, rbssyntax.Span) {
	if p1 == "" {
		return p2, s2
	}
	if p2 == "" {
		return p1, s1
	}
	if p1 < p2 {
		return p1, s1
	}
	if p2 < p1 {
		return p2, s2
	}
	if s1.Start < s2.Start {
		return p1, s1
	}
	if s2.Start < s1.Start {
		return p2, s2
	}
	if s1.End <= s2.End {
		return p1, s1
	}
	return p2, s2
}

func (b *builder) removeAlias(name string) {
	if b == nil || b.env == nil {
		return
	}
	delete(b.env.typeAliases, name)
	delete(b.env.aliasMeta, name)
	if b.aliasLayer != nil {
		delete(b.aliasLayer, name)
	}
}

func (b *builder) mergeClass(name, kind, super, layer string, order int, sourcePath string, span rbssyntax.Span, diagPath string, src []byte, tpSig, msSig string, tparams []rbstypes.TypeParamInfo, superNS string, superUses useSet) *ClassInfo {
	if name == "" {
		return nil
	}
	aliasConflict := false
	if _, hasAlias := b.env.typeAliases[name]; hasAlias {
		aliasLayer := b.aliasLayer[name]
		if aliasLayer == "" {
			aliasLayer = b.env.aliasMeta[name].layer
		}
		classOrd := aliasOrder(layer)
		aliasOrd := aliasOrder(aliasLayer)
		switch {
		case classOrd > aliasOrd:
			b.removeAlias(name)
		case classOrd < aliasOrd:
			aliasConflict = true
		default:
			aliasMeta := b.env.aliasMeta[name]
			aliasPath := aliasMeta.path
			if aliasPath == "" {
				aliasPath = diagPath
			}
			aliasSpan := aliasMeta.span
			if aliasSpan.End <= aliasSpan.Start {
				aliasSpan = span
			}
			classPath := diagPath
			classSpan := span
			if existingClass, ok := b.env.classes[name]; ok && existingClass.declDiagPath != "" {
				classPath = existingClass.declDiagPath
				classSpan = existingClass.declSpan
			}
			conflictPath, conflictSpan := earlierConflictLocation(classPath, classSpan, aliasPath, aliasSpan)
			if layer != "ruby-fallback" {
				b.addDiag(conflictPath, "rbs/conflicting-declaration", "rbs", fmt.Sprintf("conflicting declaration for %s: class/module declaration vs alias", name), b.spanRange(conflictPath, conflictSpan))
			}
			b.invalidateAliasRecord(name, aliasLayer, aliasPath, aliasSpan)
			aliasConflict = true
		}
	}
	newCand := superCandidate{raw: super, ns: superNS, uses: superUses, layer: layer, span: span, diagPath: diagPath}
	c, exists := b.env.classes[name]
	if !exists {
		c = &ClassInfo{
			Name: name, Kind: kind, Super: super,
			Methods: map[string]*Method{}, InstVars: map[string]rbstypes.Type{}, SingletonVars: map[string]rbstypes.Type{}, Constants: map[string]rbstypes.Type{},
			SourcePath: sourcePath, Layer: layer, Order: order, Declared: true,
			declSeen: true, declLayer: layer, typeParamsSig: tpSig, moduleSelfSig: msSig,
			typeParams:     cloneTypeParamInfos(tparams),
			superNamespace: superNS, superUses: superUses, conflicted: aliasConflict,
			declDiagPath: diagPath, declSpan: span,
		}
		if super != "" {
			c.superCandidates = []superCandidate{newCand}
		}
		b.env.classes[name] = c

		return c
	}
	if aliasConflict {
		c.conflicted = true
	}
	diagRange := b.spanRange(diagPath, span)
	if !c.declSeen {
		c.declSeen = true
		c.declLayer = layer
		c.declDiagPath = diagPath
		c.declSpan = span
		if c.Layer == "" || aliasOrder(layer) >= aliasOrder(c.Layer) {
			c.Kind = kind
			c.Layer = layer
			c.Order = order
			if sourcePath != "" {
				c.SourcePath = sourcePath
			}
			if super != "" {
				c.Super = super
				c.superNamespace = superNS
				c.superUses = superUses
				c.superCandidates = []superCandidate{newCand}
			}
			c.superAmbiguous = false
			c.typeParamsSig = tpSig
			c.moduleSelfSig = msSig
			c.typeParams = cloneTypeParamInfos(tparams)
		}
		return c
	}
	if c.declLayer == layer {
		// Same-layer reopenings aggregate; incompatible declarations diagnose
		// and invalidate the conflicted entity conservatively.
		if layer != "ruby-fallback" {
			if c.Kind != kind {
				b.addDiag(diagPath, "rbs/conflicting-declaration", "rbs", fmt.Sprintf("conflicting declaration kind for %s: %s vs %s", name, c.Kind, kind), diagRange)
				c.conflicted = true
			}
			if c.typeParamsSig != tpSig {
				b.addDiag(diagPath, "rbs/conflicting-declaration", "rbs", fmt.Sprintf("conflicting type parameters for %s: [%s] vs [%s]", name, c.typeParamsSig, tpSig), diagRange)
				c.conflicted = true
			}
			if msSig != "" {
				if c.moduleSelfSig == "" {
					c.moduleSelfSig = msSig
				} else if c.moduleSelfSig != msSig {
					b.addDiag(diagPath, "rbs/conflicting-declaration", "rbs", fmt.Sprintf("conflicting module self type for %s: %s vs %s", name, c.moduleSelfSig, msSig), diagRange)
					c.conflicted = true
				}
			}
		}
		if super != "" {
			c.superCandidates = append(c.superCandidates, newCand)
			if c.Super == "" && !c.superAmbiguous {
				c.Super = super
				c.superNamespace = superNS
				c.superUses = superUses
			}
		}
		return c
	}
	// Cross-layer declarations: higher precedence layers override bundled
	// layers silently; lower precedence layers never overwrite metadata.
	// Reopenings that omit superclass/type parameters/module-self preserve
	// the existing metadata rather than erasing it.
	if aliasOrder(layer) > aliasOrder(c.declLayer) {
		c.declLayer = layer
		c.Layer = layer
		c.Order = order
		if sourcePath != "" {
			c.SourcePath = sourcePath
		}
		c.Kind = kind
		if super != "" {
			c.Super = super
			c.superAmbiguous = false
			c.superNamespace = superNS
			c.superUses = superUses
			c.superCandidates = []superCandidate{newCand}
		}
		if tpSig != "" {
			c.typeParamsSig = tpSig
			c.typeParams = cloneTypeParamInfos(tparams)
		}
		if msSig != "" {
			c.moduleSelfSig = msSig
		}
	}
	return c
}

func (b *builder) ensureClass(name, kind, layer string, order int, sourcePath string, span rbssyntax.Span, diagPath string, src []byte) *ClassInfo {
	if name == "" {
		return nil
	}
	if c, ok := b.env.classes[name]; ok {
		return c
	}
	c := &ClassInfo{
		Name: name, Kind: kind,
		Methods: map[string]*Method{}, InstVars: map[string]rbstypes.Type{}, SingletonVars: map[string]rbstypes.Type{}, Constants: map[string]rbstypes.Type{},
		SourcePath: sourcePath, Layer: layer, Order: order, Declared: true,
	}
	b.env.classes[name] = c

	return c
}

func (b *builder) addMixin(owner, kind, target, layer string, order int, sourcePath string, span rbssyntax.Span, diagPath string, src []byte, namespace string, uses useSet) {
	if owner == "" || target == "" {
		return
	}
	b.mixinRefs = append(b.mixinRefs, mixinRef{
		owner: owner, kind: kind, target: target, namespace: namespace, uses: uses,
		layer: layer, order: order, span: span, diagPath: diagPath, sourcePath: sourcePath,
	})
}

func (b *builder) mergeMethod(owner, name, kind string, sig rbstypes.Method, sourcePath, layer string, order int, span rbssyntax.Span, diagPath string, src []byte) {
	b.mergeMethodFull(owner, name, kind, sig, sourcePath, layer, order, span, diagPath, src, false, false)
}

func (b *builder) mergeMethodFull(owner, name, kind string, sig rbstypes.Method, sourcePath, layer string, order int, span rbssyntax.Span, diagPath string, src []byte, inheritOverloads bool, overrideInherit bool) {
	if owner == "" || name == "" {
		return
	}
	c := b.ensureClass(owner, "class", layer, order, sourcePath, span, diagPath, src)
	if c == nil {
		return
	}
	key := kind + "|" + name
	if existing := c.Methods[key]; existing != nil {
		sameLayer := existing.Layer == layer
		sameSig := b.canonicalMethodKey(existing.Sig) == b.canonicalMethodKey(sig)
		if sameLayer {
			if sameSig {
				if inheritOverloads {
					existing.InheritOverloads = true
				}
				if overrideInherit {
					existing.OverrideInherit = true
				}
				return
			}
			// Syntactic ruby fallback duplicates are untyped/no diagnostic.
			if layer == "ruby-fallback" && (existing.Unityped || sig.UntypedArgs) {
				return
			}
			b.addDiag(diagPath, "rbs/conflicting-declaration", "rbs",
				fmt.Sprintf("conflicting signature for %s %s (%s vs %s)", owner, name, rbstypes.FormatMethod(existing.Sig), rbstypes.FormatMethod(sig)),
				b.spanRange(diagPath, span))
			existing.Sig = rbstypes.Method{UntypedArgs: true, Return: rbstypes.UnknownType()}
			existing.Unityped = true
			existing.InheritOverloads = false
			existing.OverrideInherit = false
			return
		}
		if aliasOrder(layer) < aliasOrder(existing.Layer) {
			return
		}
		if aliasOrder(layer) == aliasOrder(existing.Layer) && order < existing.Order {
			return
		}
	}
	m := &Method{Owner: owner, Name: name, Kind: kind, Sig: sig, SourcePath: sourcePath, Span: span, Layer: layer, Order: order, InheritOverloads: inheritOverloads, OverrideInherit: overrideInherit}
	if strings.HasPrefix(layer, "ruby") || layer == "inline" && sig.UntypedArgs {
		m.Unityped = true
	}
	c.Methods[key] = m
}

func aliasMetaTypeParamInfos(meta aliasMeta) []rbstypes.TypeParamInfo {
	if len(meta.typeParamInfos) > 0 {
		return meta.typeParamInfos
	}
	if len(meta.params) == 0 {
		return nil
	}
	out := make([]rbstypes.TypeParamInfo, 0, len(meta.params))
	for i, p := range meta.params {
		v := ""
		if i < len(meta.variances) {
			v = meta.variances[i]
		}
		out = append(out, rbstypes.TypeParamInfo{Name: p, Variance: v})
	}
	return out
}

func (b *builder) canonicalTypeAliasKey(body rbstypes.Type, infos []rbstypes.TypeParamInfo) string {
	vars := map[string]int{}
	aliasStack := map[string]bool{}
	for _, tp := range infos {
		if _, ok := vars[tp.Name]; !ok && tp.Name != "" {
			vars[tp.Name] = len(vars)
		}
	}
	var sb strings.Builder
	for i, tp := range infos {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(tp.Variance)
		sb.WriteByte(':')
		b.writeCanonicalType(&sb, rbstypes.VariableType(tp.Name), vars, aliasStack, 0)
		if tp.Upper != nil {
			sb.WriteByte('<')
			b.writeCanonicalType(&sb, *tp.Upper, vars, aliasStack, 0)
		}
		if tp.Lower != nil {
			sb.WriteByte('>')
			b.writeCanonicalType(&sb, *tp.Lower, vars, aliasStack, 0)
		}
		if tp.Default != nil {
			sb.WriteByte('=')
			b.writeCanonicalType(&sb, *tp.Default, vars, aliasStack, 0)
		}
	}
	sb.WriteByte('|')
	b.writeCanonicalType(&sb, body, vars, aliasStack, 0)
	return sb.String()
}

func (b *builder) mergeTypeAlias(name string, t rbstypes.Type, layer string, order int, diagPath string, span rbssyntax.Span, src []byte, params []string, variances []string, typeParams []rbstypes.TypeParamInfo) bool {
	if name == "" {
		return false
	}
	if c, hasClass := b.env.classes[name]; hasClass {
		classOrd := classDeclarationOrder(c)
		aliasOrd := aliasOrder(layer)
		switch {
		case aliasOrd > classOrd:
			c.conflicted = true
		case aliasOrd < classOrd:
			return false
		default:
			classPath := c.declDiagPath
			classSpan := c.declSpan
			if classPath == "" {
				classPath = diagPath
				classSpan = span
			}
			conflictPath, conflictSpan := earlierConflictLocation(classPath, classSpan, diagPath, span)
			if layer != "ruby-fallback" {
				b.addDiag(conflictPath, "rbs/conflicting-declaration", "rbs", fmt.Sprintf("conflicting declaration for %s: class/module declaration vs alias", name), b.spanRange(conflictPath, conflictSpan))
			}
			c.conflicted = true
			b.invalidateAliasRecord(name, layer, diagPath, span)
			return false
		}
	}
	if old, ok := b.env.typeAliases[name]; ok {
		if oldLayer := b.aliasLayer[name]; oldLayer == layer {
			oldMeta := b.env.aliasMeta[name]
			oldKey := b.canonicalTypeAliasKey(old, aliasMetaTypeParamInfos(oldMeta))
			newKey := b.canonicalTypeAliasKey(t, typeParams)
			if oldKey == newKey {
				b.addDiag(diagPath, "rbs/duplicate-declaration", "rbs", fmt.Sprintf("duplicate type alias %s", name), b.spanRange(diagPath, span))
			} else {
				b.addDiag(diagPath, "rbs/conflicting-declaration", "rbs", fmt.Sprintf("conflicting type alias %s", name), b.spanRange(diagPath, span))
				b.invalidateAlias(name)
			}
			return false
		}
		if oldOrder := aliasOrder(b.aliasLayer[name]); oldOrder > aliasOrder(layer) {
			return false
		}
	}
	if b.aliasLayer == nil {
		b.aliasLayer = map[string]string{}
	}
	b.env.typeAliases[name] = t
	b.aliasLayer[name] = layer
	b.env.aliasMeta[name] = aliasMeta{
		path: diagPath, span: span, layer: layer,
		params: append([]string(nil), params...), variances: append([]string(nil), variances...),
		typeParamInfos: cloneTypeParamInfos(typeParams),
	}
	return true
}

func aliasOrder(layer string) int {
	switch layer {
	case "core":
		return 0
	case "dragonruby":
		return 1
	case "project":
		return 2
	case "ruby-fallback":
		return -1
	case "inline":
		return 4
	}
	return 0
}

func (b *builder) mergeConstant(id string, t rbstypes.Type, layer string, order int, diagPath string, span rbssyntax.Span, src []byte) bool {
	if id == "" {
		return false
	}
	if old, ok := b.env.constants[id]; ok {
		if oldLayer := b.constLayer[id]; oldLayer == layer {
			if b.canonicalTypeKeyStandalone(old) == b.canonicalTypeKeyStandalone(t) {
				b.addDiag(diagPath, "rbs/duplicate-declaration", "rbs", fmt.Sprintf("duplicate constant declaration %s", id), b.spanRange(diagPath, span))
				return false
			}
			b.addDiag(diagPath, "rbs/conflicting-declaration", "rbs", fmt.Sprintf("conflicting constant declaration %s", id), b.spanRange(diagPath, span))
			b.env.constants[id] = rbstypes.UnknownType()
			if b.constLayer == nil {
				b.constLayer = map[string]string{}
			}
			b.constLayer[id] = layer
			return true
		}
		if aliasOrder(b.constLayer[id]) > aliasOrder(layer) {
			return false
		}
	}
	if b.constLayer == nil {
		b.constLayer = map[string]string{}
	}
	b.env.constants[id] = t
	b.constLayer[id] = layer
	return true
}

func (b *builder) mergeOwnerConstant(owner, name, id string, t rbstypes.Type, layer string, order int, diagPath string, span rbssyntax.Span, src []byte) bool {
	ok := b.mergeConstant(id, t, layer, order, diagPath, span, src)
	if ok && owner != "" {
		c := b.ensureClass(owner, "class", layer, order, "", span, diagPath, src)
		if c != nil {
			if c.Constants == nil {
				c.Constants = map[string]rbstypes.Type{}
			}
			if stored, exists := b.env.constants[id]; exists {
				c.Constants[name] = cloneTypeValue(stored)
			} else {
				c.Constants[name] = t
			}
		}
	}
	return ok
}

func (b *builder) mergeIvar(owner, name string, singleton bool, t rbstypes.Type, layer string, order int, diagPath string, span rbssyntax.Span, src []byte) {
	if owner == "" || name == "" {
		return
	}
	c := b.ensureClass(owner, "class", layer, order, "", span, diagPath, src)
	if c == nil {
		return
	}
	if singleton {
		if c.SingletonVars == nil {
			c.SingletonVars = map[string]rbstypes.Type{}
		}
	} else if c.InstVars == nil {
		c.InstVars = map[string]rbstypes.Type{}
	}
	vars := c.InstVars
	key := "i|" + name
	if singleton {
		vars = c.SingletonVars
		key = "s|" + name
	}
	if c.ivarLayer == nil {
		c.ivarLayer = map[string]string{}
	}
	if old, exists := vars[name]; exists {
		oldLayer := c.ivarLayer[key]
		if oldLayer == layer {
			if b.canonicalTypeKeyStandalone(old) != b.canonicalTypeKeyStandalone(t) {
				b.addDiag(diagPath, "rbs/conflicting-declaration", "rbs", fmt.Sprintf("conflicting instance variable declaration %s %s", owner, name), b.spanRange(diagPath, span))
				vars[name] = rbstypes.UnknownType()
				return
			}
			return
		}
		if aliasOrder(oldLayer) > aliasOrder(layer) {
			return
		}
	}
	vars[name] = t
	c.ivarLayer[key] = layer
}

func (b *builder) resolveOverrideMethods() error {
	names := make([]string, 0, len(b.env.classes))
	for name := range b.env.classes {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := b.ctx.Err(); err != nil {
			return err
		}
		c := b.env.classes[name]
		if c == nil {
			continue
		}
		keys := make([]string, 0, len(c.Methods))
		for key := range c.Methods {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			m := c.Methods[key]
			if m == nil || !m.OverrideInherit {
				continue
			}
			if err := b.resolveOverrideMethod(name, key, map[string]bool{}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (b *builder) resolveOverrideMethod(owner, key string, seen map[string]bool) error {
	if err := b.ctx.Err(); err != nil {
		return err
	}
	id := owner + "|" + key
	if seen[id] {
		return nil
	}
	seen[id] = true
	c := b.env.classes[owner]
	if c == nil {
		return nil
	}
	m := c.Methods[key]
	if m == nil || !m.OverrideInherit {
		return nil
	}
	parent := b.env.lookupInheritedMethod(owner, m.Name, m.Kind, map[string]bool{owner: true})
	if parent != nil && parent.OverrideInherit {
		if err := b.resolveOverrideMethod(parent.Owner, parent.Kind+"|"+parent.Name, seen); err != nil {
			return err
		}
		parent = b.env.lookupMethodRaw(parent.Owner, parent.Name, parent.Kind, map[string]bool{})
	}
	if parent != nil {
		resolved := parent
		if parent.InheritOverloads && !parent.Unityped && !parent.Sig.UntypedArgs {
			if rm := b.env.LookupMethod(parent.Owner, parent.Name, parent.Kind); rm != nil {
				resolved = rm
			}
		}
		m.Sig = cloneMethodSig(resolved.Sig)
		m.Unityped = resolved.Unityped || resolved.Sig.UntypedArgs
		m.OverrideInherit = false
		return nil
	}
	// Unresolved superclass/mixin: remain conservative unknown rather than
	// using the placeholder as a known signature.
	m.Sig = rbstypes.Method{UntypedArgs: true, Return: rbstypes.UnknownType()}
	m.Unityped = true
	m.OverrideInherit = false
	return nil
}

func (b *builder) resolveMemberAliases() error {
	if len(b.aliasDecls) == 0 {
		return nil
	}
	sort.SliceStable(b.aliasDecls, func(i, j int) bool {
		a, c := b.aliasDecls[i], b.aliasDecls[j]
		if aliasOrder(a.layer) != aliasOrder(c.layer) {
			return aliasOrder(a.layer) < aliasOrder(c.layer)
		}
		if a.diagPath != c.diagPath {
			return a.diagPath < c.diagPath
		}
		if a.span.Start != c.span.Start {
			return a.span.Start < c.span.Start
		}
		if a.owner != c.owner {
			return a.owner < c.owner
		}
		return a.name < c.name
	})
	resolved := make([]bool, len(b.aliasDecls))
	unresolvedByTarget := map[string][]int{}
	var queue []string
	var resolveOne func(i int) bool
	resolveOne = func(i int) bool {
		a := b.aliasDecls[i]
		if a.name == a.target {
			resolved[i] = true
			return true
		}
		target := b.env.LookupMethod(a.owner, a.target, a.kind)
		if target == nil {
			return false
		}
		b.mergeMethodFull(a.owner, a.name, a.kind, target.Sig, a.sourcePath, a.layer, a.order, a.span, a.diagPath, nil, false, false)
		resolved[i] = true
		queue = append(queue, a.name)
		return true
	}
	for i := range b.aliasDecls {
		if err := b.ctx.Err(); err != nil {
			return err
		}
		if !resolveOne(i) {
			unresolvedByTarget[b.aliasDecls[i].target] = append(unresolvedByTarget[b.aliasDecls[i].target], i)
		}
	}
	for len(queue) > 0 {
		if err := b.ctx.Err(); err != nil {
			return err
		}
		name := queue[0]
		queue = queue[1:]
		pending := unresolvedByTarget[name]
		delete(unresolvedByTarget, name)
		for _, i := range pending {
			if resolved[i] {
				continue
			}
			if !resolveOne(i) {
				a := b.aliasDecls[i]
				unresolvedByTarget[a.target] = append(unresolvedByTarget[a.target], i)
			}
		}
	}
	return nil
}

func (b *builder) spanRange(path string, span rbssyntax.Span) diag.Range {
	return b.rangeFor(path, nil, span)
}

func (b *builder) hasDeclaredName(name string) bool {
	n := strings.TrimPrefix(strings.TrimSpace(name), "::")
	if n == "" {
		return false
	}
	if b.declaredNames != nil && b.declaredNames[n] {
		return true
	}
	if _, ok := b.env.classes[n]; ok {
		return true
	}
	_, ok := b.env.typeAliases[n]
	return ok
}

// resolveRefName resolves a type reference through lexical enclosing
// namespaces, global scope, explicit use aliases, and wildcard use imports.
// ambiguous reports multiple wildcard matches; suppressed reports an explicit
// use alias whose target is missing (the use target diagnostic covers it).
func (b *builder) resolveRefName(name, namespace string, uses useSet) (key string, ambiguous, suppressed bool) {
	raw := strings.TrimSpace(name)
	if raw == "" {
		return "", false, false
	}
	absolute := strings.HasPrefix(raw, "::")
	n := strings.TrimPrefix(raw, "::")
	if absolute {
		if b.hasDeclaredName(n) {
			return n, false, false
		}
		return "", false, false
	}
	// Lexical namespaces from innermost to outermost.
	ns := strings.TrimPrefix(namespace, "::")
	for ns != "" {
		cand := ns + "::" + n
		if b.hasDeclaredName(cand) {
			return cand, false, false
		}
		if idx := strings.LastIndex(ns, "::"); idx >= 0 {
			ns = ns[:idx]
		} else {
			ns = ""
		}
	}
	if b.hasDeclaredName(n) {
		return n, false, false
	}
	if uses.Aliases != nil {
		parts := strings.Split(n, "::")
		if target, ok := uses.Aliases[parts[0]]; ok {
			target = strings.TrimPrefix(target, "::")
			cand := target
			if len(parts) > 1 {
				cand += "::" + strings.Join(parts[1:], "::")
			}
			if !b.hasDeclaredName(target) {
				// Missing use target (reported at the use clause); avoid a
				// duplicate unknown-name cascade at every reference.
				return "", false, true
			}
			if b.hasDeclaredName(cand) {
				return cand, false, false
			}
			return "", false, false
		}
	}
	var matches []string
	for _, prefix := range uses.Wildcards {
		prefix = strings.TrimPrefix(strings.TrimSuffix(prefix, "::*"), "::")
		if prefix == "" {
			continue
		}
		cand := prefix + "::" + n
		if b.hasDeclaredName(cand) && !containsString(matches, cand) {
			matches = append(matches, cand)
		}
	}
	if len(matches) == 1 {
		return matches[0], false, false
	}
	if len(matches) > 1 {
		sort.Strings(matches)
		return "", true, false
	}
	return "", false, false
}

var builtinGenericArity = map[string]int{
	"Array": 1, "Hash": 2, "Range": 1, "Enumerable": 1, "Enumerator": 1,
}

func typeParamArityRange(infos []rbstypes.TypeParamInfo) (int, int) {
	if len(infos) == 0 {
		return 0, 0
	}
	min := len(infos)
	for i, tp := range infos {
		if tp.Default != nil {
			min = i
			break
		}
	}
	return min, len(infos)
}

func (b *builder) genericArityRange(key string) (int, int, bool) {
	if c, ok := b.env.classes[key]; ok {
		if len(c.typeParams) > 0 {
			min, max := typeParamArityRange(c.typeParams)
			return min, max, true
		}
		short := key
		if idx := strings.LastIndex(short, "::"); idx >= 0 {
			short = short[idx+2:]
		}
		if n, ok := builtinGenericArity[short]; ok {
			return n, n, true
		}
		return 0, 0, true
	}
	if meta, ok := b.env.aliasMeta[key]; ok {
		if len(meta.typeParamInfos) > 0 {
			min, max := typeParamArityRange(meta.typeParamInfos)
			return min, max, true
		}
		n := len(meta.params)
		return n, n, true
	}
	return 0, 0, false
}

func (b *builder) checkTypeArity(ref typeRef, key string) {
	if ref.ArgCount <= 0 || key == "" {
		return
	}
	minArgs, maxArgs, ok := b.genericArityRange(key)
	if !ok {
		return
	}
	if ref.ArgCount >= minArgs && ref.ArgCount <= maxArgs {
		return
	}
	expected := fmt.Sprintf("%d", minArgs)
	if minArgs != maxArgs {
		expected = fmt.Sprintf("%d..%d", minArgs, maxArgs)
	}
	b.addDiag(ref.Path, "rbs/conflicting-declaration", "rbs",
		fmt.Sprintf("wrong number of type arguments for %s: expected %s, got %d", ref.Name, expected, ref.ArgCount),
		b.spanRange(ref.Path, ref.Span))
}

func (b *builder) resolveUseTargets() error {
	for _, ref := range b.useRefs {
		if err := b.ctx.Err(); err != nil {
			return err
		}
		if ref.Target == "" {
			continue
		}
		if b.hasDeclaredName(ref.Target) {
			continue
		}
		b.addDiag(ref.Path, "rbs/unknown-name", "rbs", fmt.Sprintf("unknown use target %q", ref.Target), b.spanRange(ref.Path, ref.Span))
		b.unresolved++
	}
	return nil
}

func (b *builder) derefClassKey(key string) string {
	cur := strings.TrimPrefix(strings.TrimSpace(key), "::")
	seen := map[string]bool{}
	for depth := 0; depth < 32 && cur != ""; depth++ {
		if c, ok := b.env.classes[cur]; ok && !c.conflicted {
			return cur
		}
		if seen[cur] {
			return ""
		}
		seen[cur] = true
		t, ok := b.env.typeAliases[cur]
		if !ok || (t.Kind != rbstypes.Class && t.Kind != rbstypes.Alias) || t.Name == "" {
			return ""
		}
		cur = strings.TrimPrefix(t.Name, "::")
	}
	return ""
}

func (b *builder) resolveClassSupers() error {
	// Resolve class-alias targets first so superclass/mixin references to class
	// aliases can follow them to concrete classes.
	aliases := make([]string, 0, len(b.env.aliasMeta))
	for name := range b.env.aliasMeta {
		aliases = append(aliases, name)
	}
	sort.Strings(aliases)
	for _, name := range aliases {
		if err := b.ctx.Err(); err != nil {
			return err
		}
		meta := b.env.aliasMeta[name]
		if meta.classAliasTarget == "" {
			continue
		}
		if cur, ok := b.env.typeAliases[name]; !ok || cur.Kind == rbstypes.Unknown {
			continue
		}
		if key, ambiguous, _ := b.resolveRefName(meta.classAliasTarget, meta.classAliasNS, meta.classAliasUses); key != "" && !ambiguous {
			b.env.typeAliases[name] = rbstypes.Type{Kind: rbstypes.Class, Name: key}
		}
	}
	names := make([]string, 0, len(b.env.classes))
	for name := range b.env.classes {
		names = append(names, name)
	}
	sort.Strings(names)
	resolveSuper := func(cand superCandidate) string {
		key, ambiguous, _ := b.resolveRefName(cand.raw, cand.ns, cand.uses)
		if key != "" && !ambiguous {
			if concrete := b.derefClassKey(key); concrete != "" {
				return concrete
			}
			return key
		}
		return strings.TrimPrefix(cand.raw, "::")
	}
	for _, name := range names {
		if err := b.ctx.Err(); err != nil {
			return err
		}
		c := b.env.classes[name]
		if c == nil {
			continue
		}
		var current []superCandidate
		for _, cand := range c.superCandidates {
			if cand.layer == c.declLayer && cand.raw != "" {
				current = append(current, cand)
			}
		}
		if len(current) == 0 {
			if c.Super == "" {
				continue
			}
			if key, ambiguous, _ := b.resolveRefName(c.Super, c.superNamespace, c.superUses); key != "" && !ambiguous {
				if concrete := b.derefClassKey(key); concrete != "" {
					c.Super = concrete
				} else {
					c.Super = key
				}
			}
			continue
		}
		first := resolveSuper(current[0])
		conflict := ""
		conflictCand := superCandidate{}
		for _, cand := range current[1:] {
			val := resolveSuper(cand)
			if val != first {
				conflict = val
				conflictCand = cand
				break
			}
		}
		if conflict != "" {
			if c.declLayer != "ruby-fallback" {
				b.addDiag(conflictCand.diagPath, "rbs/conflicting-declaration", "rbs",
					fmt.Sprintf("conflicting superclass for %s: %s vs %s", name, first, conflict),
					b.spanRange(conflictCand.diagPath, conflictCand.span))
			}
			c.superAmbiguous = true
			c.conflicted = true
			c.Super = ""
		} else {
			c.Super = first
			c.superAmbiguous = false
			c.superNamespace = current[0].ns
			c.superUses = current[0].uses
		}
	}
	// Canonicalize and attach mixin references in deterministic declaration order.
	for _, ref := range b.mixinRefs {
		if err := b.ctx.Err(); err != nil {
			return err
		}
		c := b.env.classes[ref.owner]
		if c == nil {
			continue
		}
		key, ambiguous, _ := b.resolveRefName(ref.target, ref.namespace, ref.uses)
		if key == "" || ambiguous {
			continue
		}
		concrete := b.derefClassKey(key)
		if concrete == "" {
			concrete = key
		}
		switch ref.kind {
		case "extend":
			if !containsString(c.Extends, concrete) {
				c.Extends = append(c.Extends, concrete)
			}
		case "prepend":
			if !containsString(c.Prepends, concrete) {
				c.Prepends = append(c.Prepends, concrete)
			}
		default:
			if !containsString(c.Mixins, concrete) {
				c.Mixins = append(c.Mixins, concrete)
			}
		}
	}
	return nil
}

func (b *builder) aliasTypeEdges(t rbstypes.Type, meta aliasMeta, out map[string]bool) {
	var walk func(rbstypes.Type, int)
	walk = func(t rbstypes.Type, depth int) {
		if depth > 64 {
			return
		}
		switch t.Kind {
		case rbstypes.Class, rbstypes.Interface, rbstypes.Alias, rbstypes.Singleton:
			if t.Name != "" {
				if key, ambiguous, _ := b.resolveRefName(t.Name, meta.typeAliasNS, meta.typeAliasUses); key != "" && !ambiguous {
					if _, ok := b.env.typeAliases[key]; ok {
						out[key] = true
					}
				} else {
					raw := strings.TrimPrefix(t.Name, "::")
					if _, ok := b.env.typeAliases[raw]; ok {
						out[raw] = true
					}
				}
			}
		}
		for _, a := range t.Args {
			walk(a, depth+1)
		}
		if t.Left != nil {
			walk(*t.Left, depth+1)
		}
		if t.Right != nil {
			walk(*t.Right, depth+1)
		}
		if t.Inner != nil {
			walk(*t.Inner, depth+1)
		}
		for _, e := range t.Elements {
			walk(e, depth+1)
		}
		for _, f := range t.Fields {
			walk(f.Type, depth+1)
		}
		if t.Proc != nil {
			for _, tp := range t.Proc.TypeParams {
				if tp.Upper != nil {
					walk(*tp.Upper, depth+1)
				}
				if tp.Lower != nil {
					walk(*tp.Lower, depth+1)
				}
				if tp.Default != nil {
					walk(*tp.Default, depth+1)
				}
			}
			if t.Proc.SelfBinding != nil {
				walk(*t.Proc.SelfBinding, depth+1)
			}
			for _, p := range t.Proc.Params {
				walk(p.Type, depth+1)
			}
			walk(t.Proc.Return, depth+1)
			if t.Proc.Block != nil {
				if t.Proc.Block.SelfBinding != nil {
					walk(*t.Proc.Block.SelfBinding, depth+1)
				}
				for _, p := range t.Proc.Block.Params {
					walk(p.Type, depth+1)
				}
				walk(t.Proc.Block.Return, depth+1)
			}
		}
	}
	walk(t, 0)
}

func (b *builder) checkAliasCycles() error {
	if len(b.env.typeAliases) == 0 {
		return nil
	}
	names := make([]string, 0, len(b.env.typeAliases))
	for name := range b.env.typeAliases {
		names = append(names, name)
	}
	sort.Strings(names)
	graph := make(map[string][]string, len(names))
	for _, name := range names {
		if err := b.ctx.Err(); err != nil {
			return err
		}
		refs := map[string]bool{}
		b.aliasTypeEdges(b.env.typeAliases[name], b.env.aliasMeta[name], refs)
		edges := make([]string, 0, len(refs))
		for ref := range refs {
			if _, ok := b.env.typeAliases[ref]; ok {
				edges = append(edges, ref)
			}
		}
		sort.Strings(edges)
		graph[name] = edges
	}
	state := map[string]int{} // 0 unvisited, 1 visiting, 2 done
	pos := map[string]int{}
	var stack []string
	inCycle := map[string]bool{}
	var visitErr error
	var visit func(name string)
	visit = func(name string) {
		if visitErr != nil {
			return
		}
		if err := b.ctx.Err(); err != nil {
			visitErr = err
			return
		}
		if state[name] == 1 {
			for i := pos[name]; i < len(stack); i++ {
				inCycle[stack[i]] = true
			}
			return
		}
		if state[name] == 2 {
			return
		}
		state[name] = 1
		pos[name] = len(stack)
		stack = append(stack, name)
		for _, next := range graph[name] {
			if visitErr != nil {
				return
			}
			visit(next)
		}
		stack = stack[:len(stack)-1]
		delete(pos, name)
		state[name] = 2
	}
	for _, name := range names {
		if state[name] == 0 {
			visit(name)
		}
		if visitErr != nil {
			return visitErr
		}
	}
	for _, name := range names {
		if !inCycle[name] {
			continue
		}
		meta := b.env.aliasMeta[name]
		path := meta.path
		span := meta.span
		b.addDiag(path, "rbs/conflicting-declaration", "rbs", fmt.Sprintf("recursive type alias %s", name), b.spanRange(path, span))
		b.env.typeAliases[name] = rbstypes.UnknownType()
	}
	return nil
}

func (b *builder) resolveUnknownNames() error {
	sort.SliceStable(b.refs, func(i, j int) bool {
		a, c := b.refs[i], b.refs[j]
		if a.Path != c.Path {
			return a.Path < c.Path
		}
		if a.Span.Start != c.Span.Start {
			return a.Span.Start < c.Span.Start
		}
		return a.Name < c.Name
	})
	builtin := map[string]bool{
		"untyped": true, "top": true, "bot": true, "bool": true, "boolish": true,
		"nil": true, "void": true, "self": true, "instance": true, "class": true,
	}
	for _, ref := range b.refs {
		if err := b.ctx.Err(); err != nil {
			return err
		}
		if ref.Name == "" || builtin[ref.Name] || ref.TypeVars[ref.Name] {
			continue
		}
		key, ambiguous, suppressed := b.resolveRefName(ref.Name, ref.Namespace, ref.Uses)
		if ambiguous {
			b.addDiag(ref.Path, "rbs/conflicting-declaration", "rbs",
				fmt.Sprintf("ambiguous type name %q via wildcard use imports", ref.Name),
				b.spanRange(ref.Path, ref.Span))
			b.unresolved++
			continue
		}
		if suppressed {
			continue
		}
		if key == "" {
			msg := fmt.Sprintf("unknown type name %q", ref.Name)
			b.addDiag(ref.Path, "rbs/unknown-name", "rbs", msg, b.spanRange(ref.Path, ref.Span))
			b.unresolved++
			continue
		}
		b.checkTypeArity(ref, key)
	}
	return nil
}

func (b *builder) finishCoverage() {
	b.env.coverage.Classes = 0
	methodCount := 0
	moduleCount := 0
	for _, c := range b.env.classes {
		b.env.coverage.Classes++
		if c.Kind == "module" {
			moduleCount++
		}
		methodCount += len(c.Methods)
	}
	b.env.coverage.Methods = methodCount
	b.env.coverage.TypeAliases = len(b.env.typeAliases)
	b.env.coverage.Constants = len(b.env.constants)
	byKind := map[string]int{}
	if b.env.coverage.Classes > 0 {
		byKind["class"] = b.env.coverage.Classes
	}
	if moduleCount > 0 {
		byKind["module"] = moduleCount
	}
	if methodCount > 0 {
		byKind["method"] = methodCount
	}
	if b.env.coverage.TypeAliases > 0 {
		byKind["typeAlias"] = b.env.coverage.TypeAliases
	}
	if b.env.coverage.Constants > 0 {
		byKind["constant"] = b.env.coverage.Constants
	}
	b.env.coverage.ByKind = byKind
	for layer := range b.env.coverage.ByLayer {
		sc := b.env.coverage.ByLayer[layer]
		sort.Strings(sc.Paths)
		b.env.coverage.ByLayer[layer] = sc
	}
	sort.SliceStable(b.env.coverage.Sources, func(i, j int) bool {
		if b.env.coverage.Sources[i].Path != b.env.coverage.Sources[j].Path {
			return b.env.coverage.Sources[i].Path < b.env.coverage.Sources[j].Path
		}
		return b.env.coverage.Sources[i].Layer < b.env.coverage.Sources[j].Layer
	})
	b.env.coverage.LimitExceeded = b.env.limitHit
}

func (e *Environment) computeFingerprint() string {
	h := sha256.New()
	fmt.Fprintf(h, "profile=%s\ncoreProfile=%s\npack=%s\nscope=%s\n", e.coverage.ProfileID, e.coverage.CoreProfileID, e.coverage.PackHash, e.coverage.ScopeRoot)
	fmt.Fprintf(h, "available=%d\nabsent=%d\nuncertain=%d\n", e.coverage.Available, e.coverage.Absent, e.coverage.Uncertain)
	fmt.Fprintf(h, "classes=%d\nmethods=%d\naliases=%d\nconstants=%d\nunresolved=%d\ndiagnostics=%d\nlimit=%v\n",
		e.coverage.Classes, e.coverage.Methods, e.coverage.TypeAliases, e.coverage.Constants, e.coverage.UnresolvedNames, e.coverage.Diagnostics, e.coverage.LimitExceeded)
	kinds := make([]string, 0, len(e.coverage.ByKind))
	for k := range e.coverage.ByKind {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	for _, k := range kinds {
		fmt.Fprintf(h, "kind:%s=%d\n", k, e.coverage.ByKind[k])
	}
	layers := make([]string, 0, len(e.coverage.ByLayer))
	for k := range e.coverage.ByLayer {
		layers = append(layers, k)
	}
	sort.Strings(layers)
	for _, l := range layers {
		sc := e.coverage.ByLayer[l]
		fmt.Fprintf(h, "layer:%s=%d/%d/%s\n", l, sc.Files, sc.Bytes, strings.Join(sc.Paths, ","))
	}
	for _, src := range e.coverage.Sources {
		fmt.Fprintf(h, "source:%s|%s|%s|%d|%s\n", src.Path, src.Layer, src.Role, src.Bytes, src.SHA256)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func copyBoolMap(m map[string]bool) map[string]bool {
	out := make(map[string]bool, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

var _ = inlinerbs.Extract
