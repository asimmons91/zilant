// Package rbstypes implements Zilant's immutable pure-Go RBS type model,
// conservative compatibility rules, and deterministic rendering (F15).
package rbstypes

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/asimmons91/zilant/internal/rbssyntax"
)

type Kind string

const (
	Unknown      Kind = "unknown"
	Class        Kind = "class"
	Interface    Kind = "interface"
	Alias        Kind = "alias"
	Variable     Kind = "variable"
	Singleton    Kind = "singleton"
	Literal      Kind = "literal"
	Union        Kind = "union"
	Intersection Kind = "intersection"
	Optional     Kind = "optional"
	Tuple        Kind = "tuple"
	Record       Kind = "record"
	Proc         Kind = "proc"
	Base         Kind = "base"
)

type RecordField struct {
	Name     string
	Optional bool
	Type     Type
}

type Param struct {
	Kind    string // req | opt | rest | trailing | key | keyrest
	Name    string
	Keyword string
	Type    Type
}

type Block struct {
	Optional    bool
	UntypedArgs bool
	SelfBinding *Type
	Params      []Param
	Return      Type
}

type Method struct {
	TypeParams  []TypeParamInfo
	SelfBinding *Type
	Params      []Param
	Block       *Block
	Return      Type
	UntypedArgs bool
}

type Type struct {
	Kind        Kind
	Name        string
	Args        []Type
	LiteralKind string // string | symbol | integer | boolean
	Value       string
	Elements    []Type
	Fields      []RecordField
	Left        *Type
	Right       *Type
	Inner       *Type
	Proc        *Method
	Base        string
}

func UnknownType() Type      { return Type{Kind: Unknown} }
func Named(name string) Type { return Type{Kind: Class, Name: name} }
func NamedArgs(name string, args ...Type) Type {
	return Type{Kind: Class, Name: name, Args: cloneTypes(args)}
}
func BaseType(name string) Type         { return Type{Kind: Base, Base: name} }
func LiteralType(kind, val string) Type { return Type{Kind: Literal, LiteralKind: kind, Value: val} }
func VariableType(name string) Type     { return Type{Kind: Variable, Name: name} }
func UnionType(a, b Type) Type          { return Type{Kind: Union, Left: &a, Right: &b} }
func OptionalType(inner Type) Type      { return Type{Kind: Optional, Inner: &inner} }
func cloneTypes(in []Type) []Type       { return append([]Type(nil), in...) }

// FromRBS converts an F13 normalized RBS type into an immutable value type.
func FromRBS(t *rbssyntax.Type) Type {
	if t == nil {
		return UnknownType()
	}
	switch t.Kind {
	case rbssyntax.TypeClass:
		return Type{Kind: Class, Name: t.Name, Args: fromRBSList(t.Args)}
	case rbssyntax.TypeInterface:
		return Type{Kind: Interface, Name: t.Name, Args: fromRBSList(t.Args)}
	case rbssyntax.TypeAlias:
		return Type{Kind: Alias, Name: t.Name, Args: fromRBSList(t.Args)}
	case rbssyntax.TypeVariable:
		return Type{Kind: Variable, Name: t.Name}
	case rbssyntax.TypeSingleton:
		if len(t.Args) > 0 {
			inner := Type{Kind: Class, Name: t.Name, Args: fromRBSList(t.Args)}
			return Type{Kind: Singleton, Inner: &inner}
		}
		return Type{Kind: Singleton, Name: t.Name}
	case rbssyntax.TypeLiteral:
		return Type{Kind: Literal, LiteralKind: t.LiteralKind, Value: t.Value}
	case rbssyntax.TypeUnion:
		l, r := FromRBS(t.Left), FromRBS(t.Right)
		return Type{Kind: Union, Left: &l, Right: &r}
	case rbssyntax.TypeIntersection:
		l, r := FromRBS(t.Left), FromRBS(t.Right)
		return Type{Kind: Intersection, Left: &l, Right: &r}
	case rbssyntax.TypeOptional:
		in := FromRBS(t.Inner)
		return Type{Kind: Optional, Inner: &in}
	case rbssyntax.TypeTuple:
		return Type{Kind: Tuple, Elements: fromRBSList(t.Elements)}
	case rbssyntax.TypeRecord:
		fields := make([]RecordField, 0, len(t.Fields))
		for _, f := range t.Fields {
			fields = append(fields, RecordField{Name: f.Name, Optional: f.Optional, Type: FromRBS(f.Type)})
		}
		return Type{Kind: Record, Fields: fields}
	case rbssyntax.TypeBase:
		return Type{Kind: Base, Base: t.Base}
	case rbssyntax.TypeProc:
		if t.Proc == nil {
			return UnknownType()
		}
		in := MethodFromRBS(t.Proc)
		return Type{Kind: Proc, Proc: &in}
	default:
		return UnknownType()
	}
}

func fromRBSList(in []*rbssyntax.Type) []Type {
	out := make([]Type, 0, len(in))
	for _, t := range in {
		out = append(out, FromRBS(t))
	}
	return out
}

// MethodFromRBS converts a normalized RBS method/block type.
func MethodFromRBS(m *rbssyntax.MethodType) Method {
	if m == nil {
		return Method{Return: UnknownType(), UntypedArgs: true}
	}
	out := Method{UntypedArgs: m.UntypedArgs, Return: FromRBS(m.Return)}
	out.TypeParams = typeParamInfosFromRBS(m.TypeParams)
	if m.SelfBinding != nil {
		sb := FromRBS(m.SelfBinding)
		out.SelfBinding = &sb
	}
	for _, p := range m.Params {
		kind := p.Kind
		if kind == "" {
			kind = "req"
		}
		out.Params = append(out.Params, Param{Kind: kind, Name: p.Name, Keyword: p.Keyword, Type: paramType(p)})
	}
	if m.Block != nil {
		b := &Block{Optional: m.Block.Optional, UntypedArgs: m.Block.UntypedArgs, Return: FromRBS(m.Block.Return)}
		if m.Block.SelfBinding != nil {
			bs := FromRBS(m.Block.SelfBinding)
			b.SelfBinding = &bs
		}
		for _, p := range m.Block.Params {
			kind := p.Kind
			if kind == "" {
				kind = "req"
			}
			b.Params = append(b.Params, Param{Kind: kind, Name: p.Name, Keyword: p.Keyword, Type: paramType(p)})
		}
		out.Block = b
	}
	return out
}

func typeParamInfosFromRBS(params []rbssyntax.TypeParam) []TypeParamInfo {
	if len(params) == 0 {
		return nil
	}
	out := make([]TypeParamInfo, 0, len(params))
	for _, tp := range params {
		v := tp.Variance
		if tp.Unchecked {
			v = "unchecked"
		} else if v != "in" && v != "out" {
			v = ""
		}
		info := TypeParamInfo{Name: tp.Name, Variance: v}
		if tp.Upper != nil {
			t := FromRBS(tp.Upper)
			info.Upper = &t
		}
		if tp.Lower != nil {
			t := FromRBS(tp.Lower)
			info.Lower = &t
		}
		if tp.Default != nil {
			t := FromRBS(tp.Default)
			info.Default = &t
		}
		out = append(out, info)
	}
	return out
}

func paramType(p rbssyntax.Param) Type {
	if p.NoType || p.Type == nil {
		return UnknownType()
	}
	return FromRBS(p.Type)
}

// Render returns a deterministic bounded human-readable type string.
func (t Type) Render() string {
	var b strings.Builder
	renderInto(&b, t, 0)
	s := b.String()
	runes := []rune(s)
	if len(runes) > 160 {
		s = string(runes[:157]) + "..."
	}
	return s
}

func sanitizeLiteral(kind, value string) string {
	runes := []rune(value)
	if len(runes) > 40 {
		value = string(runes[:40]) + "..."
	}
	switch kind {
	case "string":
		return strconv.Quote(value)
	case "symbol":
		if isSafeSymbol(value) {
			return ":" + value
		}
		return ":" + strconv.Quote(value)
	case "boolean":
		if value == "true" || value == "false" {
			return value
		}
		return strconv.Quote(value)
	default:
		for _, r := range value {
			if !(r == '-' || r == '+' || r == '_' || r == '.' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F') || r == 'x' || r == 'X') {
				return strconv.Quote(value)
			}
		}
		return value
	}
}

func isSafeSymbol(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_' || (i > 0 && r >= '0' && r <= '9') {
			continue
		}
		if i > 0 && (r == '?' || r == '!' || r == '=' || r == '@' || r == '$') {
			continue
		}
		return false
	}
	return true
}

func renderInto(b *strings.Builder, t Type, depth int) {
	if depth > 16 {
		b.WriteString("...")
		return
	}
	switch t.Kind {
	case Unknown:
		b.WriteString("untyped")
	case Class, Interface, Alias:
		b.WriteString(t.Name)
		if len(t.Args) > 0 {
			b.WriteByte('[')
			for i, a := range t.Args {
				if i > 0 {
					b.WriteString(", ")
				}
				renderInto(b, a, depth+1)
			}
			b.WriteByte(']')
		}
	case Variable:
		b.WriteString(t.Name)
	case Singleton:
		b.WriteString("singleton(")
		if t.Inner != nil {
			renderInto(b, *t.Inner, depth+1)
		} else {
			b.WriteString(t.Name)
		}
		b.WriteByte(')')
	case Literal:
		b.WriteString(sanitizeLiteral(t.LiteralKind, t.Value))
	case Union:
		if t.Left != nil {
			renderInto(b, *t.Left, depth+1)
		}
		b.WriteString(" | ")
		if t.Right != nil {
			renderInto(b, *t.Right, depth+1)
		}
	case Intersection:
		if t.Left != nil {
			renderInto(b, *t.Left, depth+1)
		}
		b.WriteString(" & ")
		if t.Right != nil {
			renderInto(b, *t.Right, depth+1)
		}
	case Optional:
		if t.Inner != nil {
			renderInto(b, *t.Inner, depth+1)
		}
		b.WriteByte('?')
	case Tuple:
		b.WriteByte('[')
		for i, e := range t.Elements {
			if i > 0 {
				b.WriteString(", ")
			}
			renderInto(b, e, depth+1)
		}
		b.WriteByte(']')
	case Record:
		b.WriteByte('{')
		for i, f := range t.Fields {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(f.Name)
			if f.Optional {
				b.WriteByte('?')
			}
			b.WriteString(": ")
			renderInto(b, f.Type, depth+1)
		}
		b.WriteByte('}')
	case Proc:
		b.WriteString("^(...) -> ...")
	case Base:
		if t.Base == "" {
			b.WriteString("untyped")
		} else {
			b.WriteString(t.Base)
		}
	default:
		b.WriteString("untyped")
	}
}

// Ancestry supplies resolved class/module relationships. Missing information
// must return ok=false / nil so compatibility remains conservative.
type Ancestry interface {
	Superclass(name string) (string, bool)
	Includes(name string) []string
	Declared(name string) bool
}

// AliasLookup resolves named RBS type aliases, substituting type arguments
// when supplied. ok=false means the alias could not be expanded and must be
// treated as unknown-compatible.
type AliasLookup interface {
	ResolveAlias(name string, args []Type) (Type, bool)
}

// TypeParamInfo describes a declared generic parameter's variance ("in",
// "out", "", or "unchecked") and optional upper/lower bounds/defaults.
// GenericLookup exposes declared parameters for variance-aware compatibility;
// ok=false means generic metadata is unavailable and compatibility must remain
// conservative unknown.
type TypeParamInfo struct {
	Name     string
	Variance string
	Upper    *Type
	Lower    *Type
	Default  *Type
}

type GenericLookup interface {
	GenericParams(name string) ([]TypeParamInfo, bool)
}

type compatState struct {
	anc         Ancestry
	aliases     AliasLookup
	aliasStack  map[string]bool
	aliasBudget int
}

func Compatible(expected, actual Type, anc Ancestry) (compatible, known bool) {
	cs := &compatState{anc: anc, aliasStack: map[string]bool{}}
	if al, ok := anc.(AliasLookup); ok {
		cs.aliases = al
	}
	return cs.compatible(expected, actual, 0)
}

func (cs *compatState) genericParams(name string) ([]TypeParamInfo, bool) {
	if gl, ok := cs.anc.(GenericLookup); ok {
		return gl.GenericParams(name)
	}
	return nil, false
}

func (cs *compatState) beginAlias(t Type, depth int) (Type, func(), bool) {
	if cs.aliases == nil || depth > 48 || cs.aliasBudget > 64 {
		return Type{}, nil, false
	}
	name := strings.TrimPrefix(t.Name, "::")
	if name == "" || cs.aliasStack[name] {
		return Type{}, nil, false
	}
	def, ok := cs.aliases.ResolveAlias(t.Name, t.Args)
	if !ok {
		return Type{}, nil, false
	}
	cs.aliasBudget++
	cs.aliasStack[name] = true
	pop := func() {
		delete(cs.aliasStack, name)
		cs.aliasBudget--
	}
	return def, pop, true
}

func (cs *compatState) compatible(expected, actual Type, depth int) (bool, bool) {
	if depth > 48 {
		return true, false
	}
	if expected.Kind == Unknown || actual.Kind == Unknown {
		return true, false
	}
	if expected.Kind == Variable || actual.Kind == Variable {
		return true, false
	}
	// Expand aliases deterministically with cycle guards before other
	// compatibility decisions when the environment can resolve them. Class
	// aliases are resolved as well when the environment knows them.
	if (expected.Kind == Alias || expected.Kind == Class) && cs.aliases != nil {
		if def, pop, ok := cs.beginAlias(expected, depth); ok {
			defer pop()
			return cs.compatible(def, actual, depth+1)
		}
		if expected.Kind == Alias {
			return true, false
		}
	}
	if (actual.Kind == Alias || actual.Kind == Class) && cs.aliases != nil {
		if def, pop, ok := cs.beginAlias(actual, depth); ok {
			defer pop()
			return cs.compatible(expected, def, depth+1)
		}
		if actual.Kind == Alias {
			return true, false
		}
	}
	if expected.Kind == Base {
		switch expected.Base {
		case "top":
			return true, true
		case "untyped", "void":
			return true, false
		case "bot":
			return true, true
		case "bool", "boolish":
			return cs.compatibleBool(expected.Base, actual, depth)
		case "nil":
			return cs.compatibleNil(expected, actual, depth)
		case "self", "instance", "class":
			return true, false
		default:
			return true, false
		}
	}
	if expected.Kind == Optional {
		if actual.Kind == Base && actual.Base == "nil" {
			return true, true
		}
		if actual.Kind == Class && actual.Name == "NilClass" {
			return true, true
		}
		if actual.Kind == Optional && actual.Inner != nil {
			return cs.compatible(expected, *actual.Inner, depth+1)
		}
		if actual.Kind == Union {
			if actual.Left == nil || actual.Right == nil {
				return true, false
			}
			ok1, k1 := cs.compatible(expected, *actual.Left, depth+1)
			ok2, k2 := cs.compatible(expected, *actual.Right, depth+1)
			if k1 && k2 {
				return ok1 && ok2, true
			}
			return true, false
		}
		if expected.Inner == nil {
			return true, false
		}
		if ok, known := cs.compatible(*expected.Inner, actual, depth+1); known {
			return ok, true
		}
		return true, false
	}
	if expected.Kind == Union {
		if expected.Left == nil || expected.Right == nil {
			return true, false
		}
		if actual.Kind == Union && actual.Left != nil && actual.Right != nil {
			ok1, k1 := cs.compatible(expected, *actual.Left, depth+1)
			ok2, k2 := cs.compatible(expected, *actual.Right, depth+1)
			if k1 && k2 {
				return ok1 && ok2, true
			}
			return true, false
		}
		ok1, k1 := cs.compatible(*expected.Left, actual, depth+1)
		if k1 && ok1 {
			return true, true
		}
		ok2, k2 := cs.compatible(*expected.Right, actual, depth+1)
		if k2 && ok2 {
			return true, true
		}
		if k1 && k2 {
			return false, true
		}
		return true, false
	}
	if expected.Kind == Intersection {
		if expected.Left == nil || expected.Right == nil {
			return true, false
		}
		ok1, k1 := cs.compatible(*expected.Left, actual, depth+1)
		ok2, k2 := cs.compatible(*expected.Right, actual, depth+1)
		if k1 && k2 {
			return ok1 && ok2, true
		}
		return true, false
	}
	if actual.Kind == Base {
		switch actual.Base {
		case "bot":
			return true, true
		case "untyped", "top", "void", "self", "instance", "class", "boolish":
			return true, false
		case "bool":
			return compatibleExpectedBool(expected)
		case "nil":
			return cs.compatibleExpectedNil(expected, depth)
		default:
			return true, false
		}
	}
	// Normalize aliases/singletons/interfaces only when concretely named.
	switch expected.Kind {
	case Alias, Interface:
		if expected.Name == "" {
			return true, false
		}
	case Class:
		if expected.Name == "" {
			return true, false
		}
	}
	switch actual.Kind {
	case Alias, Interface:
		if actual.Name == "" {
			return true, false
		}
	case Class:
		if actual.Name == "" {
			return true, false
		}
	}
	// Optional expected is union with nil; optional actual is union with nil.
	if actual.Kind == Optional {
		if actual.Inner == nil {
			return true, false
		}
		// nil member must also be compatible with expected.
		if okN, knownN := cs.compatible(expected, BaseType("nil"), depth+1); knownN {
			if okI, knownI := cs.compatible(expected, *actual.Inner, depth+1); knownI {
				return okN && okI, true
			}
			return true, false
		}
		return true, false
	}
	if actual.Kind == Union {
		if actual.Left == nil || actual.Right == nil {
			return true, false
		}
		ok1, k1 := cs.compatible(expected, *actual.Left, depth+1)
		ok2, k2 := cs.compatible(expected, *actual.Right, depth+1)
		if k1 && k2 {
			return ok1 && ok2, true
		}
		return true, false
	}
	if actual.Kind == Intersection {
		if actual.Left == nil || actual.Right == nil {
			return true, false
		}
		ok1, k1 := cs.compatible(expected, *actual.Left, depth+1)
		if k1 && ok1 {
			return true, true
		}
		ok2, k2 := cs.compatible(expected, *actual.Right, depth+1)
		if k2 && ok2 {
			return true, true
		}
		if k1 && k2 {
			return false, true
		}
		return true, false
	}
	if expected.Kind == Literal || actual.Kind == Literal {
		return cs.compatibleLiteral(expected, actual, depth)
	}
	if expected.Kind == Tuple || actual.Kind == Tuple {
		if expected.Kind != actual.Kind {
			return true, false
		}
		if len(expected.Elements) != len(actual.Elements) {
			return false, true
		}
		for i := range expected.Elements {
			ok, known := cs.compatible(expected.Elements[i], actual.Elements[i], depth+1)
			if !known {
				return true, false
			}
			if !ok {
				return false, true
			}
		}
		return true, true
	}
	if expected.Kind == Record || actual.Kind == Record {
		if expected.Kind != actual.Kind {
			return true, false
		}
		// Records are checked only when fields match structurally.
		if len(expected.Fields) != len(actual.Fields) {
			return true, false
		}
		for i := range expected.Fields {
			if expected.Fields[i].Name != actual.Fields[i].Name {
				return true, false
			}
			ok, known := cs.compatible(expected.Fields[i].Type, actual.Fields[i].Type, depth+1)
			if !known {
				return true, false
			}
			if !ok {
				return false, true
			}
		}
		return true, true
	}
	if expected.Kind == Proc || actual.Kind == Proc {
		if expected.Kind != actual.Kind {
			return true, false
		}
		// Proc/method compatibility is conservative (unknown unless clearly equal).
		if expected.Proc == nil || actual.Proc == nil {
			return true, false
		}
		if ok, known := cs.compatible(expected.Proc.Return, actual.Proc.Return, depth+1); known && !ok {
			return false, true
		}
		return true, false
	}
	if expected.Kind == Singleton || actual.Kind == Singleton {
		if expected.Kind == Singleton && actual.Kind == Singleton && expected.Name == actual.Name {
			return true, true
		}
		return true, false
	}
	if expected.Kind == Class || expected.Kind == Interface || expected.Kind == Alias {
		if actual.Kind == Class || actual.Kind == Interface || actual.Kind == Alias {
			if expected.Name == actual.Name {
				// Generic arguments: equal arguments are trivially compatible;
				// otherwise honor declared variance when available and remain
				// conservative unknown when generic metadata is unresolved.
				if len(expected.Args) == 0 || len(actual.Args) == 0 {
					return true, true
				}
				if len(expected.Args) != len(actual.Args) {
					return true, false
				}
				allEqual := true
				for i := range expected.Args {
					if expected.Args[i].Render() != actual.Args[i].Render() {
						allEqual = false
						break
					}
				}
				if allEqual {
					return true, true
				}
				params, hasParams := cs.genericParams(expected.Name)
				if !hasParams || len(params) != len(expected.Args) {
					return true, false
				}
				allKnown := true
				allOK := true
				for i := range expected.Args {
					variance := params[i].Variance
					switch variance {
					case "out":
						ok, known := cs.compatible(expected.Args[i], actual.Args[i], depth+1)
						if !known {
							allKnown = false
						} else if !ok {
							allOK = false
						}
					case "in":
						ok, known := cs.compatible(actual.Args[i], expected.Args[i], depth+1)
						if !known {
							allKnown = false
						} else if !ok {
							allOK = false
						}
					case "":
						ok1, k1 := cs.compatible(expected.Args[i], actual.Args[i], depth+1)
						ok2, k2 := cs.compatible(actual.Args[i], expected.Args[i], depth+1)
						if !k1 || !k2 {
							allKnown = false
						} else if !ok1 || !ok2 {
							allOK = false
						}
					default:
						// unchecked/unknown variance: conservative unknown.
						return true, false
					}
				}
				if !allKnown {
					return true, false
				}
				if !allOK {
					return false, true
				}
				return true, true
			}
			return nominalCompatible(expected.Name, actual.Name, cs.anc)
		}
	}
	return true, false
}

var builtinSupers = map[string][]string{
	"Integer": {"Numeric", "Object"}, "Float": {"Numeric", "Object"}, "Numeric": {"Object"},
	"String": {"Object"}, "Symbol": {"Object"}, "Array": {"Object"}, "Hash": {"Object"},
	"Range": {"Object"}, "Regexp": {"Object"}, "Proc": {"Object"}, "NilClass": {"Object"},
	"TrueClass": {"Object"}, "FalseClass": {"Object"}, "Exception": {"Object"},
	"StandardError": {"Exception", "Object"}, "RuntimeError": {"StandardError", "Exception", "Object"},
	"ArgumentError": {"StandardError", "Exception", "Object"}, "TypeError": {"StandardError", "Exception", "Object"},
	"NameError": {"StandardError", "Exception", "Object"}, "NoMethodError": {"NameError", "StandardError", "Exception", "Object"},
	"Struct": {"Object"},
}

func builtinKnown(name string) bool {
	if name == "Object" || name == "BasicObject" {
		return true
	}
	_, ok := builtinSupers[name]
	return ok
}

func builtinAssignable(expected, actual string) (bool, bool) {
	if expected == actual {
		if builtinKnown(actual) {
			return true, true
		}
		return true, false
	}
	if !builtinKnown(expected) || !builtinKnown(actual) {
		return true, false
	}
	if expected == "Object" || expected == "BasicObject" {
		return true, true
	}
	for _, s := range builtinSupers[actual] {
		if s == expected {
			return true, true
		}
	}
	return false, true
}

func nominalCompatible(expected, actual string, anc Ancestry) (bool, bool) {
	if expected == actual {
		return true, true
	}
	if ok, known := builtinAssignable(expected, actual); known {
		return ok, true
	}
	if anc == nil {
		return true, false
	}
	// Walk actual's superclass chain and mixins when ancestry is known.
	cur := actual
	seen := map[string]bool{}
	chainComplete := true
	for cur != "" && !seen[cur] {
		seen[cur] = true
		if cur == expected {
			return true, true
		}
		for _, inc := range anc.Includes(cur) {
			if inc == expected {
				return true, true
			}
		}
		sup, ok := anc.Superclass(cur)
		if !ok {
			chainComplete = false
			break
		}
		cur = sup
	}
	if chainComplete && anc.Declared(expected) {
		// If actual's complete superclass chain/mixins do not contain expected,
		// two declared nominal types are provably disjoint.
		return false, true
	}
	return true, false
}

func (cs *compatState) compatibleBool(expected string, actual Type, depth int) (bool, bool) {
	if expected == "boolish" {
		if actual.Kind == Base && (actual.Base == "bool" || actual.Base == "nil") {
			return true, true
		}
		if actual.Kind == Literal && actual.LiteralKind == "boolean" {
			return true, true
		}
	}
	if actual.Kind == Base {
		if actual.Base == "bool" {
			return true, true
		}
		if actual.Base == "nil" {
			return false, true
		}
	}
	if actual.Kind == Literal && actual.LiteralKind == "boolean" {
		return true, true
	}
	if actual.Kind == Class && (actual.Name == "TrueClass" || actual.Name == "FalseClass") {
		return true, true
	}
	if expected == "boolish" {
		return true, false
	}
	// Known non-boolean primitives are not bool; other nominals remain unknown.
	if actual.Kind == Literal {
		base := literalBase(actual)
		if base != "" && base != "bool" {
			return false, true
		}
	}
	if actual.Kind == Class && builtinKnown(actual.Name) && actual.Name != "TrueClass" && actual.Name != "FalseClass" && actual.Name != "Object" && actual.Name != "BasicObject" {
		return false, true
	}
	return true, false
}

func (cs *compatState) compatibleNil(expected Type, actual Type, depth int) (bool, bool) {
	if actual.Kind == Base && actual.Base == "nil" {
		return true, true
	}
	if actual.Kind == Class && actual.Name == "NilClass" {
		return true, true
	}
	if actual.Kind == Base && actual.Base == "bool" {
		return false, true
	}
	if actual.Kind == Literal {
		return false, true
	}
	if actual.Kind == Class && builtinKnown(actual.Name) && actual.Name != "NilClass" && actual.Name != "Object" && actual.Name != "BasicObject" {
		return false, true
	}
	return true, false
}

func compatibleExpectedBool(expected Type) (bool, bool) {
	switch expected.Kind {
	case Base:
		if expected.Base == "bool" || expected.Base == "boolish" || expected.Base == "top" {
			return true, true
		}
	case Class:
		if expected.Name == "Object" || expected.Name == "BasicObject" || expected.Name == "TrueClass" || expected.Name == "FalseClass" {
			return true, true
		}
		if builtinKnown(expected.Name) {
			return false, true
		}
	case Literal:
		if expected.LiteralKind == "boolean" {
			return true, true
		}
		return false, true
	case Optional:
		if expected.Inner == nil {
			return true, false
		}
		return compatibleExpectedBool(*expected.Inner)
	case Union:
		if expected.Left == nil || expected.Right == nil {
			return true, false
		}
		okL, kL := compatibleExpectedBool(*expected.Left)
		okR, kR := compatibleExpectedBool(*expected.Right)
		if (kL && okL) || (kR && okR) {
			return true, true
		}
		if kL && kR {
			return false, true
		}
		return true, false
	case Intersection:
		if expected.Left == nil || expected.Right == nil {
			return true, false
		}
		okL, kL := compatibleExpectedBool(*expected.Left)
		okR, kR := compatibleExpectedBool(*expected.Right)
		if (kL && !okL) || (kR && !okR) {
			return false, true
		}
		if kL && okL && kR && okR {
			return true, true
		}
		return true, false
	}
	return true, false
}

func (cs *compatState) compatibleExpectedNil(expected Type, depth int) (bool, bool) {
	switch expected.Kind {
	case Optional:
		return true, true
	case Base:
		if expected.Base == "nil" || expected.Base == "top" || expected.Base == "untyped" || expected.Base == "boolish" {
			return true, true
		}
		if expected.Base == "bot" {
			return true, true
		}
	case Union:
		if expected.Left == nil || expected.Right == nil {
			return true, false
		}
		okL, kL := cs.compatible(*expected.Left, BaseType("nil"), depth+1)
		okR, kR := cs.compatible(*expected.Right, BaseType("nil"), depth+1)
		if (kL && okL) || (kR && okR) {
			return true, true
		}
		if kL && kR {
			return false, true
		}
		return true, false
	case Class:
		if expected.Name == "NilClass" || expected.Name == "Object" || expected.Name == "BasicObject" {
			return true, true
		}
		if builtinKnown(expected.Name) {
			return false, true
		}
		if cs.anc != nil && cs.anc.Declared(expected.Name) {
			// project classes are not nil unless explicitly NilClass
			return false, true
		}
	}
	return true, false
}

func literalBase(t Type) string {
	switch t.LiteralKind {
	case "string":
		return "String"
	case "symbol":
		return "Symbol"
	case "integer":
		return "Integer"
	case "float":
		return "Float"
	case "boolean":
		return "bool"
	default:
		return ""
	}
}

func (cs *compatState) compatibleLiteral(expected, actual Type, depth int) (bool, bool) {
	if actual.Kind == Literal {
		if expected.Kind == Literal {
			if expected.LiteralKind != actual.LiteralKind {
				return false, true
			}
			if expected.LiteralKind == "boolean" {
				return true, true
			}
			if expected.Value == actual.Value {
				return true, true
			}
			// Different literal values are still same base type; treat as known
			// compatible only when literal narrowing is not required.
			return true, false
		}
		base := literalBase(actual)
		if actual.LiteralKind == "boolean" {
			if expected.Kind == Class && (expected.Name == "TrueClass" || expected.Name == "FalseClass") {
				// Actual value is "true"/"false".
				name := "TrueClass"
				if actual.Value == "false" {
					name = "FalseClass"
				}
				return expected.Name == name, true
			}
			if expected.Kind == Class && (expected.Name == "Object" || expected.Name == "BasicObject") {
				return true, true
			}
			if expected.Kind == Base && (expected.Base == "bool" || expected.Base == "boolish" || expected.Base == "top") {
				return true, true
			}
			if expected.Kind == Class && builtinKnown(expected.Name) {
				return false, true
			}
			return true, false
		}
		if base != "" {
			expectedName := ""
			if expected.Kind == Class || expected.Kind == Alias || expected.Kind == Interface {
				expectedName = expected.Name
			} else if expected.Kind == Base && expected.Base == "nil" {
				expectedName = "NilClass"
			}
			if expectedName != "" {
				if ok, known := builtinAssignable(expectedName, base); known {
					return ok, true
				}
				if ok, known := nominalCompatible(expectedName, base, cs.anc); known {
					return ok, true
				}
			}
		}
		return true, false
	}
	if expected.Kind == Literal && actual.Kind == Class {
		if actual.Name == "Object" || actual.Name == "BasicObject" {
			return true, true
		}
		return false, false
	}
	// Expected literal, actual non-literal: only known if actual is an unrelated
	// builtin primitive.
	if expected.Kind == Literal && actual.Kind == Class && builtinKnown(actual.Name) {
		base := literalBase(expected)
		if base != "" && base != "bool" && actual.Name != base && actual.Name != "Object" && actual.Name != "BasicObject" {
			return false, true
		}
	}
	return true, false
}

// FormatMethod renders a deterministic concise method type for docs/messages.
func FormatMethod(m Method) string {
	var parts []string
	for _, p := range m.Params {
		s := p.Type.Render()
		switch p.Kind {
		case "opt":
			s = "?" + s
		case "rest":
			s = "*" + s
		case "key":
			if p.Keyword != "" {
				s = p.Keyword + ": " + s
			}
		case "keyrest":
			s = "**" + s
		}
		parts = append(parts, s)
	}
	if m.UntypedArgs {
		parts = []string{"?"}
	}
	out := "(" + strings.Join(parts, ", ") + ")"
	if m.Block != nil {
		out += " { ... }"
	}
	out += " -> " + m.Return.Render()
	return out
}

var _ = fmt.Sprintf
var _ = sort.Strings
