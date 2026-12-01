//go:build !unix

package main

import "context"

// watchResize does nothing where there is no resize signal: the picture keeps
// the size the terminal had at the start.
func watchResize(context.Context, func()) {}
