package store

import "errors"

// Sentinel errors for outcomes that are the *client's* fault — the request
// is invalid for the current state, not a server failure. Handlers classify
// with errors.Is to pick a 4xx status; any error that matches none of these
// is treated as a 500.
var (
	// ErrFrozen is returned when an op is forbidden by the freeze matrix
	// (invariants.md §5) for the snippet's current state.
	ErrFrozen = errors.New("operation frozen for snippet state")

	// ErrNotFound is returned when a referenced snippet or sitting does not exist.
	ErrNotFound = errors.New("not found")

	// ErrSittingMismatch is returned when finishing a snippet with a sitting
	// that belongs to a different snippet.
	ErrSittingMismatch = errors.New("sitting does not belong to snippet")

	// ErrWouldCreateCycle is returned when reparenting a snippet under one
	// of its own descendants, which would form a cycle.
	ErrWouldCreateCycle = errors.New("reparenting would create a cycle")

	// ErrInvalidDate is returned when a date-only column value is not a
	// well-formed YYYY-MM-DD calendar date.
	ErrInvalidDate = errors.New("invalid date")
)
