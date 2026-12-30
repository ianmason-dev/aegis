package chunker

import (
	"errors"
	"fmt"
	"io"

	fastcdc "github.com/jotfs/fastcdc-go"
)

const (
	MinSize     = 256 << 10
	AverageSize = 1 << 20
	MaxSize     = 4 << 20
	FixedSize   = AverageSize
)

type Chunk struct{ Data []byte }
type Stream interface{ Next() (Chunk, error) }
type fastStream struct{ inner *fastcdc.Chunker }
type fixedStream struct{ reader io.Reader }

// New selects a documented baseline or FastCDC. Unknown modes are rejected.
func New(r io.Reader, mode string) (Stream, error) {
	switch mode {
	case "", "fastcdc":
		inner, err := fastcdc.NewChunker(r, fastcdc.Options{MinSize: MinSize, AverageSize: AverageSize, MaxSize: MaxSize})
		if err != nil {
			return nil, err
		}
		return fastStream{inner: inner}, nil
	case "fixed":
		return fixedStream{reader: r}, nil
	default:
		return nil, fmt.Errorf("unknown chunking mode %q: %w", mode, errors.New("supported modes are fastcdc and fixed"))
	}
}
func (s fastStream) Next() (Chunk, error) {
	part, err := s.inner.Next()
	return Chunk{Data: part.Data}, err
}
func (s fixedStream) Next() (Chunk, error) {
	buf := make([]byte, FixedSize)
	n, err := io.ReadFull(s.reader, buf)
	if err == io.EOF {
		return Chunk{}, io.EOF
	}
	if err != nil && err != io.ErrUnexpectedEOF {
		return Chunk{}, err
	}
	return Chunk{Data: buf[:n]}, nil
}
