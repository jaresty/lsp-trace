//go:build darwin || linux

package main

// Historical terminal wire shape retained for compatibility finalization.
type applicationLiteralDiscovery struct {
	RootIdentity                                                                  string
	LookupOpens, CanonicalNames                                                   uint64
	Parent                                                                        string
	DirectoryReservations, CandidatePages, CandidateNames, SourceStats, RootOpens uint64
	DirectoryOpens, DirectoryReads                                                uint64 // always zero: no source-directory scans
	MaxPageNames                                                                  int
}
