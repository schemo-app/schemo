package script

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/dop251/goja"
)

// Script limits. The deadline is the only way to end a runaway loop; the others cap the report, since goja
// has no memory limit, and what a script may ask of the network.
const (
	maxScriptDuration = 5 * time.Second
	maxLogLines       = 200
	maxLogLineRunes   = 4000
	maxTests          = 200
	maxCalls          = 50
	maxCallsDuration  = 60 * time.Second
)

// clock interrupts a script past its deadline (uncatchable from inside). Waiting for an answer from the
// network is not the script's own time and stops it.
type clock struct {
	mu      sync.Mutex
	timer   *time.Timer
	left    time.Duration
	started time.Time
}

func startClock(vm *goja.Runtime, within time.Duration) *clock {
	return &clock{
		timer: time.AfterFunc(within, func() { vm.Interrupt(tooLong(within)) }), left: within, started: time.Now(),
	}
}

func (c *clock) pause() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.timer.Stop() {
		c.left -= time.Since(c.started)
	}
}

func (c *clock) resume() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.started = time.Now()
	c.timer.Reset(max(c.left, 0))
}

func (c *clock) stop() { c.timer.Stop() }

// stopWith interrupts a script whose request was cancelled, and returns the call that lets go of it.
func stopWith(ctx context.Context, vm *goja.Runtime) func() bool {
	return context.AfterFunc(ctx, func() { vm.Interrupt("the request was cancelled") })
}

// tooLong is what a script that ran out of time is told, and what its report says. One wording for
// both, because the script cannot see one and the reader the other.
func tooLong(within time.Duration) string {
	return fmt.Sprintf("the script ran for longer than %g s", within.Seconds())
}
