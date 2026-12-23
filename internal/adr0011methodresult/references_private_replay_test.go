package adr0011methodresult

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lsp-trace/internal/lspwire"
)

func TestReplayPrivateAttachedJournal(t *testing.T) {
	key := lspwire.RequestKey{Generation: 7, ID: 31}
	for _, raw := range []string{"null", "[]", "[" + attachedLocation + "]"} {
		t.Run(raw, func(t *testing.T) {
			root, dir := journalRoot(t)
			identity := privateIdentity(key, []byte(raw))
			_, final, e := RunPrivateAttachedReferences(root, key, json.RawMessage(raw), identity)
			if e != nil {
				t.Fatal(e)
			}
			if e = ReplayPrivateAttachedJournal(root, []byte(raw), key, identity, final); e != nil {
				t.Fatal("ASSERT_PURE_REPLAY", e)
			}
			before, e := os.ReadDir(dir)
			if e != nil {
				t.Fatal(e)
			}
			for name, changed := range map[string]string{"duplicate": `[{"uri":"file:///a","uri":"file:///a","range":{}}]`, "invalid-location": `[{"uri":"file:///a"}]`, "different-count": "[" + attachedLocation + "," + attachedLocation + "]", "wrong-shape": "{}", "overflow": "[" + strings.Repeat("null,", 1000) + "null]"} {
				t.Run(name, func(t *testing.T) {
					other := identity
					other.RawDigest = chainDigest([]byte(changed))
					if ReplayPrivateAttachedJournal(root, []byte(changed), key, other, final) == nil {
						t.Fatal("ASSERT_REPLAY_REJECT")
					}
				})
			}
			after, e := os.ReadDir(dir)
			if e != nil || len(after) != len(before) {
				t.Fatal("ASSERT_REPLAY_NO_WRITES")
			}
			owner := referenceTransitionOwner{identity.Transaction, identity.RequestKey, identity.Invocation, identity.ResponseRead, identity.RawSelector, identity.RawDigest}
			events, e := decodeReferenceTransitionPrefix(final, owner)
			if e != nil || len(events) < 2 {
				t.Fatal("journal prefix fixture", e)
			}
			if len(applicationNames(t, root)) != len(events) {
				t.Fatal("journal record count")
			}
			{
				first := referenceTransitionJournalSelector(journalBytes(owner, events[:1]...))
				if e = os.Remove(filepath.Join(dir, first)); e != nil {
					t.Fatal(e)
				}
				if ReplayPrivateAttachedJournal(root, []byte(raw), key, identity, final) == nil {
					t.Fatal("ASSERT_REPLAY_MISSING_PREFIX")
				}
			}
		})
	}
}
