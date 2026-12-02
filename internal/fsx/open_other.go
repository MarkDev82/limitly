//go:build !windows

package fsx

import "os"

// Open opens a file for reading. Other systems let a file be deleted while it is open.
func Open(path string) (*os.File, error) { return os.Open(path) }
