// Package ast defines the AST node types produced by parsing SNOMED CT ECL expressions.
package ast

// Expression is the marker interface for all ECL AST nodes.
type Expression interface {
	eclNode()
}

// --- Hierarchy operators ---.

// DescendantOf represents the < constraint operator.
type DescendantOf struct{ Operand Expression }

// DescendantOrSelfOf represents the << constraint operator.
type DescendantOrSelfOf struct{ Operand Expression }

// ChildOf represents the <! Constraint operator.
type ChildOf struct{ Operand Expression }

// ChildOrSelfOf represents the <<! Constraint operator.
type ChildOrSelfOf struct{ Operand Expression }

// AncestorOf represents the > constraint operator.
type AncestorOf struct{ Operand Expression }

// AncestorOrSelfOf represents the >> constraint operator.
type AncestorOrSelfOf struct{ Operand Expression }

// ParentOf represents the >! Constraint operator.
type ParentOf struct{ Operand Expression }

// ParentOrSelfOf represents the >>! Constraint operator.
type ParentOrSelfOf struct{ Operand Expression }

// --- Set operators ---.

// And represents a conjunction (AND / ,) of two expression constraints.
type And struct{ Left, Right Expression }

// Or represents a disjunction (OR) of two expression constraints.
type Or struct{ Left, Right Expression }

// Minus represents an exclusion (MINUS) of two expression constraints.
type Minus struct{ Left, Right Expression }

// --- Primitives ---.

// ConceptRef represents a SNOMED CT concept reference with an optional display term.
type ConceptRef struct {
	ID   string
	Term string // optional display term (from |...|)
}

// Any represents the wildcard (*) matching all concepts.
type Any struct{}

// Nested represents a parenthesised sub-expression.
type Nested struct{ Inner Expression }

// --- MemberOf ---.

// MemberOf represents the ^ (member of) refset operator.
type MemberOf struct {
	Operand Expression

	// Fields are the member fields named by `^[field1,field2]`. Empty when the
	// operator carries no projection, which selects referencedComponentId.
	Fields []string

	// AllFields records the wildcard projection `^[*]`, which asks for every
	// member field. It is separate from Fields because an empty Fields slice
	// would otherwise be indistinguishable from a plain `^` — and `^[*] X` was
	// silently evaluated as `^ X`, answering a narrower question than the one
	// asked without saying so.
	AllFields bool
}

// --- RefsetContainingAny ---.

// RefsetContainingAny represents the ^R operator.
type RefsetContainingAny struct{ Operand Expression }

// --- Dot notation ---.

// DotExpression represents attribute navigation via the dot (.) Operator.
type DotExpression struct {
	Source    Expression
	Attribute Expression
}

// --- Refinements ---.

// Refined represents an expression constraint with a colon-separated refinement.
type Refined struct {
	Focus      Expression
	Refinement *Refinement
}

// Refinement holds attribute constraints, optionally grouped, with conjunction/disjunction.
type Refinement struct {
	// AttrSet is the boolean tree of the refinement's ungrouped attribute
	// clauses. Prefer it over Ungrouped: a flat slice cannot express OR, so
	// `a = x OR b = y` and `a = x, b = y` were indistinguishable.
	AttrSet *AttributeSet

	Groups []*AttributeGroup

	// Nested is a parenthesised sub-refinement, which the grammar allows as the
	// first operand of a refinement. It is kept as its own node so the
	// parentheses survive: `({A} OR {B}) , C` must stay distinguishable from
	// `{A} , ({B} OR C)`.
	Nested *Refinement

	// Deprecated: use AttrSet. Kept populated for compatibility with readers
	// written against v1.1; it flattens AND and OR into one list and will be
	// removed in v2.
	Ungrouped []*Attribute

	// Conjunction and Disjunction hold the sub-refinements of a
	// conjunctionRefinementSet or disjunctionRefinementSet. The grammar admits
	// one or the other at a level, never both.
	Conjunction []*Refinement
	Disjunction []*Refinement
}

// AttrSetOp is the boolean operator joining the items of an AttributeSet.
type AttrSetOp string

// Operators for AttributeSet.
const (
	AttrSetAnd AttrSetOp = "AND"
	AttrSetOr  AttrSetOp = "OR"
)

// AttributeSet is a boolean tree of attribute clauses. It preserves the operator
// and the parenthesised nesting the ECL grammar allows, which a flat
// []*Attribute cannot express.
//
// Exactly one of Attr or Items is set:
//   - Attr:  a single attribute clause (a leaf)
//   - Items: nested sets combined with Op
//
// Note there is no group leaf. The grammar keeps the two levels apart:
// `subrefinement` admits an eclattributegroup, but `subattributeset` does not,
// so a group can never appear inside an attribute set — it arrives through
// Refinement.Groups or through a sibling sub-refinement instead.
type AttributeSet struct {
	Op    AttrSetOp
	Attr  *Attribute
	Items []*AttributeSet
}

// AttributeGroup represents a curly-brace-grouped set of attributes with optional cardinality.
type AttributeGroup struct {
	// AttrSet is the boolean tree of the group's clauses. Prefer it over Attrs,
	// which cannot express OR.
	AttrSet *AttributeSet

	// Deprecated: use AttrSet. Kept populated for compatibility; removed in v2.
	Attrs       []*Attribute
	Cardinality *Cardinality
}

// Attribute represents a single attribute constraint (name op value).
type Attribute struct {
	Name        Expression
	Op          string     // "=", "!=", "<", "<=", ">", ">="
	Value       Expression // can be ConceptRef, nested Expression, ConcreteValue, or Any
	Reverse     bool       // R prefix
	Cardinality *Cardinality
}

// Cardinality represents a [min..max] cardinality constraint.
//
// Min and Max are int, whose width is the platform's: a bound wider than int is
// a parse error, so the limit is 2^31-1 on a 32-bit build and 2^63-1 on a 64-bit
// one. TODO(v2): make them int64, so the limit is the same everywhere; changing
// the type of an exported field breaks callers, so it waits for a major version.
type Cardinality struct {
	Min int
	Max int // -1 = unbounded (*)
}

// --- Concrete values ---.

// StringValue represents a quoted string literal in an attribute comparison or a
// member field filter.
type StringValue struct {
	// Value is the text without its quotes.
	//
	// In an attribute comparison it is decoded: no escapes. Writing it back as
	// ECL means escaping `"` and `\` with a backslash. A text of the form
	// alias#code must also be written twice in a set, ("alias#code"
	// "alias#code"), or it is read as an alternate identifier.
	//
	// In a member field filter the rules above do not hold. A time comparison
	// holds the date as written. A string comparison holds the text of the search
	// term: a wild: term is not fully decoded, `{{ M mapTarget = wild:"a\*b" }}`
	// keeps the backslash, and a match term loses its surrounding spaces.
	Value string
}

// StringSetValue represents a set of quoted string literals in an attribute
// comparison, `("a" "b")`: "=" matches any of them and "!=" none of them.
//
// A lone "alias#code" in parentheses is read as an alternate identifier, not as
// a set of one text, because the grammar allows both; a set of two or more can
// only be texts.
type StringSetValue struct {
	// Values are decoded texts, as StringValue.Value is.
	Values []string
}

// IntegerValue represents an integer literal in an attribute comparison.
type IntegerValue struct {
	// Value is the literal as an int, whose width is the platform's: a literal
	// wider than int is a parse error, so Value is always the number written,
	// but the limit is 2^31-1 on a 32-bit build and 2^63-1 on a 64-bit one.
	// TODO(v2): make it int64, so the limit is the same everywhere; changing the
	// type of an exported field breaks callers, so it waits for a major version.
	Value int

	// Text is the literal as written, without the "#". Comparisons use it, so
	// they are exact whatever Value's width. It wins over Value, except where
	// Value is non-zero and no longer what Text says, which reads as a node
	// edited after parsing. To change a parsed node's number, set Value and
	// clear Text: an edit to zero cannot be told from a node that sets only Text.
	Text string
}

// DecimalValue represents a decimal literal in an attribute comparison.
type DecimalValue struct {
	// Value is the nearest float64, which cannot hold every decimal.
	Value float64

	// Text is the literal as written, without the "#". Comparisons use it, so
	// `#0.1` means exactly one tenth. It wins over Value, except where Value is
	// non-zero and no longer what Text says, which reads as a node edited after
	// parsing. To change a parsed node's number, set Value and clear Text.
	Text string
}

// BooleanValue represents a boolean literal in an attribute comparison.
type BooleanValue struct{ Value bool }

// --- Filters ---.

// Filtered represents an expression constraint with one or more filter constraints.
//
// The parser emits one Filtered per filter block, nested in source order,
// because each block is satisfied on its own: two description blocks may be
// satisfied by different descriptions, and two `{{ M … }}` blocks by different
// member rows, while the clauses of one block must hold on the same one. The
// `{{ M … }}` blocks are innermost, directly over the MemberOf they filter;
// over a field projection they all hold on the projected row.
type Filtered struct {
	Operand Expression
	Filters []Filter

	// Family is the filter constraint the clauses came from. It is what tells
	// `{{ D active = false }}` (a description) from `{{ C active = false }}` (a
	// concept): ActiveFilter, ModuleFilter and EffectiveTimeFilter are shared by
	// all three families. Empty, as in a hand-built tree, reads those three as
	// concept filters, which is how they were read before the field existed.
	// The other rules of a block apply whatever the family: a node holds ONE
	// block, so a hand-built node that flattens several description blocks is
	// read as one block, and two term clauses in it are reported unsupported.
	Family FilterFamily
}

// FilterFamily names the filter constraint a Filtered came from.
type FilterFamily string

// The three filter constraints of the grammar. `{{ … }}` with no prefix is a
// description filter constraint: the grammar makes D optional and C and M
// mandatory.
const (
	FamilyDescription FilterFamily = "description"
	FamilyConcept     FilterFamily = "concept"
	FamilyMember      FilterFamily = "member"
)

// Filter is a marker interface for filter constraint nodes.
type Filter interface {
	Expression
	filterKind() string
}

// SearchTerm is one search term of a term filter, with the search style the
// grammar declared for it.
type SearchTerm struct {
	// Text is the term with its escape sequences decoded, except that a wild
	// term keeps `\*` as-is so a literal asterisk stays distinguishable from a
	// wildcard. A decoded `\\` looks the same there: see WildPattern.
	Text string

	// MatchType is "match" (word match, the default) or "wild" (glob).
	MatchType string

	// WildPattern is a wild term without that ambiguity: `*` is the wildcard,
	// `\*` a literal asterisk, `\\` a literal backslash, and the quote is
	// decoded. The parser sets it for wild terms only.
	//
	// The evaluator uses it only while it agrees with Text, so editing Text
	// alone keeps what the new Text means. To write a literal backslash before
	// a wildcard or an asterisk by hand, set both fields.
	WildPattern string
}

// TermFilter represents a description term filter ({{ term = "..." }}).
//
// The grammar allows a SET of terms — `{{ term = ("heart" "attack") }}` — with
// any-of semantics, and each member may declare its own search style. Terms
// carries them all.
type TermFilter struct {
	Op string // "=" or "!="

	// Terms holds every search term, with any-of semantics.
	Terms []SearchTerm

	// Deprecated: use Terms. Holds the first term, and cannot represent a set.
	Term string
	// Deprecated: use Terms. Holds the first term's match type.
	MatchType string
}

// TypeFilter represents a description type filter.
type TypeFilter struct {
	Op    string       // "=" or "!="
	Types []Expression // concept references for description type IDs
}

// LanguageFilter represents a description language filter.
type LanguageFilter struct {
	Op        string
	Languages []string
}

// DialectFilter represents a description dialect filter.
type DialectFilter struct {
	Op string

	// Dialects holds the entries of the dialectId form, which names language
	// reference sets by SCTID.
	Dialects []DialectEntry

	// Aliases holds the entries of the alias form (`dialect = en-gb`). It is
	// separate from Dialects because an alias is not a concept reference: mapping
	// it to a language reference set's SCTID is terminology data, which the
	// evaluator obtains from an optional provider capability.
	Aliases []DialectAliasEntry
}

// DialectAliasEntry pairs a dialect alias with its optional acceptabilities.
type DialectAliasEntry struct {
	// Alias is the language-reference-set alias as written, e.g. "en-gb". Case is
	// preserved; resolution is the provider's business.
	Alias string

	// Acceptabilities holds every acceptability the entry names, with any-of
	// semantics, exactly as in DialectEntry.
	Acceptabilities []Expression
}

// DialectEntry pairs a dialect (concept ref or alias) with its optional
// acceptabilities.
type DialectEntry struct {
	Dialect Expression // concept ref or alias

	// Acceptabilities holds every acceptability the entry names, with any-of
	// semantics. The grammar allows a set: `(preferred acceptable)`.
	Acceptabilities []Expression

	// Deprecated: use Acceptabilities. Holds the first one only.
	Acceptability Expression
}

// ActiveFilter represents an active status filter.
type ActiveFilter struct {
	Value bool

	// Any is `active = *`: either value. It is not "no clause": a description
	// block still asks for a description, and a member block lets the filter,
	// not the active-members default of `^`, decide which rows count. Value is
	// true alongside it, which is how the form was represented before.
	Any bool
}

// ModuleFilter represents a module filter.
type ModuleFilter struct {
	Op string

	// Modules holds every module the filter names, with any-of semantics. The
	// grammar allows a set: `{{ C moduleId = (900000000000207008 900000000000012004) }}`.
	Modules []Expression

	// Deprecated: use Modules. Holds the first module only.
	Module Expression
}

// EffectiveTimeFilter represents an effective time filter.
type EffectiveTimeFilter struct {
	Op string

	// Values holds every time value the filter names, with any-of semantics.
	Values []string

	// Deprecated: use Values. Holds the first value only.
	Value string
}

// ConceptActiveFilter is an alias for ActiveFilter used in concept filter constraints.
type ConceptActiveFilter = ActiveFilter

// ConceptModuleFilter is an alias for ModuleFilter used in concept filter constraints.
type ConceptModuleFilter = ModuleFilter

// ConceptEffectiveTimeFilter is an alias for EffectiveTimeFilter in concept filter constraints.
type ConceptEffectiveTimeFilter = EffectiveTimeFilter

// DefinitionStatusFilter represents a concept definition status filter.
type DefinitionStatusFilter struct {
	Op string

	// Values holds every definition status the filter names, with any-of
	// semantics.
	Values []Expression

	// Deprecated: use Values. Holds the first value only.
	Value Expression
}

// DescriptionIDFilter represents a description identifier filter
// ({{ D id = 123456789012 }}).
type DescriptionIDFilter struct {
	Op  string // "=" or "!="
	IDs []string
}

// MemberFieldFilter represents a member field filter in member filter constraints.
type MemberFieldFilter struct {
	FieldName string
	Op        string
	Value     Expression // concept ref set or expression constraint
}

// --- History supplement ---.

// HistorySupplement represents the {{ +HISTORY }} supplement.
type HistorySupplement struct {
	Operand Expression
	Profile string // "HISTORY-MIN", "HISTORY-MOD", "HISTORY-MAX", or "" for default
}

// --- v2.2 ---.

// AltIdentifier represents an alternative identifier (scheme#code).
type AltIdentifier struct {
	Scheme string
	Code   string
	Term   string
}

// Top represents the !!> (top) constraint operator.
type Top struct {
	Operand Expression
}

// Bottom represents the !!< (bottom) constraint operator.
type Bottom struct {
	Operand Expression
}

// --- eclNode() implementations ---.

func (*DescendantOf) eclNode()           {}
func (*DescendantOrSelfOf) eclNode()     {}
func (*ChildOf) eclNode()                {}
func (*ChildOrSelfOf) eclNode()          {}
func (*AncestorOf) eclNode()             {}
func (*AncestorOrSelfOf) eclNode()       {}
func (*ParentOf) eclNode()               {}
func (*ParentOrSelfOf) eclNode()         {}
func (*And) eclNode()                    {}
func (*Or) eclNode()                     {}
func (*Minus) eclNode()                  {}
func (*ConceptRef) eclNode()             {}
func (*Any) eclNode()                    {}
func (*Nested) eclNode()                 {}
func (*MemberOf) eclNode()               {}
func (*RefsetContainingAny) eclNode()    {}
func (*DotExpression) eclNode()          {}
func (*Refined) eclNode()                {}
func (*Refinement) eclNode()             {}
func (*AttributeSet) eclNode()           {}
func (*AttributeGroup) eclNode()         {}
func (*Attribute) eclNode()              {}
func (*Cardinality) eclNode()            {}
func (*StringValue) eclNode()            {}
func (*StringSetValue) eclNode()         {}
func (*IntegerValue) eclNode()           {}
func (*DecimalValue) eclNode()           {}
func (*BooleanValue) eclNode()           {}
func (*Filtered) eclNode()               {}
func (*SearchTerm) eclNode()             {}
func (*TermFilter) eclNode()             {}
func (*DescriptionIDFilter) eclNode()    {}
func (*TypeFilter) eclNode()             {}
func (*LanguageFilter) eclNode()         {}
func (*DialectFilter) eclNode()          {}
func (*DialectEntry) eclNode()           {}
func (*ActiveFilter) eclNode()           {}
func (*ModuleFilter) eclNode()           {}
func (*EffectiveTimeFilter) eclNode()    {}
func (*DefinitionStatusFilter) eclNode() {}
func (*MemberFieldFilter) eclNode()      {}
func (*HistorySupplement) eclNode()      {}
func (*AltIdentifier) eclNode()          {}
func (*Top) eclNode()                    {}
func (*Bottom) eclNode()                 {}

// --- filterKind() implementations ---.

func (*TermFilter) filterKind() string             { return "term" }
func (*DescriptionIDFilter) filterKind() string    { return "descriptionId" }
func (*TypeFilter) filterKind() string             { return "type" }
func (*LanguageFilter) filterKind() string         { return "language" }
func (*DialectFilter) filterKind() string          { return "dialect" }
func (*ActiveFilter) filterKind() string           { return "active" }
func (*ModuleFilter) filterKind() string           { return "module" }
func (*EffectiveTimeFilter) filterKind() string    { return "effectiveTime" }
func (*DefinitionStatusFilter) filterKind() string { return "definitionStatus" }
func (*MemberFieldFilter) filterKind() string      { return "memberField" }
