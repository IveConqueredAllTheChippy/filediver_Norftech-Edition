// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 IveConqueredAllTheChippy
// Part of the HD2 tools fork of Filediver; see FORK.md and LICENSES/GPL-3.0-or-later.txt.

// Package damaged keeps the file readers safe on broken files. A reader takes list lengths
// from the file; in a damaged one they can be any number, and a list of that size used up the
// memory or ended the program. A reader uses it like this:
//
//	func Load(r io.ReadSeeker) (_ *Thing, err error) {
//		defer damaged.Recover(&err)
//		...
//		items := damaged.Make[Item](r, count)
//
// Make refuses a list that is larger than the whole file. Recover makes that, and an index
// past the end of a list, the error of the function.
package damaged

import (
	"encoding/binary"
	"fmt"
	"io"
	"runtime"
)

// Error says what is wrong with a damaged file.
type Error struct{ msg string }

func (e *Error) Error() string { return "damaged file: " + e.msg }

// noSize is the most a list may take when the size of the file is not known.
const noSize = 1 << 30

// small lists are made without looking at the file size.
const small = 1 << 12

// Fail ends the reader with an [Error].
func Fail(format string, args ...any) {
	panic(&Error{fmt.Sprintf(format, args...)})
}

// size is the size of the file behind r; it does not move the reading position.
func size(r io.Reader) int64 {
	s, ok := r.(io.Seeker)
	if !ok {
		return noSize
	}
	pos, err := s.Seek(0, io.SeekCurrent)
	if err != nil {
		return noSize
	}
	end, endErr := s.Seek(0, io.SeekEnd)
	if _, err := s.Seek(pos, io.SeekStart); err != nil {
		Fail("cannot go back to %d: %v", pos, err)
	}
	if endErr != nil {
		return noSize
	}
	return end
}

// Fits says whether the file behind r is large enough for n entries of entrySize bytes, for
// readers that can go on without the list.
func Fits(r io.Reader, n uint64, entrySize int) bool {
	entrySize = max(entrySize, 1)
	return n <= small/uint64(entrySize) || n <= uint64(size(r))/uint64(entrySize)
}

// Check fails when n entries of entrySize bytes are more than the whole file behind r holds.
func Check(r io.Reader, n uint64, entrySize int) {
	if !Fits(r, n, entrySize) {
		Fail("a list of %d entries of %d bytes does not fit in %d bytes", n, max(entrySize, 1), size(r))
	}
}

// Make is make([]T, n) for a list that is read from r.
func Make[T any, N ~uint32 | ~uint64 | ~int](r io.Reader, n N) []T {
	if n < 0 {
		Fail("a list of %d entries", n)
	}
	var t T
	Check(r, uint64(n), binary.Size(t)) // -1 for types that are not of a fixed size
	return make([]T, n)
}

// Recover, deferred, turns a failed [Check] or [Make] and any index past the end of a list
// into the error of the function.
func Recover(err *error) {
	switch e := recover().(type) {
	case nil:
	case *Error:
		*err = e
	case runtime.Error:
		*err = &Error{e.Error()}
	default:
		panic(e)
	}
}
