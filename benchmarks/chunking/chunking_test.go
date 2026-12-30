package chunking

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"math/rand"
	"testing"

	"github.com/ian/aegis/internal/chunker"
)

func corpus() ([]byte, []byte) {
	base := make([]byte, 32<<20)
	r := rand.New(rand.NewSource(20261230))
	_, _ = r.Read(base)
	modified := make([]byte, 0, len(base)+64)
	modified = append(modified, base[:8<<20]...)
	modified = append(modified, bytes.Repeat([]byte{0xa7}, 64)...)
	modified = append(modified, base[8<<20:]...)
	return base, modified
}
func fingerprints(data []byte, mode string) (map[string]struct{}, error) {
	c, err := chunker.New(bytes.NewReader(data), mode)
	if err != nil {
		return nil, err
	}
	out := map[string]struct{}{}
	for {
		part, err := c.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(part.Data)
		out[hex.EncodeToString(sum[:])] = struct{}{}
	}
	return out, nil
}
func BenchmarkChunkingAndReuse(b *testing.B) {
	base, modified := corpus()
	for _, mode := range []string{"fixed", "fastcdc"} {
		b.Run(mode, func(b *testing.B) {
			baseline, err := fingerprints(base, mode)
			if err != nil {
				b.Fatal(err)
			}
			b.SetBytes(int64(len(modified)))
			b.ResetTimer()
			var chunks, reused int
			for i := 0; i < b.N; i++ {
				c, err := chunker.New(bytes.NewReader(modified), mode)
				if err != nil {
					b.Fatal(err)
				}
				reused = 0
				chunks = 0
				for {
					part, err := c.Next()
					if err == io.EOF {
						break
					}
					if err != nil {
						b.Fatal(err)
					}
					chunks++
					sum := sha256.Sum256(part.Data)
					if _, ok := baseline[hex.EncodeToString(sum[:])]; ok {
						reused += len(part.Data)
					}
				}
			}
			b.ReportMetric(float64(chunks), "chunks/op")
			b.ReportMetric(float64(reused), "reused-B/op")
		})
	}
}
