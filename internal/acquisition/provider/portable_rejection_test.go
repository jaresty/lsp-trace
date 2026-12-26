package provider

import (
	"encoding/json"
	"testing"
)

func TestPortableProviderReplayRejectsSubstitution(t *testing.T) {
	for _, tc := range []struct{ root, uri string }{{"/portable-provider", "file:///portable-provider/main.go"}, {`C:\portable-provider`, "file:///C:/portable-provider/main.go"}} {
		t.Run(tc.root, func(t *testing.T) {
			original := portableProviderRecord(t, tc.root, tc.uri)
			raw, err := json.Marshal(original)
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"root", "path", "escape", "namespace", "source-digest", "observation", "policy"} {
				t.Run(name, func(t *testing.T) {
					var record Record
					if err := json.Unmarshal(raw, &record); err != nil {
						t.Fatal(err)
					}
					switch name {
					case "root":
						record.Scope.Workspace += "/../other"
						record.Discovery.Workspace = record.Scope.Workspace
						record.Inputs.Scope, _ = json.Marshal(record.Scope)
					case "path":
						record.Files[0].Path = "../main.go"
						record.Inputs.Files, _ = json.Marshal(record.Files)
					case "escape":
						record.Files[0].URI = "file:///outside/main.go"
						record.Inputs.Files, _ = json.Marshal(record.Files)
					case "namespace":
						record.Discovery.Session.Generation++
					case "source-digest":
						record.Sources[0].Content = append(record.Sources[0].Content, '!')
					case "observation":
						record.Observations[0].Result = []byte("[]")
						record.Observations[0].Digest = digest(record.Observations[0].Result)
					case "policy":
						execution, err := record.Projection()
						if err != nil {
							t.Fatal(err)
						}
						execution.Request.RootTraversalPolicy = ""
						execution.Request.CompletionPolicy = ""
						record.Execution, err = marshalExecution(execution)
						if err != nil {
							t.Fatal(err)
						}
						record.Inputs.Request, _ = json.Marshal(execution.Request)
					}
					if err := record.Validate(); err == nil {
						t.Fatal("retained substitution accepted")
					}
				})
			}
		})
	}
}
