// Package workcoordination supplies pure decisions inside domain-owned transactions.
// It owns neither persistence nor eligibility, evidence, identity construction, or approval.
package workcoordination

import (
	"errors"
	"reflect"
)

var ErrConflict = errors.New("work coordination: conflicting request or assignment")

type Claim[T comparable] struct {
	ID, Worker, Request, Disposition string
	Task                             T
	Target                           *T
}

// Replay checks request identity before any new eligibility calculation.
func Replay[T comparable](claims []Claim[T], worker, request string, target *T) (int, error) {
	for i, c := range claims {
		if c.Request != request {
			continue
		}
		if c.Worker != worker || (c.Target == nil) != (target == nil) || target != nil && *c.Target != *target {
			return -1, ErrConflict
		}
		return i, nil
	}
	return -1, nil
}

func Claimed[T comparable](claims []Claim[T], task T) bool {
	for _, c := range claims {
		if c.Disposition == "active" && c.Task == task {
			return true
		}
	}
	return false
}

// Fence returns the one active assignment eligible for a domain transition.
func Fence[T comparable](claims []Claim[T], id, worker string, task T) (int, error) {
	for i, c := range claims {
		if c.ID == id && c.Worker == worker && c.Task == task && c.Disposition == "active" {
			return i, nil
		}
	}
	return -1, ErrConflict
}

func Release[T comparable](claims []Claim[T], id, worker string) (int, error) {
	for i, c := range claims {
		if c.ID == id {
			if c.Worker != worker || c.Disposition != "active" {
				return -1, ErrConflict
			}
			return i, nil
		}
	}
	return -1, ErrConflict
}

// Retry must precede active-fence checks: completion consumes the active claim.
// Equality concerns the accepted domain response, never rendered acknowledgement bytes.
func Retry[T any](accepted []T, response T, sameTask func(T, T) bool) (bool, error) {
	for _, old := range accepted {
		if sameTask(old, response) {
			if !reflect.DeepEqual(old, response) {
				return false, ErrConflict
			}
			return true, nil
		}
	}
	return false, nil
}
