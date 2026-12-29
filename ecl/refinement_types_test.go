package ecl_test

import (
	"context"
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gofhir/ecl/ecl"
	"github.com/gofhir/ecl/ecl/ast"
	"github.com/gofhir/ecl/ecl/providertest"
)

const (
	rtT, rtU, rtW = "400001001", "400002001", "400003001" // attribute types
	rtV, rtV2     = "300001001", "300002001"              // values

	rtC1, rtC2, rtC3 = "100001001", "100002001", "100003001"
	rtC4, rtC5, rtC6 = "100004001", "100005001", "100006001"
	rtC7, rtC8, rtC9 = "100007001", "100008001", "100009001"
	rtSource         = "500001001" // outside the focus: the source of the reverse case

	rtFocus = "(" + rtC1 + " OR " + rtC2 + " OR " + rtC3 + " OR " + rtC4 + " OR " + rtC5 +
		" OR " + rtC6 + " OR " + rtC7 + " OR " + rtC8 + " OR " + rtC9 + ")"
)

// rtProvider holds:
//
//	C1  group1: T #5            C6  ungrouped: T "abc"
//	C2  group1: T #6            C7  group1: U=V    group2: W=V
//	C3  nothing                 C8  group1: T=V
//	C4  group1: U=V             C9  group1: T=V, U=V2
//	C5  group1: T=V  group2: U=V2
//	source  ungrouped: U #5, T=V
func rtProvider() ecl.DataProvider {
	concept := func(source, typeID, target string, group int) providertest.FixtureRelationship {
		return providertest.FixtureRelationship{Source: source, TypeID: typeID, Target: target, Group: group}
	}
	concrete := func(source, typeID, kind, value string, group int) providertest.FixtureRelationship {
		return providertest.FixtureRelationship{Source: source, TypeID: typeID, Group: group,
			Concrete: &providertest.FixtureConcrete{Kind: kind, Value: value}}
	}
	spec := &providertest.FixtureSpec{
		Relationships: []providertest.FixtureRelationship{
			concrete(rtC1, rtT, "integer", "5", 1),
			concrete(rtC2, rtT, "integer", "6", 1),
			concept(rtC4, rtU, rtV, 1),
			concept(rtC5, rtT, rtV, 1), concept(rtC5, rtU, rtV2, 2),
			concrete(rtC6, rtT, "string", "abc", 0),
			concept(rtC7, rtU, rtV, 1), concept(rtC7, rtW, rtV, 2),
			concept(rtC8, rtT, rtV, 1),
			concept(rtC9, rtT, rtV, 1), concept(rtC9, rtU, rtV2, 1),
			concrete(rtSource, rtU, "integer", "5", 0), concept(rtSource, rtT, rtV, 0),
		},
	}
	for _, id := range []string{rtT, rtU, rtW, rtV, rtV2, rtC1, rtC2, rtC3, rtC4, rtC5, rtC6, rtC7, rtC8, rtC9, rtSource} {
		spec.Concepts = append(spec.Concepts, providertest.FixtureConcept{ID: id})
	}
	return providertest.NewInMemoryProvider(spec)
}

// ECL 2.3 §6.2: a reverse attribute constrains the SOURCE of the relationship,
// which is a concept, so no concrete literal can satisfy it (#52).
func TestReverseConcreteValueIsUnsupported(t *testing.T) {
	const bad = " R " + rtT + " = #5"
	exprs := []string{
		"* :" + bad,
		"* : R " + rtT + " != #5",
		"* : R " + rtT + " > #4",
		`* : R ` + rtT + ` = "abc"`,
		"* : [0..0]" + bad,
		"* : [1..1]" + bad,
		"(< " + rtC1 + ") :" + bad,              // empty focus
		"* : " + rtW + " = " + rtV2 + "," + bad, // conjunction already empty
		"* : " + rtT + " = #5 OR" + bad,         // disjunction
		"* : (" + bad + " )",                    // parentheses
		"* : " + rtT + " = #5, (" + bad + " OR " + rtU + " = *)",
		"(< " + rtC1 + ") : {" + bad + " }", // group, never reached without focus
		"* : " + rtW + " = " + rtV2 + ", {" + bad + " }",
	}
	forEachMode(t, func(t *testing.T, m providerMode) {
		p := m.wrap(rtProvider())
		for _, expr := range exprs {
			_, err := evaluate(p, expr)
			assert.ErrorIsf(t, err, ecl.ErrUnsupportedFeature, "%s", expr)
		}
	})
}

//nolint:staticcheck // hand-built ASTs exercise the deprecated fields on purpose
func TestReverseConcreteCheckReadsOnlyWhatIsEvaluated(t *testing.T) {
	ref := func(id string) ast.Expression { return &ast.ConceptRef{ID: id} }
	five := &ast.IntegerValue{Value: 5, Text: "5"}
	good := &ast.Attribute{Name: ref(rtT), Op: "=", Value: five}
	bad := &ast.Attribute{Name: ref(rtT), Op: "=", Value: five, Reverse: true}
	eval := func(r *ast.Refinement) (ecl.Set, error) {
		return ecl.Evaluate(context.Background(), &ast.Refined{Focus: ref(rtC1), Refinement: r}, rtProvider())
	}

	// ECL 2.3 §6.2: only R and the concrete value on the SAME attribute clash.
	set, err := evaluate(rtProvider(), "* : R "+rtT+" = (* : "+rtU+" = #5)")
	require.NoError(t, err)
	assert.Equal(t, []string{rtV}, set.Slice())

	// The deprecated fields are hidden by AttrSet, and a nil group is skipped.
	set, err = eval(&ast.Refinement{
		AttrSet:   &ast.AttributeSet{Attr: good},
		Ungrouped: []*ast.Attribute{bad},
		Groups: []*ast.AttributeGroup{nil, {
			AttrSet: &ast.AttributeSet{Attr: good}, Attrs: []*ast.Attribute{bad},
		}},
	})
	require.NoError(t, err)
	assert.Equal(t, []string{rtC1}, set.Slice())

	for name, r := range map[string]*ast.Refinement{
		"Ungrouped":   {Ungrouped: []*ast.Attribute{nil, bad}},
		"group Attrs": {Groups: []*ast.AttributeGroup{{Attrs: []*ast.Attribute{bad}}}},
		"nested":      {Nested: &ast.Refinement{AttrSet: &ast.AttributeSet{Attr: bad}}},
		"conjunction": {Conjunction: []*ast.Refinement{nil, {Ungrouped: []*ast.Attribute{bad}}}},
		"disjunction": {Disjunction: []*ast.Refinement{{Ungrouped: []*ast.Attribute{bad}}}},
		"set items": {AttrSet: &ast.AttributeSet{Op: ast.AttrSetOr, Items: []*ast.AttributeSet{
			nil, {Attr: good}, {Attr: bad},
		}}},
	} {
		_, err := eval(r)
		assert.ErrorIsf(t, err, ecl.ErrUnsupportedFeature, "%s", name)
	}
}

// ECL 2.3 §6.3: a cardinality counts matches, [0..0] counting none — in a
// concept with no value of the type at all as well.
func TestRefinementAnswersByHand(t *testing.T) {
	cases := []struct {
		refinement string
		want       []string
	}{
		{"[0..0] " + rtT + " = #5", []string{rtC2, rtC3, rtC4, rtC5, rtC6, rtC7, rtC8, rtC9}},
		{rtT + " = #5", []string{rtC1}},
		{"* = #5", []string{rtC1}},
		{`* = "abc"`, []string{rtC6}},
		{"(" + rtT + " OR " + rtU + ") >= #5", []string{rtC1, rtC2}},
		{rtT + " = " + rtV, []string{rtC5, rtC8, rtC9}},
		{"{ " + rtT + " = " + rtV + " }", []string{rtC5, rtC8, rtC9}},
		// A group holding only other types has zero matches, so it qualifies.
		{"{ [0..0] " + rtT + " = " + rtV + " }", []string{rtC1, rtC2, rtC4, rtC5, rtC7}},
		{"[0..0] { " + rtT + " = " + rtV + " }", []string{rtC1, rtC2, rtC3, rtC4, rtC6, rtC7}},
		{"[2..*] { [0..0] " + rtT + " = " + rtV + " }", []string{rtC7}},
		{"{ [0..0] " + rtT + " = " + rtV + " OR " + rtU + " = " + rtV2 + " }", []string{rtC1, rtC2, rtC4, rtC5, rtC7, rtC9}},
		// Both clauses in ONE group: the types of both must be fetched.
		{"{ " + rtT + " = " + rtV + ", " + rtU + " = " + rtV2 + " }", []string{rtC9}},
		{"{ " + rtT + " = " + rtV + " OR " + rtU + " = " + rtV2 + " }", []string{rtC5, rtC8, rtC9}},
		{"{ " + rtT + " = " + rtV + ", * = " + rtV2 + " }", []string{rtC9}},
	}
	forEachMode(t, func(t *testing.T, m providerMode) {
		p := m.wrap(rtProvider())
		for _, c := range cases {
			set, err := evaluate(p, rtFocus+" : "+c.refinement)
			require.NoErrorf(t, err, "%s", c.refinement)
			assert.Equalf(t, c.want, set.Slice(), "%s", c.refinement)
		}
	})
}

// emptyGroup reports, for C3, an ungrouped row and a group key with no rows.
type emptyGroup struct{ ecl.DataProvider }

func (e emptyGroup) PropertiesByGroup(ctx context.Context, id string) (map[int][]ecl.Relationship, error) {
	if id == rtC3 {
		return map[int][]ecl.Relationship{0: {{TypeID: rtU, TargetID: rtV}}, 1: {}}, nil
	}
	return e.DataProvider.PropertiesByGroup(ctx, id)
}

func TestEmptyGroupKeyStillCounts(t *testing.T) {
	p := emptyGroup{rtProvider()}
	set, err := evaluate(p, rtC3+" : { [0..0] "+rtT+" = "+rtV+" }")
	require.NoError(t, err)
	assert.Equal(t, []string{rtC3}, set.Slice())

	set, err = evaluate(p, rtC3+" : { "+rtT+" = "+rtV+" }")
	require.NoError(t, err)
	assert.Empty(t, set.Slice())
}

// propertiesSpy records which way the evaluator read relationships. With
// overReturn it answers more types than it was asked for.
type propertiesSpy struct {
	ecl.DataProvider
	calls      []string
	types      [][]string
	overReturn bool
}

func (s *propertiesSpy) PropertiesByGroup(ctx context.Context, id string) (map[int][]ecl.Relationship, error) {
	s.calls = append(s.calls, "PropertiesByGroup")
	return s.DataProvider.PropertiesByGroup(ctx, id)
}

type batchSpy struct{ *propertiesSpy }

func (s batchSpy) PropertiesByGroupBatch(ctx context.Context, ids []string) (map[string]map[int][]ecl.Relationship, error) {
	s.calls = append(s.calls, "Batch")
	return s.DataProvider.(ecl.BatchPropertiesProvider).PropertiesByGroupBatch(ctx, ids)
}

func (s batchSpy) ConcreteValuesBatch(ctx context.Context, ids, typeIDs []string) (map[string]map[string][]ecl.ConcreteValue, error) {
	s.calls = append(s.calls, "ConcreteValuesBatch")
	s.types = append(s.types, typeIDs)
	if s.overReturn {
		typeIDs = []string{rtT, rtU, rtW}
	}
	return s.DataProvider.(ecl.BatchConcreteValuesProvider).ConcreteValuesBatch(ctx, ids, typeIDs)
}

type typedSpy struct{ batchSpy }

func (s typedSpy) PropertiesByGroupOfTypes(ctx context.Context, ids []string, typeIDs ecl.Set) (map[string]map[int][]ecl.Relationship, error) {
	s.calls = append(s.calls, "Typed")
	if typeIDs == nil {
		s.types = append(s.types, nil)
	} else {
		s.types = append(s.types, typeIDs.Slice())
	}
	if s.overReturn {
		return s.DataProvider.(ecl.BatchPropertiesProvider).PropertiesByGroupBatch(ctx, ids)
	}
	return s.DataProvider.(ecl.TypedPropertiesProvider).PropertiesByGroupOfTypes(ctx, ids, typeIDs)
}

func TestWhichPropertiesAreRead(t *testing.T) {
	none := []string{}
	cases := []struct {
		refinement string
		method     string
		types      []string // nil when the method takes none
	}{
		{rtT + " = " + rtV, "Typed", []string{rtT}},
		{rtT + " != " + rtV, "Typed", []string{rtT}},
		{"[0..0] " + rtT + " = *", "Typed", []string{rtT}},
		{"<< 999999001 = " + rtV, "Typed", none}, // a name that matches nothing
		{"* = " + rtV, "Batch", nil},
		{"(*) = " + rtV, "Batch", nil},
		{"{ " + rtT + " = " + rtV + " }", "Typed", []string{rtT}},
		{"[0..0] { " + rtT + " = " + rtV + " }", "Typed", []string{rtT}},
		{"{ " + rtT + " = " + rtV + ", " + rtU + " = " + rtV2 + " }", "Typed", []string{rtT, rtU}},
		{"{ " + rtT + " = " + rtV + " OR " + rtU + " = #5 }", "Typed", []string{rtT, rtU}},
		{"{ [0..0] " + rtT + " = " + rtV + " }", "Batch", nil},
		{"{ [0..0] " + rtT + " = " + rtV + " OR " + rtU + " = " + rtV2 + " }", "Batch", nil},
		{"{ " + rtT + " = " + rtV + ", * = " + rtV2 + " }", "Batch", nil},
		{"{ " + rtT + " = " + rtV + ", * = #5 }", "Batch", nil},
		{rtT + " = #5", "ConcreteValuesBatch", []string{rtT}},
	}
	for _, c := range cases {
		spy := &propertiesSpy{DataProvider: rtProvider()}
		_, err := evaluate(typedSpy{batchSpy{spy}}, rtFocus+" : "+c.refinement)
		require.NoErrorf(t, err, "%s", c.refinement)
		assert.Equalf(t, []string{c.method}, spy.calls, "%s", c.refinement)
		if c.types == nil {
			assert.Emptyf(t, spy.types, "%s", c.refinement)
		} else if assert.Lenf(t, spy.types, 1, "%s", c.refinement) {
			assert.NotNilf(t, spy.types[0], "%s", c.refinement)
			assert.Equalf(t, c.types, spy.types[0], "%s", c.refinement)
		}
	}

	// Without the capability the batch is used, and without that, one call per concept.
	spy := &propertiesSpy{DataProvider: rtProvider()}
	_, err := evaluate(batchSpy{spy}, rtFocus+" : "+rtT+" = "+rtV)
	require.NoError(t, err)
	assert.Equal(t, []string{"Batch"}, spy.calls)

	spy = &propertiesSpy{DataProvider: rtProvider()}
	_, err = evaluate(spy, rtFocus+" : "+rtT+" = "+rtV)
	require.NoError(t, err)
	assert.Equal(t, slices.Repeat([]string{"PropertiesByGroup"}, 9), spy.calls)
}

func TestExtraTypesFromProviderDoNotChangeAnswers(t *testing.T) {
	answers := map[string][]string{
		rtT + " = #5":                    {rtC1},
		"[0..0] " + rtU + " = #5":        {rtC1, rtC2, rtC3, rtC4, rtC5, rtC6, rtC7, rtC8, rtC9},
		rtT + " != " + rtV:               {rtC1, rtC2, rtC6},
		"{ " + rtT + " != " + rtV + " }": {rtC1, rtC2},
		"{ " + rtT + " = " + rtV + " }":  {rtC5, rtC8, rtC9},
	}
	p := typedSpy{batchSpy{&propertiesSpy{DataProvider: rtProvider(), overReturn: true}}}
	for _, refinement := range slices.Sorted(maps.Keys(answers)) {
		set, err := evaluate(p, rtFocus+" : "+refinement)
		require.NoErrorf(t, err, "%s", refinement)
		assert.Equalf(t, answers[refinement], set.Slice(), "%s", refinement)
	}
}

// focusSpy counts the attempts to resolve a wildcard focus.
type focusSpy struct {
	ecl.DataProvider
	calls int
}

func (p *focusSpy) AllConcepts(ctx context.Context) (ecl.Set, error) {
	p.calls++
	return p.DataProvider.AllConcepts(ctx)
}

// The refusal comes before the focus, which can be the whole terminology.
func TestReverseConcreteIsRefusedBeforeReadingTheFocus(t *testing.T) {
	p := &focusSpy{DataProvider: rtProvider()}
	_, err := evaluate(p, "* : R "+rtT+" = #5")
	require.ErrorIs(t, err, ecl.ErrUnsupportedFeature)
	assert.Zero(t, p.calls)
}
