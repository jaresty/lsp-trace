package operation

import (
	"encoding/json"
	"lsp-trace/internal/session"
	"testing"
)

type bindingTestResolver struct {
	calls      int
	generation uint64
}

func (r *bindingTestResolver) ResolveSessionSelector(string, uint64) (string, uint64, session.Failure) {
	r.calls++
	return "canonical", r.generation, ""
}
func TestHostSessionNotWireAuthored(t *testing.T) {
	var request Request
	if err := json.Unmarshal([]byte(`{"HostSession":{"id":"canonical","generation":1},"host_session":{"id":"canonical","generation":1}}`), &request); err != nil {
		t.Fatal(err)
	}
	if request.HostSession != nil {
		t.Fatal("wire authored host binding")
	}
	resolver := &bindingTestResolver{generation: 1}
	binding, f := ResolveHostSession(resolver, "alias", 1)
	if f != nil || !binding.Matches("canonical", 1) || binding.Matches("alias", 1) || binding.Matches("canonical", 2) || resolver.calls != 1 {
		t.Fatal("invalid immutable binding")
	}
	if (&HostSession{}).Matches("canonical", 1) {
		t.Fatal("zero binding accepted")
	}
	_, f = ResolveHostSession(resolver, "alias", 2)
	if f == nil {
		t.Fatal("explicit generation drift accepted")
	}
}
