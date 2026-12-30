package chunker

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"testing"
)

func chunks(t *testing.T, data []byte) [][]byte {
	t.Helper()
	c, err := New(bytes.NewReader(data), "fastcdc")
	if err != nil {
		t.Fatal(err)
	}
	var out [][]byte
	for {
		part, err := c.Next()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, append([]byte(nil), part.Data...))
	}
}
func TestFastCDCDeterministicAndBounded(t *testing.T) {
	data := make([]byte, 9<<20)
	x := uint32(0x12345678)
	for i := range data {
		x ^= x << 13
		x ^= x >> 17
		x ^= x << 5
		data[i] = byte(x)
	}
	a, b := chunks(t, data), chunks(t, data)
	if len(a) < 2 {
		t.Fatalf("expected multiple chunks, got %d", len(a))
	}
	if len(a) != len(b) {
		t.Fatalf("chunk count changed: %d != %d", len(a), len(b))
	}
	for i := range a {
		if len(a[i]) > MaxSize {
			t.Fatalf("chunk %d exceeded maximum: %d", i, len(a[i]))
		}
		if i < len(a)-1 && len(a[i]) < MinSize {
			t.Fatalf("non-final chunk %d below minimum: %d", i, len(a[i]))
		}
		if !bytes.Equal(a[i], b[i]) {
			t.Fatalf("chunk %d was not deterministic", i)
		}
	}
}
func TestFastCDCEmptyInput(t *testing.T) {
	if got := chunks(t, nil); len(got) != 0 {
		t.Fatalf("empty input produced %d chunks", len(got))
	}
}

func TestFixedBaselineUsesAverageSize(t *testing.T) {
	data := bytes.Repeat([]byte{7}, FixedSize*2+9)
	c, err := New(bytes.NewReader(data), "fixed")
	if err != nil {
		t.Fatal(err)
	}
	first, err := c.Next()
	if err != nil || len(first.Data) != FixedSize {
		t.Fatalf("first fixed chunk length=%d err=%v", len(first.Data), err)
	}
	second, err := c.Next()
	if err != nil || len(second.Data) != FixedSize {
		t.Fatalf("second fixed chunk length=%d err=%v", len(second.Data), err)
	}
	last, err := c.Next()
	if err != nil || len(last.Data) != 9 {
		t.Fatalf("last fixed chunk length=%d err=%v", len(last.Data), err)
	}
}

func chunkDigests(t *testing.T, data []byte, mode string) map[string]bool {
	t.Helper()
	c, err := New(bytes.NewReader(data), mode)
	if err != nil {
		t.Fatal(err)
	}
	out := make(map[string]bool)
	for {
		part, err := c.Next()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(part.Data)
		out[hex.EncodeToString(sum[:])] = true
	}
}

func TestFastCDCRetainsChunksAfterInsertAndDelete(t *testing.T) {
	data := make([]byte, 20<<20)
	x := uint32(0x734a9b21)
	for i := range data {
		x ^= x << 13
		x ^= x >> 17
		x ^= x << 5
		data[i] = byte(x)
	}
	inserted := append(append([]byte(nil), data[:400_000]...), append([]byte("inserted bytes"), data[400_000:]...)...)
	deleted := append(append([]byte(nil), data[:400_000]...), data[400_100:]...)
	base := chunkDigests(t, data, "fastcdc")
	for name, edited := range map[string][]byte{"insert": inserted, "delete": deleted} {
		shared := 0
		for digest := range chunkDigests(t, edited, "fastcdc") {
			if base[digest] {
				shared++
			}
		}
		if shared < len(base)/2 {
			t.Fatalf("FastCDC retained only %d of %d original chunk identities after %s", shared, len(base), name)
		}
	}
}
