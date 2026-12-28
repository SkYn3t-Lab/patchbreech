//go:build !windows

package services

// endRunning has nothing to do: elsewhere a file that is being run can be
// removed.
func endRunning(string) {}
