package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
)

func TestValidateName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		input string
		ok    bool
	}{
		{"plain", "holiday.mp4", true},
		{"unicode", "ferie-billeder-æøå.zip", true},
		{"spaces inside", "my file.txt", true},
		{"empty", "", false},
		{"dot", ".", false},
		{"dotdot", "..", false},
		{"slash", "a/b", false},
		{"backslash", `a\b`, false},
		{"leading space", " a", false},
		{"trailing space", "a ", false},
		{"control char", "a\x00b", false},
		{"newline", "a\nb", false},
		{"invalid utf8", "a\xffb", false},
		{"max length", strings.Repeat("a", domain.MaxNameLen), true},
		{"too long", strings.Repeat("a", domain.MaxNameLen+1), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := domain.ValidateName(tt.input)
			if tt.ok && err != nil {
				t.Fatalf("ValidateName(%q) = %v, want nil", tt.input, err)
			}
			if !tt.ok && !errors.Is(err, domain.ErrInvalid) {
				t.Fatalf("ValidateName(%q) = %v, want ErrInvalid", tt.input, err)
			}
		})
	}
}

func TestNodeIsRoot(t *testing.T) {
	t.Parallel()
	parent := domain.NodeID("p")
	if !(domain.Node{}).IsRoot() {
		t.Fatal("node without parent should be root")
	}
	if (domain.Node{ParentID: &parent}).IsRoot() {
		t.Fatal("node with parent should not be root")
	}
}
