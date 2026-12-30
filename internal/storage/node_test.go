package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func digestOf(b []byte) string { sum := sha256.Sum256(b); return hex.EncodeToString(sum[:]) }
func TestPutGetAndRejectCorruption(t *testing.T) {
	root := t.TempDir()
	node := Node{Root: root}
	data := []byte{0, 1, 2, 255, 0}
	d := digestOf(data)
	if err := node.Put(d, strings.NewReader(string(data))); err != nil {
		t.Fatal(err)
	}
	got, err := node.Get(d)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(data) {
		t.Fatalf("got %v, want %v", got, data)
	}
	p, _ := node.path(d)
	if err := os.WriteFile(p, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := node.Get(d); err == nil {
		t.Fatal("Get accepted corrupted stored bytes")
	}
}
func TestPutRejectsWrongDigestAndPath(t *testing.T) {
	node := Node{Root: t.TempDir()}
	if err := node.Put(strings.Repeat("0", 64), strings.NewReader("wrong")); err == nil {
		t.Fatal("Put accepted a digest mismatch")
	}
	if _, err := node.Get("../../etc/passwd"); err == nil {
		t.Fatal("Get accepted a non-digest path")
	}
	entries, err := os.ReadDir(node.Root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("invalid write created files under %s", filepath.Clean(node.Root))
	}
}

func TestDeleteIsIdempotentAndDigestScoped(t *testing.T) {
	node := Node{Root: t.TempDir()}
	w := httptest.NewRecorder()
	req := httptest.NewRequest("DELETE", "/"+strings.Repeat("a", 64), nil)
	node.ServeHTTP(w, req)
	if w.Code != http.StatusNoContent {
		t.Fatalf("first delete status=%d", w.Code)
	}
	w = httptest.NewRecorder()
	node.ServeHTTP(w, req.Clone(req.Context()))
	if w.Code != http.StatusNoContent {
		t.Fatalf("second delete status=%d", w.Code)
	}
}
