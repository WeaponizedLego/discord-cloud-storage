package chunk_test

import (
	"bytes"
	"errors"
	"io"
	"testing"
	"testing/iotest"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/chunk"
)

func TestCount(t *testing.T) {
	t.Parallel()
	tests := []struct {
		size, chunkSize int64
		want            int
	}{
		{0, 10, 1},
		{1, 10, 1},
		{10, 10, 1},
		{11, 10, 2},
		{30, 10, 3},
		{182_400_000, chunk.DefaultSize, 12},
	}
	for _, tt := range tests {
		if got := chunk.Count(tt.size, tt.chunkSize); got != tt.want {
			t.Errorf("Count(%d, %d) = %d, want %d", tt.size, tt.chunkSize, got, tt.want)
		}
	}
}

func TestLocate(t *testing.T) {
	t.Parallel()
	sizes := []int64{10, 10, 5}
	tests := []struct {
		name     string
		from, to int64
		want     []chunk.Piece
	}{
		{"whole file", 0, 24, []chunk.Piece{{0, 0, 10}, {1, 0, 10}, {2, 0, 5}}},
		{"inside one chunk", 12, 15, []chunk.Piece{{1, 2, 6}}},
		{"across a boundary", 8, 11, []chunk.Piece{{0, 8, 10}, {1, 0, 2}}},
		{"last byte", 24, 24, []chunk.Piece{{2, 4, 5}}},
		{"past the end", 25, 30, nil},
		{"inverted", 5, 4, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := chunk.Locate(sizes, tt.from, tt.to)
			if len(got) != len(tt.want) {
				t.Fatalf("Locate = %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("Locate = %v, want %v", got, tt.want)
				}
			}
		})
	}
}

func TestSplitter(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input []byte
		size  int
		want  []int
	}{
		{"empty stream yields one empty chunk", nil, 4, []int{0}},
		{"exact multiple", []byte("abcdefgh"), 4, []int{4, 4}},
		{"short tail", []byte("abcdefghij"), 4, []int{4, 4, 2}},
		{"smaller than one chunk", []byte("ab"), 4, []int{2}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			// OneByteReader forces ReadFull to loop, as a network body would.
			s := chunk.NewSplitter(iotest.OneByteReader(bytes.NewReader(tt.input)), tt.size)
			var got []int
			var joined []byte
			for {
				c, err := s.Next()
				if errors.Is(err, io.EOF) {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				got = append(got, len(c))
				joined = append(joined, c...)
			}
			if !equal(got, tt.want) {
				t.Fatalf("chunk sizes = %v, want %v", got, tt.want)
			}
			if !bytes.Equal(joined, tt.input) {
				t.Fatal("chunks do not reassemble to the input")
			}
		})
	}
}

func TestSplitterReturnsFreshBuffers(t *testing.T) {
	t.Parallel()
	s := chunk.NewSplitter(bytes.NewReader([]byte("aabb")), 2)
	a, _ := s.Next()
	b, _ := s.Next()
	if string(a) != "aa" || string(b) != "bb" {
		t.Fatalf("got %q %q: buffers were reused", a, b)
	}
}

func TestSplitterPropagatesReadErrors(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	s := chunk.NewSplitter(iotest.ErrReader(boom), 4)
	if _, err := s.Next(); !errors.Is(err, boom) {
		t.Fatalf("Next() error = %v, want %v", err, boom)
	}
}

func FuzzLocate(f *testing.F) {
	f.Add([]byte{10, 10, 5}, int64(3), int64(17))
	f.Add([]byte{1}, int64(0), int64(0))
	f.Add([]byte{0, 7, 0, 3}, int64(6), int64(9))
	f.Fuzz(func(t *testing.T, raw []byte, from, to int64) {
		sizes := make([]int64, len(raw))
		var total int64
		for i, b := range raw {
			sizes[i] = int64(b)
			total += sizes[i]
		}
		if total == 0 {
			t.Skip()
		}
		from, to = mod(from, total), mod(to, total)
		if from > to {
			from, to = to, from
		}
		pieces := chunk.Locate(sizes, from, to)
		var covered int64
		pos := from
		for i, p := range pieces {
			if p.Lo >= p.Hi || p.Hi > sizes[p.Index] {
				t.Fatalf("piece %d is empty or past its chunk: %+v", i, p)
			}
			var start int64
			for _, s := range sizes[:p.Index] {
				start += s
			}
			if start+p.Lo != pos {
				t.Fatalf("piece %d starts at file byte %d, want %d", i, start+p.Lo, pos)
			}
			pos = start + p.Hi
			covered += p.Hi - p.Lo
		}
		if covered != to-from+1 {
			t.Fatalf("pieces cover %d bytes, want %d", covered, to-from+1)
		}
	})
}

// mod is the non-negative remainder, safe for math.MinInt64.
func mod(v, m int64) int64 { return (v%m + m) % m }

func equal(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
