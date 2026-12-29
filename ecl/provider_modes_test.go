package ecl_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/gofhir/ecl/ecl"
	"github.com/gofhir/ecl/ecl/providertest"
)

// The evaluator picks one of three ways to read a concept's relationships. All
// three must give the same answers, so the suites below run under each.

type batchOnly struct {
	ecl.DataProvider
	ecl.BatchPropertiesProvider
	ecl.BatchConcreteValuesProvider
	ecl.InboundRelationshipsProvider
	ecl.NegatingDescriptionProvider
	ecl.DialectAliasResolver
	ecl.DescriptionIDProvider
	ecl.RefsetFieldProjector
	ecl.MemberRowColumnsProvider
	ecl.MemberSearchTermsProvider
	ecl.DescriptionMetadataProvider
}

type noBatch struct {
	ecl.DataProvider
	ecl.InboundRelationshipsProvider
	ecl.NegatingDescriptionProvider
	ecl.DialectAliasResolver
	ecl.DescriptionIDProvider
	ecl.RefsetFieldProjector
	ecl.MemberRowColumnsProvider
	ecl.MemberSearchTermsProvider
	ecl.DescriptionMetadataProvider
}

type batchOnlyRows struct {
	batchOnly
	ecl.DescriptionRowMatcher
}

type noBatchRows struct {
	noBatch
	ecl.DescriptionRowMatcher
}

type providerMode struct {
	name                   string
	typed, batch, concrete bool
	wrap                   func(ecl.DataProvider) ecl.DataProvider
}

var providerModes = []providerMode{
	{name: "typed", typed: true, batch: true, concrete: true, wrap: func(p ecl.DataProvider) ecl.DataProvider { return p }},
	{name: "batch only", batch: true, concrete: true, wrap: asBatchOnly},
	{name: "neither", wrap: asNoBatch},
}

func asBatchOnly(p ecl.DataProvider) ecl.DataProvider {
	b := batchOnly{
		p, p.(ecl.BatchPropertiesProvider), p.(ecl.BatchConcreteValuesProvider),
		p.(ecl.InboundRelationshipsProvider), p.(ecl.NegatingDescriptionProvider), p.(ecl.DialectAliasResolver),
		p.(ecl.DescriptionIDProvider), p.(ecl.RefsetFieldProjector), p.(ecl.MemberRowColumnsProvider),
		p.(ecl.MemberSearchTermsProvider), p.(ecl.DescriptionMetadataProvider),
	}
	if rows, ok := p.(ecl.DescriptionRowMatcher); ok {
		return batchOnlyRows{b, rows}
	}
	return b
}

func asNoBatch(p ecl.DataProvider) ecl.DataProvider {
	b := noBatch{
		p, p.(ecl.InboundRelationshipsProvider), p.(ecl.NegatingDescriptionProvider), p.(ecl.DialectAliasResolver),
		p.(ecl.DescriptionIDProvider), p.(ecl.RefsetFieldProjector), p.(ecl.MemberRowColumnsProvider),
		p.(ecl.MemberSearchTermsProvider), p.(ecl.DescriptionMetadataProvider),
	}
	if rows, ok := p.(ecl.DescriptionRowMatcher); ok {
		return noBatchRows{b, rows}
	}
	return b
}

// forEachMode runs f once per mode, after checking that the wrapper exposes
// exactly what the mode claims: a wrapper that leaked a capability would make
// the comparison vacuous.
func forEachMode(t *testing.T, f func(t *testing.T, m providerMode)) {
	t.Helper()
	for _, m := range providerModes {
		t.Run(m.name, func(t *testing.T) {
			for _, base := range []ecl.DataProvider{standardProvider(t), semanticsProvider(), semanticsRowsProvider()} {
				p := m.wrap(base)
				_, typed := p.(ecl.TypedPropertiesProvider)
				_, batch := p.(ecl.BatchPropertiesProvider)
				_, concrete := p.(ecl.BatchConcreteValuesProvider)
				require.Equal(t, m.typed, typed, "TypedPropertiesProvider")
				require.Equal(t, m.batch, batch, "BatchPropertiesProvider")
				require.Equal(t, m.concrete, concrete, "BatchConcreteValuesProvider")
				_, rows := base.(ecl.DescriptionRowMatcher)
				_, wrappedRows := p.(ecl.DescriptionRowMatcher)
				require.Equal(t, rows, wrappedRows, "DescriptionRowMatcher")
			}
			f(t, m)
		})
	}
}

// TestProviderModes_Conformance runs every bundled case under each mode and
// compares the concepts and errors themselves, not only pass/fail.
func TestProviderModes_Conformance(t *testing.T) {
	suites, err := providertest.LoadBundledSuites()
	require.NoError(t, err)

	answer := func(p ecl.DataProvider, expr string) (ids []string, failure string) {
		set, err := evaluate(p, expr)
		if err != nil {
			return nil, err.Error()
		}
		return set.Slice(), ""
	}

	forEachMode(t, func(t *testing.T, m providerMode) {
		load := func(name string) (ecl.DataProvider, error) {
			p, err := providertest.BundledFixture(name)
			if err != nil {
				return nil, err
			}
			return m.wrap(p), nil
		}
		report, err := providertest.RunSuites(context.Background(), suites, providertest.RunOptions{LoadFixture: load})
		require.NoError(t, err)
		for _, r := range report.Results {
			if !r.Passed && !r.Skipped {
				t.Error(providertest.FormatResult(r))
			}
		}
		for _, suite := range suites {
			reference, err := providertest.BundledFixture(suite.Fixture)
			require.NoError(t, err)
			wrapped, err := load(suite.Fixture)
			require.NoError(t, err)
			for _, c := range suite.Cases {
				wantIDs, wantErr := answer(reference, c.Expression)
				gotIDs, gotErr := answer(wrapped, c.Expression)
				require.Equalf(t, wantIDs, gotIDs, "%s", c.Expression)
				require.Equalf(t, wantErr, gotErr, "%s", c.Expression)
			}
		}
	})
}
