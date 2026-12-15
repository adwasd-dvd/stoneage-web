package world

import (
	"context"
	"time"
)

// savePassage orders a player's fare or ring use behind earlier character saves.
// The unbuffered handoff lets the world cancel while the writer is still busy.
// Once the writer takes the job, only its result can tell us whether to move
// the player and publish the deduction, even if the deadline passes meanwhile.
func (w *World) savePassage(save func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	start := make(chan struct{})
	done := make(chan error)
	select {
	case w.saves <- func() {
		select {
		case <-start:
			if err := ctx.Err(); err != nil {
				done <- err
				return
			}
			done <- save(ctx)
		case <-ctx.Done():
		}
	}:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case start <- struct{}{}:
		return <-done
	case <-ctx.Done():
		return ctx.Err()
	}
}
