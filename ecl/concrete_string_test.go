package ecl_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gofhir/ecl/ecl"
	"github.com/gofhir/ecl/ecl/ast"
	"github.com/gofhir/ecl/ecl/providertest"
)

const (
	csT, csV = "400001001", "300001001" // attribute type, concept value

	csS1, csS2, csS3, csS4  = "100001001", "100002001", "100003001", "100004001"
	csS5, csS6, csS7, csS8  = "100005001", "100006001", "100007001", "100008001"
	csS9, csS10, csS11      = "100009001", "100010001", "100011001"
	csLText, csLConcept     = "100012001", "100013001"
	csQuote, csSlashQuote   = "100014001", "100015001"
	csSlashStar, csBareStar = "100016001", "100017001"

	csFocus = "(" + csS1 + " OR " + csS2 + " OR " + csS3 + " OR " + csS4 + " OR " + csS5 + " OR " +
		csS6 + " OR " + csS7 + " OR " + csS8 + " OR " + csS9 + " OR " + csS10 + " OR " + csS11 + ")"
)

// csProvider holds, all values of the one attribute type in group 1:
//
//	S1 "abc"      S4 "ABC"      S7  concept V     S10 "a"
//	S2 "xyz"      S5 #5         S8  nothing       S11 "a", "c", #5
//	S3 "other"    S6 true       S9  "abc", "xyz"
//
// and, outside the focus, LText "LOINC#1234-5" (text), LConcept the concept
// LOINC 1234-5 identifies, and the four values the escape tests tell apart.
func csProvider() ecl.DataProvider {
	value := func(source, kind, v string) providertest.FixtureRelationship {
		return providertest.FixtureRelationship{Source: source, TypeID: csT, Group: 1,
			Concrete: &providertest.FixtureConcrete{Kind: kind, Value: v}}
	}
	concept := func(source string) providertest.FixtureRelationship {
		return providertest.FixtureRelationship{Source: source, TypeID: csT, Target: csV, Group: 1}
	}
	spec := &providertest.FixtureSpec{
		Relationships: []providertest.FixtureRelationship{
			value(csS1, "string", "abc"),
			value(csS2, "string", "xyz"),
			value(csS3, "string", "other"),
			value(csS4, "string", "ABC"),
			value(csS5, "integer", "5"),
			value(csS6, "boolean", "true"),
			concept(csS7),
			value(csS9, "string", "abc"), value(csS9, "string", "xyz"),
			value(csS10, "string", "a"),
			value(csS11, "string", "a"), value(csS11, "string", "c"), value(csS11, "integer", "5"),
			value(csLText, "string", "LOINC#1234-5"),
			concept(csLConcept),
			value(csQuote, "string", `a"b`),
			value(csSlashQuote, "string", `a\"b`),
			value(csSlashStar, "string", `a\*b`),
			value(csBareStar, "string", "a*b"),
		},
		AltIdentifiers: map[string]map[string][]string{"LOINC": {"1234-5": {csV}}},
	}
	for _, id := range []string{csT, csV, csS1, csS2, csS3, csS4, csS5, csS6, csS7, csS8, csS9, csS10, csS11,
		csLText, csLConcept, csQuote, csSlashQuote, csSlashStar, csBareStar} {
		spec.Concepts = append(spec.Concepts, providertest.FixtureConcept{ID: id})
	}
	return providertest.NewInMemoryProvider(spec)
}

func attributeValue(t *testing.T, expr string) ast.Expression {
	t.Helper()
	tree, err := ecl.Parse(expr)
	require.NoErrorf(t, err, "%s", expr)
	refined, ok := tree.(*ast.Refined)
	require.Truef(t, ok, "%s: %T", expr, tree)
	require.NotNilf(t, refined.Refinement.AttrSet, "%s", expr)
	require.NotNilf(t, refined.Refinement.AttrSet.Attr, "%s", expr)
	return refined.Refinement.AttrSet.Attr.Value
}

// ECL 2.3, grammar: concreteStringSet; §5 escapedChar.
func TestParseConcreteStrings(t *testing.T) {
	one := func(v string) ast.Expression { return &ast.StringValue{Value: v} }
	set := func(v ...string) ast.Expression { return &ast.StringSetValue{Values: v} }
	cases := []struct {
		value string
		want  ast.Expression
	}{
		{`"abc"`, one("abc")},
		{`("abc")`, set("abc")},
		{`("abc" "xyz")`, set("abc", "xyz")},
		{`("a" "a")`, set("a", "a")},
		{"( \"abc\"  \n\t \"xyz\"\r\n)", set("abc", "xyz")},
		{`(" a b " "c")`, set(" a b ", "c")},
		{`" a b "`, one(" a b ")},
		{`"a\"b"`, one(`a"b`)},
		{`"a\\b"`, one(`a\b`)},
		{`"a\*b"`, one("a*b")},
		{`"a\\*b"`, one(`a\*b`)},
		{`("a\"b" "c\\d" "e\*f")`, set(`a"b`, `c\d`, "e*f")},
		{`("a\\*b")`, set(`a\*b`)},
		{`("abc" /* first */ "xyz" /* last */)`, set("abc", "xyz")},
		{`(/* c */ "abc" "xyz")`, set("abc", "xyz")},
		{`("/* kept */" "x")`, set("/* kept */", "x")},
	}
	for _, c := range cases {
		for _, op := range []string{"=", "!="} {
			assert.Equalf(t, c.want, attributeValue(t, "* : "+csT+" "+op+" "+c.value), "%s %s", op, c.value)
		}
	}
}

// ECL 2.3 §6.2: concrete strings match exactly. A set follows the language's
// other sets (§6.8, example 9.3.6): "=" is any of them, "!=" none of them.
// §6.3: a cardinality counts values.
func TestConcreteStringSetAnswers(t *testing.T) {
	cases := []struct {
		refinement string
		want       []string
	}{
		{csT + ` = "abc"`, []string{csS1, csS9}},
		{csT + ` != "abc"`, []string{csS2, csS3, csS4, csS9, csS10, csS11}},
		{csT + ` = ("abc" "xyz")`, []string{csS1, csS2, csS9}},
		{csT + ` != ("abc" "xyz")`, []string{csS3, csS4, csS10, csS11}},
		{csT + ` = ("ABC")`, []string{csS4}},
		{"[0..0] " + csT + ` = ("abc" "xyz")`, []string{csS3, csS4, csS5, csS6, csS7, csS8, csS10, csS11}},
		{"[0..0] " + csT + ` != ("abc" "xyz")`, []string{csS1, csS2, csS5, csS6, csS7, csS8, csS9}},
		{"[2..*] " + csT + ` = ("abc" "xyz")`, []string{csS9}},
		{"[2..*] " + csT + ` != ("abc" "xyz")`, []string{csS11}},
		// Values are counted, not the alternatives of the set.
		{"[2..*] " + csT + ` = ("a" "a")`, []string{}},
		{"[1..1] " + csT + ` != ("a" "b")`, []string{csS1, csS2, csS3, csS4, csS11}},

		{"{ " + csT + ` = "abc" }`, []string{csS1, csS9}},
		{"{ " + csT + ` != "abc" }`, []string{csS2, csS3, csS4, csS9, csS10, csS11}},
		{"{ " + csT + ` = ("abc" "xyz") }`, []string{csS1, csS2, csS9}},
		{"{ " + csT + ` != ("abc" "xyz") }`, []string{csS3, csS4, csS10, csS11}},
		// S8 has no group, so no group of it can hold zero matches.
		{"{ [0..0] " + csT + ` = ("abc" "xyz") }`, []string{csS3, csS4, csS5, csS6, csS7, csS10, csS11}},
		{"{ [0..0] " + csT + ` != ("abc" "xyz") }`, []string{csS1, csS2, csS5, csS6, csS7, csS9}},
		{"[0..0] { " + csT + ` = ("abc" "xyz") }`, []string{csS3, csS4, csS5, csS6, csS7, csS8, csS10, csS11}},
		{"{ [2..*] " + csT + ` = ("abc" "xyz") }`, []string{csS9}},
		{"{ [2..*] " + csT + ` != ("abc" "xyz") }`, []string{csS11}},
		{"{ [2..*] " + csT + ` = ("a" "a") }`, []string{}},
		{"{ [1..1] " + csT + ` != ("a" "b") }`, []string{csS1, csS2, csS3, csS4, csS11}},
	}
	forEachMode(t, func(t *testing.T, m providerMode) {
		p := m.wrap(csProvider())
		for _, c := range cases {
			set, err := evaluate(p, csFocus+" : "+c.refinement)
			require.NoErrorf(t, err, "%s", c.refinement)
			assert.ElementsMatchf(t, c.want, set.Slice(), "%s", c.refinement)
		}
	})
}

// With the default cardinality only: a set is the disjunction of its texts.
func TestConcreteStringSetEquivalences(t *testing.T) {
	pairs := [][2]string{
		{csT + ` = ("abc" "xyz")`, csT + ` = "abc" OR ` + csT + ` = "xyz"`},
		{csT + ` = ("abc")`, csT + ` = "abc"`},
		{"{ " + csT + ` = ("abc" "xyz") }`, "{ " + csT + ` = "abc" OR ` + csT + ` = "xyz" }`},
		{"{ " + csT + ` = ("abc") }`, "{ " + csT + ` = "abc" }`},
	}
	forEachMode(t, func(t *testing.T, m providerMode) {
		p := m.wrap(csProvider())
		for _, pair := range pairs {
			got, err := evaluate(p, csFocus+" : "+pair[0])
			require.NoErrorf(t, err, "%s", pair[0])
			want, err := evaluate(p, csFocus+" : "+pair[1])
			require.NoErrorf(t, err, "%s", pair[1])
			require.NotEmptyf(t, want.Slice(), "%s", pair[1])
			assert.ElementsMatchf(t, want.Slice(), got.Slice(), "%s", pair[0])
		}
	})
}

// A lone "alias#code", bare or in parentheses, is also an alternate identifier
// and keeps being read as one; only a set of two or more is unambiguous.
func TestConcreteStringThatLooksLikeAltIdentifier(t *testing.T) {
	cases := map[string][]string{
		`"LOINC#1234-5"`:                  {csLConcept},
		`("LOINC#1234-5")`:                {csLConcept},
		`("LOINC#1234-5" "LOINC#1234-5")`: {csLText},
		`("LOINC#1234-5" "nothing")`:      {csLText},
	}
	forEachMode(t, func(t *testing.T, m providerMode) {
		p := m.wrap(csProvider())
		for value, want := range cases {
			for _, refinement := range []string{csT + " = " + value, "{ " + csT + " = " + value + " }"} {
				set, err := evaluate(p, "("+csLText+" OR "+csLConcept+") : "+refinement)
				require.NoErrorf(t, err, "%s", refinement)
				assert.ElementsMatchf(t, want, set.Slice(), "%s", refinement)
			}
		}
	})
}

// writeECLText writes a decoded text back as ECL, as ast.StringValue documents.
func writeECLText(text string) string {
	quoted := `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(text) + `"`
	if strings.Contains(text, "#") {
		return "(" + quoted + " " + quoted + ")"
	}
	return quoted
}

func TestConcreteStringRoundTrip(t *testing.T) {
	for source, want := range map[string]string{
		`"LOINC#\*"`: "LOINC#*",
		`"a\"b\\c"`:  `a"b\c`,
	} {
		first, ok := attributeValue(t, "* : "+csT+" = "+source).(*ast.StringValue)
		require.Truef(t, ok, "%s", source)
		require.Equalf(t, want, first.Value, "%s", source)

		written := writeECLText(first.Value)
		switch v := attributeValue(t, "* : "+csT+" = "+written).(type) {
		case *ast.StringValue:
			assert.Equalf(t, want, v.Value, "%s", written)
		case *ast.StringSetValue:
			assert.Equalf(t, []string{want, want}, v.Values, "%s", written)
		default:
			t.Errorf("%s: read as %T", written, v)
		}
	}
}

// ECL 2.3 §5 escapedChar. The double backslash cases would match "a*b" if a
// text were decoded twice.
func TestConcreteStringEscapes(t *testing.T) {
	cases := map[string][]string{
		`"a\"b"`:            {csQuote},
		`("a\"b")`:          {csQuote},
		`("a\"b" "zzz")`:    {csQuote},
		`"a\\*b"`:           {csSlashStar},
		`("a\\*b")`:         {csSlashStar},
		`("a\\*b" "zzz")`:   {csSlashStar},
		`"a\*b"`:            {csBareStar},
		`("a\\\"b" "a\\b")`: {csSlashQuote},
	}
	focus := "(" + csQuote + " OR " + csSlashQuote + " OR " + csSlashStar + " OR " + csBareStar + ")"
	forEachMode(t, func(t *testing.T, m providerMode) {
		p := m.wrap(csProvider())
		for value, want := range cases {
			for _, refinement := range []string{csT + " = " + value, "{ " + csT + " = " + value + " }"} {
				set, err := evaluate(p, focus+" : "+refinement)
				require.NoErrorf(t, err, "%s", refinement)
				assert.ElementsMatchf(t, want, set.Slice(), "%s", refinement)
			}
		}
	})
}

func TestReverseConcreteStringSetIsUnsupported(t *testing.T) {
	forEachMode(t, func(t *testing.T, m providerMode) {
		p := m.wrap(csProvider())
		for _, expr := range []string{
			"* : R " + csT + ` = ("a" "b")`,
			"* : R " + csT + ` != ("a" "b")`,
			"* : { R " + csT + ` = ("a" "b") }`,
		} {
			_, err := evaluate(p, expr)
			assert.ErrorIsf(t, err, ecl.ErrUnsupportedFeature, "%s", expr)
		}
	})
}

// evaluateClauses evaluates hand-built clauses joined by conjunction, without
// braces or each within its own group.
func evaluateClauses(p ecl.DataProvider, focus string, grouped bool, attrs ...*ast.Attribute) (ecl.Set, error) {
	ref := &ast.Refinement{}
	items := make([]*ast.AttributeSet, len(attrs))
	for i, attr := range attrs {
		items[i] = &ast.AttributeSet{Attr: attr}
		if grouped {
			ref.Groups = append(ref.Groups, &ast.AttributeGroup{AttrSet: items[i]})
		}
	}
	if !grouped {
		ref.AttrSet = &ast.AttributeSet{Op: ast.AttrSetAnd, Items: items}
	}
	return ecl.Evaluate(context.Background(),
		&ast.Refined{Focus: &ast.ConceptRef{ID: focus}, Refinement: ref}, p)
}

func evaluateAttribute(p ecl.DataProvider, grouped bool, attr *ast.Attribute) (ecl.Set, error) {
	return evaluateClauses(p, csS1, grouped, attr)
}

// Texts and booleans compare with "=" and "!=" only, on a hand-built AST too,
// and whatever the data: an empty focus or an earlier clause that leaves
// nothing does not hide the error.
func TestTextAndBooleanRejectOrderOperators(t *testing.T) {
	values := []ast.Expression{
		&ast.StringValue{Value: "a"},
		&ast.StringSetValue{Values: []string{"a", "b"}},
		&ast.BooleanValue{Value: true},
	}
	name := &ast.ConceptRef{ID: csT}
	nothing := &ast.Attribute{Name: name, Op: "=", Value: &ast.StringValue{Value: "no such text"}}
	for _, grouped := range []bool{false, true} {
		for _, value := range values {
			for _, op := range []string{"<", "<=", ">", ">=", "~"} {
				for _, card := range []*ast.Cardinality{nil, {Min: 0, Max: 0}} {
					bad := &ast.Attribute{Name: name, Op: op, Value: value, Cardinality: card}
					for label, run := range map[string]func() (ecl.Set, error){
						"focus":       func() (ecl.Set, error) { return evaluateAttribute(csProvider(), grouped, bad) },
						"empty focus": func() (ecl.Set, error) { return evaluateClauses(csProvider(), "999999999", grouped, bad) },
						"emptied":     func() (ecl.Set, error) { return evaluateClauses(csProvider(), csS1, grouped, nothing, bad) },
					} {
						_, err := run()
						assert.Errorf(t, err, "%s grouped=%v %s %T %v", label, grouped, op, value, card)
					}
				}
			}
		}
	}
}

// A text stored under another attribute type does not satisfy a clause, nor
// count against "!=".
func TestConcreteStringOfAnotherTypeDoesNotCount(t *testing.T) {
	const otherType, concept = "400002001", "100018001"
	value := func(typeID, v string) providertest.FixtureRelationship {
		return providertest.FixtureRelationship{Source: concept, TypeID: typeID, Group: 1,
			Concrete: &providertest.FixtureConcrete{Kind: "string", Value: v}}
	}
	spec := &providertest.FixtureSpec{
		Relationships: []providertest.FixtureRelationship{value(csT, "zzz"), value(otherType, "abc")},
	}
	for _, id := range []string{csT, otherType, concept} {
		spec.Concepts = append(spec.Concepts, providertest.FixtureConcept{ID: id})
	}
	cases := map[string][]string{
		csT + ` = "abc"`:              {},
		csT + ` = ("abc" "def")`:      {},
		csT + ` != "zzz"`:             {},
		csT + ` != ("zzz" "def")`:     {},
		otherType + ` = "abc"`:        {concept},
		otherType + ` = "zzz"`:        {},
		"[2..*] " + csT + ` != "def"`: {},
	}
	forEachMode(t, func(t *testing.T, m providerMode) {
		p := m.wrap(providertest.NewInMemoryProvider(spec))
		for clause, want := range cases {
			for _, refinement := range []string{clause, "{ " + clause + " }"} {
				set, err := evaluate(p, concept+" : "+refinement)
				require.NoErrorf(t, err, "%s", refinement)
				assert.ElementsMatchf(t, want, set.Slice(), "%s", refinement)
			}
		}
	})
}

// Only a hand-built AST can hold an empty set: "=" matches nothing and "!="
// any text.
func TestEmptyConcreteStringSet(t *testing.T) {
	for _, grouped := range []bool{false, true} {
		for op, want := range map[string][]string{"=": {}, "!=": {csS1}} {
			set, err := evaluateAttribute(csProvider(), grouped, &ast.Attribute{
				Name: &ast.ConceptRef{ID: csT}, Op: op, Value: &ast.StringSetValue{},
			})
			require.NoError(t, err)
			assert.ElementsMatchf(t, want, set.Slice(), "grouped=%v %s", grouped, op)
		}
	}
}
