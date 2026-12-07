package rpc

import (
	"errors"
	"reflect"
	"testing"
)

// A repeated successful sensitive read is audited once per readAuditEvery;
// failures and other parameters always are.
func TestAuditReadThrottled(t *testing.T) {
	a := &auditLog{}
	ss := &session{id: Identity{Kind: KindMCP, Name: "agent"}}
	args := []reflect.Value{reflect.ValueOf(10)}
	for range 5 {
		a.addRead(ss, "Connections", nil, nil)
	}
	a.addRead(ss, "Logs", args, nil)
	a.addRead(ss, "Connections", nil, errors.New("denied"))
	a.addRead(ss, "Connections", nil, errors.New("denied"))
	if n := len(a.recent(0)); n != 4 {
		t.Fatalf("audited %d entries, want 4 (1 repeated read, 1 other read, 2 failures)", n)
	}
}
