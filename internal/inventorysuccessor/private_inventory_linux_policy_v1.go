package inventorysuccessor

import (
	"lsp-trace/internal/managedprocess"
	"lsp-trace/internal/publication"
)

const InventoryLinuxHeadVersionV1 = "lsp-trace.durable-inventory-retained-linux-head.v1"
const InventoryLinuxConfigVersionV1 = "lsp-trace.inventory-retained-linux-config.v1"
const InventoryLinuxClaimVersionV1 = "lsp-trace.inventory-native-linux-claim.v1"
const InventoryLinuxProfileVersionV1 = "lsp-trace.inventory-native-linux-profile.v1"

// Unaccepted candidate identifier, retained for explicit refusal and historical
// evidence only. Valid refuses this policy; empty still selects committed V1.
const InventoryOriginalRetentionPolicyV2 = "lsp-trace.actual-original-retention.v2"

// Preparation control is a new logical policy: two 32-pass bounded head CAS
// transactions, eight config passes, and bounded metadata scans. The one ambient
// environment acquisition is an operation entry, not a physical allocation cap.
// Input copies and identity byte passes spend the caller's separate residual.
const InventoryLinuxPreparationControlH uint64 = 2*32*16384 + 8*32768 + 1 + 8*(2+128+256+256+16*3+16)

type InventoryLinuxConfigV1 struct {
	OriginalRetention            string `json:",omitempty"`
	Version, Backend, Target     string
	ExportAttempts, PreparationH uint64
}

func (p InventoryLinuxConfigV1) Valid() bool {
	_, ok := managedprocess.QuoteOrdinaryLinuxV1(managedprocess.OrdinaryLinuxPolicyRequestV1{Version: p.Version, Backend: p.Backend, Target: p.Target, ExportAttempts: p.ExportAttempts, Input: managedprocess.OrdinaryLinuxInputV1{IdentityPasses: 2}})
	return ok && (p.OriginalRetention == "" || p.OriginalRetention == InventoryOriginalRetentionPolicyV3) && p.PreparationH >= InventoryLinuxPreparationControlH && p.PreparationH <= ^uint64(0)/32
}
func InventoryLinuxPreparationVectorV1(h uint64) ([14]uint64, bool) {
	if h > ^uint64(0)/32 {
		return [14]uint64{}, false
	}
	var v [14]uint64
	v[0] = h
	v[7] = 32 * h
	return v, true
}
func InventoryLinuxBackendVectorV1(q managedprocess.OrdinaryLinuxQuoteV1) ([14]uint64, bool) {
	valid, ok := managedprocess.QuoteOrdinaryLinuxV1(q.Request)
	if !ok || valid != q || q.CensusWork > ^uint64(0)-q.Work {
		return [14]uint64{}, false
	}
	var v [14]uint64
	v[0] = q.H
	v[7] = q.Work + q.CensusWork
	v[9] = q.Entries
	v[11] = q.CensusResponse
	v[12] = q.CensusWire
	v[13] = q.CensusRetained
	return v, true
}

// These records contain commitments only, never an environment or a resumable
// capability. Original deadline and configuration identity survive every stage.
type InventoryLinuxPreparationV1 struct {
	Source                                     publication.StoredObject `json:",omitzero"`
	Schema, ParentHead, ConfigID, Nonce, Stage string
	Deadline                                   int64
	H                                          uint64
	Vector                                     [14]uint64
	MemberDigest, RuntimeFingerprint           string
	Quote                                      managedprocess.OrdinaryLinuxQuoteV1
}
type InventoryLinuxStateV1 struct {
	// Present only for the explicit V3 representation; checked against config.
	OriginalRetention          string `json:",omitempty"`
	Preparations, PreparationH uint64
	Preparation                *InventoryLinuxPreparationV1
	NativeH                    uint64
	NativeVector               [14]uint64
}

// InventoryLinuxTotalsV1 checks the cumulative, nonrefundable Linux coordinates.
// It is shape/accounting only; historical authenticity requires the retained chain.
func InventoryLinuxTotalsV1(l *InventoryLinuxStateV1) (uint64, uint64, [14]uint64, bool) {
	var v [14]uint64
	if l == nil {
		return 0, 0, v, true
	}
	if (l.OriginalRetention != "" && l.OriginalRetention != InventoryOriginalRetentionPolicyV3) || l.Preparation == nil || l.Preparations == 0 || l.Preparations > 1<<20 || l.Preparation.H == 0 || l.Preparations > ^uint64(0)/l.Preparation.H || l.PreparationH != l.Preparations*l.Preparation.H {
		return 0, 0, v, false
	}
	pv, ok := InventoryLinuxPreparationVectorV1(l.PreparationH)
	if !ok || l.NativeH > ^uint64(0)-l.PreparationH {
		return 0, 0, v, false
	}
	for i, n := range pv {
		if l.NativeVector[i] > ^uint64(0)-n {
			return 0, 0, v, false
		}
		v[i] = n + l.NativeVector[i]
	}
	packets := 2 * l.Preparations
	if l.Preparation.Stage == "CLAIMED" {
		packets--
	} else if l.Preparation.Stage != "PREPARED" && l.Preparation.Stage != "NATIVE" {
		return 0, 0, v, false
	}
	return l.PreparationH + l.NativeH, packets, v, true
}

type InventoryLinuxPreparationHistoryV1 struct{ Before, Claimed []byte }

func NewInventoryNativeLinuxProfileV1(q managedprocess.OrdinaryLinuxQuoteV1) (InventoryNativeProfileV1, bool) {
	v, ok := InventoryLinuxBackendVectorV1(q)
	if !ok {
		return InventoryNativeProfileV1{}, false
	}
	p := NewInventoryNativeProfileV1()
	p.Schema = InventoryLinuxProfileVersionV1
	p.Linux = q
	for i, n := range v {
		if n > ^uint64(0)-p.Child[i] || n > ^uint64(0)-p.Allocation[i] {
			return InventoryNativeProfileV1{}, false
		}
		p.Child[i] += n
		p.Allocation[i] += n
	}
	return p, true
}
