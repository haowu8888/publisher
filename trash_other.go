//go:build !windows

package main

import "os"

// trash removes the file or folder at p; only Windows has a Recycle Bin
// to move it to.
func trash(p string) error { return os.RemoveAll(p) }
