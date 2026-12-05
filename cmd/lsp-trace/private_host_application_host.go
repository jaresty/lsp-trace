//go:build darwin || linux

package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/sys/unix"
	"io"
	"os"
	"path/filepath"
	"time"

	pilot "lsp-trace/internal/censuslineagepilot"
	product "lsp-trace/internal/privatehostproductv3"
)

type applicationRunTicket struct {
	ApplicationSHA256, CursorSHA256 string
	WaitReservationSHA256           string
	Sequence, StartGlobal           uint64
}
type applicationHostEvent struct {
	Event, ApplicationSHA256, RunID, UnitID, TerminalSHA256 string
	GlobalSequence                                          uint64
	Bundle                                                  *product.Bundle
}

func applicationTerminalPath(root, ticket string) string {
	return filepath.Join(root, "terminal-"+ticket[7:]+".json")
}
func applicationWriteOnce(path string, raw []byte) error {
	if len(raw) == 0 || len(raw) > 64<<10 {
		return product.ErrInvalid
	}
	parent := filepath.Dir(path)
	before, e := os.Lstat(parent)
	if e != nil {
		return e
	}
	if !before.IsDir() || before.Mode()&os.ModeSymlink != 0 {
		return product.ErrInvalid
	}
	root, e := os.OpenRoot(parent)
	if e != nil {
		return e
	}
	defer root.Close()
	dir, e := root.OpenFile(".", os.O_RDONLY, 0)
	if e != nil {
		return e
	}
	defer dir.Close()
	held, e := dir.Stat()
	if e != nil || !os.SameFile(before, held) {
		return product.ErrInvalid
	}
	name := filepath.Base(path)
	// Existing destinations are never modified or retroactively enrolled.
	if _, se := root.Lstat(name); se == nil {
		return os.ErrExist
	} else if !os.IsNotExist(se) {
		return se
	}
	// The fixed create-only intent is a spent identity even if every later IO
	// fails. Sync it BEFORE making any final inode visible. One intent admits
	// at most one stage and one completion witness; retries cannot grow orphans.
	intent := applicationPublicationIntent(name)
	if e = root.Mkdir(intent, 0700); e != nil {
		return e
	}
	intentDir, ie := root.OpenFile(intent, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if ie != nil {
		return ie
	}
	ie = intentDir.Sync()
	intentClose := intentDir.Close()
	if ie != nil || intentClose != nil {
		return errors.Join(ie, intentClose)
	}
	if ie := dir.Sync(); ie != nil {
		return ie
	}
	var nonce [16]byte
	if _, e = rand.Read(nonce[:]); e != nil {
		return e
	}
	stage := ".application-" + name + "-" + hex.EncodeToString(nonce[:])
	if len(stage) > 255 {
		return product.ErrInvalid
	}
	f, e := root.OpenFile(stage, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	// Never unlink a pathname on failure: even a checked inode can be replaced
	// between stat and unlink. Leave the single bounded, unadmitted orphan.
	// A duplicate descriptor retains the exclusive publication lock while the
	// writer's own Close is checked before publication. Readers never block.
	if e = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); e != nil {
		f.Close()
		return e
	}
	guardFD, e := unix.FcntlInt(f.Fd(), unix.F_DUPFD_CLOEXEC, 0)
	if e != nil {
		f.Close()
		return e
	}
	guard := os.NewFile(uintptr(guardFD), stage)
	defer guard.Close()
	n, e := f.Write(raw)
	if e == nil && n != len(raw) {
		e = io.ErrShortWrite
	}
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	// The final name does not exist until synced, closed bytes are ready. The
	// platform primitive refuses even a concurrent destination (including symlinks).
	if e = applicationPublishNoReplace(dir, stage, name); e != nil {
		return e
	}
	// The lock alone is not commit evidence: a crash or failed Sync releases it.
	// No completion witness is created on any required durability failure.
	if e = dir.Sync(); e != nil {
		return e
	}
	if e = dir.Close(); e != nil {
		return e
	}
	st, e := guard.Stat()
	if e != nil {
		return e
	}
	visible, e := root.Lstat(name)
	if e != nil || !os.SameFile(st, visible) || applicationFileIdentity(st) != applicationFileIdentity(visible) {
		return product.ErrInvalid
	}
	// This empty create-only witness records an ALREADY completed durability
	// boundary. It needs no further durability IO: losing this advisory witness
	// on a crash causes a false negative only, never admission of unsynced data.
	// Its exact name binds the target, held inode/metadata and payload digest.
	return root.Mkdir(filepath.Join(intent, applicationPublicationCompletion(name, st, raw)), 0700)
}
func applicationTicket(a *product.ApplicationJournal, root string, maxUnits int, calls ...int) (string, error) {
	unitCalls := 2
	if len(calls) > 1 {
		return "", product.ErrInvalid
	}
	if len(calls) == 1 {
		unitCalls = calls[0]
	}
	if unitCalls < 2 || unitCalls > 16 {
		return "", product.ErrInvalid
	}
	remaining := int((16 - a.Head().Reserved.Calls) / uint64(unitCalls))
	if maxUnits > remaining {
		maxUnits = remaining
	}
	if maxUnits < 0 {
		maxUnits = 0
	}
	quote := applicationCoordinatorQuote(maxUnits, unitCalls)
	id := pilot.Digest([]byte(fmt.Sprintf("%s/coordinator/%d", a.Head().ApplicationSHA256, a.Head().Sequence)))
	if _, e := a.ReserveOperation(id, "coordinator_host_envelope", quote, time.Now()); e != nil {
		return "", e
	}
	if e := applicationPrepareFinalize(a, root, id); e != nil {
		return "", e
	}
	return a.PutRecord(applicationRunTicket{ApplicationSHA256: a.Head().ApplicationSHA256, CursorSHA256: a.Head().CursorSHA256, WaitReservationSHA256: id, Sequence: a.Head().Sequence, StartGlobal: a.Head().Reserved.Calls})
}

func applicationCoordinatorQuote(maxUnits, unitCalls int) product.ApplicationBounds {
	waits := uint64(maxUnits*unitCalls + 2)
	// The existing metadata/work envelope includes the publication protocol:
	// per create-only target <=1 intent directory, <=1 stage/final inode, <=1
	// empty completion directory. Failure never allocates another stage for that
	// target. Admission adds <=4 fixed stats/read, never an enumeration.
	// Finalize partitions 128 records/slot from this SAME root-wide envelope.
	metadata := uint64(64<<20) + waits*(80<<20)
	return product.ApplicationBounds{ReadHashBytes: metadata, WriteBytes: 16 << 20, Records: 16384 + waits*16384, ParserBytes: metadata, Work: 1 << 20, ActiveNS: uint64(10 * time.Second)}
}

// Policy-active time is the sum of these prepaid owned wall-time slices, not
// measured child spend plus parent prepayment. Concurrent roles spend separate
// slots; no role, frontier or process receives a new ten-second allowance.
func applicationClaimWaitSlice(root, ticket string, claim []byte) error {
	for n := 0; n < 100; n++ {
		path := filepath.Join(root, fmt.Sprintf("host-wait-slice-%s-%03d.json", ticket[7:], n))
		if e := applicationWriteOnce(path, claim); e == nil {
			return nil
		} else if !os.IsExist(e) {
			return e
		}
	}
	return product.ErrPaused
}

func applicationRoleReadyPath(root, ticket, role string) string {
	return filepath.Join(root, "role-"+ticket[7:]+"-"+role+".json")
}
func applicationHostRoleIndex(role string) (int, error) {
	switch role {
	case "interpreter":
		return 0, nil
	case "reviewer":
		return 1, nil
	}
	return 0, product.ErrInvalid
}

func validApplicationDigest(id string) bool {
	return len(id) == 71 && len(id) > 7 && id[:7] == "sha256:" && func() bool {
		for _, c := range id[7:] {
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
				return false
			}
		}
		return true
	}()
}

func applicationHostHelper(args []string, r hostApplicationRequest, stdin io.Reader, stdout, stderr io.Writer, lanes ...*applicationFinalizeLane) int {
	fail := func(s string) int { fmt.Fprintln(stderr, "private application HOST:", s); return 1 }
	if len(args) < 3 || !validApplicationDigest(args[2]) {
		return fail("INVALID_TICKET")
	}
	ticketID := args[2]
	var lane *applicationFinalizeLane
	if args[0] == "finalize" {
		if len(lanes) != 1 || lanes[0] == nil {
			return fail("FINALIZE_LANE_REQUIRED")
		}
		lane = lanes[0]
	}
	if lane.check() != nil {
		return fail("FINALIZE_SLICE_EXPIRED_CHARGED")
	}
	_, policyErr := applicationUnitEnvelope(r)
	if policyErr != nil {
		return fail("UNIT_POLICY_REFUSED")
	}
	var ticket applicationRunTicket
	read := applicationReadBounded
	if args[0] == "finalize" {
		if len(lanes) != 1 || lanes[0] == nil {
			return fail("FINALIZE_LANE_REQUIRED")
		}
		lane = lanes[0]
		read = lane.read
		var reservation product.OperationReservation
		if lane.object("data", ticketID, &ticket) != nil || lane.object("claim", ticket.WaitReservationSHA256, &reservation) != nil || reservation.EventID != ticket.WaitReservationSHA256 || reservation.Kind != "coordinator_host_envelope" || reservation.Bounds.ActiveNS != uint64(10*time.Second) || reservation.Sequence != ticket.Sequence {
			return fail("FINALIZE_TICKET_PREPAYMENT_REFUSED")
		}
	} else if product.ReadApplicationRecord(r.Configuration.Store, ticketID, &ticket) != nil {
		return fail("TICKET_REFUSED")
	}
	if lane.check() != nil {
		return fail("FINALIZE_SLICE_EXPIRED_CHARGED")
	}
	if ticket.ApplicationSHA256 != applicationFinalizeConfigDigest(r.Configuration, lane) {
		return fail("TICKET_REFUSED")
	}
	switch args[0] {
	case "finalize":
		if len(args) != 3 {
			return fail("INVALID_FINALIZE")
		}
		raw, e := lane.observations(stdin)
		var returns [2]product.CohortRoleReturn
		if e != nil || lane.check() != nil || len(raw) > 16384 || json.Unmarshal(raw, &returns) != nil {
			return fail("INVALID_HOST_OBSERVATIONS")
		}
		terminal, e := read(applicationTerminalPath(r.Configuration.Store, ticketID), 64<<10)
		if e != nil {
			return fail("TERMINAL_UNAVAILABLE")
		}
		if lane.check() != nil {
			return fail("FINALIZE_SLICE_EXPIRED_CHARGED")
		}
		terminalSHA := pilot.Digest(terminal)
		var report applicationTerminal
		if lane.check() != nil || !applicationValidTerminal(terminal) || json.Unmarshal(terminal, &report) != nil {
			return fail("TERMINAL_REFUSED")
		}
		ids := map[string]bool{}
		kind := "HOST_OBSERVED_RETURNS_NOT_AUTHENTICATED"
		for n, role := range []string{"interpreter", "reviewer"} {
			b, e := read(applicationRoleReadyPath(r.Configuration.Store, ticketID, role), 4096)
			var ready product.Ready
			if e != nil || lane.check() != nil || json.Unmarshal(b, &ready) != nil {
				return fail("READY_UNAVAILABLE")
			}
			if lane.check() != nil {
				return fail("FINALIZE_SLICE_EXPIRED_CHARGED")
			}
			ret := returns[n]
			if reason := applicationReturnReason(ret, ready, role, terminalSHA, ids[ret.LaunchID]); reason != "" {
				if lane.check() != nil {
					return fail("FINALIZE_SLICE_EXPIRED_CHARGED")
				}
				return applicationRefusedReturn(lane.root, ticketID, n, ret, ready, role, terminalSHA, reason, ids[ret.LaunchID], stdout, stderr, lane)
			}
			ids[ret.LaunchID] = true
			if ret.Kind == "SCRIPTED_CONTRACT" {
				kind = "SCRIPTED_CONTRACT_RETURNS_NOT_AGENTS"
			}
		}
		view := struct {
			Schema, Status, ApplicationSHA256, RunID, TerminalSHA256, InventoryHead string
			Returns                                                                 [2]product.CohortRoleReturn
			Authority                                                               int
			Accepted                                                                bool
			SourceCompleteness                                                      string
		}{"private-application-host-observation.v1", kind, ticket.ApplicationSHA256, ticketID, terminalSHA, report.InventoryHead, returns, 0, false, "UNKNOWN"}
		if lane.check() != nil {
			return fail("FINALIZE_SLICE_EXPIRED_CHARGED")
		}
		b, _ := json.Marshal(view)
		if lane.check() != nil {
			return fail("FINALIZE_SLICE_EXPIRED_CHARGED")
		}
		if applicationFinalizePublish(lane.root, "host-observation-"+ticketID[7:]+".json", b, true, lane) != nil {
			return fail("HOST_OBSERVATION_PUBLICATION_FAILED")
		}
		if lane.check() != nil {
			return fail("HOST_OBSERVATION_PUBLICATION_FAILED")
		}
		return encodeHostProductV3(stdout, view)
	}
	return fail("INVALID_HELPER")
}
