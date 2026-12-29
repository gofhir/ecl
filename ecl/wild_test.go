package ecl_test

import (
	"context"
	"math/rand/v2"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/gofhir/ecl/ecl"
	"github.com/gofhir/ecl/ecl/ast"
	"github.com/gofhir/ecl/ecl/providertest"
)

// rowTerms records the terms the row path sends.
type rowTerms struct {
	ecl.DataProvider
	terms []ecl.SearchTermOpts
}

func (r *rowTerms) MatchDescriptionRows(_ context.Context, f ecl.DescriptionRowFilter) (ecl.Set, error) {
	for _, c := range f.Terms {
		r.terms = append(r.terms, c.Terms...)
	}
	return ecl.NewSet(), nil
}

// sentTerms evaluates tree on each description path and returns the terms each
// one sent.
func sentTerms(t *testing.T, tree ast.Expression) (perRow, perDimension []ecl.SearchTermOpts) {
	t.Helper()
	rows := &rowTerms{DataProvider: defaultsRowsProvider()}
	_, err := ecl.Evaluate(context.Background(), tree, rows)
	require.NoError(t, err)

	calls := &descriptionCalls{DataProvider: defaultsRowsProvider()}
	_, err = ecl.Evaluate(context.Background(), tree, calls)
	require.NoError(t, err)
	for _, c := range calls.calls {
		o := c.(ecl.DescriptionFilterOpts)
		perDimension = append(perDimension, ecl.SearchTermOpts{Term: o.Term, MatchType: o.MatchType, WildPattern: o.WildPattern})
	}
	return rows.terms, perDimension
}

func TestEvaluate_WildPatternSent(t *testing.T) {
	wild := func(text, pattern string) ecl.SearchTermOpts {
		return ecl.SearchTermOpts{Term: text, MatchType: "wild", WildPattern: pattern}
	}
	built := func(terms ...ast.SearchTerm) ast.Expression {
		return &ast.Filtered{Operand: &ast.Any{}, Family: ast.FamilyDescription, Filters: []ast.Filter{&ast.TermFilter{Op: "=", Terms: terms}}}
	}
	hand := func(text, pattern string) ast.Expression {
		return built(ast.SearchTerm{Text: text, MatchType: "wild", WildPattern: pattern})
	}
	edited := func(text string) ast.Expression {
		tree := mustParse(t, `* {{ D term = wild:"a\\*b" }}`)
		tree.(*ast.Filtered).Filters[0].(*ast.TermFilter).Terms[0].Text = text
		return tree
	}
	for _, tc := range []struct {
		name string
		tree ast.Expression
		want []ecl.SearchTermOpts
	}{
		{name: "parsed", tree: mustParse(t, `* {{ D term = wild:"a\\*b" }}`), want: []ecl.SearchTermOpts{wild(`a\*b`, `a\\*b`)}},
		{name: "set", tree: mustParse(t, `* {{ D term = (wild:"a\\*b" wild:"a\*b" "c") }}`), want: []ecl.SearchTermOpts{
			wild(`a\*b`, `a\\*b`), wild(`a\*b`, `a\*b`), {Term: "c", MatchType: "match"},
		}},
		{name: "built, escaped asterisk", tree: hand(`a\*b`, ""), want: []ecl.SearchTermOpts{wild(`a\*b`, `a\*b`)}},
		{name: "built, backslash", tree: hand(`a\b*`, ""), want: []ecl.SearchTermOpts{wild(`a\b*`, `a\\b*`)}},
		{name: "built, two backslashes", tree: hand(`a\\b`, ""), want: []ecl.SearchTermOpts{wild(`a\\b`, `a\\\\b`)}},
		{name: "built, backslash before escaped asterisk", tree: hand(`a\\*b`, ""), want: []ecl.SearchTermOpts{wild(`a\\*b`, `a\\\*b`)}},
		{name: "both fields", tree: hand(`a\*b`, `a\\*b`), want: []ecl.SearchTermOpts{wild(`a\*b`, `a\\*b`)}},
		{name: "pattern that no longer says Text", tree: hand("c*", `a\\*b`), want: []ecl.SearchTermOpts{wild("c*", "c*")}},
		{name: "pattern with a quote written as source", tree: hand(`a"b`, `a\"b`), want: []ecl.SearchTermOpts{wild(`a"b`, `a"b`)}},
		{name: "outer spaces", tree: mustParse(t, `* {{ D term = wild:" a\\* " }}`), want: []ecl.SearchTermOpts{wild(` a\* `, ` a\\* `)}},
		{name: "Text edited", tree: edited("zz*"), want: []ecl.SearchTermOpts{wild("zz*", "zz*")}},
		{name: "Text emptied", tree: edited(""), want: []ecl.SearchTermOpts{wild("", "")}},
		{
			name: "not wild", tree: built(ast.SearchTerm{Text: "a", MatchType: "match", WildPattern: "a"}),
			want: []ecl.SearchTermOpts{{Term: "a", MatchType: "match"}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			perRow, perDimension := sentTerms(t, tc.tree)
			require.Equal(t, tc.want, perRow)
			require.Equal(t, tc.want, perDimension)
		})
	}
}

// wordsProvider holds one concept per term, each with that single description.
func wordsProvider(terms []string) (p ecl.DataProvider, ids []string) {
	spec := &providertest.FixtureSpec{}
	ids = make([]string, len(terms))
	for i, term := range terms {
		ids[i] = strconv.Itoa(40000001 + i)
		spec.Concepts = append(spec.Concepts, providertest.FixtureConcept{ID: ids[i]})
		spec.Descriptions = append(spec.Descriptions, providertest.FixtureDescription{
			ID: strconv.Itoa(50000001 + i), Concept: ids[i], Language: "en", Value: term,
		})
	}
	return providertest.NewInMemoryProvider(spec), ids
}

// The reference provider must read every escape on each of its matchers.
func TestEvaluate_WildBackslashOnEveryMatcher(t *testing.T) {
	// ids[0] is `a\xb`, ids[1] is `a*b`.
	rows, ids := wordsProvider([]string{`a\xb`, "a*b"})
	perDimension := providertest.WithoutRowMatcher(rows)
	for name, p := range map[string]ecl.DataProvider{"per row": rows, "per dimension": perDimension} {
		t.Run(name, func(t *testing.T) {
			runSemCasesOn(t, p, []semCase{
				{expr: `* {{ D term = wild:"a\\*b" }}`, want: []string{ids[0]}},
				{expr: `* {{ D term = wild:"a\*b" }}`, want: []string{ids[1]}},
				{expr: `* {{ D term != wild:"a\\*b" }}`, want: []string{ids[1]}},
				{expr: `* {{ D term = wild:"a\\*b", id = 50000001 }}`, want: []string{ids[0]}},
				{expr: `* {{ D term = wild:"a\\*b", id = 50000002 }}`, want: nil},
				{expr: `* {{ D term = (wild:"a\\*b" "zz") }}`, want: []string{ids[0]}},
				{expr: `* {{ D term = wild:"A\\*B" }}`, want: []string{ids[0]}},
			})
		})
	}
}

// The oracle is a regular expression built token by token from the grammar, so
// that it shares nothing with the code under test.
func TestEvaluate_WildAgreesWithGrammar(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	word := func(alphabet []string) []string {
		tokens := make([]string, 1+r.IntN(4))
		for i := range tokens {
			tokens[i] = alphabet[r.IntN(len(alphabet))]
		}
		return tokens
	}

	seen := map[string]bool{}
	var texts []string
	for range 300 {
		text := strings.Join(word([]string{"a", "b", `\`, "*", `"`, " "}), "")
		if !seen[text] {
			seen[text] = true
			texts = append(texts, text)
		}
	}
	rows, ids := wordsProvider(texts)
	perDimension := providertest.WithoutRowMatcher(rows)

	regex := map[string]string{"a": "a", "b": "b", " ": " ", "*": ".*", `\*`: `\*`, `\\`: `\\`, `\"`: `"`}
	matched := 0
	for range 400 {
		tokens := word([]string{"a", "b", "*", `\*`, `\\`, `\"`, " "})
		var pattern strings.Builder
		for _, token := range tokens {
			pattern.WriteString(regex[token])
		}
		oracle := regexp.MustCompile("^" + pattern.String() + "$")
		var want []string
		for i, text := range texts {
			if oracle.MatchString(text) {
				want = append(want, ids[i])
			}
		}
		matched += len(want)

		expr := `* {{ D term = wild:"` + strings.Join(tokens, "") + `" }}`
		for _, p := range []ecl.DataProvider{rows, perDimension} {
			got := evalIDs(t, p, expr)
			require.Truef(t, equalIDs(want, got), "%s returns %v, want %v", expr, got, want)
		}
	}
	require.Positive(t, matched)
}
