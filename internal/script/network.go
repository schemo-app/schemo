package script

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/dop251/goja"

	"schemo/internal/domain"
)

// call is a request a script asked for, waiting for the code that asked to finish.
type call struct {
	request domain.ScriptCall
	answer  goja.Callable
}

// send queues a request. Its answer comes after the code that asked, as it does where scripts really wait.
func (s *runState) send(args goja.FunctionCall) goja.Value {
	if s.in.Tools.Send == nil {
		panic(s.vm.NewTypeError("pm.sendRequest is not available here"))
	}
	answer, ok := goja.AssertFunction(args.Argument(1))
	if !ok {
		panic(s.vm.NewTypeError("pm.sendRequest: the second argument must be a function"))
	}
	if s.calls++; s.calls > maxCalls {
		panic(s.vm.NewGoError(fmt.Errorf("pm.sendRequest: a script may send %d requests", maxCalls)))
	}
	var request domain.ScriptCall
	if err := json.Unmarshal([]byte(text(args.Argument(0))), &request); err != nil {
		panic(s.vm.NewGoError(err))
	}
	s.queue = append(s.queue, call{request: request, answer: answer})
	return goja.Undefined()
}

// settle sends what the script queued, and what the answers queue in turn.
func (s *runState) settle() error {
	for len(s.queue) > 0 {
		next := s.queue[0]
		s.queue = s.queue[1:]
		response, err := s.exchange(next.request)
		if s.ctx.Err() != nil {
			return s.ctx.Err()
		}
		answer, reason := goja.Undefined(), goja.Null()
		if err != nil {
			reason = s.vm.ToValue(err.Error())
		} else {
			answer = s.vm.ToValue(responseValue(response))
		}
		if _, err := next.answer(goja.Undefined(), reason, answer); err != nil {
			return err
		}
	}
	return nil
}

func (s *runState) exchange(request domain.ScriptCall) (*domain.Response, error) {
	s.clock.pause()
	defer s.clock.resume()
	started := time.Now()
	ctx, cancel := context.WithTimeout(s.ctx, s.callsLeft)
	defer cancel()
	response, err := s.in.Tools.Send(ctx, request)
	s.callsLeft -= time.Since(started)
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return nil, fmt.Errorf("the requests of the script took longer than %g s", maxCallsDuration.Seconds())
	case err != nil:
		return nil, err
	case response.Error != "":
		return nil, errors.New(response.Error)
	}
	return response, nil
}

// cookies are the ones the jar holds for the request.
func (s *runState) cookies(goja.FunctionCall) goja.Value {
	if s.in.Tools.Cookies == nil {
		return s.vm.ToValue([]any{})
	}
	pairs, err := s.in.Tools.Cookies(s.ctx)
	if err != nil {
		panic(s.vm.NewGoError(err))
	}
	return s.vm.ToValue(headerValues(pairs))
}

// fill puts variables into a text.
func (s *runState) fill(call goja.FunctionCall) goja.Value {
	if s.in.Tools.Fill == nil {
		return call.Argument(0)
	}
	filled, err := s.in.Tools.Fill(s.ctx, text(call.Argument(0)))
	if err != nil {
		panic(s.vm.NewGoError(err))
	}
	return s.vm.ToValue(filled)
}
