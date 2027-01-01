package rbstypes

import (
	"strings"
	"testing"
	"unicode/utf8"
)

type fakeAncestry struct {
	supers   map[string]string
	includes map[string][]string
	aliases  map[string]Type
}

func (f *fakeAncestry) Superclass(name string) (string, bool) {
	s, ok := f.supers[name]
	return s, ok
}
func (f *fakeAncestry) Includes(name string) []string { return f.includes[name] }
func (f *fakeAncestry) GenericParams(name string) ([]TypeParamInfo, bool) {
	switch name {
	case "Array":
		return []TypeParamInfo{{Name: "T", Variance: ""}}, true
	case "Sink":
		return []TypeParamInfo{{Name: "T", Variance: "in"}}, true
	}
	return nil, true
}
func (f *fakeAncestry) Declared(name string) bool {
	_, ok := f.supers[name]
	return ok
}
func (f *fakeAncestry) ResolveAlias(name string, args []Type) (Type, bool) {
	t, ok := f.aliases[strings.TrimPrefix(name, "::")]
	if !ok {
		return Type{}, false
	}
	if len(t.Args) == 0 || len(args) == 0 {
		return t, true
	}
	// Very small substitution for test aliases.
	sub := map[string]Type{}
	for i, p := range t.Args {
		if p.Kind == Variable && i < len(args) {
			sub[p.Name] = args[i]
		}
	}
	var subst func(Type) Type
	subst = func(x Type) Type {
		if x.Kind == Variable {
			if r, ok := sub[x.Name]; ok {
				return r
			}
		}
		out := x
		if len(x.Args) > 0 {
			out.Args = make([]Type, len(x.Args))
			for i, a := range x.Args {
				out.Args[i] = subst(a)
			}
		}
		if x.Left != nil {
			l := subst(*x.Left)
			out.Left = &l
		}
		if x.Right != nil {
			r := subst(*x.Right)
			out.Right = &r
		}
		if x.Inner != nil {
			in := subst(*x.Inner)
			out.Inner = &in
		}
		return out
	}
	return subst(t), true
}

func TestTypeModelCompatibilityTable(t *testing.T) {
	anc := &fakeAncestry{
		supers:   map[string]string{"Child": "Base", "Base": "Object", "Object": ""},
		includes: map[string][]string{"Child": {"Mix"}},
		aliases: map[string]Type{
			"count": Named("Integer"),
			"loop1": aliasType("loop2"),
			"loop2": aliasType("loop1"),
			"list":  NamedArgs("Array", VariableType("T")),
		},
	}

	cases := []struct {
		name     string
		expected Type
		actual   Type
		ok       bool
		known    bool
	}{
		{"unknown expected", UnknownType(), Named("String"), true, false},
		{"unknown actual", Named("String"), UnknownType(), true, false},
		{"variable expected", VariableType("T"), Named("String"), true, false},
		{"variable actual", Named("String"), VariableType("T"), true, false},
		{"top accepts all", BaseType("top"), Named("Integer"), true, true},
		{"bot assignable all", Named("Integer"), BaseType("bot"), true, true},
		{"untyped expected", BaseType("untyped"), Named("Integer"), true, false},
		{"void actual", Named("Integer"), BaseType("void"), true, false},
		{"bool literal", BaseType("bool"), LiteralType("boolean", "true"), true, true},
		{"bool vs nil mismatch", BaseType("bool"), BaseType("nil"), false, true},
		{"boolish accepts nil", BaseType("boolish"), BaseType("nil"), true, true},
		{"nil vs nil", BaseType("nil"), BaseType("nil"), true, true},
		{"nil vs String", BaseType("nil"), Named("String"), false, true},
		{"nominal same", Named("String"), Named("String"), true, true},
		{"nominal builtin super", Named("Numeric"), Named("Integer"), true, true},
		{"nominal builtin disjoint", Named("String"), Named("Integer"), false, true},
		{"nominal object", Named("Object"), Named("String"), true, true},
		{"declared subclass", Named("Base"), Named("Child"), true, true},
		{"declared mixin", Named("Mix"), Named("Child"), true, true},
		{"declared disjoint", Named("Base"), Named("Object"), false, true},
		{"declared unknown ancestry", Named("String"), Named("Child"), true, false},
		{"singleton same", Type{Kind: Singleton, Name: "Foo"}, Type{Kind: Singleton, Name: "Foo"}, true, true},
		{"singleton diff", Type{Kind: Singleton, Name: "Foo"}, Type{Kind: Singleton, Name: "Bar"}, true, false},
		{"literal string to String", Named("String"), LiteralType("string", "x"), true, true},
		{"literal string to Integer", Named("Integer"), LiteralType("string", "x"), false, true},
		{"literal int to Integer", Named("Integer"), LiteralType("integer", "1"), true, true},
		{"literal symbol to Symbol", Named("Symbol"), LiteralType("symbol", "a"), true, true},
		{"literal bool to bool", BaseType("bool"), LiteralType("boolean", "true"), true, true},
		{"expected optional nil", OptionalType(Named("Integer")), BaseType("nil"), true, true},
		{"expected optional NilClass", OptionalType(Named("Integer")), Named("NilClass"), true, true},
		{"expected optional integer", OptionalType(Named("Integer")), Named("Integer"), true, true},
		{"expected optional vs union nil", OptionalType(Named("Integer")), UnionType(Named("Integer"), BaseType("nil")), true, true},
		{"expected optional vs bad union", OptionalType(Named("Integer")), UnionType(Named("Integer"), Named("String")), false, true},
		{"expected optional mismatch", OptionalType(Named("Integer")), Named("String"), false, true},
		{"actual optional accepted", OptionalType(Named("Integer")), OptionalType(Named("Integer")), true, true},
		{"actual optional mismatch", Named("Integer"), OptionalType(Named("Integer")), false, true},
		{"expected union accepts member", UnionType(Named("Integer"), Named("String")), Named("String"), true, true},
		{"expected union rejects float", UnionType(Named("Integer"), Named("String")), Named("Float"), false, true},
		{"actual union all members", Named("Object"), UnionType(Named("Integer"), Named("String")), true, true},
		{"actual union member mismatch", Named("Integer"), UnionType(Named("Integer"), Named("String")), false, true},
		{"expected intersection all", IntersectionType(Named("Integer"), Named("Numeric")), Named("Integer"), true, true},
		{"expected intersection fails", IntersectionType(Named("Integer"), Named("String")), Named("Integer"), false, true},
		{"actual intersection one member", Named("Integer"), IntersectionType(Named("Integer"), Named("String")), true, true},
		{"tuple same", TupleType(Named("String"), Named("Integer")), TupleType(Named("String"), Named("Integer")), true, true},
		{"tuple mismatch", TupleType(Named("String"), Named("Integer")), TupleType(Named("String"), Named("String")), false, true},
		{"tuple arity", TupleType(Named("String")), TupleType(Named("String"), Named("Integer")), false, true},
		{"record same", RecordType(field("a", Named("String")), field("b", Named("Integer"))), RecordType(field("a", Named("String")), field("b", Named("Integer"))), true, true},
		{"record field mismatch", RecordType(field("a", Named("String"))), RecordType(field("a", Named("Integer"))), false, true},
		{"record unknown shape", RecordType(field("a", Named("String"))), RecordType(field("b", Named("String"))), true, false},
		{"proc incompatible return", procType(Named("Integer")), procType(Named("String")), false, true},
		{"proc compatible unknown", procType(Named("String")), procType(Named("String")), true, false},
		{"alias expected expands", aliasType("count"), Named("String"), false, true},
		{"alias expected accepts", aliasType("count"), Named("Integer"), true, true},
		{"alias actual expands", Named("String"), aliasType("count"), false, true},
		{"alias cycle unknown", aliasType("loop1"), Named("String"), true, false},
		{"generic alias expands arg", aliasTypeArgs("list", Named("Integer")), NamedArgs("Array", Named("String")), false, true},
		{"generic alias accepts arg", aliasTypeArgs("list", Named("Integer")), NamedArgs("Array", Named("Integer")), true, true},
		{"contravariant accepts super arg", NamedArgs("Sink", Named("Integer")), NamedArgs("Sink", Named("Numeric")), true, true},
		{"contravariant rejects sub arg", NamedArgs("Sink", Named("Numeric")), NamedArgs("Sink", Named("Integer")), false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ok, known := Compatible(tc.expected, tc.actual, anc)
			if ok != tc.ok || known != tc.known {
				t.Fatalf("Compatible(%s, %s) = %v/%v; want %v/%v", tc.expected.Render(), tc.actual.Render(), ok, known, tc.ok, tc.known)
			}
		})
	}
	// nil ancestry must never panic and remains conservative.
	if ok, known := Compatible(Named("Base"), Named("Child"), nil); !ok || known {
		t.Fatalf("nil ancestry = %v/%v", ok, known)
	}
}

func aliasType(name string) Type { return Type{Kind: Alias, Name: name} }
func aliasTypeArgs(name string, args ...Type) Type {
	return Type{Kind: Alias, Name: name, Args: cloneTypes(args)}
}
func IntersectionType(a, b Type) Type {
	return Type{Kind: Intersection, Left: &a, Right: &b}
}
func TupleType(elems ...Type) Type { return Type{Kind: Tuple, Elements: cloneTypes(elems)} }
func RecordType(fields ...RecordField) Type {
	return Type{Kind: Record, Fields: fields}
}
func field(name string, t Type) RecordField { return RecordField{Name: name, Type: t} }
func procType(ret Type) Type {
	return Type{Kind: Proc, Proc: &Method{Return: ret}}
}

func TestRenderDeterminismAndBounds(t *testing.T) {
	deep := Named("String")
	for i := 0; i < 80; i++ {
		deep = OptionalType(deep)
	}
	if _, known := Compatible(deep, deep, nil); known {
		t.Fatalf("deep type compatibility should remain conservative unknown")
	}
	render := deep.Render()
	if len(render) > 160 {
		t.Fatalf("render not bounded: len=%d %q", len(render), render)
	}
	if render != deep.Render() {
		t.Fatalf("render not deterministic")
	}
	long := Named(strings.Repeat("A", 200)).Render()
	if len(long) != 160 || !strings.HasSuffix(long, "...") {
		t.Fatalf("long render not truncated: len=%d", len(long))
	}
	union := UnionType(Named("Integer"), Named("String"))
	if union.Render() != "Integer | String" {
		t.Fatalf("union render = %q", union.Render())
	}
	rec := RecordType(field("a", Named("String")), RecordField{Name: "b", Optional: true, Type: Named("Integer")})
	if rec.Render() != "{a: String, b?: Integer}" {
		t.Fatalf("record render = %q", rec.Render())
	}
	if OptionalType(Named("Integer")).Render() != "Integer?" {
		t.Fatalf("optional render = %q", OptionalType(Named("Integer")).Render())
	}
	if (Type{Kind: Proc}).Render() != "^(...) -> ..." {
		t.Fatalf("proc render = %q", (Type{Kind: Proc}).Render())
	}
}

func TestRenderUnicodeBoundsAndLiteralSanitization(t *testing.T) {
	long := Named(strings.Repeat("é", 200)).Render()
	if !utf8.ValidString(long) {
		t.Fatalf("truncated render is not valid UTF-8: %q", long)
	}
	if utf8.RuneCountInString(long) > 160 || !strings.HasSuffix(long, "...") {
		t.Fatalf("unicode render bounds/count wrong: runes=%d %q", utf8.RuneCountInString(long), long)
	}
	strLit := LiteralType("string", "bad\x1b[31m\n").Render()
	if strings.ContainsAny(strLit, "\x1b\n") || !strings.Contains(strLit, `\x1b`) {
		t.Fatalf("string literal not sanitized: %q", strLit)
	}
	symLit := LiteralType("symbol", "bad\x1b").Render()
	if strings.ContainsAny(symLit, "\x1b\n") || !strings.HasPrefix(symLit, ":") {
		t.Fatalf("symbol literal not sanitized: %q", symLit)
	}
	intLit := LiteralType("integer", "1\x1b").Render()
	if strings.ContainsRune(intLit, '\x1b') || !strings.Contains(intLit, `\x1b`) {
		t.Fatalf("integer literal not sanitized: %q", intLit)
	}
}
