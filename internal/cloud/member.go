package cloud

import (
	"context"
	"schemo/internal/db"
	"schemo/internal/domain"

	invitev1 "github.com/schemo-app/proto/go/invite/v1"
	rolev1 "github.com/schemo-app/proto/go/role/v1"
	workspacev1 "github.com/schemo-app/proto/go/workspace/v1"
	"google.golang.org/grpc"
)

// Members is the team of a workspace as the window sees it. Every call returns the whole team again,
// and a workspace with no account answers as a workspace with no team rather than as a failure.
type Members struct {
	store  *db.Store
	server MemberServer
	caller domain.Principal
}

func NewMembers(store *db.Store, server MemberServer, caller domain.Principal) *Members {
	return &Members{store: store, server: server, caller: caller}
}

// Team is the team of one workspace. A workspace that is not in the account answers as a workspace with no team
// rather than as a failure: it has never been anywhere and nobody can be in it.
func (s *Members) Team(ctx context.Context, workspaceID string) (Team, error) {
	workspace, err := s.store.Workspace(ctx, workspaceID)
	if err != nil {
		return Team{}, err
	}
	if workspace.RemoteID == "" {
		return Team{WorkspaceID: workspace.ID, Personal: workspace.Kind == domain.WorkspacePersonal}, nil
	}

	caller, err := s.caller.Caller(ctx)
	if err != nil {
		return Team{}, err
	}
	return s.of(ctx, caller, workspace)
}

// Roles lists the roles of the caller's organisation, for a form that picks them before the
// workspace exists.
func (s *Members) Roles(ctx context.Context) ([]domain.Role, error) {
	caller, err := s.caller.Caller(ctx)
	if err != nil {
		return nil, err
	}
	account, err := s.server.Workspaces(ctx, caller)
	if err != nil {
		return nil, err
	}
	if account.OwnOrgID == "" {
		// Normal right after sign-in: the organisation appears with the next round.
		return nil, domain.Refuse(domain.CodeWorkspaceMissing, domain.ErrNotFound, nil)
	}
	return s.server.Roles(ctx, caller, account.OwnOrgID, domain.ScopeWorkspace)
}

// Invite makes an invitation link with a role; an empty address makes a link to share by hand.
func (s *Members) Invite(ctx context.Context, workspaceID, email, roleID string) (Team, error) {
	held, err := s.linked(ctx, workspaceID)
	if err != nil {
		return Team{}, err
	}
	asked := domain.Invitation{Email: email, RoleID: roleID}
	if _, err := s.server.Invite(ctx, held.caller, held.remote.OrgID, held.local.RemoteID, asked); err != nil {
		return Team{}, err
	}
	return s.of(ctx, held.caller, held.local)
}

// Revoke takes a link back before anybody has used it.
func (s *Members) Revoke(ctx context.Context, workspaceID, inviteID string) (Team, error) {
	held, err := s.linked(ctx, workspaceID)
	if err != nil {
		return Team{}, err
	}
	if _, err := s.server.RevokeInvite(ctx, held.caller, held.remote.OrgID, inviteID); err != nil {
		return Team{}, err
	}
	return s.of(ctx, held.caller, held.local)
}

// SetRole gives somebody another role here. Their place in the organisation is untouched: the two
// are separate, and a workspace's owner is not an org's.
func (s *Members) SetRole(
	ctx context.Context,
	workspaceID, userID, roleID string,
) (Team, error) {
	held, err := s.linked(ctx, workspaceID)
	if err != nil {
		return Team{}, err
	}
	if _, err := s.server.ChangeRole(ctx, held.caller, held.local.RemoteID, userID, roleID); err != nil {
		return Team{}, err
	}
	return s.of(ctx, held.caller, held.local)
}

// Remove takes somebody out of the workspace. They stay in the organisation, and their devices stop
// syncing it — a refusal rather than a reset: there is nothing left for them to start over.
func (s *Members) Remove(ctx context.Context, workspaceID, userID string) (Team, error) {
	held, err := s.linked(ctx, workspaceID)
	if err != nil {
		return Team{}, err
	}
	if err := s.server.RemoveMember(ctx, held.caller, held.local.RemoteID, userID); err != nil {
		return Team{}, err
	}
	return s.of(ctx, held.caller, held.local)
}

// of reads a workspace's members, invitations and roles together; invitations are filtered to this workspace.
func (s *Members) of(
	ctx context.Context,
	caller domain.Caller,
	local domain.Workspace,
) (Team, error) {
	accountID := local.RemoteID
	held, err := s.workspace(ctx, caller, accountID)
	if err != nil {
		return Team{}, err
	}

	people, err := s.server.Members(ctx, caller, accountID)
	if err != nil {
		return Team{}, err
	}
	// The server does not mark "you", so the reader's row is found here and not offered for removal.
	mine, err := s.caller.Me(ctx)
	if err != nil {
		return Team{}, err
	}
	for at := range people {
		people[at].Self = people[at].UserID == mine.UserID
	}

	waiting, err := s.pendingInvites(ctx, caller, held, accountID)
	if err != nil {
		return Team{}, err
	}
	roles, err := s.workspaceRoles(ctx, caller, held)
	if err != nil {
		return Team{}, err
	}
	return Team{
		WorkspaceID: local.ID,
		AccountID:   accountID,
		Personal:    held.Kind == domain.WorkspacePersonal,
		Members:     people,
		Invites:     waiting,
		Roles:       roles,
	}, nil
}

// pendingInvites are the invitations to this workspace still waiting for an answer; someone who may
// not invite sees none.
func (s *Members) pendingInvites(
	ctx context.Context,
	caller domain.Caller,
	held domain.RemoteWorkspace,
	accountID string,
) ([]domain.Invite, error) {
	if !held.Access.Invite {
		return []domain.Invite{}, nil
	}
	made, err := s.server.Invites(ctx, caller, held.OrgID)
	if err != nil {
		return nil, err
	}
	waiting := make([]domain.Invite, 0, len(made))
	for _, one := range made {
		if one.WorkspaceID == accountID && one.Status == "pending" {
			waiting = append(waiting, one)
		}
	}
	return waiting, nil
}

// workspaceRoles are the roles a member can be given. Role menus need organization permissions
// beyond workspace membership, so a refusal of those is no roles rather than an error.
func (s *Members) workspaceRoles(
	ctx context.Context,
	caller domain.Caller,
	held domain.RemoteWorkspace,
) ([]domain.Role, error) {
	if !held.Access.ManageMembers {
		return nil, nil
	}
	roles, err := s.server.Roles(ctx, caller, held.OrgID, domain.ScopeWorkspace)
	if err == nil {
		return roles, nil
	}
	switch domain.CodeOf(err) {
	case domain.CodeNotAllowed, domain.CodeWorkspaceMissing, domain.CodeNotFound:
		return nil, nil
	}
	return nil, err
}

// workspace reads the workspace from the account, which owns its organisation and kind.
func (s *Members) workspace(
	ctx context.Context,
	caller domain.Caller,
	accountID string,
) (domain.RemoteWorkspace, error) {
	account, err := s.server.Workspaces(ctx, caller)
	if err != nil {
		return domain.RemoteWorkspace{}, err
	}
	for _, one := range account.Workspaces {
		if one.ID == accountID {
			return one, nil
		}
	}
	// Removed or deleted in the panel; the next round marks the workspace itself.
	return domain.RemoteWorkspace{}, domain.Refuse(domain.CodeWorkspaceMissing, domain.ErrNotFound, nil)
}

// linkedWorkspace is a workspace here, its row in the account and who is asking.
type linkedWorkspace struct {
	local  domain.Workspace
	remote domain.RemoteWorkspace
	caller domain.Caller
}

// linked resolves a workspace's account row and the caller. An unlinked workspace has no team, which
// the window is told.
func (s *Members) linked(ctx context.Context, workspaceID string) (linkedWorkspace, error) {
	local, err := s.store.Workspace(ctx, workspaceID)
	if err != nil {
		return linkedWorkspace{}, err
	}
	if local.RemoteID == "" {
		return linkedWorkspace{}, domain.Refuse(domain.CodeWorkspaceMissing, domain.ErrNotFound, nil)
	}
	caller, err := s.caller.Caller(ctx)
	if err != nil {
		return linkedWorkspace{}, err
	}
	remote, err := s.workspace(ctx, caller, local.RemoteID)
	if err != nil {
		return linkedWorkspace{}, err
	}
	return linkedWorkspace{local: local, remote: remote, caller: caller}, nil
}

// Team is a workspace's members and invitations; every change returns it whole from the server.
type Team struct {
	// WorkspaceID is the workspace here, which is what the window asked with.
	WorkspaceID string `json:"workspaceId"`
	// AccountID is the workspace's id in the account, empty for a workspace that has never been linked.
	AccountID string `json:"accountId,omitempty"`
	// Personal says the workspace is somebody's own: nobody may be put in it, and there is nothing for
	// the window to offer — the server refuses every put, and the window says why.
	Personal bool `json:"personal"`
	// Members are the people in it, the one reading marked among them.
	Members []domain.Member `json:"members"`
	// Invites are the links that have not been used up or taken back, for this workspace only.
	Invites []domain.Invite `json:"invites"`
	// Roles are the roles that may be handed out here: the workspace ones of the organisation the
	// workspace stands in.
	Roles []domain.Role `json:"roles"`
}

// MemberServer is the account's member API. Every method takes the caller, since the token refreshes
// behind the account.
type MemberServer interface {
	// Workspaces is the workspaces of the account. It is how the organisation a workspace stands in is read: an
	// invitation is made in it, and the roles that may be handed out are its own.
	Workspaces(ctx context.Context, caller domain.Caller) (domain.AccountWorkspaces, error)

	Members(ctx context.Context, caller domain.Caller, workspaceID string) ([]domain.Member, error)
	ChangeRole(
		ctx context.Context,
		caller domain.Caller,
		workspaceID, userID, roleID string,
	) (domain.Member, error)
	RemoveMember(ctx context.Context, caller domain.Caller, workspaceID, userID string) error

	// Invites is the invitations an organisation has made; the ones for one workspace are those that
	// name it. Invite makes one, and the letter goes out inside the call.
	Invites(ctx context.Context, caller domain.Caller, orgID string) ([]domain.Invite, error)
	Invite(
		ctx context.Context,
		caller domain.Caller,
		orgID, workspaceID string,
		asked domain.Invitation,
	) (domain.Invite, error)
	RevokeInvite(
		ctx context.Context, caller domain.Caller, orgID, inviteID string,
	) (domain.Invite, error)

	// Roles is the roles of an organisation in one scope: what may be handed to somebody in a workspace.
	Roles(ctx context.Context, caller domain.Caller, orgID, scope string) ([]domain.Role, error)
}

// Members is the people in a workspace.
func (c *Client) Members(
	ctx context.Context,
	caller domain.Caller,
	workspaceID string,
) ([]domain.Member, error) {
	held, err := callServer(c, ctx, caller,
		func(ctx context.Context, conn *grpc.ClientConn) ([]*workspacev1.WorkspaceMember, error) {
			client := workspacev1.NewWorkspaceMembershipServiceClient(conn)
			return allPages(func(token string) ([]*workspacev1.WorkspaceMember, string, error) {
				page, err := client.ListMembers(ctx, workspacev1.ListMembersRequest_builder{WorkspaceId: workspaceID, PageToken: token}.Build())
				return page.GetMembers(), page.GetNextPageToken(), err
			})
		})
	if err != nil {
		return nil, err
	}

	out := make([]domain.Member, 0, len(held))
	for _, one := range held {
		out = append(out, memberOf(one))
	}
	return out, nil
}

// ChangeRole moves somebody to another role in a workspace only: their place in the organisation is
// untouched, because the two are separate and a workspace's owner is not an org's.
func (c *Client) ChangeRole(
	ctx context.Context,
	caller domain.Caller,
	workspaceID, userID, roleID string,
) (domain.Member, error) {
	answer, err := callServer(c, ctx, caller,
		func(ctx context.Context, conn *grpc.ClientConn) (
			*workspacev1.ChangeMemberRoleResponse, error,
		) {
			return workspacev1.NewWorkspaceMembershipServiceClient(conn).ChangeMemberRole(ctx,
				workspacev1.ChangeMemberRoleRequest_builder{
					WorkspaceId:  workspaceID,
					TargetUserId: userID,
					RoleId:       roleID,
				}.Build())
		})
	if err != nil {
		return domain.Member{}, err
	}
	return memberOf(answer.GetMember()), nil
}

// RemoveMember takes somebody out of a workspace. They stay in the organisation, and their devices stop
// syncing the workspace because they are no longer in it.
func (c *Client) RemoveMember(
	ctx context.Context,
	caller domain.Caller,
	workspaceID, userID string,
) error {
	_, err := callServer(c, ctx, caller,
		func(ctx context.Context, conn *grpc.ClientConn) (
			*workspacev1.RemoveMemberResponse, error,
		) {
			return workspacev1.NewWorkspaceMembershipServiceClient(conn).RemoveMember(ctx,
				workspacev1.RemoveMemberRequest_builder{
					WorkspaceId:  workspaceID,
					TargetUserId: userID,
				}.Build())
		})
	return err
}

// Leave takes the caller out of a workspace. Whether they are its last manager is the server's rule.
func (c *Client) Leave(ctx context.Context, caller domain.Caller, workspaceID string) error {
	_, err := callServer(c, ctx, caller,
		func(ctx context.Context, conn *grpc.ClientConn) (
			*workspacev1.LeaveResponse, error,
		) {
			return workspacev1.NewWorkspaceMembershipServiceClient(conn).Leave(ctx,
				workspacev1.LeaveRequest_builder{
					WorkspaceId: workspaceID,
				}.Build())
		})
	return err
}

// Roles lists an organisation's roles in one scope; the app asks for workspace roles to hand out.
func (c *Client) Roles(
	ctx context.Context,
	caller domain.Caller,
	orgID, scope string,
) ([]domain.Role, error) {
	answer, err := callServer(c, ctx, caller,
		func(ctx context.Context, conn *grpc.ClientConn) (*rolev1.ListRolesResponse, error) {
			return rolev1.NewRoleServiceClient(conn).ListRoles(ctx,
				rolev1.ListRolesRequest_builder{OrgId: orgID, Scope: roleScopeOut(scope)}.Build())
		})
	if err != nil {
		return nil, err
	}

	out := make([]domain.Role, 0, len(answer.GetRoles()))
	for _, one := range answer.GetRoles() {
		out = append(out, domain.Role{
			ID:          one.GetId(),
			Name:        one.GetName(),
			Description: one.GetDescription(),
			BuiltIn:     one.GetIsBuiltIn(),
		})
	}
	return out, nil
}

// Invites lists an organisation's invitations; the server answers per organisation.
func (c *Client) Invites(
	ctx context.Context,
	caller domain.Caller,
	orgID string,
) ([]domain.Invite, error) {
	held, err := callServer(c, ctx, caller,
		func(ctx context.Context, conn *grpc.ClientConn) ([]*invitev1.Invite, error) {
			client := invitev1.NewInviteServiceClient(conn)
			return allPages(func(token string) ([]*invitev1.Invite, string, error) {
				page, err := client.ListInvites(ctx, invitev1.ListInvitesRequest_builder{OrgId: orgID, PageToken: token}.Build())
				return page.GetInvites(), page.GetNextPageToken(), err
			})
		})
	if err != nil {
		return nil, err
	}

	out := make([]domain.Invite, 0, len(held))
	for _, one := range held {
		out = append(out, inviteOf(one))
	}
	return out, nil
}

// Invite makes a link; the email goes out within the call, so a failed letter is not reported here.
func (c *Client) Invite(
	ctx context.Context,
	caller domain.Caller,
	orgID, workspaceID string,
	asked domain.Invitation,
) (domain.Invite, error) {
	answer, err := callServer(c, ctx, caller,
		func(ctx context.Context, conn *grpc.ClientConn) (*invitev1.CreateInviteResponse, error) {
			return invitev1.NewInviteServiceClient(conn).CreateInvite(ctx,
				invitev1.CreateInviteRequest_builder{
					OrgId:          orgID,
					WorkspaceId:    workspaceID,
					RoleId:         asked.RoleID,
					InviteeEmail:   asked.Email,
					ExpiresInHours: asked.ExpiresHours,
				}.Build())
		})
	if err != nil {
		return domain.Invite{}, err
	}
	return inviteOf(answer.GetInvite()), nil
}

// RevokeInvite kills a link that has not been used up.
func (c *Client) RevokeInvite(
	ctx context.Context,
	caller domain.Caller,
	orgID, inviteID string,
) (domain.Invite, error) {
	answer, err := callServer(c, ctx, caller,
		func(ctx context.Context, conn *grpc.ClientConn) (*invitev1.RevokeInviteResponse, error) {
			return invitev1.NewInviteServiceClient(conn).RevokeInvite(ctx,
				invitev1.RevokeInviteRequest_builder{OrgId: orgID, InviteId: inviteID}.Build())
		})
	if err != nil {
		return domain.Invite{}, err
	}
	return inviteOf(answer.GetInvite()), nil
}

func memberOf(one *workspacev1.WorkspaceMember) domain.Member {
	member := one.GetMember()
	person := member.GetPerson()
	return domain.Member{UserID: person.GetUserId(), Email: person.GetEmail(), Name: person.GetName(), RoleID: member.GetRole().GetId(), RoleName: member.GetRole().GetName(), Gone: person.GetDeleted()}
}

func inviteOf(one *invitev1.Invite) domain.Invite {
	return domain.Invite{
		ID:          one.GetId(),
		WorkspaceID: one.GetWorkspaceId(),
		Email:       one.GetEmail(),
		RoleID:      one.GetRole().GetId(),
		RoleName:    one.GetRole().GetName(),
		Status:      inviteStatusIn(one.GetStatus()),
		MaxUses:     one.GetMaxUses(),
		UsedCount:   one.GetUsedCount(),
		CreatedAt:   millis(one.GetCreatedAt()),
		ExpiresAt:   millis(one.GetExpiresAt()),
	}
}

func roleScopeOut(scope string) rolev1.RoleScope {
	if scope == "org" {
		return rolev1.RoleScope_ROLE_SCOPE_ORG
	}
	return rolev1.RoleScope_ROLE_SCOPE_WORKSPACE
}

func inviteStatusIn(status invitev1.InviteStatus) string {
	switch status {
	case invitev1.InviteStatus_INVITE_STATUS_PENDING:
		return "pending"
	case invitev1.InviteStatus_INVITE_STATUS_EXPIRED:
		return "expired"
	case invitev1.InviteStatus_INVITE_STATUS_EXHAUSTED:
		return "exhausted"
	case invitev1.InviteStatus_INVITE_STATUS_REVOKED:
		return "revoked"
	default:
		return ""
	}
}
