package server

import (
	"context"
	"testing"

	"github.com/MontFerret/plugin/pkg/protocol"
)

func TestOperateRejectsInvalidHandles(t *testing.T) {
	srv, err := New(Config{Name: "test", Version: "0.1.0"})
	if err != nil {
		t.Fatal(err)
	}

	svc := &pluginService{Server: srv}
	res, err := svc.Operate(context.Background(), &protocol.OperateRequest{
		HandleId: 99,
		Operation: &protocol.Operation{Kind: &protocol.Operation_GetMember{
			GetMember: &protocol.GetMember{Name: "name"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if res.GetError().GetCode() != errCodeNotFound {
		t.Fatalf("error code = %q, want %q", res.GetError().GetCode(), errCodeNotFound)
	}
}
