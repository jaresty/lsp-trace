package acquisition

// interruptionRecording is populated at scheduler decisions, not from reports.
type interruptionRecording struct {
	visits             map[string]int
	cache              []CacheQueryStop
	path               *PathInterruption
	acquisitionStopped bool
}

func (r *interruptionRecording) query(target string, d Direction) int {
	key := string(d) + ":" + target
	n := r.visits[key]
	r.visits[key] = n + 1
	return n
}

func (s Supply) observationPresent() bool {
	return len(s.Observation) > 0
}
