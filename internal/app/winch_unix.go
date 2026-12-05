//go:build unix

package app

import (
	"os"
	"os/signal"
	"syscall"
)

// watchResize redraws when the pane's pty is resized. TSP's resize event carries the width only, so a pane
// made shorter or taller would otherwise keep the old row count until the next key or tick.
func watchResize(redraw func(), stop <-chan struct{}) {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGWINCH)
	go func() {
		defer signal.Stop(ch)
		for {
			select {
			case <-ch:
				redraw()
			case <-stop:
				return
			}
		}
	}()
}
