package store

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// NotFoundError is the error for a job, run, or item that the store does not hold. Its
// text is "no <kind> <id>". errors.Is(err, sql.ErrNoRows) stays true for it.
type NotFoundError struct {
	Kind string // job, run, or item
	ID   string
}

func (e *NotFoundError) Error() string { return "no " + e.Kind + " " + e.ID }

func (e *NotFoundError) Unwrap() error { return sql.ErrNoRows }

// notFound turns sql.ErrNoRows into a NotFoundError for kind and id. Other errors stay.
func notFound(err error, kind, id string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return &NotFoundError{Kind: kind, ID: id}
	}
	return err
}

// ItemStatuses are the statuses of an item, in the order of its lifecycle.
var ItemStatuses = []string{Preparing, Ready, InFlight, Started, Waiting, Unsure, Stuck, Done, Gone, Dismissed}

// RunStatuses are the statuses of a run.
var RunStatuses = []string{RunRunning, RunDone, RunFailed, RunCanceled}

// CheckStatuses returns an error for the first status in given that is not in valid.
// kind names the object in the error, such as item or run.
func CheckStatuses(kind string, given, valid []string) error {
	for _, s := range given {
		if !slices.Contains(valid, s) {
			return fmt.Errorf("unknown %s status %q: use %s", kind, s, strings.Join(valid, ", "))
		}
	}
	return nil
}
