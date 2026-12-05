//go:build darwin || linux

package main

import (
	"bytes"
	"encoding/json"
	"io"

	pilot "lsp-trace/internal/censuslineagepilot"
	product "lsp-trace/internal/privatehostproductv3"
)

type hostApplicationRequest struct {
	Schema            string
	Configuration     product.ApplicationConfig
	Template          hostProductRequestV3
	MaxUnitsPerRun    int
	UnitResponseBytes int
	UnitTimeoutMS     int
	UnitEnvelope      *hostApplicationUnitEnvelope `json:",omitempty"`
	ApprovalSHA256    string
}

func hostApplicationUnitPolicyDigest(r hostApplicationRequest, lanes ...*applicationFinalizeLane) string {
	return applicationFinalizeDigest(struct {
		Template                         hostProductRequestV3
		UnitResponseBytes, UnitTimeoutMS int
		UnitEnvelope                     *hostApplicationUnitEnvelope `json:",omitempty"`
	}{r.Template, r.UnitResponseBytes, r.UnitTimeoutMS, r.UnitEnvelope}, lanes...)
}
func hostApplicationDigest(r hostApplicationRequest, lanes ...*applicationFinalizeLane) string {
	r.ApprovalSHA256 = ""
	return applicationFinalizeDigest(r, lanes...)
}

func applicationFinalizeDigest(value any, lanes ...*applicationFinalizeLane) string {
	if applicationFinalizeCheck(lanes...) != nil {
		return ""
	}
	raw, e := json.Marshal(value)
	if e != nil || applicationFinalizeCheck(lanes...) != nil {
		return ""
	}
	return pilot.Digest(raw)
}
func applicationFinalizeConfigDigest(c product.ApplicationConfig, lanes ...*applicationFinalizeLane) string {
	c.ApprovalSHA256 = ""
	return applicationFinalizeDigest(c, lanes...)
}
func decodeHostApplicationRaw(raw []byte, validateTemplate bool, lanes ...*applicationFinalizeLane) (hostApplicationRequest, error) {
	var r hostApplicationRequest
	gate := func() error { return applicationFinalizeCheck(lanes...) }
	if e := gate(); e != nil {
		return r, e
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&r) != nil {
		return r, product.ErrInvalid
	}
	if e := gate(); e != nil {
		return r, e
	}
	if d.Decode(new(any)) != io.EOF {
		return r, product.ErrInvalid
	}
	if e := gate(); e != nil {
		return r, e
	}
	canonical, _ := json.Marshal(r)
	if e := gate(); e != nil {
		return r, e
	}
	if _, e := applicationChildAllowance(r, r.Template); e != nil {
		return r, e
	}
	// The fixed root/header lane is bounded. Deeper template verification runs
	// only AFTER OpenApplication durably consumes the stored bootstrap attempt.
	if !validateTemplate {
		if len(raw) > 64<<10 || !bytes.Equal(raw, canonical) {
			return r, product.ErrInvalid
		}
		return r, nil
	}
	if e := gate(); e != nil {
		return r, e
	}
	o, e := parseCensusCLIOptions(r.Template.CensusArguments)
	if ce := gate(); ce != nil {
		return r, ce
	}
	requestDigest := hostApplicationDigest(r, lanes...)
	if ce := gate(); ce != nil {
		return r, ce
	}
	configDigest := applicationFinalizeConfigDigest(r.Configuration, lanes...)
	if ce := gate(); ce != nil {
		return r, ce
	}
	unitDigest := hostApplicationUnitPolicyDigest(r, lanes...)
	if ce := gate(); ce != nil {
		return r, ce
	}
	if !bytes.Equal(raw, canonical) || r.Schema != "private-host-application-request.v1" || r.ApprovalSHA256 != requestDigest || r.Configuration.ApprovalSHA256 != configDigest || r.Configuration.UnitPolicySHA256 != unitDigest || r.Configuration.ProducerConfigSHA256 != unitDigest || r.Configuration.SourceRoot != o.Workspace || r.Configuration.RevisionAssertion != r.Template.RevisionAssertion || r.Template.RuntimeGrantSHA256 != "" || r.Template.Configuration.ApprovalSHA256 != "" || r.Template.Configuration.Requested != 0 || r.Template.Configuration.ScopeSHA256 != "" || r.Template.Configuration.ProducerConfigSHA256 != "" || r.MaxUnitsPerRun < 1 || r.MaxUnitsPerRun > 16 || r.UnitResponseBytes < 1024 || r.UnitResponseBytes > 8192 || e != nil || len(o.Sources) != 1 || o.Sources[0] != "." || !o.PrivateEnumerationProjection || r.Template.ExchangeTimeoutMS > 60000 || r.Template.OperationTimeoutMS < 1 || r.Template.OperationTimeoutMS > 240000 || r.Configuration.ProducerExecutableSHA256 != r.Template.ServerSHA256 {
		return r, product.ErrInvalid
	}
	if ce := gate(); ce != nil {
		return r, ce
	}
	if hostProductLexicalRelatedV3(r.Configuration.SourceRoot, r.Configuration.Store) {
		return r, product.ErrInvalid
	}
	return r, nil
}

type applicationActivation struct {
	Mailbox, UnitID string
	Base            uint64
}
type applicationTerminal struct {
	Schema, Status, Accounting, SourceCompleteness, InventoryHead string
	Units, Targets, Calls, RequestBytes, ResponseBytes            int
	Discovered, Selected, Excluded, SourceGaps                    uint64
	CatalogBytes, ViewBytes                                       uint64
	KnownOwnedWork                                                product.ApplicationBounds
	Denominator                                                   string
	Reserved                                                      product.ApplicationBounds
	OwnedIO                                                       product.ApplicationIO
	ChildLedgerPolicyDebits                                       pilot.PageCostPrivateV3
	ReservationToKnownOwnedRatio                                  string
	ExcludedAccounting                                            string
	Authority                                                     int
	Accepted                                                      bool
	FeatureIdentity, AbsenceInference                             string
	SelectionDomain                                               string                      `json:",omitempty"`
	UnvisitedExtent                                               string                      `json:",omitempty"`
	LiteralDiscovery                                              applicationLiteralDiscovery `json:",omitzero"`
}

type applicationFullWriter struct{ io.Writer }

func (w applicationFullWriter) Write(p []byte) (int, error) {
	n, e := w.Writer.Write(p)
	if e == nil && n != len(p) {
		e = io.ErrShortWrite
	}
	return n, e
}
