package publication

import "syscall"

func statChangeTime(s *syscall.Stat_t) (int64, int64) {
	return int64(s.Ctimespec.Sec), int64(s.Ctimespec.Nsec)
}
