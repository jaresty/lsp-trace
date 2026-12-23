package graphprovenance

import (
	"context"
	"encoding/json"
	"testing"

	"lsp-trace/internal/acquisition"
	"lsp-trace/internal/publication"
	"lsp-trace/internal/sourceobject"
)

func storeCorrectionRecord(t *testing.T, root *publication.Root, r NativeRecord) publication.StoredObject {
	t.Helper()
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := publication.StoreObjectContext(context.Background(), root, nativeRecordPrefix, raw)
	if err != nil {
		t.Fatal(err)
	}
	return ref
}
func correctionOpened(t *testing.T) (*publication.Root, NativeOpened) {
	t.Helper()
	in, _ := nativeFixture(t)
	in.PostTraversal = append(in.PostTraversal, receiptV2(in.WorkspaceURI+"/post.go", "post.go", PostTraversal, "READABLE", []byte("post-only source"), nil))
	_, root := nativeRoot(t)
	ref, err := CaptureNativeRecord(context.Background(), root, in, NativeRetentionLimits{})
	if err != nil {
		t.Fatal(err)
	}
	opened, err := OpenNativeRecord(context.Background(), root, ref, NativeRetentionLimits{}, func(role NativeObjectRole, _ sourceobject.Identity) {
		if role == NativeSourceBody {
			t.Fatal("semantic source Get")
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	return root, opened
}
func TestNativeReopenScheduledLanguage(t *testing.T) {
	root, opened := correctionOpened(t)
	r := opened.Record
	r.Intent.Request.Root.Locator.LanguageID = "go"
	sourceIndex := -1
	for i := range r.Operations {
		o := &r.Operations[i].Observation
		if o.Method == "source/prepareDocument" && o.TargetID == "root" {
			sourceIndex = i
			o.Params, _ = json.Marshal(r.Intent.Request.Root.Locator)
			break
		}
	}
	if sourceIndex < 0 {
		t.Fatal("fixture lacks root supply")
	}
	ref := storeCorrectionRecord(t, root, r)
	if _, err := OpenNativeRecord(context.Background(), root, ref, NativeRetentionLimits{}, nil); err != nil {
		t.Fatalf("matching language control: %v", err)
	}
	for _, language := range []string{"rust", ""} {
		r.Operations[sourceIndex].Observation.Source.LanguageID = language
		ref = storeCorrectionRecord(t, root, r)
		if _, err := OpenNativeRecord(context.Background(), root, ref, NativeRetentionLimits{}, nil); err == nil {
			t.Fatal("ASSERT_SCHEDULED_LANGUAGE: conflicting language admitted")
		}
	}
	// No language declaration means no language correspondence claim.
	r.Intent.Request.Root.Locator.LanguageID = ""
	r.Operations[sourceIndex].Observation.Params, _ = json.Marshal(r.Intent.Request.Root.Locator)
	r.Operations[sourceIndex].Observation.Source.LanguageID = "rust"
	ref = storeCorrectionRecord(t, root, r)
	if _, err := OpenNativeRecord(context.Background(), root, ref, NativeRetentionLimits{}, nil); err != nil {
		t.Fatalf("unspecified language control: %v", err)
	}
}
func TestNativeOpenedAdmittedMembership(t *testing.T) {
	for _, mode := range []string{"identity", "observation", "post-traversal", "forged", "zero", "json-copy", "snapshot-removal"} {
		t.Run(mode, func(t *testing.T) {
			root, opened := correctionOpened(t)
			var original sourceobject.Identity
			index := -1
			for i, o := range opened.Record.Operations {
				if o.Observation.Source != nil && o.Observation.Source.Content != nil {
					original = *o.Observation.Source.Content
					index = i
					break
				}
			}
			if index < 0 {
				t.Fatal("fixture lacks source")
			}
			// This distinct identity is present only in post-traversal evidence.
			postID := opened.Record.PostTraversal[len(opened.Record.PostTraversal)-1].Content.Identity
			if postID == original {
				t.Fatal("post-only fixture collapsed")
			}
			if object, err := ResolveNativeSource(context.Background(), root, opened, postID, NativeRetentionLimits{}); err != nil || object.Identity != postID {
				t.Fatalf("admitted post-only member: %v", err)
			}
			store, err := sourceobject.NewUnbounded(root)
			if err != nil {
				t.Fatal(err)
			}
			foreign, err := store.Publish([]byte("not an admitted member"))
			if err != nil {
				t.Fatal(err)
			}
			candidate := opened
			selected := foreign
			switch mode {
			case "identity":
				*candidate.Record.Operations[index].Observation.Source.Content = foreign
			case "observation":
				candidate.Record.Operations = append(candidate.Record.Operations, NativeOperationRecord{Observation: acquisition.SemanticObservation{Source: &acquisition.SourceObservation{Content: &foreign}}})
			case "post-traversal":
				candidate.Record.PostTraversal = append(candidate.Record.PostTraversal, NativePostObservation{Content: &NativeObjectRef{Role: NativeSourceBody, Identity: foreign}})
			case "forged":
				candidate = NativeOpened{Record: opened.Record, Views: opened.Views, SeedSpec: opened.SeedSpec}
				selected = original
			case "zero":
				candidate = NativeOpened{}
				selected = original
			case "json-copy":
				raw, e := json.Marshal(opened)
				if e != nil {
					t.Fatal(e)
				}
				candidate = NativeOpened{}
				if e = json.Unmarshal(raw, &candidate); e != nil {
					t.Fatal(e)
				}
				selected = original
			case "snapshot-removal":
				candidate.Record = NativeRecord{}
				candidate.Views = acquisition.SemanticViews{}
				candidate.SeedSpec = nil
				selected = original
			}
			object, err := ResolveNativeSource(context.Background(), root, candidate, selected, NativeRetentionLimits{})
			if mode == "snapshot-removal" {
				if err != nil || object.Identity != original {
					t.Fatalf("ASSERT_ADMITTED_MEMBERSHIP: snapshot removal changed authority: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("ASSERT_ADMITTED_MEMBERSHIP: unadmitted selection accepted")
			}
			if mode == "identity" || mode == "observation" || mode == "post-traversal" {
				object, err = ResolveNativeSource(context.Background(), root, candidate, original, NativeRetentionLimits{})
				if err != nil || object.Identity != original {
					t.Fatalf("original membership lost: %v", err)
				}
				wrongLength := original
				wrongLength.ByteLength++
				if _, err = ResolveNativeSource(context.Background(), root, candidate, wrongLength, NativeRetentionLimits{}); err == nil {
					t.Fatal("length not part of membership identity")
				}
			}
		})
	}
}
