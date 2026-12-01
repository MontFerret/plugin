package client

import (
	"testing"

	"github.com/MontFerret/plugin/pkg/protocol"
)

func TestProxyIdentityStaysLocal(t *testing.T) {
	// Neither owner has an RPC connection. The same wire ID can occur in both.
	first := &remoteModule{}
	second := &remoteModule{}
	ref := &protocol.HandleValue{Id: 1, Kind: "cursor"}
	value, err := first.importHandle(ref)
	if err != nil {
		t.Fatal(err)
	}
	other, err := second.importHandle(ref)
	if err != nil {
		t.Fatal(err)
	}
	h := value.(*handle)
	if h.ResourceID() == 0 || h.ResourceID() == other.(*handle).ResourceID() {
		t.Fatal("distinct live proxies need distinct resource IDs")
	}
	copy := h.Copy()
	if copy != h || copy.Hash() != h.Hash() || copy.String() != h.String() || h.String() == "" {
		t.Fatal("copy lost local identity")
	}
	got, err := first.exportHandle(copy)
	if err != nil || got != ref {
		t.Fatalf("same-owner encoding = %v, %v", got, err)
	}
	if _, err := second.exportHandle(copy); err == nil {
		t.Fatal("accepted a foreign handle with the same wire ID")
	}
}
