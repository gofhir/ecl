package providertest

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gofhir/ecl/ecl"
)

func TestDiffGroups(t *testing.T) {
	rel := func(typeID, target string) ecl.Relationship {
		return ecl.Relationship{TypeID: typeID, TargetID: target, GroupNum: 1}
	}
	value := func(v string) ecl.Relationship {
		return ecl.Relationship{TypeID: "t", GroupNum: 1, ConcreteValue: &ecl.ConcreteValue{Kind: "integer", Value: v}}
	}
	one := func(rels ...ecl.Relationship) map[int][]ecl.Relationship { return map[int][]ecl.Relationship{1: rels} }

	for name, c := range map[string]struct {
		want, got map[int][]ecl.Relationship
		differs   bool
	}{
		"order is free":        {want: one(rel("t", "a"), rel("t", "b")), got: one(rel("t", "b"), rel("t", "a"))},
		"empty group may go":   {want: one(), got: nil},
		"empty group may stay": {want: nil, got: one()},
		"equal payloads":       {want: one(value("5")), got: one(value("5"))},
		"other target":         {want: one(rel("t", "a")), got: one(rel("t", "b")), differs: true},
		"other type":           {want: one(rel("t", "a")), got: one(rel("u", "a")), differs: true},
		"other payload":        {want: one(value("5")), got: one(value("6")), differs: true},
		"payload lost":         {want: one(value("5")), got: one(rel("t", "")), differs: true},
		"other repetition": {
			want:    one(rel("t", "a"), rel("t", "a"), rel("t", "b")),
			got:     one(rel("t", "a"), rel("t", "b"), rel("t", "b")),
			differs: true,
		},
		"missing group": {want: one(rel("t", "a")), got: nil, differs: true},
		"extra group":   {want: nil, got: one(rel("t", "a")), differs: true},
	} {
		assert.Equalf(t, c.differs, len(diffGroups(c.want, c.got)) > 0, "%s", name)
	}
}

func TestCloneGroupsIsIndependent(t *testing.T) {
	original := map[int][]ecl.Relationship{1: {
		{TypeID: "t", TargetID: "v", GroupNum: 1},
		{TypeID: "u", GroupNum: 1, ConcreteValue: &ecl.ConcreteValue{Kind: "integer", Value: "5"}},
	}}
	clone := cloneGroups(original)
	require.Empty(t, diffGroups(original, clone))

	original[1][0].TypeID = "x"
	original[1][1].ConcreteValue.Value = "6"
	original[2] = []ecl.Relationship{{TypeID: "t"}}
	assert.Equal(t, map[int][]ecl.Relationship{1: {
		{TypeID: "t", TargetID: "v", GroupNum: 1},
		{TypeID: "u", GroupNum: 1, ConcreteValue: &ecl.ConcreteValue{Kind: "integer", Value: "5"}},
	}}, clone)
}

func TestReferenceTypedProperties(t *testing.T) {
	p := NewInMemoryProvider(&FixtureSpec{Relationships: []FixtureRelationship{
		{Source: "c", TypeID: "t", Target: "v", Group: 1},
		{Source: "c", TypeID: "u", Target: "v", Group: 2},
		{Source: "d", TypeID: "u", Target: "v", Group: 1},
	}})
	typed, ok := p.(ecl.TypedPropertiesProvider)
	require.True(t, ok)

	got, err := typed.PropertiesByGroupOfTypes(context.Background(), []string{"c", "d"}, ecl.NewSetFromSlice([]string{"t"}))
	require.NoError(t, err)
	assert.Equal(t, map[string]map[int][]ecl.Relationship{"c": {1: {{TypeID: "t", TargetID: "v", GroupNum: 1}}}}, got)

	got, err = typed.PropertiesByGroupOfTypes(context.Background(), []string{"c"}, ecl.NewSet())
	require.NoError(t, err)
	assert.Empty(t, got)

	_, ok = WithoutRowMatcher(p).(ecl.TypedPropertiesProvider)
	assert.True(t, ok, "WithoutRowMatcher forwards the capability")
}
