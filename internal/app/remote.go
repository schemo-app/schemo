package app

import (
	"context"

	"schemo/internal/cloud"
)

// inviteSender adapts Members for the create form, which needs per-address results rather than the
// whole team.
type inviteSender struct{ members *cloud.Members }

func (s inviteSender) Invite(ctx context.Context, workspaceID, email, roleID string) error {
	_, err := s.members.Invite(ctx, workspaceID, email, roleID)
	return err
}
