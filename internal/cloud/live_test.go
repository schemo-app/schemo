package cloud

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"schemo/internal/db"
	"schemo/internal/domain"
)

type streams struct {
	*fakeSyncServer

	opened   int
	cursors  [][]domain.WorkspaceCursor
	give     []domain.Signal
	refuse   error
	endFirst int
	called   chan struct{}
}

func (s *streams) Connect(
	ctx context.Context,
	_ domain.Caller,
	cursors []domain.WorkspaceCursor,
	on func(domain.Signal) error,
) error {
	for _, one := range cursors {
		s.namedStream = append(s.namedStream, one.WorkspaceID)
	}
	s.cursors = append(s.cursors, cursors)
	s.opened++

	select {
	case s.called <- struct{}{}:
	default:
	}

	for _, signal := range s.give {
		if err := on(signal); err != nil {
			return err
		}
	}

	if s.refuse != nil {
		return s.refuse
	}
	if s.opened <= s.endFirst {
		return nil
	}

	<-ctx.Done()
	return nil
}

func newLive(t *testing.T) (*Sync, *db.Store, *streams, *syncEvents) {
	t.Helper()
	w := teamWorkspace()
	w.Cursor = 40
	engine, store, server, notifier := bareEngine(t, w)
	live := &streams{fakeSyncServer: server, called: make(chan struct{}, 8)}
	engine.server = live
	engine.till = time.Millisecond
	// A stream follows only the workspaces of the signed-in account.
	engine.mine = accountOf()
	return engine, store, live, notifier
}

// TestAPokeAsksForARoundAndAppliesNothing verifies that a poke only wakes the sync round.
func TestAPokeAsksForARoundAndAppliesNothing(t *testing.T) {
	engine, store, server, _ := newLive(t)
	for at := range 50 {
		server.give = append(server.give,
			domain.Signal{Poke: domain.Poke{WorkspaceID: remote, Content: int64(41 + at)}})
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	engine.watch(ctx, []domain.SyncWorkspace{{ID: workspaceA, RemoteID: remote}})

	select {
	case <-engine.wake:
	case <-ctx.Done():
		t.Fatal("a poke did not ask for a round")
	}

	if held, _ := workspaceHere(t, store, workspaceA); held.Cursor != 40 {
		t.Errorf("the stream moved the cursor to %d, want nothing applied: a poke is a number", held.Cursor)
	}

	time.Sleep(50 * time.Millisecond)
	asked := 1
drain:
	for {
		select {
		case <-engine.wake:
			if asked++; asked > 2 {
				t.Fatalf("a burst of %d pokes asked for %d rounds, want one", len(server.give), asked)
			}
		default:
			break drain
		}
	}
}

func TestAPokeBelowTheCursorsAsksForNothing(t *testing.T) {
	engine, _, server, _ := newLive(t)
	server.give = []domain.Signal{
		{Poke: domain.Poke{WorkspaceID: remote, Content: 40}},
		{Poke: domain.Poke{WorkspaceID: remote, Content: 12}},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	engine.watch(ctx, []domain.SyncWorkspace{{ID: workspaceA, RemoteID: remote}})

	select {
	case <-server.called:
	case <-ctx.Done():
		t.Fatal("no stream was opened")
	}

	time.Sleep(50 * time.Millisecond)
	if len(engine.wake) != 0 {
		t.Error("a poke that named nothing new asked for a round")
	}
}

func TestAPokeOfTheHistoryAsksForARound(t *testing.T) {
	engine, _, server, _ := newLive(t)
	server.give = []domain.Signal{{Poke: domain.Poke{WorkspaceID: remote, Content: 40, History: 3}}}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	engine.watch(ctx, []domain.SyncWorkspace{{ID: workspaceA, RemoteID: remote}})

	select {
	case <-engine.wake:
	case <-ctx.Done():
		t.Fatal("a poke of the history did not ask for a round")
	}
}

func TestAStreamIsOpenedWithTheCursorsTheDeviceHolds(t *testing.T) {
	engine, store, server, _ := newLive(t)
	_, err := store.ApplyHistoryPage(t.Context(), workspaceA, nil, 7)
	must(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	engine.watch(ctx, []domain.SyncWorkspace{{ID: workspaceA, RemoteID: remote}})

	select {
	case <-server.called:
	case <-ctx.Done():
		t.Fatal("no stream was opened")
	}

	want := []domain.WorkspaceCursor{{WorkspaceID: remote, Content: 40, History: 7}}
	if len(server.cursors) != 1 || !slices.Equal(server.cursors[0], want) {
		t.Errorf("stream opened with %v, want the cursors the device holds: %v", server.cursors, want)
	}
}

func TestAStreamFollowsTheWorkspaceTheServerKnowsItBy(t *testing.T) {
	engine, _, server, _ := newLive(t)
	server.give = []domain.Signal{{Poke: domain.Poke{WorkspaceID: remote, Content: 41}}}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	engine.watch(ctx, []domain.SyncWorkspace{{ID: workspaceA, RemoteID: remote}})

	select {
	case <-engine.wake:
	case <-ctx.Done():
		t.Fatal("a poke did not ask for a round")
	}
	namedOnce(t, "the stream", server.namedStream, remote)
}

func TestNoStreamIsOpenedForAWorkspaceTheAccountDoesNotHave(t *testing.T) {
	engine, _, server, _ := newLive(t)
	engine.rememberAccountWorkspaces([]domain.RemoteWorkspace{{ID: "theirs", Name: "Payments"}}, accountOf())

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	engine.watch(ctx, []domain.SyncWorkspace{{ID: workspaceA, RemoteID: remote}})

	time.Sleep(50 * time.Millisecond)
	if server.opened != 0 {
		t.Errorf("streams opened = %d, want none for a workspace the account does not have", server.opened)
	}
}

func TestAStreamThatEndedIsOpenedAgain(t *testing.T) {
	engine, _, server, _ := newLive(t)
	server.refuse = domain.Refuse(domain.CodeServerUnreachable, nil, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	engine.watch(ctx, []domain.SyncWorkspace{{ID: workspaceA, RemoteID: remote}})

	for range 2 {
		select {
		case <-server.called:
		case <-ctx.Done():
			t.Fatalf("the stream was opened %d times, want it reopened after it ended", server.opened)
		}
	}
}

func TestAStreamOfASessionThatEndedIsNotOpenedAgain(t *testing.T) {
	engine, _, server, _ := newLive(t)
	server.refuse = domain.Refuse(domain.CodeNotSignedIn, domain.ErrNotAllowed, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	engine.watch(ctx, []domain.SyncWorkspace{{ID: workspaceA, RemoteID: remote}})

	select {
	case <-server.called:
	case <-ctx.Done():
		t.Fatal("the stream was never opened")
	}

	select {
	case <-server.called:
		t.Fatalf("the stream was opened %d times, want it left alone", server.opened)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestAStreamTheServerEndedAsksForARoundAtOnce(t *testing.T) {
	engine, _, server, _ := newLive(t)
	server.endFirst = 1

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	engine.watch(ctx, []domain.SyncWorkspace{{ID: workspaceA, RemoteID: remote}})

	select {
	case <-engine.wake:
	case <-ctx.Done():
		t.Fatal("a stream the server ended of its own accord did not ask for a round")
	}
}

func TestAnOrdinaryRefusalWaitsForTheNextRound(t *testing.T) {
	engine, _, server, _ := newLive(t)
	server.refuse = domain.Refuse(domain.CodeServerUnreachable, nil, nil)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	engine.watch(ctx, []domain.SyncWorkspace{{ID: workspaceA, RemoteID: remote}})

	for range 2 {
		select {
		case <-server.called:
		case <-ctx.Done():
			t.Fatal("the stream was not reopened")
		}
	}

	if len(engine.wake) != 0 {
		t.Error("a stream that ended in an error asked for a round")
	}
}

func TestAWorkspaceNobodyLinkedIsNotWatched(t *testing.T) {
	engine, _, server, _ := newLive(t)

	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	engine.watch(ctx, []domain.SyncWorkspace{
		{ID: workspaceA, Name: "Team"},
		{ID: "paused", RemoteID: remote, State: domain.SyncPaused},
	})

	time.Sleep(50 * time.Millisecond)
	if server.opened != 0 {
		t.Errorf("streams opened = %d, want none for a workspace with nowhere to go", server.opened)
	}
}

func TestAStreamIsOnePerWorkspace(t *testing.T) {
	engine, _, server, _ := newLive(t)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	workspaces := []domain.SyncWorkspace{{ID: workspaceA, RemoteID: remote}}
	engine.watch(ctx, workspaces)

	select {
	case <-server.called:
	case <-ctx.Done():
		t.Fatal("no stream was opened")
	}

	engine.watch(ctx, workspaces)
	time.Sleep(50 * time.Millisecond)
	if server.opened != 1 {
		t.Errorf("streams opened = %d, want one per workspace", server.opened)
	}
}

func TestAStreamIsGivenUpWhenTheEngineStops(t *testing.T) {
	engine, _, server, _ := newLive(t)
	server.refuse = domain.Refuse(domain.CodeServerUnreachable, nil, nil)

	ctx, cancel := context.WithCancel(context.Background())
	engine.watch(ctx, []domain.SyncWorkspace{{ID: workspaceA, RemoteID: remote}})

	select {
	case <-server.called:
	case <-ctx.Done():
		t.Fatal("no stream was opened")
	}

	cancel()
	engine.Stop(context.Background())

	time.Sleep(50 * time.Millisecond)
	opened := server.opened
	time.Sleep(50 * time.Millisecond)
	if server.opened != opened {
		t.Errorf("streams opened = %d after the engine stopped, want no more", server.opened-opened)
	}
}

func twoFollowed(t *testing.T) (*Sync, *streams) {
	t.Helper()
	engine, store, server, _ := newLive(t)
	keep(t, store, domain.SyncWorkspace{
		ID: "space-b", Name: "Second", RemoteID: "remote-b", State: domain.SyncSynced, Cursor: 5,
		RemoteAccount: accountOf(),
	})
	return engine, server
}

func TestOneStreamFollowsEveryWorkspace(t *testing.T) {
	engine, server := twoFollowed(t)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	engine.watch(ctx, []domain.SyncWorkspace{
		{ID: workspaceA, RemoteID: remote, State: domain.SyncSynced},
		{ID: "space-b", RemoteID: "remote-b", State: domain.SyncSynced},
	})

	select {
	case <-server.called:
	case <-ctx.Done():
		t.Fatal("no stream was opened")
	}

	if server.opened != 1 || len(server.cursors[0]) != 2 {
		t.Fatalf("opened %d streams with %v, want one stream following both workspaces",
			server.opened, server.cursors)
	}
}

func TestAPokeWakesOnlyTheWorkspaceItIsAbout(t *testing.T) {
	engine, server := twoFollowed(t)
	server.give = []domain.Signal{{Poke: domain.Poke{WorkspaceID: "remote-b", Content: 9}}}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	engine.watch(ctx, []domain.SyncWorkspace{
		{ID: workspaceA, RemoteID: remote, State: domain.SyncSynced},
		{ID: "space-b", RemoteID: "remote-b", State: domain.SyncSynced},
	})

	select {
	case <-engine.wake:
	case <-ctx.Done():
		t.Fatal("a poke did not ask for a round")
	}
	if got := engine.takeRequestedWorkspaces(); len(got) != 1 || got[0] != "space-b" {
		t.Errorf("asked = %v, want only the workspace the poke was about", got)
	}
}

func TestAChangeOfTheListAsksForAFullRound(t *testing.T) {
	engine, server := twoFollowed(t)
	server.give = []domain.Signal{{WorkspacesChanged: true}}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	engine.watch(ctx, []domain.SyncWorkspace{{ID: workspaceA, RemoteID: remote, State: domain.SyncSynced}})

	select {
	case <-engine.wake:
	case <-ctx.Done():
		t.Fatal("a change of the list did not ask for a round")
	}
	if got := engine.takeRequestedWorkspaces(); got != nil {
		t.Errorf("asked = %v, want every workspace (nil)", got)
	}
}

func TestTheStreamIsOpenedAgainWhenTheWorkspacesChange(t *testing.T) {
	engine, server := twoFollowed(t)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	a := domain.SyncWorkspace{ID: workspaceA, RemoteID: remote, State: domain.SyncSynced}
	b := domain.SyncWorkspace{ID: "space-b", RemoteID: "remote-b", State: domain.SyncSynced}
	engine.watch(ctx, []domain.SyncWorkspace{a})
	<-server.called
	engine.watch(ctx, []domain.SyncWorkspace{a})
	engine.watch(ctx, []domain.SyncWorkspace{a, b})

	select {
	case <-server.called:
	case <-ctx.Done():
		t.Fatal("the stream was not opened again for the new workspace")
	}
	if server.opened != 2 {
		t.Errorf("streams opened = %d, want two: the first, and one for the new set", server.opened)
	}
}

// A stream that held for a while and then dropped is reopened after the base wait.
func TestAStreamThatHeldBeforeItFailedIsNotWaitedForLonger(t *testing.T) {
	base := 5 * time.Second
	failed := errors.New("unavailable")

	if got := reopenDelay(2*time.Minute, base, time.Hour, failed); got != base {
		t.Errorf("wait after a stream that held for an hour = %v, want the base %v", got, base)
	}
	if got := reopenDelay(base, base, time.Second, failed); got != 2*base {
		t.Errorf("wait after a stream that failed at once = %v, want it doubled", got)
	}
	if got := reopenDelay(maxBackoff, base, time.Second, failed); got != maxBackoff {
		t.Errorf("wait at the ceiling = %v, want it kept", got)
	}
	if got := reopenDelay(2*time.Minute, base, time.Second, nil); got != base {
		t.Errorf("wait after a clean end = %v, want the base %v", got, base)
	}
}

// unwatched waits until the engine holds no stream.
func unwatched(t *testing.T, engine *Sync) {
	t.Helper()
	for range 200 {
		engine.mu.Lock()
		gone := engine.stream == nil
		engine.mu.Unlock()
		if gone {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the stream is still open")
}

// A stream this device closed is not a server that refused it.
func TestAStreamClosedHereIsNotAFailure(t *testing.T) {
	engine, _, _, _ := newEngine(t)
	closed := make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	engine.mine = accountOf()
	held := &stream{cancel: cancel}
	go func() {
		engine.keepLive(ctx, held)
		close(closed)
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	<-closed

	if status, err := engine.Status(t.Context()); err != nil || status.Failure != nil || status.RoundAt != 0 {
		t.Errorf("status = %+v, %v, want the round left as it was", status, err)
	}
}

// "Sync now" is a call of the window, over as soon as it answers; the stream it opened is not.
func TestAStreamOutlivesTheCallThatOpenedIt(t *testing.T) {
	engine, _, server, _ := newLive(t)
	life, stop := context.WithCancel(t.Context())
	engine.life = life
	call, answered := context.WithCancel(t.Context())
	engine.watch(call, []domain.SyncWorkspace{{ID: workspaceA, RemoteID: remote}})
	<-server.called
	answered()

	time.Sleep(50 * time.Millisecond)
	engine.mu.Lock()
	open := engine.stream != nil
	engine.mu.Unlock()
	if !open {
		t.Error("the stream ended with the call that opened it")
	}
	stop()
	unwatched(t, engine)
}

func TestSigningOutClosesTheStream(t *testing.T) {
	engine, _, server, _ := newLive(t)
	engine.watch(t.Context(), []domain.SyncWorkspace{{ID: workspaceA, RemoteID: remote}})
	<-server.called

	engine.session = syncSession{refusal: domain.Refuse(domain.CodeNotSignedIn, nil, nil)}
	round(t, engine)
	unwatched(t, engine)
}
