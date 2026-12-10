package crypt_test

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"testing"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/crypt"
)

func newKeyring(t *testing.T, seed byte) *crypt.Keyring {
	t.Helper()
	k, err := crypt.NewKeyring(bytes.Repeat([]byte{seed}, crypt.KeySize), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestParseMasterKey(t *testing.T) {
	t.Parallel()
	good := base64.StdEncoding.EncodeToString(make([]byte, 32))
	if _, err := crypt.ParseMasterKey(good); err != nil {
		t.Fatalf("valid key rejected: %v", err)
	}
	for _, bad := range []string{"", "not base64!", base64.StdEncoding.EncodeToString(make([]byte, 16))} {
		if _, err := crypt.ParseMasterKey(bad); err == nil {
			t.Errorf("ParseMasterKey(%q) accepted a bad key", bad)
		}
	}
}

func TestFileKeyWrapRoundTrip(t *testing.T) {
	t.Parallel()
	k := newKeyring(t, 1)
	key, wrapped, err := k.NewFileKey("file-1")
	if err != nil {
		t.Fatal(err)
	}
	got, err := k.UnwrapFileKey("file-1", wrapped)
	if err != nil {
		t.Fatal(err)
	}
	if got != key {
		t.Fatal("unwrapped key differs")
	}
}

func TestFileKeyUnwrapRejects(t *testing.T) {
	t.Parallel()
	k := newKeyring(t, 1)
	_, wrapped, err := k.NewFileKey("file-1")
	if err != nil {
		t.Fatal(err)
	}
	tampered := bytes.Clone(wrapped)
	tampered[len(tampered)-1] ^= 1
	cases := map[string]func() error{
		"other file id": func() error { _, err := k.UnwrapFileKey("file-2", wrapped); return err },
		"other master":  func() error { _, err := newKeyring(t, 2).UnwrapFileKey("file-1", wrapped); return err },
		"tampered":      func() error { _, err := k.UnwrapFileKey("file-1", tampered); return err },
		"truncated":     func() error { _, err := k.UnwrapFileKey("file-1", wrapped[:5]); return err },
	}
	for name, fn := range cases {
		if err := fn(); !errors.Is(err, crypt.ErrDecrypt) {
			t.Errorf("%s: err = %v, want ErrDecrypt", name, err)
		}
	}
}

func TestChunkRoundTripAndBinding(t *testing.T) {
	t.Parallel()
	k := newKeyring(t, 1)
	key, _, err := k.NewFileKey("f")
	if err != nil {
		t.Fatal(err)
	}
	plain := []byte("fifteen mebibytes, give or take")
	sealed, err := crypt.SealChunk(key, "f", 3, plain)
	if err != nil {
		t.Fatal(err)
	}
	if len(sealed) != len(plain)+crypt.Overhead {
		t.Fatalf("sealed length %d, want %d", len(sealed), len(plain)+crypt.Overhead)
	}
	got, err := crypt.OpenChunk(key, "f", 3, sealed)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("OpenChunk = %q, %v", got, err)
	}
	if _, err := crypt.OpenChunk(key, "f", 4, sealed); !errors.Is(err, crypt.ErrDecrypt) {
		t.Error("chunk opened under another index: reordering would go unnoticed")
	}
	if _, err := crypt.OpenChunk(key, "g", 3, sealed); !errors.Is(err, crypt.ErrDecrypt) {
		t.Error("chunk opened under another file id: swapping would go unnoticed")
	}
}

func TestBackupRoundTrip(t *testing.T) {
	t.Parallel()
	k := newKeyring(t, 7)
	sealed, err := k.SealBackup([]byte("sqlite bytes"), []byte("guild-1"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := k.OpenBackup(sealed, []byte("guild-1"))
	if err != nil || string(got) != "sqlite bytes" {
		t.Fatalf("OpenBackup = %q, %v", got, err)
	}
	if _, err := k.OpenBackup(sealed, []byte("guild-2")); !errors.Is(err, crypt.ErrDecrypt) {
		t.Error("backup opened with the wrong associated data")
	}
}

func FuzzChunkRoundTrip(f *testing.F) {
	f.Add([]byte("hello"), 0)
	f.Add([]byte{}, 41)
	k, err := crypt.NewKeyring(bytes.Repeat([]byte{9}, crypt.KeySize), rand.Reader)
	if err != nil {
		f.Fatal(err)
	}
	key, _, err := k.NewFileKey("fuzz")
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, plain []byte, index int) {
		if index < 0 {
			t.Skip()
		}
		sealed, err := crypt.SealChunk(key, "fuzz", index, plain)
		if err != nil {
			t.Fatal(err)
		}
		got, err := crypt.OpenChunk(key, "fuzz", index, sealed)
		if err != nil || !bytes.Equal(got, plain) {
			t.Fatalf("round trip failed: %v", err)
		}
		if len(sealed) > 0 {
			sealed[len(sealed)/2] ^= 0x80
			if _, err := crypt.OpenChunk(key, "fuzz", index, sealed); err == nil {
				t.Fatal("tampered chunk decrypted")
			}
		}
	})
}
