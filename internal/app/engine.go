package app

import (
	"context"

	"schemo/internal/domain"
	"schemo/internal/request"
)

// engineExecutor hands history's attempts to the engine with the jar; the engine leaves the jar
// alone while the settings say cookies are not sent.
type engineExecutor struct {
	engine *request.Engine
	jar    request.EngineJar
}

var _ request.Executor = engineExecutor{}

func (e engineExecutor) Execute(ctx context.Context, req request.Request) (*domain.Response, error) {
	req.Jar = e.jar
	return e.engine.Do(ctx, req), nil
}
