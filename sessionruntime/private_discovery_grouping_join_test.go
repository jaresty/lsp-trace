package sessionruntime

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"
)

// Synthetic package-private state is only a validation fixture. It is NOT a
// native original, a runtime issuance proof, or an exported evidence constructor.
// No manager, provider, pipe, process, filesystem or historical replay is used.
func syntheticRetainedJoin() PrivateDiscoveryOwnedMethods {
	const uri = "file:///synthetic/a.go"
	source := []byte("package x\nfunc X() {}\n")
	binding := OwnedDocumentBinding{URI: uri, Version: 1, SHA256: fmt.Sprintf("sha256:%x", sha256.Sum256(source))}
	symbol := OwnedMethodPair{SessionID: "synthetic", Generation: 1, Method: "textDocument/documentSymbol", Source: &binding, Params: json.RawMessage(`{"textDocument":{"uri":"file:///synthetic/a.go"}}`), Result: json.RawMessage(`[{"name":"X","kind":12,"range":{"start":{"line":1,"character":0},"end":{"line":1,"character":11}},"selectionRange":{"start":{"line":1,"character":5},"end":{"line":1,"character":6}}}]`)}
	symbol.Key.ID = 1
	pairs := []OwnedMethodPair{symbol}
	queries := []PrivateDiscoveryGroupingQuery{{Method: symbol.Method, URI: uri}}
	for i, method := range []string{"textDocument/definition", "textDocument/references"} {
		params := `{"textDocument":{"uri":"file:///synthetic/a.go"},"position":{"line":1,"character":5}`
		if i == 1 {
			params += `,"context":{"includeDeclaration":true}`
		}
		params += `}`
		p := OwnedMethodPair{SessionID: "synthetic", Generation: 1, Method: method, Source: &binding, Params: json.RawMessage(params), Result: json.RawMessage(`[{"uri":"file:///synthetic/a.go","range":{"start":{"line":1,"character":5},"end":{"line":1,"character":6}}}]`)}
		p.Key.ID = uint64(i + 2)
		p.Key.Generation = 1
		p.Write = RequestWriteObservation{SessionID: "synthetic", Generation: 1, Key: p.Key, Method: method, FrameBytes: 1}
		p.Read = ResponseReadObservation{SessionID: "synthetic", Generation: 1, Key: p.Key, FrameBytes: 1}
		pairs = append(pairs, p)
		queries = append(queries, PrivateDiscoveryGroupingQuery{Method: method, URI: uri, Line: 1, Character: 5})
	}
	return PrivateDiscoveryOwnedMethods{state: &privateDiscoveryOwnedMethods{sessionID: "synthetic", generation: 1, workspace: "/synthetic", deadline: time.Now().Add(time.Minute), metadata: SessionMetadata{ProviderName: "synthetic", ProviderVersion: "1", PositionEncoding: "utf-16", DocumentSymbolSupport: true}, pairs: pairs, queries: queries, sources: map[string]*DocumentSupply{uri: {SessionID: "synthetic", Generation: 1, URI: uri, DocumentVersion: 1, Classification: "LSP_SUPPLIED", Method: "textDocument/didOpen", Content: source}}}}
}

func TestRetainedJoinSyntheticExactFamilies(t *testing.T) {
	for _, tc := range []struct {
		name    string
		indices []int
		methods []string
	}{{"D", []int{1}, []string{"textDocument/definition"}}, {"R", []int{2}, []string{"textDocument/references"}}, {"RD", []int{2, 1}, []string{"textDocument/references", "textDocument/definition"}}, {"DR", []int{1, 2}, []string{"textDocument/definition", "textDocument/references"}}} {
		t.Run(tc.name, func(t *testing.T) {
			o := syntheticRetainedJoin()
			count := 0
			original, e := o.ConsumeDiscoveryGroupingMethodsOwned(context.Background(), tc.indices, "query", "revision", "PRIVATE", func(v PrivateGroupingOwnedView) error {
				count++
				got := []string{}
				for _, p := range v.Methods {
					got = append(got, p.Method)
				}
				if !reflect.DeepEqual(got, tc.methods) {
					t.Fatalf("ASSERT_JOIN_FAMILIES: got %v want %v", got, tc.methods)
				}
				for i, p := range v.Methods {
					if !reflect.DeepEqual(p, o.state.pairs[tc.indices[i]]) {
						t.Fatal("ASSERT_JOIN_ORIGINALS")
					}
				}
				v.Source[0] = '!'
				v.Methods[0].Result[0] = '!'
				return nil
			})
			if e != nil || count != 1 {
				t.Fatalf("ASSERT_JOIN_FAMILIES: callbacks=%d error=%v", count, e)
			}
			v, e := original.Snapshot(PrivateGroupingQueryMaxBytes)
			if e != nil || v.Source[0] != 'p' || v.Methods[0].Result[0] != '[' || len(v.Methods) != len(tc.indices) {
				t.Fatal("ASSERT_JOIN_ORIGINALS", e)
			}
			for _, i := range tc.indices {
				if _, e := o.ConsumeDiscoveryGroupingOwned(context.Background(), i, "query", "revision", "PRIVATE", func(PrivateGroupingOwnedView) error { t.Fatal("ASSERT_JOIN_REUSE: callback"); return nil }); e == nil {
					t.Fatal("ASSERT_JOIN_REUSE")
				}
			}
			t.Log("ASSERT_JOIN_FAMILIES: PASS")
			t.Log("ASSERT_JOIN_ORIGINALS: PASS")
			t.Log("ASSERT_JOIN_REUSE: PASS")
		})
	}
}

func TestRetainedJoinSyntheticRefusals(t *testing.T) {
	cases := []struct {
		name    string
		change  func(*privateDiscoveryOwnedMethods)
		indices []int
	}{
		{"query", func(s *privateDiscoveryOwnedMethods) { s.queries[2].Character++ }, []int{1, 2}},
		{"uri", func(s *privateDiscoveryOwnedMethods) { s.queries[2].URI += "other" }, []int{1, 2}},
		{"generation", func(s *privateDiscoveryOwnedMethods) { s.pairs[2].Generation++ }, []int{1, 2}},
		{"session", func(s *privateDiscoveryOwnedMethods) { s.pairs[2].SessionID = "foreign" }, []int{1, 2}},
		{"source", func(s *privateDiscoveryOwnedMethods) {
			b := *s.pairs[2].Source
			b.SHA256 = "foreign"
			s.pairs[2].Source = &b
		}, []int{1, 2}},
		{"params", func(s *privateDiscoveryOwnedMethods) {
			s.pairs[2].Params = bytes.Replace(s.pairs[2].Params, []byte(`"character":5`), []byte(`"character":6`), 1)
		}, []int{1, 2}},
		{"duplicate-kind", func(s *privateDiscoveryOwnedMethods) {
			s.queries[2].Method = "textDocument/definition"
			s.pairs[2].Method = "textDocument/definition"
		}, []int{1, 2}},
		{"duplicate-id", func(s *privateDiscoveryOwnedMethods) {
			s.pairs[2].Key = s.pairs[1].Key
			s.pairs[2].Write.Key = s.pairs[2].Key
			s.pairs[2].Read.Key = s.pairs[2].Key
		}, []int{1, 2}},
		{"D-generation", func(s *privateDiscoveryOwnedMethods) { s.pairs[1].Generation++ }, []int{1, 2}},
		{"D-source", func(s *privateDiscoveryOwnedMethods) {
			b := *s.pairs[1].Source
			b.SHA256 = "foreign"
			s.pairs[1].Source = &b
		}, []int{1, 2}},
		{"D-read-ordinal", func(s *privateDiscoveryOwnedMethods) { s.pairs[1].Read.Key.ID++ }, []int{1, 2}},
		{"R-write-method", func(s *privateDiscoveryOwnedMethods) { s.pairs[2].Write.Method = "textDocument/definition" }, []int{1, 2}},
		{"R-key-generation", func(s *privateDiscoveryOwnedMethods) { s.pairs[2].Key.Generation++ }, []int{1, 2}},
		{"spent-peer", func(s *privateDiscoveryOwnedMethods) { s.groupingTaken[2] = true }, []int{1, 2}},
		{"expired", func(s *privateDiscoveryOwnedMethods) { s.deadline = time.Now().Add(-time.Second) }, []int{1, 2}},
		{"duplicate-index", func(*privateDiscoveryOwnedMethods) {}, []int{1, 1}},
		{"unacquired", func(*privateDiscoveryOwnedMethods) {}, []int{1, 3}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := syntheticRetainedJoin()
			tc.change(o.state)
			called := false
			evidence, e := o.ConsumeDiscoveryGroupingMethodsOwned(context.Background(), tc.indices, "query", "revision", "PRIVATE", func(PrivateGroupingOwnedView) error { called = true; return nil })
			if e == nil || called || evidence.SourceByteLength() != 0 {
				t.Fatalf("ASSERT_JOIN_REFUSAL: error=%v disclosed=%v", e, called)
			}
			t.Log("ASSERT_JOIN_REFUSAL: PASS")
		})
	}
}

func TestRetainedJoinSyntheticFailureRetiresBoth(t *testing.T) {
	for _, mode := range []string{"callback", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			o := syntheticRetainedJoin()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			evidence, e := o.ConsumeDiscoveryGroupingMethodsOwned(ctx, []int{1, 2}, "query", "revision", "PRIVATE", func(PrivateGroupingOwnedView) error {
				if mode == "cancel" {
					cancel()
					return nil
				}
				return errors.New("consumer refused")
			})
			if e == nil || evidence.SourceByteLength() != 0 || !o.state.groupingTaken[1] || !o.state.groupingTaken[2] {
				t.Fatal("ASSERT_JOIN_FAILURE_RETIRE", e)
			}
			t.Log("ASSERT_JOIN_FAILURE_RETIRE: PASS")
		})
	}
}

func TestRetainedJoinSyntheticConcurrentOneShot(t *testing.T) {
	o := syntheticRetainedJoin()
	var wg sync.WaitGroup
	results := make(chan bool, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, e := o.ConsumeDiscoveryGroupingMethodsOwned(context.Background(), []int{1, 2}, "query", "revision", "PRIVATE", func(PrivateGroupingOwnedView) error { return nil })
			results <- e == nil
		}()
	}
	wg.Wait()
	close(results)
	successes := 0
	for ok := range results {
		if ok {
			successes++
		}
	}
	if successes != 1 {
		t.Fatal("ASSERT_JOIN_CONCURRENT", successes)
	}
	t.Log("ASSERT_JOIN_CONCURRENT: PASS")
}
