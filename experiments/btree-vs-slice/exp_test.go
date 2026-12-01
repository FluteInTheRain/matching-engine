package exp

import (
	"fmt"
	"sort"
	"testing"

	"github.com/google/btree"
)

// lvl stands for the engine's price level (pointer, like the real one).
type lvl struct{ price, total int64 }

// sliceSide mimics engine/book.go: sorted by price ascending, best (highest bid) last.
type sliceSide struct{ l []*lvl }

func (s *sliceSide) idx(p int64) (int, bool) {
	i := sort.Search(len(s.l), func(i int) bool { return s.l[i].price >= p })
	return i, i < len(s.l) && s.l[i].price == p
}
func (s *sliceSide) insert(v *lvl) {
	i, _ := s.idx(v.price)
	s.l = append(s.l, nil)
	copy(s.l[i+1:], s.l[i:])
	s.l[i] = v
}
func (s *sliceSide) remove(p int64) {
	i, _ := s.idx(p)
	copy(s.l[i:], s.l[i+1:])
	s.l[len(s.l)-1] = nil
	s.l = s.l[:len(s.l)-1]
}
func (s *sliceSide) best() *lvl { return s.l[len(s.l)-1] }

type treeSide struct{ t *btree.BTreeG[*lvl] }

func newTree() *treeSide {
	return &treeSide{btree.NewG(32, func(a, b *lvl) bool { return a.price < b.price })}
}
func (s *treeSide) insert(v *lvl)  { s.t.ReplaceOrInsert(v) }
func (s *treeSide) remove(p int64) { s.t.Delete(&lvl{price: p}) }
func (s *treeSide) best() *lvl     { v, _ := s.t.Max(); return v }

type side interface {
	insert(*lvl)
	remove(int64)
	best() *lvl
}

const base, step = 1_000_000, 2

func build(kind string, n int) side {
	var s side
	if kind == "slice" {
		s = &sliceSide{}
	} else {
		s = newTree()
	}
	for i := 0; i < n; i++ { // ascending inserts: each lands at the best end, as in a rising market
		s.insert(&lvl{price: base + int64(i)*step, total: 1})
	}
	return s
}

var sizes = []int{10, 100, 1000, 10000, 100000}

func run(b *testing.B, name string, price func(n int) int64) {
	for _, kind := range []string{"slice", "btree"} {
		for _, n := range sizes {
			b.Run(fmt.Sprintf("%s/%s/levels=%d", name, kind, n), func(b *testing.B) {
				s := build(kind, n)
				p := price(n)
				v := &lvl{price: p, total: 1}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					s.insert(v)
					s.remove(p)
				}
			})
		}
	}
}

func BenchmarkInsertRemoveNearBest(b *testing.B) {
	run(b, "NearBest", func(n int) int64 { return base + int64(n)*step + 10 })
}
func BenchmarkInsertRemoveMiddle(b *testing.B) {
	run(b, "Middle", func(n int) int64 { return base + int64(n/2)*step + 1 })
}
func BenchmarkInsertRemoveFar(b *testing.B) {
	run(b, "Far", func(n int) int64 { return base - 10 })
}

var sink *lvl

func BenchmarkBest(b *testing.B) {
	for _, kind := range []string{"slice", "btree"} {
		for _, n := range sizes {
			b.Run(fmt.Sprintf("Best/%s/levels=%d", kind, n), func(b *testing.B) {
				s := build(kind, n)
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					sink = s.best()
				}
			})
		}
	}
}
