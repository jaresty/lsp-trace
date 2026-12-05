//go:build (darwin || linux) && lsp_trace_retained_stage

package inventorysuccessor

import (
	"crypto/subtle"
	"encoding/hex"
	"os"
	"strings"

	"golang.org/x/sys/unix"
	"lsp-trace/internal/lspwire"
	"lsp-trace/sessionruntime"
)

// Bind before provider startup. The inherited number is only a candidate;
// retain an independently owned CLOEXEC duplicate, never the number itself.
var outcomeOnly bool

var retainedQualificationSink = func() *os.File {
	token := os.Getenv(RetainedQualificationBinding)
	_ = os.Unsetenv(RetainedQualificationBinding)
	token, outcomeOnly = strings.CutPrefix(token, "outcomes:")
	if len(os.Args) != 8 || os.Args[1] != "census" || os.Args[2] != "durable" || os.Args[3] != "acquire" || os.Args[6] != "--store" {
		return nil
	}
	// Reserved only in this tagged acquire: even an orphan ExtraFiles slot
	// (missing/invalid binding) must not be inherited on provider exec.
	if _, err := unix.FcntlInt(3, unix.F_SETFD, unix.FD_CLOEXEC); err != nil {
		return nil
	}
	f := bindRetainedRecipient(3, token)
	if f != nil {
		_ = unix.Close(3) // validated handoff; the duplicate now owns the capability
	}
	return f
}()
var retainedQualificationEnabled = retainedQualificationSink != nil

func bindRetainedRecipient(candidate int, token string) *os.File {
	var want, got [RetainedQualificationBindingBytes]byte
	if len(token) != 2*len(want) {
		return nil
	}
	if _, err := hex.Decode(want[:], []byte(token)); err != nil {
		return nil
	}
	fd, err := unix.FcntlInt(uintptr(candidate), unix.F_DUPFD_CLOEXEC, 4)
	if err != nil {
		return nil
	}
	f := os.NewFile(uintptr(fd), "retained-qualification")
	var st unix.Stat_t
	reject := func() *os.File { _ = f.Close(); return nil }
	if unix.Fstat(fd, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&07777 != 0600 || st.Uid != uint32(os.Geteuid()) || st.Nlink != 0 || st.Size != int64(len(want)) {
		return reject()
	}
	flags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
	if err != nil || flags&unix.O_ACCMODE != unix.O_RDWR || flags&unix.O_APPEND != 0 {
		return reject()
	}
	if n, err := f.ReadAt(got[:], 0); err != nil || n != len(got) {
		return reject()
	}
	proof := RetainedQualificationProof(got, uint64(st.Dev), uint64(st.Ino))
	if subtle.ConstantTimeCompare(want[:], proof[:]) != 1 {
		return reject()
	}
	if _, err = f.Seek(int64(len(want)), 0); err != nil {
		return reject()
	}
	return f
}

func recordRetainedOutcomes(execute, complete error) {
	if retainedQualificationSink == nil || !outcomeOnly {
		return
	}
	record := [2]byte{'S', 'S'}
	if execute != nil {
		record[0] = 'F'
	}
	if complete != nil {
		record[1] = 'F'
	}
	_, _ = retainedQualificationSink.Write(record[:])
}

func recordRetainedQualification(boundary byte, err error) {
	if retainedQualificationSink == nil || outcomeOnly {
		return
	}
	var record = [2]byte{boundary, 0}
	if boundary >= RetainedBatchExecute && boundary <= RetainedBatchAfterQueries {
		if d, ok := PrivateDiscoveryOperationRefusalV2(err); ok {
			record[1] = byte(d.Stage)
			if boundary == RetainedBatchQueries && d.Stage == sessionruntime.PrivateDiscoveryConsume {
				record[0] = retainedSymbolBoundary(err)
			}
		}
	}
	_, _ = retainedQualificationSink.Write(record[:])
}

// Input belongs to this Execute's validated error carrier. Selected is promoted
// by the manager only after the generation-local pending key accepts the frame.
// LastFrame alone may be unrelated or late; never classify its payload.
func retainedSymbolBoundary(err error) byte {
	// Do not take refusal and facts from different causes in a joined error.
	carrier, ok := err.(*privateDiscoveryOperationResponseFailureV2)
	if !ok || carrier == nil || !carrier.known || carrier.diagnostic.Stage != sessionruntime.PrivateDiscoveryConsume {
		return RetainedBatchQueries
	}
	facts := &carrier.responses
	if !facts.Available || facts.Truncated || facts.Count != 1 || !facts.Valid() {
		return RetainedBatchQueries
	}
	r := &facts.Records[0]
	if r.Ordinal != 1 || !r.Sent || r.Correlation.Method != sessionruntime.PrivateMethodDocumentSymbol || !r.Classification.Observed || r.Classification.Status != sessionruntime.PrivateClassificationFailure {
		return RetainedBatchQueries
	}
	if r.Selected == (lspwire.ResponseFacts{}) && r.LastDisposition != sessionruntime.PrivateResponseSelected {
		return RetainedSymbolNoSelection
	}
	if r.LastDisposition != sessionruntime.PrivateResponseSelected || r.SelectedRead.Outcome != sessionruntime.PrivateDecodeSucceeded || r.Selected.Association != lspwire.ResponseIDMatched || r.Selected.State != lspwire.ResponseValidJSON {
		return RetainedBatchQueries
	}
	if r.Selected.Error == lspwire.ResponseObject && r.Selected.Result == lspwire.ResponseAbsent {
		return RetainedSymbolSelectedError
	}
	if r.Selected.Error == lspwire.ResponseAbsent && r.Selected.Result != lspwire.ResponseAbsent {
		return RetainedSymbolSelectedNonError
	}
	return RetainedBatchQueries
}
