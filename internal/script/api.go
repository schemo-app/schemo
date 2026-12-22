package script

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"

	"schemo/internal/domain"
)

// runState is one script's run. The prelude builds `pm` on the bridge and deletes it, so this is the
// only way in or out of the sandbox.
type runState struct {
	ctx   context.Context
	vm    *goja.Runtime
	in    domain.ScriptInput
	run   *domain.ScriptRun
	clock *clock

	// The requests the script asked for, how many there were and the time left for them.
	queue     []call
	calls     int
	callsLeft time.Duration

	// waiting are the checks whose promise has not settled, by their place in the report.
	waiting    map[int]time.Time
	rejections []*goja.Promise

	// Set when a cap was reached, so the report can say so at the end instead of showing a script that
	// looks like it printed exactly two hundred lines.
	logsCapped  bool
	testsCapped bool
}

// bridge installs the bridge and runs the prelude; a prelude failure is a bug here and returns as a
// failed run, not a crash.
func (s *runState) bridge() error {
	program, err := preludeProgram()
	if err != nil {
		return err
	}

	object := s.vm.NewObject()
	fields := map[string]any{
		"request": s.vm.ToValue(requestValue(s.in.Request)),
		"get":     s.get,
		"set":     s.set,
		"log":     s.log,
		"test":    s.test,
		"unset":   s.unset,
		"skip":    s.skip,
		"send":    s.send,
		"cookies": s.cookies,
		"fill":    s.fill,
		"digest":  s.digest,
		"decode":  s.decode,
		"encode":  s.encode,
		"info":    map[string]any{"scope": string(s.in.Scope), "name": s.in.Name, "id": s.in.NodeID},
	}
	if s.in.Response != nil {
		fields["response"] = s.vm.ToValue(responseValue(s.in.Response))
	}
	for name, value := range fields {
		if err := object.Set(name, value); err != nil {
			return fmt.Errorf("the sandbox does not compile: %w", err)
		}
	}
	if err := s.vm.Set("__bridge", object); err != nil {
		return fmt.Errorf("the sandbox does not compile: %w", err)
	}

	if _, err := s.vm.RunProgram(program); err != nil {
		return fmt.Errorf("the sandbox does not start: %w", err)
	}
	return nil
}

// get reads a variable: `variables` falls back to environment and globals, the others read one scope.
func (s *runState) get(call goja.FunctionCall) goja.Value {
	if s.in.Variables == nil {
		return goja.Undefined()
	}
	value, ok, err := s.in.Variables.Lookup(domain.VarScope(text(call.Argument(0))),
		text(call.Argument(1)))
	if err != nil {
		// A scope that cannot be read is thrown and not answered with nothing: a script that checks a
		// token has to be able to tell "there is none" from "it could not be read".
		panic(s.vm.NewGoError(err))
	}
	if ok {
		return s.vm.ToValue(value)
	}
	return goja.Undefined()
}

// set writes a variable. Where it lands is the caller's business: the run scope disappears with the
// run, an environment outlives it, and the sandbox does not know the difference.
func (s *runState) set(call goja.FunctionCall) goja.Value {
	if s.in.Variables == nil {
		panic(s.vm.NewTypeError("this script has no variables"))
	}
	if err := s.in.Variables.Set(domain.VarScope(text(call.Argument(0))), text(call.Argument(1)),
		text(call.Argument(2))); err != nil {
		// A variable that cannot be written — a read-only environment, a name that is not a name — is
		// the script's business to see, so it is thrown rather than logged.
		panic(s.vm.NewGoError(err))
	}
	return goja.Undefined()
}

func (s *runState) unset(call goja.FunctionCall) goja.Value {
	if s.in.Variables == nil {
		return goja.Undefined()
	}
	if err := s.in.Variables.Unset(domain.VarScope(text(call.Argument(0))), text(call.Argument(1))); err != nil {
		panic(s.vm.NewGoError(err))
	}
	return goja.Undefined()
}

func (s *runState) log(call goja.FunctionCall) goja.Value {
	level := text(call.Argument(0))
	if len(s.run.Logs) >= maxLogLines {
		s.logsCapped = true
		return goja.Undefined()
	}

	message := text(call.Argument(1))
	if runes := []rune(message); len(runes) > maxLogLineRunes {
		message = string(runes[:maxLogLineRunes]) + "…"
	}
	s.run.Logs = append(s.run.Logs, domain.ScriptLog{Level: level, Message: message})
	return goja.Undefined()
}

// test runs one named check. A check that throws is a failed check and not a failed script: the
// rest of the script runs on, which is what makes a script with five checks report all five.
func (s *runState) test(call goja.FunctionCall) goja.Value {
	check, ok := goja.AssertFunction(call.Argument(1))
	if !ok {
		panic(s.vm.NewTypeError("pm.test: the second argument must be a function"))
	}
	if len(s.run.Tests) >= maxTests {
		s.testsCapped = true
		return goja.Undefined()
	}

	result := domain.TestResult{Name: text(call.Argument(0)), Passed: true}
	started := time.Now()
	if returned, err := check(goja.Undefined()); err != nil {
		if _, stopped := err.(*goja.InterruptedError); stopped {
			// The time is up: that is not this check failing, it is the sandbox closing.
			panic(err)
		}
		result.Passed, result.Error = false, messageOf(err)
	} else if then, ok := thenOf(returned); ok {
		// It has passed when its promise says so; until then it is a check nobody finished.
		result.Passed = false
		result.Error = "the test waits for a promise that nothing settles"
		at := len(s.run.Tests)
		s.waiting[at] = started
		defer s.await(then, returned, at)
	}
	result.DurationUs = time.Since(started).Microseconds()
	s.run.Tests = append(s.run.Tests, result)
	return goja.Undefined()
}

// await finishes a check when its promise settles.
func (s *runState) await(then goja.Callable, promise goja.Value, at int) {
	finish := func(passed bool) func(goja.FunctionCall) goja.Value {
		return func(call goja.FunctionCall) goja.Value {
			started, waits := s.waiting[at]
			if !waits {
				return goja.Undefined()
			}
			delete(s.waiting, at)
			result := &s.run.Tests[at]
			result.Passed, result.Error = passed, ""
			if !passed {
				result.Error = messageIn(call.Argument(0))
			}
			result.DurationUs = time.Since(started).Microseconds()
			return goja.Undefined()
		}
	}
	if _, err := then(promise, s.vm.ToValue(finish(true)), s.vm.ToValue(finish(false))); err != nil {
		delete(s.waiting, at)
		s.run.Tests[at].Error = messageOf(err)
	}
}

// rejected keeps the promises that failed with nobody listening: each is an error of the script.
func (s *runState) rejected(promise *goja.Promise, operation goja.PromiseRejectionOperation) {
	if operation == goja.PromiseRejectionReject {
		s.rejections = append(s.rejections, promise)
		return
	}
	s.rejections = slices.DeleteFunc(s.rejections, func(one *goja.Promise) bool { return one == promise })
}

// skip is a pre-request script saying this request must not go out.
func (s *runState) skip(goja.FunctionCall) goja.Value {
	s.run.SkipRequest = true
	return goja.Undefined()
}

// readBack applies the script's edits; an untouched field reads undefined and is kept, unlike "".
func (s *runState) readBack(request *domain.ScriptRequest) {
	if request == nil {
		return
	}
	object := s.member("pm", "request")
	if object == nil {
		return
	}
	if value := object.Get("method"); isText(value) {
		request.Method = value.String()
	}
	if value := object.Get("url"); isText(value) {
		request.URL = value.String()
	}
	// Byte kinds were shown nothing; reading that back would empty an upload.
	if !request.BodyKind.IsBytes() {
		if value := object.Get("body"); isText(value) {
			request.Body = value.String()
		}
	}
	if value := object.Get("headers"); isText(value) {
		request.Headers = headerPairs(value)
	}
}

// messageOf is what a failed check says: the message it threw, without the stack it threw it from.
// The stack of a failed assertion leads into the prelude, which is not a line the reader wrote.
func messageOf(err error) string {
	exception, ok := errors.AsType[*goja.Exception](err)
	if !ok {
		return err.Error()
	}
	return messageIn(exception.Value())
}

func messageIn(value goja.Value) string {
	if object, ok := value.(*goja.Object); ok {
		if message := object.Get("message"); isText(message) {
			return message.String()
		}
	}
	return value.String()
}

// failure is the thrown message with its location, or the timeout, which is not the script's mistake.
func (s *runState) failure(err error) string {
	if interrupted, ok := errors.AsType[*goja.InterruptedError](err); ok {
		return fmt.Sprint(interrupted.Value())
	}
	return err.Error()
}

// closeReport says what the caps hid. Without it a report that stops at the two-hundredth line
// reads as a script that printed two hundred lines.
func (s *runState) closeReport() {
	if s.logsCapped {
		s.run.Logs = append(s.run.Logs, domain.ScriptLog{
			Level: "warn", Message: fmt.Sprintf("log truncated: the first %d lines were kept", maxLogLines),
		})
	}
	if s.testsCapped {
		s.run.Logs = append(s.run.Logs, domain.ScriptLog{
			Level: "warn", Message: fmt.Sprintf("tests truncated: the first %d were kept", maxTests),
		})
	}
}

// member walks a path through the globals (`pm`, then `request`) and answers nothing when the
// script replaced one of them with a non-object. The report then keeps the request as it was.
func (s *runState) member(names ...string) *goja.Object {
	var value goja.Value = s.vm.GlobalObject()
	for _, name := range names {
		object, ok := value.(*goja.Object)
		if !ok {
			return nil
		}
		value = object.Get(name)
	}
	if object, ok := value.(*goja.Object); ok {
		return object
	}
	return nil
}

// scriptBody is the body a script sees: text kinds as text, byte kinds as nothing, since bytes in a
// JavaScript string come back corrupted.
func scriptBody(request *domain.ScriptRequest) string {
	if request.BodyKind.IsBytes() {
		return ""
	}
	return request.Body
}

// requestValue is the request as a script sees it: plain fields it may assign to. A header's name
// is `key` because that is what Postman calls it, so scripts written there port over.
func requestValue(request *domain.ScriptRequest) map[string]any {
	value := map[string]any{"method": "", "url": "", "body": "", "headers": []any{}}
	if request == nil {
		return value
	}
	value["method"], value["url"], value["body"] = request.Method, request.URL, scriptBody(request)
	value["headers"] = headerValues(request.Headers)
	return value
}

func headerValues(pairs []domain.HeaderPair) []any {
	out := make([]any, 0, len(pairs))
	for _, pair := range pairs {
		out = append(out, map[string]any{"key": pair.Name, "value": pair.Value})
	}
	return out
}

// responseValue is the answer as a script sees it. `responseTime` is in milliseconds, as Postman
// counts it, so a script asserting on a slow response need not know this app keeps microseconds.
func responseValue(response *domain.Response) map[string]any {
	return map[string]any{
		"code": response.Status,
		// The reason alone: net/http writes the code before it.
		"status":       strings.TrimPrefix(response.StatusText, strconv.Itoa(response.Status)+" "),
		"responseTime": response.DurationUs / 1000,
		"body":         response.Body,
		"headers":      headerValues(response.Headers),
	}
}

// headerPairs reads a header list a script left behind: either the list the prelude built (pairs
// inside `__items`) or a plain array, if the script replaced the whole thing.
func headerPairs(value goja.Value) []domain.HeaderPair {
	items := value
	if object, ok := value.(*goja.Object); ok {
		if inside := object.Get("__items"); isText(inside) {
			items = inside
		}
	}
	exported, ok := items.Export().([]any)
	if !ok {
		return nil
	}

	out := make([]domain.HeaderPair, 0, len(exported))
	for _, item := range exported {
		fields, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name := exportedString(fields["key"])
		if name == "" {
			name = exportedString(fields["name"])
		}
		if name == "" {
			continue
		}
		out = append(out, domain.HeaderPair{Name: name, Value: exportedString(fields["value"])})
	}
	return out
}

// text is a JS value as the string a Go call needs. An argument that was not given at all reads as
// empty, which is what a missing name means everywhere else in this API.
func text(value goja.Value) string {
	if !isText(value) {
		return ""
	}
	return value.String()
}

// A field the script never touched reads as undefined, which a request cannot be given.
func isText(value goja.Value) bool {
	return value != nil && !goja.IsUndefined(value) && !goja.IsNull(value)
}

func exportedString(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	return fmt.Sprint(value)
}

// thenOf is how a value that is a promise is waited for.
func thenOf(value goja.Value) (goja.Callable, bool) {
	object, ok := value.(*goja.Object)
	if !ok {
		return nil, false
	}
	return goja.AssertFunction(object.Get("then"))
}
