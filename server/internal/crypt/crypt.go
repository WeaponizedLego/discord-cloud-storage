// Package crypt seals file chunks and metadata backups.
//
// Scheme: one 32-byte master key (from config) derives two subkeys with HKDF:
// a wrap key that encrypts each file's random content key, and a backup key
// for metadata snapshots. A file's content key seals each chunk with
// AES-256-GCM. The nonce is the chunk index, which is safe because every file
// has its own key and a chunk index is used once per file. The associated
// data binds the ciphertext to its file and index, so chunks cannot be
// swapped or reordered without detection.
package crypt

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strconv"
)

// KeySize is the size of every key in this package.
const KeySize = 32

// Overhead is how many bytes sealing adds to a chunk.
const Overhead = 16

// ErrDecrypt means a ciphertext was tampered with, truncated or sealed with
// another key. Deliberately vague.
var ErrDecrypt = errors.New("decrypt failed")

// FileKey encrypts one file's chunks.
type FileKey [KeySize]byte

// Keyring holds the subkeys derived from the master key.
type Keyring struct {
	wrap   cipher.AEAD
	backup cipher.AEAD
	rand   io.Reader
}

// ParseMasterKey decodes a base64 master key of exactly KeySize bytes.
func ParseMasterKey(b64 string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, fmt.Errorf("master key is not base64: %w", err)
	}
	if len(key) != KeySize {
		return nil, fmt.Errorf("master key is %d bytes, want %d", len(key), KeySize)
	}
	return key, nil
}

// NewKeyring derives the subkeys from master. rand supplies nonces and new
// file keys (crypto/rand.Reader in production).
func NewKeyring(master []byte, rand io.Reader) (*Keyring, error) {
	if len(master) != KeySize {
		return nil, fmt.Errorf("master key is %d bytes, want %d", len(master), KeySize)
	}
	wrap, err := deriveAEAD(master, "shardbox/wrap/v1")
	if err != nil {
		return nil, err
	}
	backup, err := deriveAEAD(master, "shardbox/backup/v1")
	if err != nil {
		return nil, err
	}
	return &Keyring{wrap: wrap, backup: backup, rand: rand}, nil
}

func deriveAEAD(master []byte, info string) (cipher.AEAD, error) {
	sub, err := hkdf.Key(sha256.New, master, nil, info, KeySize)
	if err != nil {
		return nil, fmt.Errorf("derive %s: %w", info, err)
	}
	return newGCM(sub)
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("aes: %w", err)
	}
	return cipher.NewGCM(block)
}

// NewFileKey returns a random content key and its wrapped form for storage.
// The fileID is bound into the wrapping so a wrapped key cannot be moved to
// another file.
func (k *Keyring) NewFileKey(fileID string) (FileKey, []byte, error) {
	var key FileKey
	if _, err := io.ReadFull(k.rand, key[:]); err != nil {
		return key, nil, fmt.Errorf("generate file key: %w", err)
	}
	wrapped, err := k.seal(k.wrap, key[:], []byte("key|"+fileID))
	return key, wrapped, err
}

// UnwrapFileKey recovers a content key wrapped by NewFileKey.
func (k *Keyring) UnwrapFileKey(fileID string, wrapped []byte) (FileKey, error) {
	var key FileKey
	plain, err := k.open(k.wrap, wrapped, []byte("key|"+fileID))
	if err != nil {
		return key, err
	}
	if len(plain) != KeySize {
		return key, ErrDecrypt
	}
	copy(key[:], plain)
	return key, nil
}

// SealBackup encrypts a metadata snapshot.
func (k *Keyring) SealBackup(plain, aad []byte) ([]byte, error) {
	return k.seal(k.backup, plain, aad)
}

// OpenBackup decrypts a snapshot sealed by SealBackup.
func (k *Keyring) OpenBackup(sealed, aad []byte) ([]byte, error) {
	return k.open(k.backup, sealed, aad)
}

// seal prepends a random nonce.
func (k *Keyring) seal(aead cipher.AEAD, plain, aad []byte) ([]byte, error) {
	nonce := make([]byte, aead.NonceSize(), aead.NonceSize()+len(plain)+aead.Overhead())
	if _, err := io.ReadFull(k.rand, nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}
	return aead.Seal(nonce, nonce, plain, aad), nil
}

func (k *Keyring) open(aead cipher.AEAD, sealed, aad []byte) ([]byte, error) {
	ns := aead.NonceSize()
	if len(sealed) < ns+aead.Overhead() {
		return nil, ErrDecrypt
	}
	plain, err := aead.Open(nil, sealed[:ns], sealed[ns:], aad)
	if err != nil {
		return nil, ErrDecrypt
	}
	return plain, nil
}

// SealChunk encrypts chunk index of file fileID with key.
func SealChunk(key FileKey, fileID string, index int, plain []byte) ([]byte, error) {
	aead, err := newGCM(key[:])
	if err != nil {
		return nil, err
	}
	return aead.Seal(make([]byte, 0, len(plain)+aead.Overhead()), chunkNonce(index), plain, chunkAAD(fileID, index)), nil
}

// OpenChunk decrypts a chunk sealed by SealChunk.
func OpenChunk(key FileKey, fileID string, index int, sealed []byte) ([]byte, error) {
	aead, err := newGCM(key[:])
	if err != nil {
		return nil, err
	}
	plain, err := aead.Open(nil, chunkNonce(index), sealed, chunkAAD(fileID, index))
	if err != nil {
		return nil, ErrDecrypt
	}
	return plain, nil
}

func chunkNonce(index int) []byte {
	nonce := make([]byte, 12)
	binary.BigEndian.PutUint64(nonce[4:], uint64(index))
	return nonce
}

func chunkAAD(fileID string, index int) []byte {
	return []byte("chunk|" + fileID + "|" + strconv.Itoa(index))
}
