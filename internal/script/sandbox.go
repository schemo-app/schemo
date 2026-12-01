package script

import (
	_ "embed"
	"fmt"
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
func (e *Engine) Run(in domain.ScriptInput) (run domain.ScriptRun) {
	started := time.Now()
	run = domain.ScriptRun{
		Scope: in.Scope,
		OK:    true,
		Logs:  []domain.ScriptLog{},
		Tests: []domain.TestResult{},
	}
	defer func() { run.DurationUs = time.Since(started).Microseconds() }()

	vm := goja.New()
	state := &runState{vm: vm, in: in, run: &run}
	if err := state.bridge(); err != nil {
		run.OK, run.Error = false, err.Error()
		return run
	}

	stop := limitScript(vm, e.within)
	defer stop()

	program, err := goja.Compile(scriptName(in.Scope), in.Source, false)
	if err != nil {
		run.OK, run.Error = false, err.Error()
		return run
	}
	if _, err := vm.RunProgram(program); err != nil {
		run.OK, run.Error = false, state.failure(err)
	}

	state.readBack(in.Request)
	state.closeReport()
	return run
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
