package placement

import (
	"reflect"
	"testing"
)

func TestSelectIsStableUniqueAndBounded(t *testing.T) {
	nodes := []string{"n1", "n2", "n3", "n4", "n1"}
	a := Select("chunk-digest", nodes, 3)
	b := Select("chunk-digest", nodes, 3)
	if len(a) != 3 || !reflect.DeepEqual(a, b) {
		t.Fatalf("unstable selection: %v %v", a, b)
	}
	seen := map[string]bool{}
	for _, n := range a {
		if seen[n] {
			t.Fatalf("duplicate node %s", n)
		}
		seen[n] = true
	}
	if got := Select("x", nodes, 9); len(got) != 4 {
		t.Fatalf("wanted all unique nodes, got %v", got)
	}
}
func TestAddingNodeMovesOnlySomeKeys(t *testing.T) {
	old := []string{"n1", "n2", "n3"}
	next := []string{"n1", "n2", "n3", "n4"}
	moved := 0
	for i := 0; i < 500; i++ {
		key := string(rune(i + 1))
		a := Select(key, old, 3)
		b := Select(key, next, 3)
		same := true
		for _, n := range a {
			found := false
			for _, m := range b {
				if n == m {
					found = true
				}
			}
			if !found {
				same = false
			}
		}
		if !same {
			moved++
		}
	}
	if moved == 0 || moved >= 500 {
		t.Fatalf("unexpected movement after node addition: %d", moved)
	}
}
