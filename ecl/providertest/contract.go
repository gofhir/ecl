package providertest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"testing"

	"github.com/gofhir/ecl/ecl"
)

// VerifyContract checks a DataProvider against the rules the evaluator relies on,
// using the provider's OWN data.
//
// Every assertion here is data-independent: it probes the provider for concepts,
// refsets and relationships it actually has, then asserts an invariant that must
// hold whatever those are. So it works against a small in-memory map, a
// PostgreSQL closure table, or a full SNOMED International release.
//
//	func TestMyProvider(t *testing.T) {
//	    providertest.VerifyContract(t, func() ecl.DataProvider {
//	        return newMyProvider(t)
//	    })
//	}
//
// A check whose invariant the provider's data cannot exercise — no inactive
// concepts to test the active axis with, no refsets to test the refset inverse —
// is skipped with a reason rather than failed. A skip means "not proven here", so
// read the output: a provider that skips most of the suite has not been verified.
//
// This is deliberately NOT the bundled conformance suite. Those cases assert
// concrete concept IDs from the bundled fixture, so a correct provider carrying
// different data fails almost all of them: measured, 89 of 116. That measurement
// is why this function exists. Use VerifyFixture for the suite.
//
// A fresh provider is requested per check so state cannot leak between them.
func VerifyContract(t *testing.T, newProvider func() ecl.DataProvider) {
	t.Helper()

	checks := []struct {
		name string
		run  func(context.Context, *testing.T, ecl.DataProvider)
	}{
		{"NeverReturnsNilSet", checkNeverReturnsNilSet},
		{"EmptyInputYieldsEmptyOutput", checkEmptyInputYieldsEmptyOutput},
		{"NilSourceIDsIsWildcard", checkNilSourceIDsIsWildcard},
		{"HierarchyIsTransitive", checkHierarchyIsTransitive},
		{"IncludeSelfAddsTheInput", checkIncludeSelfAddsTheInput},
		{"DescendantsAndAncestorsAgree", checkDescendantsAndAncestorsAgree},
		{"ChildrenAreDescendants", checkChildrenAreDescendants},
		{"ActiveAxisBelongsToFilterConcepts", checkActiveAxisBelongsToFilterConcepts},
		{"RefsetMembershipIsInvertible", checkRefsetMembershipIsInvertible},
		{"HistoryProfilesAreNested", checkHistoryProfilesAreNested},
		{"ResultsAreDeterministic", checkResultsAreDeterministic},

		// Optional capabilities. Each check skips when the provider does not
		// implement the interface; when it does, the check asserts that the
		// capability AGREES with the required method it accelerates. A batch that
		// disagrees with its per-concept equivalent is the worst possible bug
		// here: the evaluator prefers the batch, so the disagreement decides the
		// answer and nothing else would notice.
		{"BatchPropertiesAgreesWithPerConcept", checkBatchPropertiesAgrees},
		{"TypedPropertiesAgreesWithPerConcept", checkTypedPropertiesAgrees},
		{"BatchConcreteValuesAgreesWithPerPair", checkBatchConcreteValuesAgrees},
		{"InboundRelationshipsAgreesWithTargets", checkInboundAgreesWithTargets},
		{"NegatedDescriptionIsNotSetSubtraction", checkNegatedDescriptionIsRowLevel},
		{"DialectAliasResolvesToRealRefsets", checkDialectAliasResolves},
		{"DescriptionIDIsApplied", checkDescriptionIDIsMatchable},
		{"ProjectedMembersMatchRefsetMembers", checkRefsetFieldProjection},
		{"MemberActiveColumnCoversEveryMember", checkMemberRowColumns},
		{"DescriptionMetadataIsApplied", checkDescriptionMetadata},
		{"DescriptionRowsAgreeWithMatchDescription", checkDescriptionRows},
	}

	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			c.run(context.Background(), t, newProvider())
		})
	}
}

// checkNeverReturnsNilSet covers the contract's first rule. Returning (nil, nil)
// for "nothing found" is idiomatic Go and used to panic inside the evaluator.
func checkNeverReturnsNilSet(ctx context.Context, t *testing.T, p ecl.DataProvider) {
	all := mustAllConcepts(ctx, t, p)
	ids := sample(all, 1)

	assertNonNil := func(name string, set ecl.Set, err error) {
		if err != nil {
			return // an error is a legitimate answer; a nil Set with nil error is not
		}
		if set == nil {
			t.Errorf("%s returned a nil Set; the contract requires ecl.NewSet() for the empty result", name)
		}
	}

	assertNonNil("AllConcepts", all, nil)

	set, err := p.Descendants(ctx, ids, false)
	assertNonNil("Descendants", set, err)
	set, err = p.Ancestors(ctx, ids, false)
	assertNonNil("Ancestors", set, err)
	set, err = p.Children(ctx, ids, false)
	assertNonNil("Children", set, err)
	set, err = p.Parents(ctx, ids, false)
	assertNonNil("Parents", set, err)
	set, err = p.ConceptExists(ctx, ids)
	assertNonNil("ConceptExists", set, err)
	set, err = p.RefsetMembers(ctx, ids)
	assertNonNil("RefsetMembers", set, err)
	set, err = p.RefsetsContainingMembers(ctx, ids)
	assertNonNil("RefsetsContainingMembers", set, err)
	set, err = p.FilterConcepts(ctx, ecl.NewSetFromSlice(ids), ecl.ConceptFilterOpts{})
	assertNonNil("FilterConcepts", set, err)
	set, err = p.MatchDescription(ctx, ecl.DescriptionFilterOpts{Term: "zzz-no-such-term"})
	assertNonNil("MatchDescription", set, err)
	set, err = p.HistoricalAssociations(ctx, ecl.NewSetFromSlice(ids), "HISTORY-MAX")
	assertNonNil("HistoricalAssociations", set, err)
	set, err = p.ResolveIdentifier(ctx, "no-such-scheme", "no-such-code")
	assertNonNil("ResolveIdentifier", set, err)
}

// checkEmptyInputYieldsEmptyOutput covers the rule that an empty input must not be
// read as "no filter" and answered with the whole terminology.
func checkEmptyInputYieldsEmptyOutput(ctx context.Context, t *testing.T, p ecl.DataProvider) {
	assertEmpty := func(name string, set ecl.Set, err error) {
		if err != nil {
			return
		}
		if set != nil && set.Len() > 0 {
			t.Errorf("%s answered %d concepts for an empty input; an empty input must yield the empty Set", name, set.Len())
		}
	}

	set, err := p.Descendants(ctx, nil, false)
	assertEmpty("Descendants(nil)", set, err)
	set, err = p.Descendants(ctx, []string{}, true)
	assertEmpty("Descendants(empty, includeSelf)", set, err)
	set, err = p.Ancestors(ctx, nil, false)
	assertEmpty("Ancestors(nil)", set, err)
	set, err = p.Children(ctx, nil, false)
	assertEmpty("Children(nil)", set, err)
	set, err = p.Parents(ctx, nil, false)
	assertEmpty("Parents(nil)", set, err)
	set, err = p.ConceptExists(ctx, nil)
	assertEmpty("ConceptExists(nil)", set, err)
	set, err = p.RefsetMembers(ctx, nil)
	assertEmpty("RefsetMembers(nil)", set, err)
	set, err = p.FilterConcepts(ctx, ecl.NewSet(), ecl.ConceptFilterOpts{})
	assertEmpty("FilterConcepts(empty)", set, err)
	set, err = p.RelationshipTargets(ctx, ecl.NewSet(), ecl.NewSet())
	assertEmpty("RelationshipTargets(empty, empty)", set, err)
}

// checkNilSourceIDsIsWildcard covers the convention the evaluator relies on for
// the reverse-wildcard form `R attr = *`. A provider that dereferences sourceIDs
// without checking panics on that expression.
func checkNilSourceIDsIsWildcard(ctx context.Context, t *testing.T, p ecl.DataProvider) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("RelationshipTargets panicked on nil sourceIDs: %v\n"+
				"nil means wildcard here; the evaluator passes it for `R attr = *`", r)
		}
	}()

	all := mustAllConcepts(ctx, t, p)
	types := ecl.NewSetFromSlice(sample(all, 5))

	wildcard, err := p.RelationshipTargets(ctx, nil, types)
	if err != nil {
		t.Skipf("RelationshipTargets reported: %v", err)
	}
	if wildcard == nil {
		t.Error("RelationshipTargets returned a nil Set for the wildcard form")
	}

	// An empty non-nil Set is NOT the wildcard: it means "no sources".
	empty, err := p.RelationshipTargets(ctx, ecl.NewSet(), types)
	if err == nil && empty != nil && empty.Len() > 0 {
		t.Errorf("RelationshipTargets answered %d targets for an empty (non-nil) source set; "+
			"only nil means wildcard", empty.Len())
	}
}

// checkHierarchyIsTransitive covers Descendants and Ancestors being transitive:
// a descendant's descendants are descendants too.
func checkHierarchyIsTransitive(ctx context.Context, t *testing.T, p ecl.DataProvider) {
	root, children := findConceptWithChildren(ctx, t, p)

	descendants, err := p.Descendants(ctx, []string{root}, false)
	if err != nil {
		t.Skipf("Descendants reported: %v", err)
	}
	descendants = nonNilSet(descendants)

	for _, child := range sample(ecl.NewSetFromSlice(children), 3) {
		if !descendants.Contains(child) {
			t.Errorf("Children(%s) includes %s but Descendants(%s) does not", root, child, root)
		}
		grandchildren, err := p.Descendants(ctx, []string{child}, false)
		if err != nil {
			continue
		}
		for _, g := range sample(nonNilSet(grandchildren), 3) {
			if !descendants.Contains(g) {
				t.Errorf("%s is a descendant of %s, which is a descendant of %s, "+
					"but Descendants(%s) omits it: the relation is not transitive",
					g, child, root, root)
			}
		}
	}
}

// checkIncludeSelfAddsTheInput covers the includeSelf flag: it adds the input
// concepts and changes nothing else.
func checkIncludeSelfAddsTheInput(ctx context.Context, t *testing.T, p ecl.DataProvider) {
	root, _ := findConceptWithChildren(ctx, t, p)

	without, err := p.Descendants(ctx, []string{root}, false)
	if err != nil {
		t.Skipf("Descendants reported: %v", err)
	}
	with, err := p.Descendants(ctx, []string{root}, true)
	if err != nil {
		t.Skipf("Descendants reported: %v", err)
	}
	without, with = nonNilSet(without), nonNilSet(with)

	if !with.Contains(root) {
		t.Errorf("Descendants(%s, includeSelf=true) omits %s", root, root)
	}
	if without.Contains(root) {
		t.Errorf("Descendants(%s, includeSelf=false) includes %s", root, root)
	}
	if got, want := with.Len(), without.Len()+1; got != want {
		t.Errorf("Descendants(%s, includeSelf=true) has %d concepts, want %d: "+
			"includeSelf must add the input and nothing else", root, got, want)
	}
}

// checkDescendantsAndAncestorsAgree covers the two directions describing the same
// relation: if y is a descendant of x then x is an ancestor of y.
func checkDescendantsAndAncestorsAgree(ctx context.Context, t *testing.T, p ecl.DataProvider) {
	root, _ := findConceptWithChildren(ctx, t, p)

	descendants, err := p.Descendants(ctx, []string{root}, false)
	if err != nil {
		t.Skipf("Descendants reported: %v", err)
	}
	for _, d := range sample(nonNilSet(descendants), 5) {
		ancestors, err := p.Ancestors(ctx, []string{d}, false)
		if err != nil {
			continue
		}
		if !nonNilSet(ancestors).Contains(root) {
			t.Errorf("%s is in Descendants(%s) but %s is not in Ancestors(%s): "+
				"the two directions disagree", d, root, root, d)
		}
	}
}

// checkChildrenAreDescendants covers Children being the depth-1 slice of
// Descendants, and Parents likewise for Ancestors.
func checkChildrenAreDescendants(ctx context.Context, t *testing.T, p ecl.DataProvider) {
	root, children := findConceptWithChildren(ctx, t, p)

	descendants, err := p.Descendants(ctx, []string{root}, false)
	if err != nil {
		t.Skipf("Descendants reported: %v", err)
	}
	for _, c := range children {
		if !nonNilSet(descendants).Contains(c) {
			t.Errorf("Children(%s) includes %s but Descendants(%s) does not", root, c, root)
		}
	}

	child := children[0]
	parents, err := p.Parents(ctx, []string{child}, false)
	if err != nil {
		t.Skipf("Parents reported: %v", err)
	}
	ancestors, err := p.Ancestors(ctx, []string{child}, false)
	if err != nil {
		t.Skipf("Ancestors reported: %v", err)
	}
	for _, parent := range sample(nonNilSet(parents), 5) {
		if !nonNilSet(ancestors).Contains(parent) {
			t.Errorf("Parents(%s) includes %s but Ancestors(%s) does not", child, parent, child)
		}
	}
}

// checkActiveAxisBelongsToFilterConcepts covers the rule that only FilterConcepts
// may filter by the active flag.
//
// The wildcard is resolved BEFORE filters are applied, so an AllConcepts that
// returns only active concepts makes `* {{ C active = false }}` unable to return
// anything, whatever FilterConcepts does.
func checkActiveAxisBelongsToFilterConcepts(ctx context.Context, t *testing.T, p ecl.DataProvider) {
	all := mustAllConcepts(ctx, t, p)

	inactiveSet, err := p.FilterConcepts(ctx, all, ecl.ConceptFilterOpts{Active: boolPtr(false)})
	if err != nil {
		t.Skipf("FilterConcepts reported: %v", err)
	}
	inactiveSet = nonNilSet(inactiveSet)

	if inactiveSet.Len() == 0 {
		t.Skip("the provider reports no inactive concepts among AllConcepts, so the active axis cannot be exercised; " +
			"if your terminology DOES have inactive concepts, AllConcepts is filtering them out, which breaks `* {{ C active = false }}`")
	}

	// Every inactive concept must also be visible through ConceptExists, which
	// must not filter by the flag either.
	ids := sample(inactiveSet, 5)
	exists, err := p.ConceptExists(ctx, ids)
	if err != nil {
		t.Skipf("ConceptExists reported: %v", err)
	}
	for _, id := range ids {
		if !nonNilSet(exists).Contains(id) {
			t.Errorf("ConceptExists omits the inactive concept %s; only FilterConcepts may filter by the active flag", id)
		}
	}

	// The two halves must partition the input.
	activeSet, err := p.FilterConcepts(ctx, all, ecl.ConceptFilterOpts{Active: boolPtr(true)})
	if err != nil {
		t.Skipf("FilterConcepts reported: %v", err)
	}
	if got, want := nonNilSet(activeSet).Len()+inactiveSet.Len(), all.Len(); got != want {
		t.Errorf("FilterConcepts(active=true) and (active=false) cover %d concepts, but AllConcepts has %d: "+
			"the two must partition the input", got, want)
	}
}

// checkRefsetMembershipIsInvertible covers RefsetMembers and
// RefsetsContainingMembers describing the same relation from the two ends, which
// is what the ^R operator relies on.
func checkRefsetMembershipIsInvertible(ctx context.Context, t *testing.T, p ecl.DataProvider) {
	all := mustAllConcepts(ctx, t, p)

	// Any concept may be a refset; probe for one that has members.
	for _, candidate := range sample(all, 40) {
		members, err := p.RefsetMembers(ctx, []string{candidate})
		if err != nil || nonNilSet(members).Len() == 0 {
			continue
		}
		for _, m := range sample(nonNilSet(members), 3) {
			refsets, err := p.RefsetsContainingMembers(ctx, []string{m})
			if err != nil {
				t.Skipf("RefsetsContainingMembers reported: %v", err)
			}
			if !nonNilSet(refsets).Contains(candidate) {
				t.Errorf("%s is in RefsetMembers(%s) but %s is not in RefsetsContainingMembers(%s): "+
					"the two directions disagree, so ^R cannot work", m, candidate, candidate, m)
			}
		}
		return
	}
	t.Skip("no refset with members found among the sampled concepts, so the refset inverse cannot be exercised")
}

// checkHistoryProfilesAreNested covers the MIN / MOD / MAX profiles.
//
// MIN follows SAME_AS only, MOD adds a few more association types and MAX follows
// every one, so the results must nest. A provider that ignores the profile returns
// the same set for all three, which this catches whenever any association exists.
func checkHistoryProfilesAreNested(ctx context.Context, t *testing.T, p ecl.DataProvider) {
	all := mustAllConcepts(ctx, t, p)
	probe := ecl.NewSetFromSlice(sample(all, 40))

	minSet, err := p.HistoricalAssociations(ctx, probe, "HISTORY-MIN")
	if err != nil {
		t.Skipf("HistoricalAssociations reported: %v", err)
	}
	modSet, err := p.HistoricalAssociations(ctx, probe, "HISTORY-MOD")
	if err != nil {
		t.Skipf("HistoricalAssociations reported: %v", err)
	}
	maxSet, err := p.HistoricalAssociations(ctx, probe, "HISTORY-MAX")
	if err != nil {
		t.Skipf("HistoricalAssociations reported: %v", err)
	}
	minSet, modSet, maxSet = nonNilSet(minSet), nonNilSet(modSet), nonNilSet(maxSet)

	if maxSet.Len() == 0 {
		t.Skip("no historical association found for the sampled concepts, so the profiles cannot be exercised; " +
			"note the input is the set of REPLACEMENT concepts, not the historical ones")
	}
	if minSet.Minus(modSet).Len() > 0 {
		t.Error("HISTORY-MIN returned concepts HISTORY-MOD did not: MIN must be a subset of MOD")
	}
	if modSet.Minus(maxSet).Len() > 0 {
		t.Error("HISTORY-MOD returned concepts HISTORY-MAX did not: MOD must be a subset of MAX")
	}
}

// checkResultsAreDeterministic covers a provider answering the same question the
// same way twice, which every set operation in the evaluator assumes.
func checkResultsAreDeterministic(ctx context.Context, t *testing.T, p ecl.DataProvider) {
	all := mustAllConcepts(ctx, t, p)
	ids := sample(all, 5)

	first, err := p.Descendants(ctx, ids, true)
	if err != nil {
		t.Skipf("Descendants reported: %v", err)
	}
	second, err := p.Descendants(ctx, ids, true)
	if err != nil {
		t.Skipf("Descendants reported: %v", err)
	}
	a, b := nonNilSet(first).Slice(), nonNilSet(second).Slice()
	if len(a) != len(b) {
		t.Fatalf("Descendants returned %d concepts, then %d for the same input", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("Descendants returned different results for the same input: %v vs %v", a, b)
		}
	}
}

// checkBatchPropertiesAgrees covers BatchPropertiesProvider returning the same
// relationships as PropertiesByGroup.
//
// The evaluator prefers the batch when it is present, so a disagreement decides
// every refinement's answer and nothing else in the suite would catch it.
func checkBatchPropertiesAgrees(ctx context.Context, t *testing.T, p ecl.DataProvider) {
	batch, ok := p.(ecl.BatchPropertiesProvider)
	if !ok {
		t.Skip("the provider does not implement ecl.BatchPropertiesProvider; the evaluator will call PropertiesByGroup once per focus concept")
	}

	all := mustAllConcepts(ctx, t, p)
	ids := sample(all, 20)

	// Read and copied first: a batch that edits cached rows must not change what
	// it is compared with.
	singles := make(map[string]map[int][]ecl.Relationship, len(ids))
	for _, id := range ids {
		if single, err := p.PropertiesByGroup(ctx, id); err == nil {
			singles[id] = cloneGroups(single)
		}
	}

	batched, err := batch.PropertiesByGroupBatch(ctx, ids)
	if err != nil {
		t.Fatalf("PropertiesByGroupBatch: %v", err)
	}

	for id, single := range singles {
		for _, diff := range diffGroups(single, batched[id]) {
			t.Errorf("concept %s: PropertiesByGroupBatch disagrees with PropertiesByGroup: %s", id, diff)
		}
		// Not even an empty group may be invented or dropped: `{ [0..0] a = x }`
		// counts it.
		for group := range single {
			if _, ok := batched[id][group]; !ok {
				t.Errorf("concept %s: PropertiesByGroupBatch dropped group %d, which PropertiesByGroup reports", id, group)
			}
		}
		for group := range batched[id] {
			if _, ok := single[group]; !ok {
				t.Errorf("concept %s: PropertiesByGroupBatch reported group %d, which PropertiesByGroup does not", id, group)
			}
		}
	}
}

// checkTypedPropertiesAgrees covers TypedPropertiesProvider returning what
// PropertiesByGroup does, limited to the requested types.
func checkTypedPropertiesAgrees(ctx context.Context, t *testing.T, p ecl.DataProvider) {
	typed, ok := p.(ecl.TypedPropertiesProvider)
	if !ok {
		t.Skip("the provider does not implement ecl.TypedPropertiesProvider; the evaluator will read every attribute type")
	}

	ids := sample(mustAllConcepts(ctx, t, p), 20)
	singles := make(map[string]map[int][]ecl.Relationship, len(ids))
	found := ecl.NewSet()
	for _, id := range ids {
		single, err := p.PropertiesByGroup(ctx, id)
		if err != nil {
			continue
		}
		singles[id] = cloneGroups(single)
		for _, rels := range single {
			for _, r := range rels {
				found = found.Union(ecl.NewSetFromSlice([]string{r.TypeID}))
			}
		}
	}

	types := found.Slice()
	subsets := [][]string{{}}
	if len(types) > 0 {
		subsets = append(subsets, types[:1], types[1:], types)
	}
	for _, subset := range subsets {
		wanted := ecl.NewSetFromSlice(subset)
		got, err := typed.PropertiesByGroupOfTypes(ctx, ids, wanted)
		if err != nil {
			t.Fatalf("PropertiesByGroupOfTypes(%v): %v", subset, err)
		}
		for id, single := range singles {
			for _, diff := range diffGroups(ofTypes(single, wanted), got[id]) {
				t.Errorf("concept %s types %v: PropertiesByGroupOfTypes disagrees with PropertiesByGroup: %s", id, subset, diff)
			}
		}
	}
	if len(types) == 0 {
		t.Skip("no relationship found among the sampled concepts, so agreement could only be checked on empty results")
	}
}

// cloneGroups copies the rows, so a provider that filters its own maps in place
// cannot change what it is compared with.
func cloneGroups(groups map[int][]ecl.Relationship) map[int][]ecl.Relationship {
	out := make(map[int][]ecl.Relationship, len(groups))
	for group, rels := range groups {
		out[group] = slices.Clone(rels)
		for i, r := range rels {
			if r.ConcreteValue != nil {
				value := *r.ConcreteValue
				out[group][i].ConcreteValue = &value
			}
		}
	}
	return out
}

func ofTypes(groups map[int][]ecl.Relationship, types ecl.Set) map[int][]ecl.Relationship {
	out := make(map[int][]ecl.Relationship, len(groups))
	for group, rels := range groups {
		for _, r := range rels {
			if types.Contains(r.TypeID) {
				out[group] = append(out[group], r)
			}
		}
	}
	return out
}

// diffGroups describes how two relationship groupings differ, comparing each
// group's rows as a multiset. An absent group equals an empty one.
func diffGroups(want, got map[int][]ecl.Relationship) []string {
	rows := func(rels []ecl.Relationship) []string {
		out := make([]string, len(rels))
		for i, r := range rels {
			out[i] = fmt.Sprintf("{type %q target %q group %d", r.TypeID, r.TargetID, r.GroupNum)
			if v := r.ConcreteValue; v != nil {
				out[i] += fmt.Sprintf(" %s %q", v.Kind, v.Value)
			}
			out[i] += "}"
		}
		slices.Sort(out)
		return out
	}

	var diffs []string
	for group, rels := range want {
		if w, g := rows(rels), rows(got[group]); !slices.Equal(w, g) {
			diffs = append(diffs, fmt.Sprintf("group %d: want %v, got %v", group, w, g))
		}
	}
	for group, rels := range got {
		if _, ok := want[group]; !ok && len(rels) > 0 {
			diffs = append(diffs, fmt.Sprintf("group %d: want no such group, got %v", group, rows(rels)))
		}
	}
	return diffs
}

// checkBatchConcreteValuesAgrees covers BatchConcreteValuesProvider returning the
// same values as ConcreteValues, for the same reason.
func checkBatchConcreteValuesAgrees(ctx context.Context, t *testing.T, p ecl.DataProvider) {
	batch, ok := p.(ecl.BatchConcreteValuesProvider)
	if !ok {
		t.Skip("the provider does not implement ecl.BatchConcreteValuesProvider; the evaluator will call ConcreteValues once per concept and type")
	}

	all := mustAllConcepts(ctx, t, p)
	ids := sample(all, 20)
	types := sample(all, 10) // any concept may be an attribute type

	batched, err := batch.ConcreteValuesBatch(ctx, ids, types)
	if err != nil {
		t.Fatalf("ConcreteValuesBatch: %v", err)
	}

	found := false
	for _, id := range ids {
		for _, typeID := range types {
			single, err := p.ConcreteValues(ctx, id, typeID)
			if err != nil {
				continue
			}
			if len(single) > 0 {
				found = true
			}
			if len(single) != len(batched[id][typeID]) {
				t.Errorf("concept %s type %s: ConcreteValues returned %d values, ConcreteValuesBatch %d",
					id, typeID, len(single), len(batched[id][typeID]))
			}
		}
	}
	if !found {
		t.Skip("no concrete value found among the sampled pairs, so agreement could only be checked on empty results")
	}
}

// checkInboundAgreesWithTargets covers InboundRelationshipsProvider agreeing with
// RelationshipTargets about WHICH concepts are pointed at.
//
// The capability adds the multiplicity a Set cannot carry, but the membership must
// still match: the evaluator uses RelationshipTargets for `R attr = value` and the
// capability for the counted forms, so a disagreement makes two spellings of one
// question give different answers.
func checkInboundAgreesWithTargets(ctx context.Context, t *testing.T, p ecl.DataProvider) {
	inbound, ok := p.(ecl.InboundRelationshipsProvider)
	if !ok {
		t.Skip("the provider does not implement ecl.InboundRelationshipsProvider; a cardinality or \"!=\" on a reverse attribute will report ErrUnsupportedFeature")
	}

	all := mustAllConcepts(ctx, t, p)
	types := ecl.NewSetFromSlice(sample(all, 10))

	byTarget, err := inbound.InboundRelationships(ctx, all, types)
	if err != nil {
		t.Fatalf("InboundRelationships: %v", err)
	}
	if len(byTarget) == 0 {
		t.Skip("no inbound relationship found for the sampled types, so agreement cannot be checked")
	}

	// Every target the capability reports must also be a target according to
	// RelationshipTargets, asked with the sources the capability named.
	for target, rels := range byTarget {
		sources := make([]string, 0, len(rels))
		for _, r := range rels {
			sources = append(sources, r.SourceID)
		}
		targets, err := p.RelationshipTargets(ctx, ecl.NewSetFromSlice(sources), types)
		if err != nil {
			t.Skipf("RelationshipTargets reported: %v", err)
		}
		if !nonNilSet(targets).Contains(target) {
			t.Errorf("InboundRelationships says %v point at %s, but RelationshipTargets does not report %s as a target",
				sources, target, target)
		}
	}
}

// checkNegatedDescriptionIsRowLevel covers NegatingDescriptionProvider negating
// per description ROW rather than by subtracting sets.
//
// The distinction is the entire reason the capability exists: a concept holding
// both an FSN and a Spanish synonym satisfies `language != es` through the FSN, so
// the negated result is NOT the complement of the positive one. A provider that
// implements the interface by subtracting has changed nothing.
func checkNegatedDescriptionIsRowLevel(ctx context.Context, t *testing.T, p ecl.DataProvider) {
	negating, ok := p.(ecl.NegatingDescriptionProvider)
	if !ok {
		t.Skip("the provider does not implement ecl.NegatingDescriptionProvider; negated description filters will report ErrUnsupportedFeature")
	}

	// Find a concept with descriptions in TWO languages: it is the only shape that
	// tells row-level negation apart from set subtraction, because it must appear
	// in both the positive and the negated result.
	byLanguage := map[string]ecl.Set{}
	for _, code := range []string{"en", "es", "fr", "de", "nl", "sv", "da", "no", "fi", "et"} {
		set, err := p.MatchDescription(ctx, ecl.DescriptionFilterOpts{Languages: []string{code}})
		if err != nil {
			t.Skipf("MatchDescription reported: %v", err)
		}
		if s := nonNilSet(set); s.Len() > 0 {
			byLanguage[code] = s
		}
	}
	if len(byLanguage) < 2 {
		t.Skip("fewer than two description languages found among the common codes, so row-level negation cannot be told apart from set subtraction here")
	}

	// Sorted, so the check exercises the same language every run: iterating the
	// map picked one at random and returned after the first usable candidate, which
	// made coverage vary between runs.
	languages := make([]string, 0, len(byLanguage))
	for code := range byLanguage {
		languages = append(languages, code)
	}
	sort.Strings(languages)

	for _, language := range languages {
		positive := byLanguage[language]
		// Concepts in this language that are also in some other language.
		multilingual := ecl.NewSet()
		for other, set := range byLanguage {
			if other != language {
				multilingual = multilingual.Union(positive.Intersect(set))
			}
		}
		if multilingual.Len() == 0 {
			continue
		}

		negated, err := negating.MatchDescriptionNegated(ctx, ecl.NegatedDescriptionFilterOpts{
			Opts:             ecl.DescriptionFilterOpts{Languages: []string{language}},
			LanguagesNegated: true,
		})
		if err != nil {
			t.Fatalf("MatchDescriptionNegated: %v", err)
		}

		missing := multilingual.Minus(nonNilSet(negated))
		if missing.Len() > 0 {
			t.Errorf("%v have a description in %q AND in another language, so they satisfy `language != %s` "+
				"through that other description, but MatchDescriptionNegated omits them. "+
				"The negation has to be applied per description ROW; subtracting the concepts that have a %q "+
				"description is what this capability exists to replace.",
				missing.Slice(), language, language, language)
		}
		return
	}
	t.Skip("no concept found with descriptions in two languages, so row-level negation cannot be told apart from set subtraction here")
}

// ---------------------------------------------------------------------------
// Probing helpers
// ---------------------------------------------------------------------------.

// mustAllConcepts fetches AllConcepts, skipping the check when the provider
// cannot answer it: everything here needs somewhere to start.
func mustAllConcepts(ctx context.Context, t *testing.T, p ecl.DataProvider) ecl.Set {
	t.Helper()
	all, err := p.AllConcepts(ctx)
	if err != nil {
		if errors.Is(err, ecl.ErrUnsupportedFeature) {
			t.Skipf("AllConcepts is not implemented, so the contract cannot be probed: %v", err)
		}
		t.Skipf("AllConcepts reported: %v", err)
	}
	all = nonNilSet(all)
	if all.Len() == 0 {
		t.Skip("AllConcepts is empty, so there is no data to probe")
	}
	return all
}

// findConceptWithChildren returns a concept that has children, skipping the check
// when the provider exposes no hierarchy.
func findConceptWithChildren(ctx context.Context, t *testing.T, p ecl.DataProvider) (parent string, children []string) {
	t.Helper()
	all := mustAllConcepts(ctx, t, p)

	for _, id := range sample(all, 40) {
		children, err := p.Children(ctx, []string{id}, false)
		if err != nil {
			continue
		}
		if kids := nonNilSet(children).Slice(); len(kids) > 0 {
			return id, kids
		}
	}
	t.Skip("no concept with children found among the sampled concepts, so the hierarchy cannot be probed")
	return "", nil
}

// sample returns up to n elements of a set, in the set's sorted order so the
// choice is deterministic across runs.
func sample(set ecl.Set, n int) []string {
	if set == nil {
		return nil
	}
	ids := set.Slice()
	if len(ids) > n {
		ids = ids[:n]
	}
	return ids
}

// nonNilSet normalizes a Set so a provider that breaks the non-nil rule produces
// a reported failure rather than a panic inside this suite.
func nonNilSet(s ecl.Set) ecl.Set {
	if s == nil {
		return ecl.NewSet()
	}
	return s
}

func boolPtr(b bool) *bool { return &b }

// checkDialectAliasResolves covers DialectAliasResolver.
//
// The failure this guards is an implementation that answers every alias, whether
// it knows it or not. The capability's contract is that an unknown alias must be
// ABSENT from the map: absent means "cannot resolve", which the evaluator reports,
// while returning an empty slice reads as "no dialect constraint" and silently
// widens the query to every dialect. An implementation backed by a map lookup gets
// this right by accident; one that builds the result by iterating the request does
// not.
//
// It also checks that a resolved alias names reference sets the provider actually
// has members for, since an alias mapped to an SCTID nothing is a member of makes
// every expression using it return the empty set.
func checkDialectAliasResolves(ctx context.Context, t *testing.T, p ecl.DataProvider) {
	resolver, ok := p.(ecl.DialectAliasResolver)
	if !ok {
		t.Skip("the provider does not implement ecl.DialectAliasResolver; the dialect alias form will report ErrUnsupportedFeature")
	}

	// en-gb and en-us are the two aliases every SNOMED CT edition shares, so they
	// are the only ones a data-independent check may expect.
	const gb, us = "en-gb", "en-us"
	resolved, err := resolver.ResolveDialectAliases(ctx, []string{gb, us})
	if err != nil {
		t.Fatalf("ResolveDialectAliases: %v", err)
	}
	if len(resolved) == 0 {
		t.Skipf("the provider resolves neither %s nor %s, so there is nothing to check", gb, us)
	}

	for alias, ids := range resolved {
		if len(ids) == 0 {
			t.Errorf("alias %q maps to an empty slice; an alias that cannot be resolved must be ABSENT from the map, because an empty slice reads as \"no dialect constraint\" and widens the query to every dialect", alias)
		}
	}

	// A nonsense alias must not come back. It is deliberately not a plausible
	// dialect: a provider is entitled to know aliases this check has never heard
	// of, so only something no edition could define proves anything.
	const nonsense = "zz-nonexistent-dialect"
	got, err := resolver.ResolveDialectAliases(ctx, []string{nonsense})
	if err != nil {
		t.Fatalf("ResolveDialectAliases with an unknown alias: %v", err)
	}
	if _, present := got[nonsense]; present {
		t.Errorf("the provider resolved %q, an alias no SNOMED CT edition defines; an unknown alias must be absent from the result so the evaluator can report it instead of matching every dialect", nonsense)
	}
}

// checkDescriptionIDIsMatchable covers DescriptionIDProvider, as far as a
// data-independent check can.
//
// It verifies one property: an id no description carries matches nothing. That is
// small, and it is the direction that matters — a description id filter which
// matches something it should not is WIDER than what was asked, and widening
// silently is the failure this capability exists to avoid. It was worth having a
// field for the ids only if the ids are actually applied.
//
// # What this deliberately does NOT check
//
// The property that really matters is that the id and the sibling clauses hold on
// the SAME description row: `{{ D id = X, language = es }}` must not match a
// concept whose FSN carries the id and whose synonym is Spanish. Checking that
// needs a real description id, and DataProvider has no method that enumerates
// them — there is no way to ask "give me an id you know". Guessing from a
// hardcoded list would test the guess, not the provider.
//
// Rather than add a method to the contract for the benefit of a test, the row-level
// property is covered where a real id IS available: the bundled conformance suite,
// whose 05-filters.yaml pairs a Spanish description's id with `language = es` and
// then with `language = en` and requires the second to be empty. Run
// VerifyFixture for that; this check cannot stand in for it, and says so rather
// than implying coverage it does not have.
func checkDescriptionIDIsMatchable(ctx context.Context, t *testing.T, p ecl.DataProvider) {
	byID, ok := p.(ecl.DescriptionIDProvider)
	if !ok {
		t.Skip("the provider does not implement ecl.DescriptionIDProvider; `{{ D id = ... }}` will report ErrUnsupportedFeature")
	}

	// Not a plausible description id in any edition: fifteen digits and no valid
	// check digit, so a provider that knows it is not answering from data.
	const absent = "999999999999999"

	got, err := byID.MatchDescriptionByID(ctx, ecl.DescriptionIDFilterOpts{DescriptionIDs: []string{absent}})
	if err != nil {
		t.Fatalf("MatchDescriptionByID: %v", err)
	}
	if s := nonNilSet(got); s.Len() > 0 {
		t.Errorf("an id no description carries matched %d concept(s), so the id constraint is not being applied;\n"+
			"a description id filter that matches more than it should is wider than what was asked, which is exactly\n"+
			"what carrying the ids in a capability rather than an ignored Opts field is meant to prevent", s.Len())
	}

	// The negated form of the same id: every concept with any description should
	// come back, since none of them carries it. This is the other direction, and
	// it catches a Negate flag that is read but never applied.
	negated, err := byID.MatchDescriptionByID(ctx, ecl.DescriptionIDFilterOpts{
		DescriptionIDs: []string{absent},
		Negate:         true,
	})
	if err != nil {
		t.Fatalf("MatchDescriptionByID negated: %v", err)
	}
	all, err := p.MatchDescription(ctx, ecl.DescriptionFilterOpts{})
	if err != nil {
		t.Skipf("MatchDescription reported: %v", err)
	}
	if want, got := nonNilSet(all).Len(), nonNilSet(negated).Len(); want > 0 && got != want {
		t.Errorf("`id != %s` matched %d concept(s) but %d have descriptions at all;\n"+
			"no description carries that id, so every one of them satisfies the negation", absent, got, want)
	}
}

// checkRefsetFieldProjection covers RefsetFieldProjector.
//
// One property, and it is the one that makes the capability worth having:
// projecting referencedComponentId must return exactly what RefsetMembers
// returns. That column IS the member, so the two are the same question asked two
// ways, and an implementation where they disagree has either a projection that
// reads the wrong column or a membership that misses rows.
//
// It found a real defect in the reference fixture: association reference set rows
// were reachable through the projection and not through RefsetMembers, so
// `^ [referencedComponentId] X` returned a member that `^ X` did not.
//
// The other fields cannot be checked without knowing the reference set's
// descriptor, which DataProvider does not expose. Refusing a field is checked
// only for its ERROR SHAPE, since that is data-independent: a provider that
// cannot express a field must wrap ErrUnsupportedFeature, so a caller mapping
// sentinels to HTTP answers does not report an unhealthy backend for an
// expression that will never work.
func checkRefsetFieldProjection(ctx context.Context, t *testing.T, p ecl.DataProvider) {
	projector, ok := p.(ecl.RefsetFieldProjector)
	if !ok {
		t.Skip("the provider does not implement ecl.RefsetFieldProjector; `^ [field] X` will report ErrUnsupportedFeature")
	}

	refsets := discoverRefsets(ctx, t, p)
	if len(refsets) == 0 {
		t.Skip("no reference set with members could be discovered, so a projection has nothing to return")
	}

	for _, refsetID := range refsets {
		members, err := p.RefsetMembers(ctx, []string{refsetID})
		if err != nil {
			t.Fatalf("RefsetMembers: %v", err)
		}
		projected, err := projector.ProjectRefsetField(ctx, ecl.RefsetProjectionOpts{
			RefsetIDs: []string{refsetID},
			Field:     fieldReferencedComponentID,
		})
		if err != nil {
			t.Fatalf("ProjectRefsetField(referencedComponentId): %v", err)
		}

		want, got := nonNilSet(members), nonNilSet(projected)
		if want.Len() != got.Len() || want.Minus(got).Len() > 0 {
			t.Errorf("reference set %s: RefsetMembers returned %d concept(s) and projecting referencedComponentId returned %d;\n"+
				"that column is the member itself, so the two must agree — one of them is reading or missing rows",
				refsetID, want.Len(), got.Len())
		}
	}

	// A field no reference set descriptor defines. The shape of the refusal is
	// what matters, not that it refuses: an empty Set would read as "no members
	// matched" and be taken for an answer.
	_, err := projector.ProjectRefsetField(ctx, ecl.RefsetProjectionOpts{
		RefsetIDs: []string{refsets[0]},
		Field:     "zzNotAField",
	})
	switch {
	case err == nil:
		t.Errorf("projecting a field no reference set defines returned no error; an unusable field must be refused, because an empty Set reads as \"no members matched\" and a caller takes that for an answer")
	case !errors.Is(err, ecl.ErrUnsupportedFeature):
		t.Errorf("projecting an unusable field returned %v, which does not wrap ecl.ErrUnsupportedFeature;\n"+
			"a caller mapping sentinels to HTTP answers would report an unhealthy backend for an expression that will never work", err)
	}
}

// checkMemberRowColumns covers MemberRowColumnsProvider, as far as a
// data-independent check can.
//
// Every member row has an active flag, "1" or "0", so every member RefsetMembers returns
// has a row that active = 1 or active = 0 selects. The two together may return
// more — RefsetMembers is entitled to leave out members whose rows are all
// inactive — but never less. A provider that only knows the refset's
// additional fields answers neither: the empty set, which is the silent wrong
// answer the capability exists to rule out.
func checkMemberRowColumns(ctx context.Context, t *testing.T, p ecl.DataProvider) {
	if _, ok := p.(ecl.MemberRowColumnsProvider); !ok {
		t.Skip("the provider does not implement ecl.MemberRowColumnsProvider; `{{ M active/moduleId/effectiveTime … }}` will report ErrUnsupportedFeature")
	}

	refsets := discoverRefsets(ctx, t, p)
	if len(refsets) == 0 {
		t.Skip("no reference set with members could be discovered, so there is no member row to check")
	}

	for _, refsetID := range refsets {
		members, err := p.RefsetMembers(ctx, []string{refsetID})
		if err != nil {
			t.Fatalf("RefsetMembers: %v", err)
		}
		either := ecl.NewSet()
		for _, flag := range []string{"1", "0"} {
			got, err := p.RefsetMembersFiltered(ctx, []string{refsetID}, ecl.MemberFilterOpts{
				FieldName: ecl.MemberColumnActive, Op: "=", ValueSet: ecl.NewSetFromSlice([]string{flag}),
			})
			if err != nil {
				t.Fatalf("RefsetMembersFiltered(active = %s): %v", flag, err)
			}
			either = either.Union(nonNilSet(got))
		}

		// The flag is "1" or "0"; a provider that answers any other value with
		// members is not comparing the column at all.
		bogus, err := p.RefsetMembersFiltered(ctx, []string{refsetID}, ecl.MemberFilterOpts{
			FieldName: ecl.MemberColumnActive, Op: "=", ValueSet: ecl.NewSetFromSlice([]string{"zz"}),
		})
		if err != nil {
			t.Fatalf("RefsetMembersFiltered(active = zz): %v", err)
		}
		if n := nonNilSet(bogus).Len(); n > 0 {
			t.Errorf("reference set %s: active = zz, a value no row has, returned %d member(s); the provider is ignoring the active column's value", refsetID, n)
		}
		// With a projector the evaluator sends the active default on the same
		// row through ProjectRefsetField, so the two paths must agree on it.
		if projector, ok := p.(ecl.RefsetFieldProjector); ok {
			activeRow := ecl.MemberFilterOpts{FieldName: ecl.MemberColumnActive, Op: "=", ValueSet: ecl.NewSetFromSlice([]string{"1"})}
			viaFilter, err := p.RefsetMembersFiltered(ctx, []string{refsetID}, activeRow)
			if err != nil {
				t.Fatalf("RefsetMembersFiltered(active = 1): %v", err)
			}
			viaProjection, err := projector.ProjectRefsetField(ctx, ecl.RefsetProjectionOpts{
				RefsetIDs: []string{refsetID}, Field: fieldReferencedComponentID, Filters: []ecl.MemberFilterOpts{activeRow},
			})
			if err != nil {
				t.Fatalf("ProjectRefsetField(referencedComponentId, active = 1): %v", err)
			}
			a, b := nonNilSet(viaFilter), nonNilSet(viaProjection)
			if a.Len() != b.Len() || a.Minus(b).Len() > 0 {
				t.Errorf("reference set %s: active = 1 returns %d member(s) through RefsetMembersFiltered and %d through ProjectRefsetField; the evaluator uses either, so they must agree",
					refsetID, a.Len(), b.Len())
			}
		}
		if missing := nonNilSet(members).Minus(either); missing.Len() > 0 {
			t.Errorf("reference set %s: %d member(s) have no row that active = 1 or active = 0 selects;\n"+
				"every member row has an active flag, so each member must turn up under one of them — the provider is not answering the active column",
				refsetID, missing.Len())
		}
	}
}

// checkDescriptionMetadata covers DescriptionMetadataProvider, as far as a
// data-independent check can: a module and an effectiveTime no description
// can carry must match nothing. A provider that ignores the fields answers
// every description instead — the wider answer the declaration rules out.
func checkDescriptionMetadata(ctx context.Context, t *testing.T, p ecl.DataProvider) {
	if _, ok := p.(ecl.DescriptionMetadataProvider); !ok {
		t.Skip("the provider does not implement ecl.DescriptionMetadataProvider; `{{ D active/moduleId/effectiveTime … }}` will report ErrUnsupportedFeature")
	}
	for name, opts := range map[string]ecl.DescriptionFilterOpts{
		probeModuleID:              {ModuleIDs: []string{"0"}},
		"effectiveTime = 00000000": {EffectiveTime: "00000000", EffectiveTimeOp: "="},
		"effectiveTime > 99991231": {EffectiveTime: "99991231", EffectiveTimeOp: ">"},
	} {
		got, err := p.MatchDescription(ctx, opts)
		switch {
		case err != nil && name == probeModuleID:
			// "0" is no SCTID, which a provider may refuse.
			t.Logf("MatchDescription(%s) refused the probe: %v", name, err)
			continue
		case err != nil:
			t.Fatalf("MatchDescription(%s): %v", name, err)
		}
		if n := nonNilSet(got).Len(); n > 0 {
			t.Errorf("MatchDescription(%s), which no description can satisfy, returned %d concept(s); the provider is ignoring that field", name, n)
		}
	}
}

// checkDescriptionRows covers DescriptionRowMatcher, as far as a
// data-independent check can:
//
//   - a filter with no condition asks for any description, so it returns what
//     the active and the inactive halves of MatchDescription return together;
//   - it finds every concept MatchDescription finds by type, the two active
//     halves together are the empty filter, and Concepts scopes the answer;
//   - a language no description has matches nothing, and its negation matches
//     what the empty filter does;
//   - two conditions on one row return no more than either alone, and two
//     languages can hold on no row at all — which a provider answering each
//     condition on a different row of the concept breaks for any concept with
//     descriptions in both.
func checkDescriptionRows(ctx context.Context, t *testing.T, p ecl.DataProvider) {
	rows, ok := p.(ecl.DescriptionRowMatcher)
	if !ok {
		t.Skip("the provider does not implement ecl.DescriptionRowMatcher; two term clauses in one block, and term or metadata with dialect, report ErrUnsupportedFeature or are answered per dimension")
	}
	match := func(f ecl.DescriptionRowFilter) ecl.Set {
		t.Helper()
		got, err := rows.MatchDescriptionRows(ctx, f)
		if err != nil {
			t.Fatalf("MatchDescriptionRows: %v", err)
		}
		return nonNilSet(got)
	}
	anyDescription := match(ecl.DescriptionRowFilter{})

	halves := ecl.NewSet()
	for _, active := range []bool{true, false} {
		v := active
		got, err := p.MatchDescription(ctx, ecl.DescriptionFilterOpts{Active: &v})
		if err != nil {
			t.Fatalf("MatchDescription(active = %v): %v", active, err)
		}
		halves = halves.Union(nonNilSet(got))
	}
	if _, honorsActive := p.(ecl.DescriptionMetadataProvider); honorsActive && (anyDescription.Len() != halves.Len() || anyDescription.Minus(halves).Len() > 0) {
		t.Errorf("an empty DescriptionRowFilter returns %d concept(s), MatchDescription's active halves %d; both are every concept with a description", anyDescription.Len(), halves.Len())
	}

	checkDescriptionRowsAnswer(ctx, t, p, match, anyDescription)

	none := ecl.ValueCondition{Values: []string{"zz"}}
	// A value no description can have, on each dimension: a provider that
	// ignores the dimension answers every description instead.
	impossible := map[string]ecl.DescriptionRowFilter{
		"language zz":               {Languages: []ecl.ValueCondition{none}},
		probeTypeID:                 {Types: []ecl.ValueCondition{{Values: []string{"0"}}}},
		probeModuleID:               {Modules: []ecl.ValueCondition{{Values: []string{"0"}}}},
		probeDescriptionID:          {IDs: []ecl.ValueCondition{{Values: []string{"0"}}}},
		"effectiveTime = 00000000":  {EffectiveTimes: []ecl.TimeCondition{{Values: []string{"00000000"}, Op: "="}}},
		"term with no word like it": {Terms: []ecl.TermCondition{{Terms: []ecl.SearchTermOpts{{Term: "zzzzzzzzzzzz"}}}}},
		probeDialect:                {Dialects: []ecl.DialectCondition{{Entries: []ecl.DialectEntryOpts{{DialectIDs: []string{"0"}}}}}},
	}
	// The SCTID probes use "0", which a provider may refuse as invalid; that
	// is not ignoring the dimension. The others carry nothing to validate.
	sctidProbe := map[string]bool{probeTypeID: true, probeModuleID: true, probeDescriptionID: true, probeDialect: true}
	for name, f := range impossible {
		got, err := rows.MatchDescriptionRows(ctx, f)
		switch {
		case err != nil && sctidProbe[name]:
			t.Logf("MatchDescriptionRows(%s) refused the probe: %v", name, err)
			continue
		case err != nil:
			t.Errorf("MatchDescriptionRows(%s): %v", name, err)
			continue
		}
		if n := nonNilSet(got).Len(); n > 0 {
			t.Errorf("%s, which no description satisfies, returned %d concept(s); the provider is ignoring that condition", name, n)
		}

		// Negated, the same impossible condition holds on every row, so the
		// answer is every concept with a description: a provider that ignores
		// Negate answers the empty set instead. Dialects are left out — their
		// negation needs a membership in another dialect, not any row.
		negated, ok := negate(f)
		if !ok {
			continue
		}
		got, err = rows.MatchDescriptionRows(ctx, negated)
		switch {
		case err != nil && sctidProbe[name]:
			t.Logf("MatchDescriptionRows(NOT %s) refused the probe: %v", name, err)
			continue
		case err != nil:
			// The positive form was answered, so the negated one must be too.
			t.Errorf("MatchDescriptionRows(NOT %s): %v", name, err)
			continue
		}
		if n := nonNilSet(got).Len(); n != anyDescription.Len() {
			t.Errorf("NOT (%s) returned %d concept(s), the empty filter %d; every description satisfies it, so the provider is ignoring Negate", name, n, anyDescription.Len())
		}
	}

	// Active, against MatchDescription when the provider also declares it
	// honors the field there: both read the same flag on the same rows.
	if _, honorsActive := p.(ecl.DescriptionMetadataProvider); honorsActive {
		for _, active := range []bool{true, false} {
			v := active
			want, err := p.MatchDescription(ctx, ecl.DescriptionFilterOpts{Active: &v})
			if err != nil {
				t.Fatalf("MatchDescription(active = %v): %v", active, err)
			}
			got := match(ecl.DescriptionRowFilter{Active: &v})
			if w := nonNilSet(want); got.Len() != w.Len() || got.Minus(w).Len() > 0 {
				t.Errorf("active = %v returns %d concept(s) through MatchDescriptionRows and %d through MatchDescription; the two must agree", active, got.Len(), w.Len())
			}
		}
	}

	// Two values of one column can hold on no single row, whatever the data:
	// a provider answering each condition on a different description of the
	// concept returns every concept with a description of each.
	for name, f := range map[string]ecl.DescriptionRowFilter{
		"language = en and language = es": {Languages: []ecl.ValueCondition{{Values: []string{"en"}}, {Values: []string{"es"}}}},
		"type = FSN and type = synonym":   {Types: []ecl.ValueCondition{{Values: []string{typeFSN}}, {Values: []string{typeSynonym}}}},
	} {
		if got := match(f); got.Len() > 0 {
			t.Errorf("%s on ONE row returned %d concept(s); no description has both, so the provider is answering the conditions on different rows", name, got.Len())
		}
	}
}

// checkDescriptionRowsAnswer is the half of checkDescriptionRows that a
// provider answering nothing fails: without it every probe there passes on an
// empty answer.
func checkDescriptionRowsAnswer(ctx context.Context, t *testing.T, p ecl.DataProvider, match func(ecl.DescriptionRowFilter) ecl.Set, anyDescription ecl.Set) {
	t.Helper()
	// Not vacuous: every concept MatchDescription finds by type has a
	// description, so the empty filter finds it too. A provider answering
	// nothing would pass every probe below.
	typed, err := p.MatchDescription(ctx, ecl.DescriptionFilterOpts{TypeIDs: []string{typeFSN, typeSynonym}})
	if err != nil {
		t.Fatalf("MatchDescription(type = FSN or synonym): %v", err)
	}
	if missing := nonNilSet(typed).Minus(anyDescription); missing.Len() > 0 {
		t.Errorf("an empty DescriptionRowFilter misses %d concept(s) MatchDescription finds by type, %v; it asks for any description", missing.Len(), sample(missing, 3))
	}

	// Every row is active or not, so the two halves are the empty filter.
	if halves := match(ecl.DescriptionRowFilter{Active: boolPtr(true)}).Union(match(ecl.DescriptionRowFilter{Active: boolPtr(false)})); halves.Len() != anyDescription.Len() || anyDescription.Minus(halves).Len() > 0 {
		t.Errorf("active = true and active = false return %d concept(s) together, the empty filter %d; every description is one or the other", halves.Len(), anyDescription.Len())
	}

	// Concepts scopes the answer and nothing else, as the evaluator sends it
	// on every operand but a wildcard: the whole set and a part of it.
	for _, scope := range []ecl.Set{anyDescription, ecl.NewSetFromSlice(sample(anyDescription, anyDescription.Len()/2))} {
		if got := match(ecl.DescriptionRowFilter{Concepts: scope}); got.Len() != scope.Len() || scope.Minus(got).Len() > 0 {
			t.Errorf("Concepts of %d concept(s), each with a description, returned %d; the candidates scope the answer", scope.Len(), got.Len())
		}
	}
}

// The probe names of the description-row checks whose value is the SCTID "0".
// The FSN and synonym description types.
const typeFSN, typeSynonym = "900000000000003001", "900000000000013009"

const (
	probeTypeID        = "typeId 0"
	probeModuleID      = "moduleId 0"
	probeDescriptionID = "id 0"
	probeDialect       = "dialect 0"
)

// negate returns f with its one condition negated, for the conditions whose
// negation holds on every row when the condition holds on none.
func negate(f ecl.DescriptionRowFilter) (ecl.DescriptionRowFilter, bool) {
	flip := func(cs []ecl.ValueCondition) []ecl.ValueCondition {
		out := append([]ecl.ValueCondition(nil), cs...)
		for i := range out {
			out[i].Negate = !out[i].Negate
		}
		return out
	}
	switch {
	case len(f.Languages) > 0:
		return ecl.DescriptionRowFilter{Languages: flip(f.Languages)}, true
	case len(f.Types) > 0:
		return ecl.DescriptionRowFilter{Types: flip(f.Types)}, true
	case len(f.Modules) > 0:
		return ecl.DescriptionRowFilter{Modules: flip(f.Modules)}, true
	case len(f.IDs) > 0:
		return ecl.DescriptionRowFilter{IDs: flip(f.IDs)}, true
	case len(f.Terms) > 0:
		t := append([]ecl.TermCondition(nil), f.Terms...)
		for i := range t {
			t[i].Negate = !t[i].Negate
		}
		return ecl.DescriptionRowFilter{Terms: t}, true
	}
	return f, false
}

// discoverRefsets finds reference sets that have members, by asking which ones
// contain the concepts the provider knows. There is no method that enumerates
// reference sets, so this works with what the interface offers and returns
// nothing when the provider cannot answer.
func discoverRefsets(ctx context.Context, t *testing.T, p ecl.DataProvider) []string {
	t.Helper()

	all, err := p.AllConcepts(ctx)
	if err != nil {
		return nil
	}
	concepts := nonNilSet(all).Slice()
	if len(concepts) > 200 {
		concepts = concepts[:200] // a sample is enough to find a reference set
	}

	found, err := p.RefsetsContainingMembers(ctx, concepts)
	if err != nil {
		return nil
	}
	out := nonNilSet(found).Slice()
	sort.Strings(out)
	return out
}
