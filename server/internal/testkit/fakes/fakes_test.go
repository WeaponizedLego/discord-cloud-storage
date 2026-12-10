package fakes_test

import (
	"testing"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/testkit/contract"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/testkit/fakes"
)

func TestBlobStoreContract(t *testing.T) {
	t.Parallel()
	contract.TestBlobStore(t, fakes.NewBlobStore(), "c1")
}
