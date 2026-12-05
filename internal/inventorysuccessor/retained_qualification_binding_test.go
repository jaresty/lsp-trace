//go:build (darwin || linux) && lsp_trace_retained_stage

package inventorysuccessor

import (
	"bytes"
	"encoding/hex"
	"golang.org/x/sys/unix"
	"os"
	"testing"
)

func TestRetainedQualificationOutcomes(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "outcomes")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	oldSink, oldMode := retainedQualificationSink, outcomeOnly
	defer func() { retainedQualificationSink, outcomeOnly = oldSink, oldMode }()
	retainedQualificationSink, outcomeOnly = f, true
	for _, tc := range []struct {
		execute, complete error
		want              string
	}{
		{nil, nil, "SS"}, {os.ErrInvalid, nil, "FS"}, {nil, os.ErrInvalid, "SF"}, {os.ErrInvalid, os.ErrInvalid, "FF"},
	} {
		pos, err := f.Seek(0, 1)
		if err != nil {
			t.Fatal(err)
		}
		recordRetainedOutcomes(tc.execute, tc.complete)
		recordRetainedQualification(RetainedBatchResult, nil)
		var b [3]byte
		n, _ := f.ReadAt(b[:], pos)
		if string(b[:n]) != tc.want {
			t.Fatalf("outcome %s: got %q", tc.want, b[:n])
		}
	}
}

func TestRetainedQualificationRecipient(t *testing.T) {
	header := bytes.Repeat([]byte{42}, RetainedQualificationBindingBytes)
	token := hex.EncodeToString(header)
	file := func(t *testing.T, unlink bool, contents []byte) *os.File {
		t.Helper()
		f, e := os.CreateTemp(t.TempDir(), "recipient")
		if e != nil {
			t.Fatal("create")
		}
		t.Cleanup(func() { f.Close() })
		if unlink && os.Remove(f.Name()) != nil {
			t.Fatal("unlink")
		}
		if _, e = f.WriteAt(contents, 0); e != nil {
			t.Fatal("setup write")
		}
		return f
	}
	proof := func(f *os.File) string {
		t.Helper()
		var st unix.Stat_t
		if unix.Fstat(int(f.Fd()), &st) != nil {
			t.Fatal("stat")
		}
		p := RetainedQualificationProof([RetainedQualificationBindingBytes]byte(header), uint64(st.Dev), uint64(st.Ino))
		return hex.EncodeToString(p[:])
	}
	for _, tc := range []struct {
		name     string
		unlinked bool
		header   []byte
		binding  string
	}{
		{"absent-binding", true, header, ""}, {"old-marker", true, header, "3"}, {"linked-unrelated-regular", false, header, token}, {"unlinked-wrong-binding", true, bytes.Repeat([]byte{1}, len(header)), token}, {"wrong-size", true, nil, token},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := file(t, tc.unlinked, tc.header)
			binding := tc.binding
			if binding == token {
				binding = proof(f)
			}
			if got := bindRetainedRecipient(int(f.Fd()), binding); got != nil {
				got.Close()
				t.Fatal("unrelated recipient enabled")
			}
			st, e := f.Stat()
			if e != nil || st.Size() != int64(len(tc.header)) {
				t.Fatal("recipient modified")
			}
			if len(tc.header) > 0 {
				b := make([]byte, len(tc.header))
				if _, e = f.ReadAt(b, 0); e != nil || !bytes.Equal(b, tc.header) {
					t.Fatal("recipient modified")
				}
			}
		})
	}
	t.Run("copied-header-different-recipient", func(t *testing.T) {
		a := file(t, true, header)
		b := file(t, true, header)
		if got := bindRetainedRecipient(int(b.Fd()), proof(a)); got != nil {
			got.Close()
			t.Fatal("wrong anonymous recipient enabled")
		}
	})
	t.Run("closed-and-nonfile", func(t *testing.T) {
		r, w, e := os.Pipe()
		if e != nil {
			t.Fatal("pipe")
		}
		defer r.Close()
		fd := int(w.Fd())
		if f := bindRetainedRecipient(fd, token); f != nil {
			t.Fatal("pipe enabled")
		}
		w.Close()
		if f := bindRetainedRecipient(fd, token); f != nil {
			t.Fatal("closed enabled")
		}
	})
	t.Run("stable-after-reuse", func(t *testing.T) {
		recipient := file(t, true, header)
		other := file(t, false, header)
		candidate, e := unix.Dup(int(recipient.Fd()))
		if e != nil {
			t.Fatal("dup")
		}
		defer unix.Close(candidate)
		owned := bindRetainedRecipient(candidate, proof(recipient))
		if owned == nil {
			t.Fatal("valid binding refused")
		}
		defer owned.Close()
		flags, e := unix.FcntlInt(owned.Fd(), unix.F_GETFD, 0)
		if e != nil || flags&unix.FD_CLOEXEC == 0 {
			t.Fatal("owned handle inheritable")
		}
		if e := unix.Dup2(int(other.Fd()), candidate); e != nil {
			t.Fatal("replace candidate")
		}
		if _, e := owned.Write([]byte{1, 0}); e != nil {
			t.Fatal("write")
		}
		a, _ := recipient.Stat()
		b, _ := other.Stat()
		if a.Size() != int64(len(header)+2) || b.Size() != int64(len(header)) {
			t.Fatal("did not retain original recipient")
		}
	})
}
