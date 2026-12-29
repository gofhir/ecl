package ecl_test

import (
	"context"
	"strconv"
	"testing"

	"github.com/gofhir/ecl/ecl"
)

// sparseValues is a provider that answers only what it holds: each concept is
// also an attribute type of nothing, and has one concrete value. The bundled
// provider scans per (concept, type) pair, which would swamp the measurement.
type sparseValues struct {
	ecl.UnimplementedDataProvider
	all    ecl.Set
	values map[string]string // concept → the one type it has a value of
}

func (p sparseValues) AllConcepts(context.Context) (ecl.Set, error) { return p.all, nil }

func (p sparseValues) ConcreteValuesBatch(_ context.Context, conceptIDs, typeIDs []string) (map[string]map[string][]ecl.ConcreteValue, error) {
	wanted := make(map[string]bool, len(typeIDs))
	for _, id := range typeIDs {
		wanted[id] = true
	}
	out := make(map[string]map[string][]ecl.ConcreteValue, len(conceptIDs))
	for _, id := range conceptIDs {
		if typeID := p.values[id]; wanted[typeID] {
			out[id] = map[string][]ecl.ConcreteValue{typeID: {{Kind: "integer", Value: "5"}}}
		}
	}
	return out, nil
}

// BenchmarkWildcardConcrete should grow in proportion to the concepts (#53).
func BenchmarkWildcardConcrete(b *testing.B) {
	for _, n := range []int{5000, 20000} {
		ids := make([]string, n)
		p := sparseValues{values: make(map[string]string, n)}
		for i := range ids {
			ids[i] = strconv.Itoa(100000000 + i)
		}
		for i, id := range ids {
			p.values[id] = ids[i%10]
		}
		p.all = ecl.NewSetFromSlice(ids)
		tree, err := ecl.Parse("* : * = #5")
		if err != nil {
			b.Fatal(err)
		}
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				set, err := ecl.Evaluate(context.Background(), tree, p)
				if err != nil || set.Len() != n {
					b.Fatalf("got %v, %v", set, err)
				}
			}
		})
	}
}
