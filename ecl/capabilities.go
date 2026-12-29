package ecl

import "context"

// This file declares OPTIONAL capabilities a DataProvider may implement.
//
// The evaluator type-asserts for each one and falls back to the DataProvider
// method when it is absent, so implementing them is never required and never a
// breaking change — the same shape the standard library uses for io.ReaderFrom or
// http.Flusher.
//
// They exist because some things cannot be expressed through DataProvider as it
// stands, and widening that interface would break every implementation:
//
//   - PropertiesByGroup and ConcreteValues are per-concept BY SIGNATURE, so a
//     broad refinement issues one query per focus concept. Against SNOMED
//     International, `< 404684003 : 363698007 = *` is ~110,000 round trips.
//   - PropertiesByGroup has no way to say which attribute types matter, so a
//     refinement naming one type still reads every relationship.
//   - RelationshipTargets returns a Set, losing the inbound multiplicity that a
//     cardinality on a reverse attribute needs and the per-type total that "!="
//     needs. Those forms return ErrUnsupportedFeature without this.
//   - DescriptionFilterOpts has no way to say "match rows that do NOT satisfy
//     this", so a negated description filter returns ErrUnsupportedFeature.
//   - A dialect ALIAS is not a concept reference, and resolving it to a language
//     reference set is terminology data no parser can compute.
//   - DescriptionFilterOpts has no field for a description's own SCTID, and
//     adding one would make the constraint vanish for every existing provider.
//   - A reference set member has columns other than the member itself, and which
//     of them hold a component id depends on the reference set descriptor.
//
// Note what is NOT here. A filter value SET — `{{ D term = ("a" "b") }}`,
// `{{ C effectiveTime = ("20240131" "20230731") }}` — has any-of semantics, so it
// is the union of the single-value filters and the evaluator decomposes it into
// one call per value. That needs no capability and works with every provider. A
// Terms or EffectiveTimes field would have been worse than useless: every existing
// implementation would ignore it in silence, and the filter would quietly match on
// one value out of the set.
//
// Implement the ones your storage can answer efficiently and leave the rest.
//
// The bundled providertest.VerifyContract has a check per capability: when it
// finds one, it asserts the capability AGREES with the required method it
// accelerates. That is the failure mode worth guarding — the evaluator prefers the
// capability, so a batch that disagrees with its per-concept equivalent silently
// decides every answer, and nothing else would notice.

// BatchPropertiesProvider answers PropertiesByGroup for many concepts at once.
//
// Implement it to collapse the evaluator's per-concept loop over refinements into
// one query. A refinement over N focus concepts costs one call instead of N.
//
// The result must contain an entry for every requested concept that has any
// relationship; a concept with none may be absent or map to an empty map. Group 0
// means "ungrouped", as in PropertiesByGroup.
type BatchPropertiesProvider interface {
	PropertiesByGroupBatch(ctx context.Context, conceptIDs []string) (map[string]map[int][]Relationship, error)
}

// TypedPropertiesProvider answers PropertiesByGroupBatch limited to the given
// attribute types.
//
// Implement it so a refinement reads only the rows it can match, rather than
// every attribute of every focus concept. The result holds what
// PropertiesByGroup would return for each concept, without the rows of other
// types; a group or a concept left with none may be absent. The set typeIDs is
// never nil, and an empty one asks for no type at all.
//
// It is never called when the types cannot be restricted — an attribute named
// `*`, or a group condition such as `{ [0..0] a = x }` that a group of other
// types satisfies — so implement BatchPropertiesProvider as well, or those
// refinements fall back to one PropertiesByGroup call per concept.
type TypedPropertiesProvider interface {
	PropertiesByGroupOfTypes(ctx context.Context, conceptIDs []string, typeIDs Set) (map[string]map[int][]Relationship, error)
}

// BatchConcreteValuesProvider answers ConcreteValues for many (concept, type)
// pairs at once.
//
// Implement it to collapse the per-concept, per-type loop the concrete-value
// comparison would otherwise perform: without it, a wildcard attribute type over
// N concepts and T types costs N×T calls.
//
// The outer key is the concept ID and the inner key the attribute type ID. A pair
// with no values may be absent.
type BatchConcreteValuesProvider interface {
	ConcreteValuesBatch(ctx context.Context, conceptIDs, typeIDs []string) (map[string]map[string][]ConcreteValue, error)
}

// InboundRelationshipsProvider returns the relationships pointing AT each of the
// given concepts, preserving multiplicity.
//
// Implement it to enable the reverse-attribute forms the evaluator otherwise
// reports as unsupported:
//
//	[m..n] R attr = value      needs the inbound count
//	R attr != value            needs the per-type inbound total
//
// It does not unlock a reverse attribute inside an attribute group: that form is
// rejected because grouping has no meaning there, not for want of data.
//
// The key is the TARGET concept — the one being pointed at — and the value every
// relationship whose target it is and whose type is in typeIDs. A concept with no
// inbound relationship of those types may be absent.
//
// This is the piece RelationshipTargets cannot supply: it returns a Set, so it
// answers "which concepts are pointed at" but not "how many times, and by what".
type InboundRelationshipsProvider interface {
	InboundRelationships(ctx context.Context, targetIDs Set, typeIDs Set) (map[string][]InboundRelationship, error)
}

// InboundRelationship is one relationship pointing at a concept.
type InboundRelationship struct {
	// SourceID is the concept the relationship comes from.
	SourceID string

	// TypeID is the attribute type.
	TypeID string
}

// NegatingDescriptionProvider evaluates a description filter whose clauses may be
// negated at the ROW level.
//
// Implement it to enable `{{ D term != … }}`, `{{ D language != … }}` and
// `{{ D type != … }}`, which the evaluator otherwise reports as unsupported.
//
// Row-level is the whole point and cannot be emulated with set arithmetic: a
// negated description filter selects concepts that HAVE a description failing the
// comparison, so a concept with both an FSN and a Spanish synonym satisfies
// `language != es` through its FSN. Subtracting the concepts that have a Spanish
// description removes it, which is why the evaluator refuses to do that.
type NegatingDescriptionProvider interface {
	MatchDescriptionNegated(ctx context.Context, filter NegatedDescriptionFilterOpts) (Set, error)
}

// NegatedDescriptionFilterOpts carries a description filter in which each
// dimension states its own polarity.
//
// A concept matches when it has at least ONE description satisfying every
// dimension that is set, reading each through its Negate flag.
type NegatedDescriptionFilterOpts struct {
	// Opts holds the values to compare against, with the same any-of semantics
	// as DescriptionFilterOpts.
	Opts DescriptionFilterOpts

	// TermNegated inverts the Term comparison: match a description whose term
	// does NOT satisfy it.
	TermNegated bool

	// TypeIDsNegated inverts the TypeIDs comparison: match a description whose
	// type is NOT among them.
	TypeIDsNegated bool

	// LanguagesNegated inverts the Languages comparison.
	LanguagesNegated bool
}

// DialectAliasResolver maps a dialect alias to the language reference sets it
// names.
//
// Implement it to enable the alias form of the dialect filter:
//
//	{{ D dialect = en-gb }}
//	{{ D dialect = (en-gb en-us) }}
//
// Without it that form returns ErrUnsupportedFeature, while the explicit
// `dialectId = 900000000000508004` form always works.
//
// The mapping is terminology data, not something a parser can compute. Only the
// international English aliases are universal — every national dialect uses a
// language reference set in its own namespace, and the same alias can mean
// different refsets in different editions — so a table built into this library
// would resolve some expressions and silently mis-resolve others.
//
// Aliases are passed as written, so an implementation must decide its own case
// handling; "en-GB" and "en-gb" name the same reference set in practice. The
// result maps each alias to the SCTIDs of its language reference sets; an alias
// may legitimately map to several. An alias the implementation does not know must
// be ABSENT from the map rather than mapped to an empty slice: absent means "I
// cannot resolve this", which the evaluator reports, whereas silently dropping it
// would widen the query to every dialect.
type DialectAliasResolver interface {
	ResolveDialectAliases(ctx context.Context, aliases []string) (map[string][]string, error)
}

// DescriptionIDProvider evaluates a description filter that constrains the
// description's own SCTID.
//
// Implement it to enable `{{ D id = 12345 }}` and `{{ D id != 12345 }}`, which
// the evaluator otherwise reports as unsupported.
//
// It is a capability rather than a field on DescriptionFilterOpts for the reason
// every other one here exists: a new field is silently ignored by every provider
// written against the current contract, so the id constraint would simply vanish
// and the filter would return every concept satisfying the OTHER clauses. That is
// not a smaller answer, it is a WIDER one — the failure mode this package refuses
// everywhere — and it is exactly what the description id filter used to do before
// it was rejected outright.
//
// The constraint is per description ROW, like negation: the same description must
// carry one of the listed ids AND satisfy Opts. A concept whose FSN has the id and
// whose synonym has the term does not match `{{ D id = X, term = "y" }}`.
type DescriptionIDProvider interface {
	MatchDescriptionByID(ctx context.Context, filter DescriptionIDFilterOpts) (Set, error)
}

// DescriptionIDFilterOpts carries a description id constraint alongside the rest
// of the description filter.
type DescriptionIDFilterOpts struct {
	// Opts holds the sibling clauses — term, type, language and the rest — which
	// the SAME description row must also satisfy.
	Opts DescriptionFilterOpts

	// DescriptionIDs are the description SCTIDs to match, with any-of semantics.
	// Never empty when the evaluator calls this.
	DescriptionIDs []string

	// Negate inverts the id comparison: match a description whose id is NOT among
	// DescriptionIDs. It does not invert Opts, whose clauses stay positive —
	// negating those needs NegatingDescriptionProvider, and the evaluator reports
	// the combination rather than guessing which of the two should win.
	Negate bool
}

// RefsetFieldProjector returns the values of ONE reference set member field.
//
// Implement it to enable the projection form of the memberOf operator:
//
//	^ [targetComponentId] 900000000000527005 |SAME AS association reference set|
//
// which is how the specification's own examples ask "what replaced this inactive
// concept?" — the members are the historical concepts, and the answer wanted is
// the field pointing at their replacements, not the members themselves.
//
// # One field, and it must hold concept ids
//
// `^[a,b]` names several fields and is inherently TABULAR: two columns cannot be
// a Set, and picking one or unioning them would answer a different question. The
// evaluator reports that form rather than choosing, and so does `^[*]`.
//
// A field holding something other than a component id — mapTarget, mapAdvice,
// mapPriority — cannot be a Set of concept ids either. The evaluator cannot know
// which fields those are, since it depends on the reference set's descriptor, so
// the implementation is the one that must refuse.
//
// Refuse by returning an error that WRAPS ErrUnsupportedFeature, naming the
// field. That is not decoration: the evaluator passes such an error through
// without adding ErrProvider, so a caller mapping sentinels to HTTP answers says
// 501 for an expression that will never work rather than 503 for a backend that
// is perfectly healthy. Returning the empty Set instead would be worse than
// either — it reads as "no members matched", and a caller would take it for an
// answer.
//
// # The member filter travels with the projection
//
// A `{{ M ... }}` constraint on the same expression restricts which member ROWS
// are projected, so it arrives in Filters rather than being applied afterwards.
// Applying it afterwards would filter the projected VALUES, which are a different
// column of a different row — the whole point of the example above is that the
// filter names referencedComponentId while the result is targetComponentId.
type RefsetFieldProjector interface {
	ProjectRefsetField(ctx context.Context, opts RefsetProjectionOpts) (Set, error)
}

// RefsetProjectionOpts describes a reference set field projection.
type RefsetProjectionOpts struct {
	// RefsetIDs are the reference sets whose members to project, with any-of
	// semantics.
	RefsetIDs []string

	// Field is the member field to return, e.g. "targetComponentId". Never empty.
	Field string

	// Filters are the `{{ M ... }}` clauses that must ALL hold on the same member
	// row as the projected field. Empty when the expression has none.
	Filters []MemberFilterOpts
}

// MemberRowColumnsProvider declares that RefsetMembersFiltered — and
// ProjectRefsetField, where implemented — answer the three columns every
// reference set member row has, under their RF2 names: "active" ("1" or "0"),
// "moduleId" and "effectiveTime" (YYYYMMDD). See MemberFilterOpts.
//
// Implement it to enable `{{ M active = … }}`, `{{ M moduleId = … }}` and
// `{{ M effectiveTime = … }}`. Without it those filters report
// ErrUnsupportedFeature: a provider written before they were sent would look the
// columns up as additional fields, find none, and answer the empty set — a wrong
// answer nobody would notice, where a refusal says what is missing.
type MemberRowColumnsProvider interface {
	// AnswersMemberRowColumns is a declaration, not a query; the evaluator
	// only checks that it exists.
	AnswersMemberRowColumns()
}

// MemberSearchTermsProvider declares that RefsetMembersFiltered and, when
// implemented, ProjectRefsetField honor MemberFilterOpts.Terms. Without it a
// string search on a member field reports ErrUnsupportedFeature, since even
// a single unqualified term asks for word prefixes, not equality.
type MemberSearchTermsProvider interface {
	AnswersMemberSearchTerms()
}

// DescriptionMetadataProvider declares that MatchDescription and its
// capability variants honor the description metadata fields of
// DescriptionFilterOpts: Active, ModuleIDs and EffectiveTime/EffectiveTimeOp.
//
// Implement it to enable `{{ D active = … }}`, `{{ D moduleId = … }}` and
// `{{ D effectiveTime … }}` — and the same filters with no prefix, which the
// grammar makes description filters. The fields have always been in the
// contract, but the evaluator did not send them until these filters were read
// as description filters, so a provider written before may ignore them and
// answer every description. Without the declaration those filters report
// ErrUnsupportedFeature instead.
//
// The declaration also covers combining Active with the other fields: the
// evaluator adds Active = true to a description block that has no active
// clause, because only active descriptions are matched by default. A provider
// implementing neither this nor DescriptionRowMatcher is sent no such default,
// and so may answer from inactive descriptions.
type DescriptionMetadataProvider interface {
	// AnswersDescriptionMetadata is a declaration, not a query; the evaluator
	// only checks that it exists.
	AnswersDescriptionMetadata()
}

// DescriptionRowMatcher evaluates a whole `{{ D … }}` block on single
// description rows: the concepts having ONE description that satisfies every
// clause of the block.
//
// Without it the evaluator answers a block from separate calls — the clauses
// MatchDescription carries in one call, the dialect clauses through
// MatchDialect, each value set fanned out — and intersects them at concept
// level. That cannot express two clauses on the same dimension (two term
// clauses must hold on one row, and DescriptionFilterOpts carries one term),
// and it lets a term and a dialect, or an active flag and a dialect, be
// satisfied by DIFFERENT descriptions of the concept. With it, the block
// travels whole and the provider decides per row, so both work.
//
// When a provider implements it, the evaluator sends it every description
// block and the other description methods and capabilities are not consulted
// for blocks. Implementing it declares that EVERY condition of
// DescriptionRowFilter is honored: a field the provider ignored would widen
// the answer without a word, so a provider that cannot test one dimension per
// row should not implement it. VerifyContract checks each dimension.
type DescriptionRowMatcher interface {
	MatchDescriptionRows(ctx context.Context, filter DescriptionRowFilter) (Set, error)
}

// DescriptionRowFilter is one description block. A description row matches
// when EVERY condition, in every list, holds on it; a filter with no condition
// at all asks for any description. Each condition is any-of over its own
// values, and Negate inverts it for that row only.
type DescriptionRowFilter struct {
	// Concepts are the candidates the block filters. The answer is read as a
	// subset of them, and a provider should use them to scope its query; nil
	// means every concept.
	Concepts Set

	Terms []TermCondition

	// Types, Languages, Modules and IDs compare the row's typeId, languageCode,
	// moduleId and its own SCTID with the condition's values.
	Types     []ValueCondition
	Languages []ValueCondition
	Modules   []ValueCondition
	IDs       []ValueCondition

	// EffectiveTimes compare the row's effectiveTime (YYYYMMDD).
	EffectiveTimes []TimeCondition

	// Active, when non-nil, is the row's own active flag. It is true for a block
	// with no active clause; nil means the block wrote `active = *`.
	Active *bool

	// Dialects are the row's own language reference set memberships.
	Dialects []DialectCondition
}

// TermCondition holds on a row whose term matches any of Terms, or none of
// them when Negate is set.
type TermCondition struct {
	Terms  []SearchTermOpts
	Negate bool
}

// SearchTermOpts is one search term: Term with its MatchType, "match" (word
// prefix, the default) or "wild" (glob), as in DescriptionFilterOpts.
type SearchTermOpts struct {
	Term      string
	MatchType string
	// WildPattern is set for a "wild" term, as in DescriptionFilterOpts.
	WildPattern string
}

// ValueCondition holds on a row whose value is one of Values, or none of them
// when Negate is set. A row without the value satisfies the negated form only.
type ValueCondition struct {
	Values []string
	Negate bool
}

// TimeCondition holds on a row whose effectiveTime compares with Op ("=",
// "<", ">=", …) to any of Values; with "!=" it holds when the time equals none
// of them. A row with no effectiveTime satisfies no TimeCondition.
type TimeCondition struct {
	Values []string
	Op     string
}

// DialectCondition holds on a row that is a member of a reference set of any
// entry, with one of the entry's acceptabilities when it names any. With Negate
// it holds on a row that has a language reference set membership NOT matching
// any entry — acceptable in another dialect — as MatchDialect reads "!=": a
// description preferred in en-GB and acceptable in en-US satisfies
// `dialectId != en-GB` through its en-US membership, and one with no
// membership at all satisfies neither form.
type DialectCondition struct {
	Entries []DialectEntryOpts
	Negate  bool
}
