package programc

import ()

// PartitionMathPrivate contains mathematical results only, never source claims.
type PartitionMathPrivate struct {
	Outcome, Algorithm, LogicalDigest string
	Resolution                        float64
	Seed                              uint64
	Communities                       []Community
}
