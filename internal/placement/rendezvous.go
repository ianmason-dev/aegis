package placement

import (
	"crypto/sha256"
	"encoding/binary"
	"sort"
)

type scoredNode struct {
	id    string
	score uint64
}

// Select returns up to count stable rendezvous-hash winners in descending score order.
func Select(key string, nodes []string, count int) []string {
	if count <= 0 || len(nodes) == 0 {
		return nil
	}
	scores := make([]scoredNode, 0, len(nodes))
	seen := make(map[string]bool, len(nodes))
	for _, id := range nodes {
		if seen[id] {
			continue
		}
		seen[id] = true
		h := sha256.Sum256([]byte(key + "\x00" + id))
		scores = append(scores, scoredNode{id: id, score: binary.BigEndian.Uint64(h[:8])})
	}
	sort.Slice(scores, func(i, j int) bool {
		if scores[i].score == scores[j].score {
			return scores[i].id < scores[j].id
		}
		return scores[i].score > scores[j].score
	})
	if count > len(scores) {
		count = len(scores)
	}
	out := make([]string, count)
	for i := range out {
		out[i] = scores[i].id
	}
	return out
}
