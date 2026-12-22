package script

import (
	"context"
	_ "embed"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"

	"schemo/internal/domain"
)

// The prelude is embedded so it cannot go missing.
//
//go:embed prelude.js
var preludeSource string

// The two halves of a script's name in a stack trace: what failed should say at which moment of the
// request it was running, because the same mistake reads very differently in each.
const (
	preName  = "pre-request.js"
	postName = "post-response.js"
)

// Engine runs scripts. It keeps nothing between runs: goja is not thread-safe, so every run gets a
// runtime of its own, and a collection's fifty requests do not share one.
type Engine struct {
	// within is how long a script may run. It is a field and not a constant so that a test can watch
	// the limit work without waiting five seconds for it.
	within time.Duration
}

func NewEngine() *Engine {
	return &Engine{within: maxScriptDuration}
}

// Run executes one script. A throw or a timeout is also a report, so the tab draws the same shape.
func (e *Engine) Run(ctx context.Context, in domain.ScriptInput) (run domain.ScriptRun) {
	started := time.Now()
	run = domain.ScriptRun{
		Scope: in.Scope,
		OK:    true,
		Logs:  []domain.ScriptLog{},
		Tests: []domain.TestResult{},
	}
	defer func() { run.DurationUs = time.Since(started).Microseconds() }()

	vm := goja.New()
	state := &runState{ctx: ctx, vm: vm, in: in, run: &run, callsLeft: maxCallsDuration, waiting: map[int]time.Time{}}
	vm.SetPromiseRejectionTracker(state.rejected)
	if err := state.bridge(); err != nil {
		run.OK, run.Error = false, err.Error()
		return run
	}

	state.clock = startClock(vm, e.within)
	defer state.clock.stop()
	defer stopWith(ctx, vm)()

	program, err := compile(scriptName(in.Scope), in.Source)
	if err != nil {
		run.OK, run.Error = false, err.Error()
		return run
	}
	_, err = vm.RunProgram(program)
	if err == nil {
		err = state.settle()
	}
	if err != nil {
		run.OK, run.Error = false, state.failure(err)
	} else if len(state.rejections) > 0 {
		run.OK, run.Error = false, state.rejections[0].Result().String()
	}

	state.readBack(in.Request)
	state.closeReport()
	return run
}

// compile reads a script. One that awaits outside a function is read as the body of an async one, on the same
// lines, so that a failure still names the line it is on.
func compile(name, source string) (*goja.Program, error) {
	program, err := goja.Compile(name, source, false)
	if err != nil && strings.Contains(source, "await") {
		if waiting, wrappedErr := goja.Compile(name, "(async () => {"+source+"\n})()", false); wrappedErr == nil {
			return waiting, nil
		}
	}
	return program, err
}

// scriptName is what a stack trace calls the script.
func scriptName(scope domain.ScriptScope) string {
	if scope == domain.ScriptPost {
		return postName
	}
	return preName
}

// The prelude is compiled once: it is the same file for every run, and a collection of fifty
// requests would otherwise parse it fifty times. A Program stays safe to run in many runtimes.
var compilePrelude = sync.OnceValues(func() (*goja.Program, error) {
	return goja.Compile("prelude.js", preludeSource, false)
})

func preludeProgram() (*goja.Program, error) {
	prelude, err := compilePrelude()
	if err != nil {
		return nil, fmt.Errorf("the sandbox does not compile: %w", err)
	}
	return prelude, nil
}
