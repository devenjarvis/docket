//go:build !unix

package index

import "os/exec"

// group leaves the tool as it is: a timeout kills the tool itself, and
// WaitDelay bounds the wait on anything it started.
func group(*exec.Cmd) {}
