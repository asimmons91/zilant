package rbssyntax

// DeclKind identifies a normalized RBS declaration.
type DeclKind string

const (
	DeclClass       DeclKind = "class"
	DeclModule      DeclKind = "module"
	DeclInterface   DeclKind = "interface"
	DeclTypeAlias   DeclKind = "type-alias"
	DeclConstant    DeclKind = "constant"
	DeclGlobal      DeclKind = "global"
	DeclClassAlias  DeclKind = "class-alias"
	DeclModuleAlias DeclKind = "module-alias"
)

// MemberKind identifies a normalized RBS member.
type MemberKind string

const (
	MemberMethod     MemberKind = "method"
	MemberAttribute  MemberKind = "attribute"
	MemberIvar       MemberKind = "ivar"
	MemberCvar       MemberKind = "cvar"
	MemberMixin      MemberKind = "mixin"
	MemberAlias      MemberKind = "alias"
	MemberVisibility MemberKind = "visibility"
	MemberConstant   MemberKind = "constant"
)

// TypeKind identifies an RBS type expression.
type TypeKind string

const (
	TypeClass        TypeKind = "class"
	TypeInterface    TypeKind = "interface"
	TypeAlias        TypeKind = "alias"
	TypeVariable     TypeKind = "variable"
	TypeSingleton    TypeKind = "singleton"
	TypeLiteral      TypeKind = "literal"
	TypeUnion        TypeKind = "union"
	TypeIntersection TypeKind = "intersection"
	TypeOptional     TypeKind = "optional"
	TypeRecord       TypeKind = "record"
	TypeTuple        TypeKind = "tuple"
	TypeBase         TypeKind = "base"
	TypeProc         TypeKind = "proc"
)

// File is the normalized RBS file view.
type File struct {
	Span         Span
	Uses         []*UseDirective
	Declarations []*Declaration
	Comments     []Comment
	Annotations  []Annotation
}

// Annotation is a %a{...} style RBS annotation preserved with raw text.
type Annotation struct {
	Span Span
	Raw  string
	Text string
	Kind string // brace, paren, bracket, pipe, angle
}

// UseDirective is a top-level RBS `use` directive.
type UseDirective struct {
	Span        Span
	Clauses     []UseClause
	Annotations []Annotation
}

// UseClause is one comma-separated use clause.
type UseClause struct {
	Span     Span
	Path     string
	Wildcard bool
	Alias    string
}

// TypeParam is a generic type parameter.
type TypeParam struct {
	Span      Span
	Name      string
	Variance  string // "", "in", "out"
	Unchecked bool
	Upper     *Type
	Lower     *Type
	Default   *Type
}

// Declaration is a normalized RBS declaration.
type Declaration struct {
	Kind        DeclKind
	Span        Span
	Name        string
	NameSpan    Span
	TypeParams  []TypeParam
	Super       *Type
	ModuleSelf  []*Type
	Members     []*Member
	Nested      []*Declaration
	Type        *Type
	AliasTarget string
	AliasSpan   Span
	Visibility  string
	Annotations []Annotation
	Comments    []Comment
}

// Member is a normalized RBS class/module/interface member.
type Member struct {
	Kind            MemberKind
	Span            Span
	Visibility      string
	Name            string
	NameSpan        Span
	Target          string
	TargetSpan      Span
	MethodKind      string // instance | singleton | module_function
	MethodTypes     []*MethodType
	OverloadInherit bool
	Type            *Type
	IvarName        string
	IvarOmitted     bool
	AttrKind        string // attr_reader | attr_writer | attr_accessor
	SingletonAttr   bool
	MixinKind       string // include | extend | prepend
	MixinTarget     string
	Override        bool
	Unannotated     bool
	Annotations     []Annotation
	Comments        []Comment
}

// MethodType is a normalized RBS method/proc signature.
type MethodType struct {
	Span        Span
	TypeParams  []TypeParam
	Params      []Param
	Block       *BlockType
	SelfBinding *Type
	Return      *Type
	UntypedArgs bool
	Annotations []Annotation
}

// Param is one method/proc parameter.
type Param struct {
	Span    Span
	Kind    string // req | opt | rest | trailing | key | keyrest
	Name    string
	Keyword string
	Type    *Type
	NoType  bool
}

// BlockType describes a method/proc block signature.
type BlockType struct {
	Span        Span
	Optional    bool
	Params      []Param
	SelfBinding *Type
	Return      *Type
	UntypedArgs bool
}

// RecordField is a record type field.
type RecordField struct {
	Span     Span
	Name     string
	Optional bool
	Type     *Type
}

// Type is a normalized RBS type expression. The active fields depend on Kind.
type Type struct {
	Kind        TypeKind
	Span        Span
	Name        string
	Absolute    bool
	Args        []*Type
	LiteralKind string // string | symbol | integer | boolean
	Value       string
	Elements    []*Type
	Fields      []RecordField
	Left        *Type
	Right       *Type
	Inner       *Type
	Proc        *MethodType
	Base        string
}
