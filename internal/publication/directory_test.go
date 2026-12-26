package publication

import (
	"os"
	"testing"
)

func TestDirectorySyncResultNotFileSync(t *testing.T) {
	root, err := OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	// Publish succeeds after syncing the temporary FILE. Deliberately close only
	// the pinned DIRECTORY descriptor to force a distinct directory-sync failure.
	if got := NewPublisher().Publish(Request{Root: root, Selector: "artifact.json", Bytes: []byte("bytes"), ArtifactSchemaID: "fixture"}); got.Err() != nil {
		t.Fatal(got.Err())
	}
	wantErr := root.file.Sync()
	checked, err := root.SyncDirectory()
	if checked != (wantErr == nil) || (err == nil) != (wantErr == nil) {
		t.Fatalf("actual directory result: %v %v; direct sync: %v", checked, err, wantErr)
	}
	if err := root.file.Close(); err != nil {
		t.Fatal(err)
	}
	if checked, err := syncDirectory(root.file); checked || err == nil {
		t.Fatalf("file sync masked directory failure: %v %v", checked, err)
	}
	if checked, err := syncDirectory(nil); checked || err == nil {
		t.Fatalf("nil directory accepted: %v %v", checked, err)
	}
	root.file = nil
}

func TestPrivateValidationUsesPinnedRootIdentity(t *testing.T) {
	path := t.TempDir() + "/private"
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := os.Rename(path, path+"-opened"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := root.ValidatePrivate(); err != nil {
		t.Fatalf("pathname substitution affected pinned descriptor: %v", err)
	}
	if err := os.Chmod(path+"-opened", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := root.ValidatePrivate(); err == nil {
		t.Fatal("descriptor privacy change was accepted")
	}
}

func TestDirectorySyncUsesPinnedRoot(t *testing.T) {
	path := t.TempDir() + "/parent"
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	// No pathname lookup is permitted, even when the diagnostic path is absent.
	root.path = path + "-absent"
	wantErr := root.file.Sync()
	if checked, err := root.SyncDirectory(); checked != (wantErr == nil) || (err == nil) != (wantErr == nil) {
		t.Fatalf("pinned directory: %v %v; direct sync: %v", checked, err, wantErr)
	}
}
