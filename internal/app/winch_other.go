//go:build !unix

package app

// watchResize is a no-op where the pty has no resize signal; the height is re-read on every render.
func watchResize(func(), <-chan struct{}) {}
