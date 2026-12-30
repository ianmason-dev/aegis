package storage

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
)

var digestPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

// Node stores immutable blobs under their SHA-256 digest.
type Node struct{ Root string }

func (n Node) path(digest string) (string, error) {
	if !digestPattern.MatchString(digest) {
		return "", errors.New("invalid SHA-256 digest")
	}
	return filepath.Join(n.Root, digest[:2], digest[2:]), nil
}

func (n Node) Put(digest string, body io.Reader) error {
	p, err := n.path(digest)
	if err != nil {
		return err
	}
	data, err := io.ReadAll(io.LimitReader(body, 64<<20+1))
	if err != nil {
		return err
	}
	if len(data) > 64<<20 {
		return errors.New("chunk exceeds 64 MiB limit")
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != digest {
		return errors.New("chunk digest mismatch")
	}
	if existing, readErr := os.ReadFile(p); readErr == nil {
		existingSum := sha256.Sum256(existing)
		if hex.EncodeToString(existingSum[:]) == digest {
			if !bytes.Equal(existing, data) {
				return errors.New("SHA-256 collision: digest already names different bytes")
			}
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(p), ".aegis-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err := f.Chmod(0600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, p); err != nil {
		return fmt.Errorf("commit chunk: %w", err)
	}
	return nil
}

func (n Node) Get(digest string) ([]byte, error) {
	p, err := n.path(digest)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != digest {
		return nil, errors.New("stored chunk failed digest verification")
	}
	return data, nil
}

func (n Node) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut && r.Method != http.MethodGet && r.Method != http.MethodDelete {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	digest := r.URL.Path
	if len(digest) > 0 && digest[0] == '/' {
		digest = digest[1:]
	}
	if r.Method == http.MethodPut {
		if err := n.Put(digest, r.Body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusCreated)
		return
	}
	if r.Method == http.MethodDelete {
		p, err := n.path(digest)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			http.Error(w, "could not remove chunk", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	data, err := n.Get(digest)
	if err != nil {
		http.Error(w, "chunk unavailable or corrupt", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Length", fmt.Sprint(len(data)))
	_, _ = w.Write(data)
}
