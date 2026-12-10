// Package chunk splits streams into fixed-size parts and maps byte ranges to
// chunk indexes. It is pure: no I/O beyond the reader it is handed.
package chunk

import (
	"errors"
	"fmt"
	"io"
)

// DefaultSize is 15 MiB: comfortably under Discord's 20 MiB attachment limit,
// with room for encryption overhead.
const DefaultSize = 15 << 20

// Count is how many chunks a file of size bytes needs. An empty file still
// gets one (empty) chunk so that every file has at least one message.
func Count(size, chunkSize int64) int {
	if size <= 0 {
		return 1
	}
	return int((size + chunkSize - 1) / chunkSize)
}

// Piece is the part of one chunk that a byte range needs: bytes [Lo, Hi)
// of chunk Index.
type Piece struct {
	Index  int
	Lo, Hi int64
}

// Locate maps the inclusive byte range [from, to] of a file onto its chunks,
// given each chunk's stored plaintext size. Using stored sizes (not a fixed
// chunk size) keeps old files readable if the chunk size setting changes.
// Locate returns nil if the range is empty or outside the file.
func Locate(sizes []int64, from, to int64) []Piece {
	if from < 0 || to < from {
		return nil
	}
	var out []Piece
	var start int64
	for i, size := range sizes {
		end := start + size
		if size > 0 && end > from && start <= to {
			out = append(out, Piece{Index: i, Lo: max(from, start) - start, Hi: min(to+1, end) - start})
		}
		if end > to {
			break
		}
		start = end
	}
	return out
}

// Splitter reads a stream as consecutive chunks of a fixed size.
type Splitter struct {
	r    io.Reader
	size int
	done bool
	n    int
}

// NewSplitter returns a Splitter over r producing chunks of size bytes.
func NewSplitter(r io.Reader, size int) *Splitter {
	return &Splitter{r: r, size: size}
}

// Next returns the next chunk in a freshly allocated slice (safe to hand to
// another goroutine). The last chunk may be shorter. Next returns io.EOF when
// the stream is exhausted, after having returned at least one chunk: an empty
// stream yields a single empty chunk.
func (s *Splitter) Next() ([]byte, error) {
	if s.done {
		return nil, io.EOF
	}
	buf := make([]byte, s.size)
	n, err := io.ReadFull(s.r, buf)
	switch {
	case err == nil:
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		s.done = true
		if n == 0 && s.n > 0 {
			return nil, io.EOF
		}
	default:
		return nil, fmt.Errorf("read chunk %d: %w", s.n, err)
	}
	s.n++
	return buf[:n], nil
}
