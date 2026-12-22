package cloud

import (
	"cmp"
	"context"
	"errors"
	"log"
	"schemo/internal/domain"
	"slices"
	"strings"
)

func (s *Sync) round(ctx context.Context, only []string) error {
	return s.exclusive(ctx, func() error { return s.exchangeRound(ctx, only) })
}

// exchangeRound ends every round it begins, so the windows never keep showing a round that has stopped.
func (s *Sync) exchangeRound(ctx context.Context, only []string) error {
	paused, err := s.store.SyncPaused(ctx)
	if paused {
		s.watch(nil)
		return nil
	}
	s.beginRound()
	if err == nil {
		err = s.exchange(ctx, only)
	}
	// Being signed out ends the round quietly, and is not a failure to show: it is already said, and a
	// round run just before a sign-in completes would otherwise leave "the server refused" on screen
	// next to an account that works. Every other failure goes to the loop to be retried with backoff.
	if _, quiet := errors.AsType[signedOut](err); quiet {
		s.finishRound(nil)
		return nil
	}
	s.finishRound(err)
	return err
}

// signedOut is a refusal of the session itself, which no retry would change.
type signedOut struct{ error }

func (e signedOut) Unwrap() error { return e.error }

func (s *Sync) exchange(ctx context.Context, only []string) error {
	ctx, who, err := s.signedInAs(ctx)
	if err != nil {
		if domain.CodeOf(err) == domain.CodeNotSignedIn {
			s.watch(nil)
			return signedOut{err}
		}
		return err
	}
	limits, err := s.serverLimits(ctx, who.Key)
	if err != nil {
		return err
	}

	var discoveryErr error
	if only == nil {
		discoveryErr = s.reconcile(ctx, who)
	}
	workspaces, err := s.workspacesOf(ctx, who)
	if err != nil {
		return err
	}

	var first error
	for _, workspace := range workspaces {
		if only != nil && !slices.Contains(only, workspace.ID) {
			continue
		}
		// A pause stops the round between two workspaces rather than after the last one.
		if paused, err := s.store.SyncPaused(ctx); err != nil || paused {
			return cmp.Or(first, err)
		}
		if err := s.exchangeWorkspace(ctx, workspace, limits); err != nil && first == nil {
			first = err
		}
	}
	if only == nil {
		// Read again for the cursors, which the exchange has moved.
		if workspaces, err = s.workspacesOf(ctx, who); err != nil {
			return err
		}
		s.watch(workspaces)
	}
	return cmp.Or(first, discoveryErr)
}

// workspacesOf is the workspaces linked to the account. Another account's stay for its next sign-in:
// this one's token has no business in them.
func (s *Sync) workspacesOf(ctx context.Context, who domain.Identity) ([]domain.SyncWorkspace, error) {
	workspaces, err := s.store.SyncWorkspaces(ctx)
	return slices.DeleteFunc(workspaces, func(workspace domain.SyncWorkspace) bool {
		return !workspace.Linked() || workspace.RemoteAccount != who.Key
	}), err
}

// signedInAs is who the round is for, and the context its calls are made with.
func (s *Sync) signedInAs(ctx context.Context) (context.Context, domain.Identity, error) {
	pinned, me, err := s.session.Session(ctx)
	if err != nil {
		return ctx, domain.Identity{}, err
	}
	if strings.TrimSpace(me.Email) == "" || me.UserID == "" {
		return ctx, domain.Identity{}, notSignedIn()
	}
	return pinned, domain.Identity{
		Key:    domain.AccountKey(serverAddressOrDefault(me.Server), me.Email),
		UserID: me.UserID,
	}, nil
}

// exchangeWorkspace pushes and pulls one workspace; a read-only member only pulls, since pushes
// would be refused.
func (s *Sync) exchangeWorkspace(
	ctx context.Context,
	workspace domain.SyncWorkspace,
	limits domain.Limits,
) error {
	var pushErr, clearErr error
	if !workspace.ReadOnly {
		clearErr = s.clearHistory(ctx, workspace)
		pushErr = s.push(ctx, workspace, limits)
	}
	pullErr := s.pull(ctx, workspace)

	var historyErr error
	if pullErr == nil && clearErr == nil {
		historyErr = s.pullHistory(ctx, workspace)
	}
	if err := cmp.Or(pushErr, pullErr, clearErr, historyErr); err != nil {
		return err
	}
	return s.store.Synced(ctx, workspace.ID, s.now().UnixMilli())
}

func (s *Sync) serverLimits(ctx context.Context, account string) (domain.Limits, error) {
	if s.limitsOf == account && s.limits.MaxPushBytes > 0 {
		return s.limits, nil
	}
	limits, err := s.server.Limits(ctx)
	if err != nil {
		return domain.Limits{}, err
	}
	s.limits, s.limitsOf = limits, account
	return limits, nil
}

func isRefusal(err error) bool {
	switch domain.CodeOf(err) {
	case domain.CodeNotSignedIn, domain.CodeServerUnreachable, domain.CodeServerRefused,
		domain.CodeWorkspaceMissing, domain.CodeNotFound, domain.CodeNotAllowed:
		return true
	}
	return domain.AsFailure(err) != nil
}

// reconcile pairs local and remote workspaces and handles account switches. What it did before an
// error stays done.
func (s *Sync) reconcile(ctx context.Context, who domain.Identity) error {
	account, err := s.server.Workspaces(ctx)
	if err != nil {
		return err
	}
	remote, mine := account.Workspaces, who.Key

	if err := s.rebindIfRecreated(ctx, who); err != nil {
		return err
	}
	if err := s.releaseOtherAccounts(ctx, mine); err != nil {
		return err
	}
	workspaces, err := s.store.SyncWorkspaces(ctx)
	if err != nil {
		return err
	}
	if err := s.discardRemovedWorkspaces(ctx, workspaces, remote, mine); err != nil {
		return err
	}

	pairs := newPairing(workspaces, remote)
	if err := s.adoptKinds(ctx, pairs, mine); err != nil {
		return err
	}
	if err := s.pairPersonal(ctx, pairs, mine); err != nil {
		return err
	}
	if err := s.mirrorRemoteWorkspaces(ctx, pairs, mine); err != nil {
		return err
	}
	if err := s.store.SetContext(ctx, mine); err != nil {
		return err
	}
	// Everything here may be kept for another account and out of sight.
	if err := s.store.EnsureOne(ctx); err != nil {
		return err
	}
	refused, err := s.createWaiting(ctx, account.OwnOrgID, pairs, mine)
	return cmp.Or(err, refused)
}

// releaseOtherAccounts lets go of what an account this device was signed in to before has left in
// it. Nothing is let go of the account that is signed in now.
func (s *Sync) releaseOtherAccounts(ctx context.Context, mine string) error {
	before, err := s.store.Context(ctx)
	if err != nil || before == "" || before == mine {
		return err
	}
	return s.store.Release(ctx, before)
}

// pairing is what a round of reconcile knows of which local workspace stands for which one in the
// account, kept up to date as the round pairs them.
type pairing struct {
	workspaces []domain.SyncWorkspace
	remote     []domain.RemoteWorkspace
	// paired holds the account's workspaces that have a local one; linked, the local ones linked now.
	paired map[string]bool
	linked map[string]bool
}

func newPairing(workspaces []domain.SyncWorkspace, remote []domain.RemoteWorkspace) *pairing {
	p := &pairing{
		workspaces: workspaces,
		remote:     remote,
		paired:     make(map[string]bool, len(workspaces)),
		linked:     make(map[string]bool),
	}
	for _, workspace := range workspaces {
		if workspace.RemoteID != "" {
			p.paired[workspace.RemoteID] = true
		}
	}
	return p
}

// unpaired is the workspaces with nobody to be paired with: the local ones the account does not know
// yet and the account's ones that nothing here stands for.
func (p *pairing) unpaired() ([]domain.SyncWorkspace, []domain.RemoteWorkspace) {
	here := make([]domain.SyncWorkspace, 0, len(p.workspaces))
	for _, workspace := range p.workspaces {
		if workspace.RemoteID == "" && !p.linked[workspace.ID] {
			here = append(here, workspace)
		}
	}
	there := make([]domain.RemoteWorkspace, 0, len(p.remote))
	for _, one := range p.remote {
		if !p.paired[one.ID] {
			there = append(there, one)
		}
	}
	return here, there
}

// adoptKinds applies the account's kind and access for paired workspaces; a revoked role stops pushes.
// A copy kept for another member's account keeps the access that account had.
func (s *Sync) adoptKinds(ctx context.Context, p *pairing, mine string) error {
	for _, workspace := range p.workspaces {
		if workspace.RemoteID == "" {
			continue
		}
		for _, one := range p.remote {
			if one.ID != workspace.RemoteID {
				continue
			}
			if isForeign(workspace, mine) {
				log.Printf("[sync] %s is not shown: another account of this device keeps its copy", workspace.ID)
				continue
			}
			if err := s.store.Adopt(ctx, workspace.ID, one); err != nil {
				return err
			}
		}
	}
	return nil
}

// pairPersonal links the workspace the app is born with to the account's own workspace, when both are
// still waiting for it.
func (s *Sync) pairPersonal(ctx context.Context, p *pairing, mine string) error {
	here, there := p.unpaired()
	personal := findWorkspace(here, domain.WorkspacePersonalID)
	if personal == nil {
		return nil
	}
	twin, found := personalWorkspaceOfAccount(there)
	if !found {
		return nil
	}
	if err := s.store.Link(ctx, personal.ID, twin, mine); err != nil {
		return err
	}
	p.paired[twin.ID] = true
	p.linked[personal.ID] = true
	return nil
}

// mirrorRemoteWorkspaces makes here the workspaces that are only in the account.
func (s *Sync) mirrorRemoteWorkspaces(ctx context.Context, p *pairing, mine string) error {
	_, there := p.unpaired()
	for _, one := range there {
		if err := s.store.Mirror(ctx, one, mine); err != nil {
			return err
		}
		p.paired[one.ID] = true
	}
	return nil
}

// createWaiting creates local-only workspaces in the account, continuing past failures: `refused` is
// the account's refusal, `err` a local failure.
func (s *Sync) createWaiting(
	ctx context.Context,
	orgID string,
	p *pairing,
	mine string,
) (refused, err error) {
	for _, workspace := range p.workspaces {
		if p.linked[workspace.ID] || !isWaitingToLink(workspace) || isForeign(workspace, mine) {
			continue
		}
		if workspace.Name == "" {
			held, err := s.store.Holds(ctx, workspace.ID)
			if err != nil {
				return refused, err
			}
			if !held {
				continue
			}
		}

		failed, err := s.createRemote(ctx, orgID, workspace, mine)
		if err != nil {
			return refused, err
		}
		refused = cmp.Or(refused, failed)
	}
	return refused, nil
}

// createRemote makes the account's copy of a local workspace. The remote id is kept before asking, so
// a retry after a lost answer creates nothing twice. `refused` is the server's answer, `err` a local
// failure.
func (s *Sync) createRemote(
	ctx context.Context,
	orgID string,
	workspace domain.SyncWorkspace,
	mine string,
) (refused, err error) {
	remoteID := workspace.RemoteID
	if remoteID == "" {
		remoteID = s.ids()
		if err := s.store.MarkLinkPending(ctx, workspace.ID, remoteID, mine); err != nil {
			return nil, err
		}
	}
	created, refused := s.server.Create(ctx, orgID, remoteID,
		workspace.Name, workspace.Color, workspace.Kind)
	if refused != nil {
		return refused, nil
	}
	return nil, s.store.Link(ctx, workspace.ID, created, mine)
}

// LinkNow immediately creates a remote workspace and links it to a local workspace.
//
//wails:ignore
func (s *Sync) LinkNow(ctx context.Context, workspaceID string) error {
	return s.exclusive(ctx, func() error { return s.linkNow(ctx, workspaceID) })
}

func (s *Sync) linkNow(ctx context.Context, workspaceID string) error {
	ctx, who, err := s.signedInAs(ctx)
	if err != nil {
		return err
	}
	account, err := s.server.Workspaces(ctx)
	if err != nil {
		return err
	}
	workspaces, err := s.store.SyncWorkspaces(ctx)
	if err != nil {
		return err
	}

	workspace := findWorkspace(workspaces, workspaceID)
	if workspace == nil {
		return domain.Refuse(domain.CodeWorkspaceMissing, domain.ErrNotFound, nil)
	}

	if isForeign(*workspace, who.Key) {
		return domain.Refuse(domain.CodeWorkspaceMissing, domain.ErrNotFound, nil)
	}
	refused, err := s.createRemote(ctx, account.OwnOrgID, *workspace, who.Key)
	if err := cmp.Or(err, refused); err != nil {
		return err
	}

	s.Wake()
	return nil
}

func (s *Sync) discardRemovedWorkspaces(
	ctx context.Context,
	workspaces []domain.SyncWorkspace,
	remote []domain.RemoteWorkspace,
	mine string,
) error {
	if len(remote) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(remote))
	for _, one := range remote {
		seen[one.ID] = true
	}

	gone := false
	for _, workspace := range workspaces {
		if !workspace.Linked() || workspace.RemoteAccount != mine || seen[workspace.RemoteID] {
			continue
		}
		if err := s.store.DeleteWorkspace(ctx, workspace.ID); err != nil {
			return err
		}
		gone = true
	}
	if !gone {
		return nil
	}
	return s.store.EnsureOne(ctx)
}

// rebindIfRecreated handles account re-creation cases on the server (e.g. database resets).
func (s *Sync) rebindIfRecreated(ctx context.Context, who domain.Identity) error {
	seen, known, err := s.store.Seen(ctx, who.Key)
	switch {
	case err != nil:
		return err
	case !known:
		return s.store.Remember(ctx, who.Key, who.UserID)
	case seen == who.UserID:
		return nil
	default:
		return s.store.Rebind(ctx, who.Key, who.UserID)
	}
}
