package providertest_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/gofhir/ecl/ecl"
	"github.com/gofhir/ecl/ecl/providertest"
)

// A caller that predates WildPattern sends only Term, where `\*` is a literal
// asterisk and any other backslash is itself. With WildPattern, `\\` is one
// backslash and the `*` after it a wildcard.
func TestMatchDescription_WildPatternAndTerm(t *testing.T) {
	p := providertest.NewInMemoryProvider(&providertest.FixtureSpec{
		Concepts: []providertest.FixtureConcept{{ID: "22298006"}, {ID: "73211009"}},
		Descriptions: []providertest.FixtureDescription{
			{Concept: "22298006", Value: `a\xb`},
			{Concept: "73211009", Value: "a*b"},
		},
	})
	for _, tc := range []struct {
		name, term, pattern string
		want                []string
	}{
		{name: "Term only", term: `a\*b`, want: []string{"73211009"}},
		{name: "Term only, backslash", term: `A\x*`, want: []string{"22298006"}},
		{name: "pattern", term: `a\*b`, pattern: `A\\*b`, want: []string{"22298006"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := p.MatchDescription(context.Background(), ecl.DescriptionFilterOpts{Term: tc.term, MatchType: "wild", WildPattern: tc.pattern})
			require.NoError(t, err)
			require.ElementsMatch(t, tc.want, got.Slice())

			got, err = p.(ecl.DescriptionRowMatcher).MatchDescriptionRows(context.Background(), ecl.DescriptionRowFilter{
				Terms: []ecl.TermCondition{{Terms: []ecl.SearchTermOpts{{Term: tc.term, MatchType: "wild", WildPattern: tc.pattern}}}},
			})
			require.NoError(t, err)
			require.ElementsMatch(t, tc.want, got.Slice())
		})
	}
}
