package ecl_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/gofhir/ecl/ecl"
	"github.com/gofhir/ecl/ecl/ast"
)

// The search term types are comparable, so a caller may key a map by them. A
// field of a slice, map or func type would stop that caller compiling.
func TestSearchTermTypesStayComparable(t *testing.T) {
	parsed := map[ast.SearchTerm]bool{{Text: "heart", MatchType: "match"}: true}
	sent := map[ecl.SearchTermOpts]bool{{Term: "heart", MatchType: "match"}: true}
	require.True(t, parsed[ast.SearchTerm{Text: "heart", MatchType: "match"}])
	require.True(t, sent[ecl.SearchTermOpts{Term: "heart", MatchType: "match"}])
}
