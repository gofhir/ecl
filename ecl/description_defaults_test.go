package ecl_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/gofhir/ecl/ecl"
	"github.com/gofhir/ecl/ecl/ast"
	"github.com/gofhir/ecl/ecl/providertest"
)

// ECL 6.8: "By default, only active descriptions are included in the
// substrate." Every expected set below follows from that sentence applied to
// the fixture, whatever the clause filters on.

const (
	dfRetired = "31000001" // its only description is inactive
	dfMixed   = "31000002" // an inactive description in dfDialectB, and an active one that is not

	dfSynonym    = "900000000000013009"
	dfFSN        = "900000000000003001"
	dfDefinition = "900000000000550004" // no other description has it

	dfModuleA = "32000001"
	dfModuleB = "32000002"
	dfModuleC = "32000003"

	dfDescA = "33000001"
	dfDescB = "33000002"
	dfDescC = "33000003"

	dfDialectA = "34000001" // dfDescA only
	dfDialectB = "34000002" // dfDescB only
	dfDialectC = "34000003" // dfDescC only

	dfNoType = "(< " + dfDialectA + ")" // an operand that names nothing
)

// defaultsRowsProvider holds the two concepts above, with every capability of
// the reference provider.
func defaultsRowsProvider() ecl.DataProvider {
	inactive := false
	member := func(concept, language, description, dialect string) providertest.FixtureDialectMember {
		return providertest.FixtureDialectMember{
			ConceptID: concept, Language: language, DescriptionID: description,
			DialectID: dialect, AcceptabilityID: semPreferred,
		}
	}
	return providertest.NewInMemoryProvider(&providertest.FixtureSpec{
		Concepts: []providertest.FixtureConcept{{ID: dfRetired}, {ID: dfMixed}},
		Descriptions: []providertest.FixtureDescription{
			{ID: dfDescA, Concept: dfRetired, Language: "sv", TypeID: dfDefinition, ModuleID: dfModuleA, EffectiveTime: "20100101", Value: "gammal", Active: &inactive},
			{ID: dfDescB, Concept: dfMixed, Language: "da", TypeID: dfSynonym, ModuleID: dfModuleB, EffectiveTime: "20120101", Value: "foraeldet", Active: &inactive},
			{ID: dfDescC, Concept: dfMixed, Language: "en", TypeID: dfFSN, ModuleID: dfModuleC, EffectiveTime: "20240101", Value: "current"},
		},
		Dialects: []providertest.FixtureDialectMember{
			member(dfRetired, "sv", dfDescA, dfDialectA),
			member(dfMixed, "da", dfDescB, dfDialectB),
			member(dfMixed, "en", dfDescC, dfDialectC),
		},
	})
}

// A defaultsCase is one block's clauses and what they select: by default, and
// with each value of the active filter. Its perDimension is set where the path
// without ecl.DescriptionRowMatcher answers otherwise by default.
type defaultsCase struct {
	clause                         string
	byDefault, any, inactive, only []string
	perDimension                   *perDimensionResult
}

// perDimensionResult is H3: two calls let the dialect and the active flag hold
// on different descriptions of one concept.
type perDimensionResult struct{ byDefault, inactive []string }

func defaultsCases() []defaultsCase {
	retired, mixed, both := []string{dfRetired}, []string{dfMixed}, []string{dfRetired, dfMixed}
	// inactiveOnly selects rows that are inactive, so nothing by default.
	inactiveOnly := func(clause string, ids []string) defaultsCase {
		return defaultsCase{clause: clause, any: ids, inactive: ids}
	}
	// activeOnly selects the one active row.
	activeOnly := func(clause string) defaultsCase {
		return defaultsCase{clause: clause, byDefault: mixed, any: mixed, only: mixed}
	}
	// negated holds on every row but the active one.
	negated := func(clause string) defaultsCase {
		return defaultsCase{clause: clause, any: both, inactive: both}
	}
	return []defaultsCase{
		inactiveOnly(`term = "gammal"`, retired),
		inactiveOnly(`language = sv`, retired),
		inactiveOnly(`typeId = `+dfDefinition, retired),
		inactiveOnly(`moduleId = `+dfModuleA, retired),
		inactiveOnly(`effectiveTime = "20100101"`, retired),
		inactiveOnly(`id = `+dfDescA, retired),
		inactiveOnly(`dialectId = `+dfDialectA, retired),
		inactiveOnly(`term = "foraeldet"`, mixed),
		inactiveOnly(`effectiveTime < "20200101"`, both),

		activeOnly(`term = "current"`),
		activeOnly(`language = en`),

		negated(`term != "current"`),
		negated(`language != en`),
		negated(`typeId != ` + dfFSN),
		negated(`moduleId != ` + dfModuleC),
		negated(`effectiveTime != "20240101"`),
		negated(`id != ` + dfDescC),
		{
			clause: `dialectId != ` + dfDialectC, any: both, inactive: both,
			perDimension: &perDimensionResult{byDefault: mixed, inactive: both},
		},
		{
			clause: `dialectId = ` + dfDialectB, any: mixed, inactive: mixed,
			perDimension: &perDimensionResult{byDefault: mixed, inactive: mixed},
		},
		{
			clause: `dialectId = ` + dfDialectC, byDefault: mixed, any: mixed, only: mixed,
			perDimension: &perDimensionResult{byDefault: mixed, inactive: mixed},
		},
		// A clause that constrains nothing still asks for a description.
		{clause: `typeId != ` + dfNoType, byDefault: mixed, any: both, inactive: both, only: mixed},
	}
}

func TestDescriptionDefaults_ByClause(t *testing.T) {
	for name, perDimension := range map[string]bool{"per row": false, "per dimension": true} {
		t.Run(name, func(t *testing.T) {
			p := defaultsRowsProvider()
			if perDimension {
				p = providertest.WithoutRowMatcher(p)
			}
			for _, tc := range defaultsCases() {
				for suffix, want := range map[string][]string{
					"":                 tc.byDefault,
					", active = *":     tc.any,
					", active = false": tc.inactive,
					", active = true":  tc.only,
				} {
					expr := `* {{ D ` + tc.clause + suffix + ` }}`
					if h3 := tc.perDimension; perDimension && h3 != nil {
						switch suffix {
						case "", ", active = true":
							want = h3.byDefault
						case ", active = false":
							want = h3.inactive
						}
					}
					t.Run(expr, func(t *testing.T) {
						if perDimension && tc.clause == `moduleId != `+dfModuleC {
							_, err := evaluate(p, expr)
							require.ErrorIs(t, err, ecl.ErrUnsupportedFeature, "DescriptionFilterOpts has no negated module")
							return
						}
						got := evalIDs(t, p, expr)
						require.Truef(t, equalIDs(want, got), "%q returns %v, want %v", expr, got, want)
					})
				}
			}
		})
	}
}

func TestDescriptionDefaults_Blocks(t *testing.T) {
	retired, mixed, both := []string{dfRetired}, []string{dfMixed}, []string{dfRetired, dfMixed}
	cases := []semCase{
		// Each block decides for itself.
		{expr: `* {{ D term = "foraeldet", active = false }} {{ D term = "current" }}`, want: mixed},
		{expr: `* {{ D term = "gammal", active = * }} {{ D term = "gammal" }}`, want: nil},
		{expr: `* {{ D active = false }} {{ D language = en }}`, want: mixed},
		// Blocks that constrain nothing else.
		{expr: `* {{ D active = * }}`, want: both},
		{expr: `* {{ D active = * }} {{ D typeId != ` + dfNoType + ` }}`, want: mixed},
		{expr: `* {{ D active = false }}`, want: both},
		{expr: `* {{ D active = true }}`, want: mixed},
		// An unprefixed filter is a description filter.
		{expr: `* {{ term = "gammal" }}`, want: nil},
		{expr: `` + dfRetired + ` {{ D language = sv }}`, want: nil},
		// The concept filters keep both active and inactive concepts (6.9).
		{expr: `* {{ C active = true }}`, want: both},
		{expr: `* {{ C active = false }}`, want: nil},
	}
	t.Run("per row", func(t *testing.T) { runSemCasesOn(t, defaultsRowsProvider(), cases) })
	t.Run("per dimension", func(t *testing.T) {
		runSemCasesOn(t, providertest.WithoutRowMatcher(defaultsRowsProvider()), cases)
	})
	// With the rows alone, the default does not depend on the metadata
	// declaration.
	t.Run("rows without the metadata declaration", func(t *testing.T) {
		base := defaultsRowsProvider()
		p := struct {
			ecl.DataProvider
			ecl.DescriptionRowMatcher
		}{base, base.(ecl.DescriptionRowMatcher)}
		runSemCasesOn(t, p, []semCase{{expr: `* {{ D term = "gammal" }}`, want: nil}, {expr: `* {{ D term = "gammal", active = * }}`, want: retired}})
	})
}

// A filter without an active clause is the filter with `active = true`, and
// where the dialect is out of it, `active = *` is the union of both values.
func TestDescriptionDefaults_Metamorphic(t *testing.T) {
	clauses := []string{
		`term = "gammal"`, `term = "current"`, `term = "foraeldet"`, `term != "current"`,
		`term = ("gammal" "current")`, `language = sv`, `language != en`, `typeId = ` + dfSynonym,
		`typeId != ` + dfNoType, `moduleId = ` + dfModuleB, `effectiveTime >= "20120101"`, `id = ` + dfDescB,
		`dialectId = ` + dfDialectB, `dialectId != ` + dfDialectC,
	}
	blocks := append([]string(nil), clauses...)
	for _, a := range clauses {
		for _, b := range []string{`language = en`, `effectiveTime < "20200101"`, `dialectId = ` + dfDialectA} {
			blocks = append(blocks, a+", "+b)
		}
	}
	for name, p := range map[string]ecl.DataProvider{
		"per row":       defaultsRowsProvider(),
		"per dimension": providertest.WithoutRowMatcher(defaultsRowsProvider()),
	} {
		t.Run(name, func(t *testing.T) {
			answered := 0
			for _, block := range blocks {
				run := func(suffix string) ([]string, error) {
					set, err := evaluate(p, `* {{ D `+block+suffix+` }}`)
					if err != nil {
						return nil, err
					}
					return set.Slice(), nil
				}
				got, err := run("")
				written, werr := run(", active = true")
				if errors.Is(err, ecl.ErrUnsupportedFeature) {
					require.ErrorIsf(t, werr, ecl.ErrUnsupportedFeature, "%q", block)
					continue
				}
				require.NoErrorf(t, err, "%q", block)
				require.NoErrorf(t, werr, "%q", block)
				require.Truef(t, equalIDs(got, written), "%q: %v by default, %v with active = true", block, got, written)
				answered++
				if containsDialect(block) {
					continue
				}
				either, err := run(", active = *")
				require.NoErrorf(t, err, "%q", block)
				inactive, err := run(", active = false")
				require.NoErrorf(t, err, "%q", block)
				union := ecl.NewSetFromSlice(got).Union(ecl.NewSetFromSlice(inactive)).Slice()
				require.Truef(t, equalIDs(either, union), "%q: active = * gives %v, the union of both values %v", block, either, union)
			}
			require.Greater(t, answered, len(blocks)/2, "most blocks must be answered for the relation to say anything")
		})
	}
}

func containsDialect(block string) bool { return strings.Contains(block, "dialectId") }

// A hand-built term filter that sets only the deprecated Term must filter like
// Terms: constraining nothing, the default would answer every active
// description.
func TestDescriptionDefaults_DeprecatedTermOnly(t *testing.T) {
	for name, p := range map[string]ecl.DataProvider{
		"per row":       defaultsRowsProvider(),
		"per dimension": providertest.WithoutRowMatcher(defaultsRowsProvider()),
	} {
		for _, tc := range []struct {
			op, term, matchType string
			want                []string
		}{
			{op: "=", term: "current", want: []string{dfMixed}},
			{op: "=", term: "gammal", want: nil},
			{op: "=", term: "curr*", matchType: "wild", want: []string{dfMixed}},
			{op: "=", term: "curr", matchType: "wild", want: nil},
			{op: "!=", term: "current", want: nil},
		} {
			t.Run(name+" "+tc.op+tc.term, func(t *testing.T) {
				tf := &ast.TermFilter{Op: tc.op, Term: tc.term, MatchType: tc.matchType} //nolint:staticcheck // the deprecated field is the point
				tree := &ast.Filtered{Operand: &ast.Any{}, Filters: []ast.Filter{tf}, Family: ast.FamilyDescription}
				got, err := ecl.Evaluate(context.Background(), tree, p)
				require.NoError(t, err)
				require.Truef(t, equalIDs(tc.want, got.Slice()), "got %v, want %v", got.Slice(), tc.want)
				require.Nil(t, tf.Terms, "the caller's node must not be modified")
				require.Len(t, tree.Filters, 1)
			})
		}
	}
}

// Without Family an active filter reads as the concept's, so it does not
// replace the description default.
func TestDescriptionDefaults_ActiveOfTheConcept(t *testing.T) {
	tree := &ast.Filtered{Operand: &ast.Any{}, Filters: []ast.Filter{
		&ast.TermFilter{Op: "=", Terms: []ast.SearchTerm{{Text: "gammal", MatchType: "match"}}},
		&ast.ActiveFilter{Value: true},
	}}
	got, err := ecl.Evaluate(context.Background(), tree, defaultsRowsProvider())
	require.NoError(t, err)
	require.Empty(t, got.Slice())
}

// descriptionCalls records what the description methods are asked.
type descriptionCalls struct {
	ecl.DataProvider
	calls []any
	fail  error
}

func (d *descriptionCalls) MatchDescription(ctx context.Context, o ecl.DescriptionFilterOpts) (ecl.Set, error) {
	d.calls = append(d.calls, o)
	if d.fail != nil {
		return nil, d.fail
	}
	return d.DataProvider.MatchDescription(ctx, o)
}

func (d *descriptionCalls) MatchDialect(ctx context.Context, c ecl.Set, o ecl.DialectFilterOpts) (ecl.Set, error) {
	d.calls = append(d.calls, o)
	return d.DataProvider.MatchDialect(ctx, c, o)
}

type byIDCalls struct{ *descriptionCalls }

func (d byIDCalls) MatchDescriptionByID(ctx context.Context, o ecl.DescriptionIDFilterOpts) (ecl.Set, error) {
	d.calls = append(d.calls, o)
	return d.DataProvider.(ecl.DescriptionIDProvider).MatchDescriptionByID(ctx, o)
}

type negatingCalls struct{ *descriptionCalls }

func (d negatingCalls) MatchDescriptionNegated(ctx context.Context, o ecl.NegatedDescriptionFilterOpts) (ecl.Set, error) {
	d.calls = append(d.calls, o)
	return d.DataProvider.(ecl.NegatingDescriptionProvider).MatchDescriptionNegated(ctx, o)
}

// A provider that declares neither ecl.DescriptionRowMatcher nor
// ecl.DescriptionMetadataProvider may not combine Active with the other
// fields, so it is asked exactly what it was asked in v1.7.0.
func TestDescriptionDefaults_UndeclaredProviderIsUnchanged(t *testing.T) {
	bare := func(r *descriptionCalls) ecl.DataProvider { return r }
	byID := func(r *descriptionCalls) ecl.DataProvider { return byIDCalls{r} }
	negating := func(r *descriptionCalls) ecl.DataProvider { return negatingCalls{r} }
	match := func(term string) ecl.DescriptionFilterOpts {
		return ecl.DescriptionFilterOpts{Term: term, MatchType: "match"}
	}
	dialect := ecl.DialectFilterOpts{Dialects: []ecl.DialectEntryOpts{{DialectIDs: []string{dfDialectB}}}}
	retired, mixed, both := []string{dfRetired}, []string{dfMixed}, []string{dfRetired, dfMixed}

	for _, tc := range []struct {
		name  string
		wrap  func(*descriptionCalls) ecl.DataProvider
		expr  string
		tree  ast.Expression
		calls []any
		want  []string
		err   error
	}{
		{name: "term", wrap: bare, expr: `* {{ D term = "gammal" }}`, calls: []any{match("gammal")}, want: retired},
		{name: "language", wrap: bare, expr: `* {{ D language = sv }}`, calls: []any{ecl.DescriptionFilterOpts{Languages: []string{"sv"}}}, want: retired},
		{name: "term set", wrap: bare, expr: `* {{ D term = ("gammal" "current") }}`, calls: []any{match("gammal"), match("current")}, want: both},
		{name: "dialect only", wrap: bare, expr: `* {{ D dialectId = ` + dfDialectB + ` }}`, calls: []any{dialect}, want: mixed},
		{name: "nothing constrained", wrap: bare, expr: `* {{ D typeId != ` + dfNoType + ` }}`, err: ecl.ErrUnsupportedFeature},
		{name: "active", wrap: bare, expr: `* {{ D active = false }}`, err: ecl.ErrUnsupportedFeature},
		{name: "negated", wrap: bare, expr: `* {{ D language != sv }}`, err: ecl.ErrUnsupportedFeature},
		{name: "id", wrap: bare, expr: `* {{ D id = ` + dfDescA + ` }}`, err: ecl.ErrUnsupportedFeature},
		{
			name: "id", wrap: byID, expr: `* {{ D id = ` + dfDescA + ` }}`,
			calls: []any{ecl.DescriptionIDFilterOpts{DescriptionIDs: []string{dfDescA}}}, want: retired,
		},
		{
			name: "negated", wrap: negating, expr: `* {{ D language != en }}`,
			calls: []any{ecl.NegatedDescriptionFilterOpts{Opts: ecl.DescriptionFilterOpts{Languages: []string{"en"}}, LanguagesNegated: true}},
			want:  both,
		},
		{
			// The deprecated Term alone constrains nothing on this path.
			name: "deprecated term", wrap: bare,
			tree:  &ast.Filtered{Operand: &ast.Any{}, Family: ast.FamilyDescription, Filters: []ast.Filter{&ast.TermFilter{Op: "=", Term: "gammal"}}}, //nolint:staticcheck // the point
			calls: []any{ecl.DescriptionFilterOpts{}}, want: both,
		},
	} {
		t.Run(tc.name+" "+tc.expr, func(t *testing.T) {
			r := &descriptionCalls{DataProvider: defaultsRowsProvider()}
			tree := tc.tree
			if tree == nil {
				tree = mustParse(t, tc.expr)
			}
			got, err := ecl.Evaluate(context.Background(), tree, tc.wrap(r))
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err)
				require.Empty(t, r.calls)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.calls, r.calls)
			require.Truef(t, equalIDs(tc.want, got.Slice()), "got %v, want %v", got.Slice(), tc.want)
		})
	}
}

// The default changes which error comes first only as writing `active = true`
// does: the description call now precedes the dialect alias.
func TestDescriptionDefaults_ErrorOrderOfTheWrittenClause(t *testing.T) {
	boom := errors.New("boom")
	for _, expr := range []string{`* {{ D dialect = en-gb }}`, `* {{ D dialect = en-gb, active = true }}`} {
		t.Run(expr, func(t *testing.T) {
			p := struct {
				*descriptionCalls
				ecl.DescriptionMetadataProvider
			}{&descriptionCalls{DataProvider: defaultsRowsProvider(), fail: boom}, nil}
			_, err := evaluate(p, expr)
			require.ErrorIs(t, err, boom)
			require.ErrorIs(t, err, ecl.ErrProvider)
		})
	}
}
