// Package fsx reads files that another program is still writing, without getting in its way.
package fsx

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
)

// ReadLines calls fn for every COMPLETE line (one ended by '\n') of f from offset on, with the
// line ending removed, and returns the offset just after the last newline it consumed. A last
// line without a newline is not consumed: its writer may not have finished it, and the next
// call (from the returned offset) will see it whole. Lines longer than maxLine are skipped
// (counted in skipped) but consumed. The slice given to fn is only valid during the call.
//
// bufio.Scanner is deliberately not used: Claude Code transcripts have lines of several MB.
func ReadLines(f *os.File, offset int64, maxLine int, fn func(line []byte)) (next int64, skipped int, err error) {
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return offset, 0, err
	}
	br := bufio.NewReaderSize(f, 1<<20)
	next = offset
	var acc []byte
	var pending int64 // bytes of the line being read, wherever they went
	over := false
	for {
		chunk, rerr := br.ReadSlice('\n')
		switch {
		case rerr == nil:
			total := pending + int64(len(chunk))
			next += total
			if over || total-1 > int64(maxLine) {
				skipped++
			} else {
				line := chunk
				if len(acc) > 0 {
					acc = append(acc, chunk...)
					line = acc
				}
				line = bytes.TrimRight(line, "\r\n")
				fn(line)
			}
			acc, pending, over = acc[:0], 0, false
		case errors.Is(rerr, bufio.ErrBufferFull):
			pending += int64(len(chunk))
			if over || pending > int64(maxLine) {
				over, acc = true, acc[:0]
				continue
			}
			acc = append(acc, chunk...)
		case errors.Is(rerr, io.EOF):
			return next, skipped, nil // what is left is an unfinished line: leave it for later
		default:
			return next, skipped, rerr
		}
	}
}
