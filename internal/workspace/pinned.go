package workspace

import (
	"context"

	"schemo/internal/db"
)

// KeepEnvironment fixes the environment a context works in to the one active now, so that selecting another
// does not change what is already under way. A context that names one keeps it.
func KeepEnvironment(ctx context.Context, store *db.Store, workspace string) (context.Context, error) {
	if _, named := ctx.Value(usedEnvironment{}).(string); named {
		return ctx, nil
	}
	state, err := store.EnvState(ctx, workspace)
	if err != nil {
		return ctx, err
	}
	return UsingEnvironment(ctx, state.ActiveID), nil
}
