package httpapi

import (
	"errors"
	"testing"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
)

func TestParseRange(t *testing.T) {
	t.Parallel()
	tests := []struct {
		header      string
		size        int64
		from, to    int64
		partial     bool
		unsatisfied bool
	}{
		{"", 100, 0, 99, false, false},
		{"bytes=0-9", 100, 0, 9, true, false},
		{"bytes=90-", 100, 90, 99, true, false},
		{"bytes=-10", 100, 90, 99, true, false},
		{"bytes=-500", 100, 0, 99, true, false},
		{"bytes=50-500", 100, 50, 99, true, false},
		{"bytes=100-", 100, 0, 0, false, true},
		{"bytes=0-1,5-6", 100, 0, 99, false, false}, // several ranges: whole file
		{"bytes=9-1", 100, 0, 99, false, false},     // inverted: ignored
		{"items=0-1", 100, 0, 99, false, false},
		{"bytes=abc", 100, 0, 99, false, false},
		{"bytes=-1", 0, 0, 0, false, true},
	}
	for _, tt := range tests {
		from, to, partial, err := parseRange(tt.header, tt.size)
		if tt.unsatisfied {
			if !errors.Is(err, domain.ErrRangeNotSatisfiable) {
				t.Errorf("parseRange(%q, %d) err = %v, want unsatisfiable", tt.header, tt.size, err)
			}
			continue
		}
		if err != nil || from != tt.from || to != tt.to || partial != tt.partial {
			t.Errorf("parseRange(%q, %d) = %d-%d partial %v err %v, want %d-%d partial %v", tt.header, tt.size, from, to, partial, err, tt.from, tt.to, tt.partial)
		}
	}
}

func TestInlineSafe(t *testing.T) {
	t.Parallel()
	for mime, want := range map[string]bool{
		"image/png": true, "video/mp4": true, "audio/flac": true, "application/pdf": true, "text/plain; charset=utf-8": true,
		"image/svg+xml": false, "text/html; charset=utf-8": false, "application/xhtml+xml": false, "application/octet-stream": false,
	} {
		if got := inlineSafe(mime); got != want {
			t.Errorf("inlineSafe(%q) = %v, want %v", mime, got, want)
		}
	}
}
