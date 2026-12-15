package cloud

import (
	"context"
	"slices"
	"sync/atomic"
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
	engine.life = t.Context()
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
	engine.watch([]domain.SyncWorkspace{{ID: workspaceA, RemoteID: remote}})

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
	engine.watch([]domain.SyncWorkspace{{ID: workspaceA, RemoteID: remote}})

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
	engine.watch([]domain.SyncWorkspace{{ID: workspaceA, RemoteID: remote}})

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
	// The round moves the cursor on, and the stream starts from where it got to.
	server.page = domain.Page{Cursor: 45, Changes: []domain.SyncChange{{Seq: 45}}}

	round(t, engine)
	select {
	case <-server.called:
	case <-time.After(2 * time.Second):
		t.Fatal("no stream was opened")
	}

	want := []domain.WorkspaceCursor{{WorkspaceID: remote, Content: 45, History: 7}}
	if len(server.cursors) != 1 || !slices.Equal(server.cursors[0], want) {
		t.Errorf("stream opened with %v, want the cursors the device holds: %v", server.cursors, want)
	}
}

func TestAStreamFollowsTheWorkspaceTheServerKnowsItBy(t *testing.T) {
	engine, _, server, _ := newLive(t)
	server.give = []domain.Signal{{Poke: domain.Poke{WorkspaceID: remote, Content: 41}}}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	engine.watch([]domain.SyncWorkspace{{ID: workspaceA, RemoteID: remote}})

	select {
	case <-engine.wake:
	case <-ctx.Done():
		t.Fatal("a poke did not ask for a round")
	}
	namedOnce(t, "the stream", server.namedStream, remote)
}

func TestAStreamIsOnePerWorkspace(t *testing.T) {
	engine, _, server, _ := newLive(t)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	workspaces := []domain.SyncWorkspace{{ID: workspaceA, RemoteID: remote}}
	engine.watch(workspaces)

	select {
	case <-server.called:
	case <-ctx.Done():
		t.Fatal("no stream was opened")
	}

	engine.watch(workspaces)
	time.Sleep(50 * time.Millisecond)
	if server.opened != 1 {
		t.Errorf("streams opened = %d, want one per workspace", server.opened)
	}
}

func TestAStreamIsGivenUpWhenTheEngineStops(t *testing.T) {
	engine, _, server, _ := newLive(t)
	server.refuse = domain.Refuse(domain.CodeServerUnreachable, nil, nil)

	ctx, cancel := context.WithCancel(context.Background())
	engine.watch([]domain.SyncWorkspace{{ID: workspaceA, RemoteID: remote}})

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
		ID: "space-b", Name: "Second", RemoteID: "remote-b", Cursor: 5,
		RemoteAccount: accountOf(),
	})
	return engine, server
}

func TestOneStreamFollowsEveryWorkspace(t *testing.T) {
	engine, server := twoFollowed(t)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	engine.watch([]domain.SyncWorkspace{
		{ID: workspaceA, RemoteID: remote},
		{ID: "space-b", RemoteID: "remote-b"},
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
	engine.watch([]domain.SyncWorkspace{
		{ID: workspaceA, RemoteID: remote},
		{ID: "space-b", RemoteID: "remote-b"},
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
	engine.watch([]domain.SyncWorkspace{{ID: workspaceA, RemoteID: remote}})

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
	a := domain.SyncWorkspace{ID: workspaceA, RemoteID: remote}
	b := domain.SyncWorkspace{ID: "space-b", RemoteID: "remote-b"}
	engine.watch([]domain.SyncWorkspace{a})
	<-server.called
	engine.watch([]domain.SyncWorkspace{a})
	engine.watch([]domain.SyncWorkspace{a, b})

	select {
	case <-server.called:
	case <-ctx.Done():
		t.Fatal("the stream was not opened again for the new workspace")
	}
	if server.opened != 2 {
		t.Errorf("streams opened = %d, want two: the first, and one for the new set", server.opened)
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

func TestSigningOutClosesTheStream(t *testing.T) {
	engine, _, server, _ := newLive(t)
	engine.watch([]domain.SyncWorkspace{{ID: workspaceA, RemoteID: remote}})
	<-server.called

	engine.session = syncSession{refusal: domain.Refuse(domain.CodeNotSignedIn, nil, nil)}
	round(t, engine)
	unwatched(t, engine)
}

// The stream follows what a round exchanges: a workspace with no copy in the account, or with a copy in
// somebody else's, has nothing to be told about.
func TestTheStreamFollowsOnlyTheWorkspacesOfTheAccount(t *testing.T) {
	engine, store, server, _ := newLive(t)
	keep(t, store, domain.SyncWorkspace{ID: "foreign", Name: "Theirs", RemoteID: "remote-c", RemoteAccount: "somebody-else"})
	keep(t, store, domain.SyncWorkspace{ID: "empty"})

	round(t, engine)
	<-server.called
	namedOnce(t, "the stream", server.namedStream, remote)
}

// A stream that held for a while and then ended asks for a round, which opens the next one. The server
// being away is the round's to find out, so the stream says nothing about the sync.
func TestAStreamThatHeldAsksForARoundWhenItEnds(t *testing.T) {
	engine, _, server, notifier := newLive(t)
	server.refuse = domain.Refuse(domain.CodeServerUnreachable, nil, nil)
	var reads atomic.Int64
	engine.now = func() time.Time { return time.UnixMilli(0).Add(time.Duration(reads.Add(1)) * healthyStream) }

	engine.watch([]domain.SyncWorkspace{{ID: workspaceA, RemoteID: remote}})
	select {
	case <-engine.wake:
	case <-time.After(2 * time.Second):
		t.Fatal("the end of a stream that held did not ask for a round")
	}
	if told := notifier.told(); told != 0 {
		t.Errorf("the windows were told %d times, want the status left to the round", told)
	}
	engine.watch([]domain.SyncWorkspace{{ID: workspaceA, RemoteID: remote}})
	<-server.called
	<-server.called
}

// A stream that falls at once would do so again: the round waits rather than going in a circle.
func TestAStreamThatFellAtOnceIsNotReopenedInACircle(t *testing.T) {
	engine, _, server, _ := newLive(t)
	server.refuse = domain.Refuse(domain.CodeServerUnreachable, nil, nil)

	engine.watch([]domain.SyncWorkspace{{ID: workspaceA, RemoteID: remote}})
	<-server.called
	unwatched(t, engine)
	time.Sleep(50 * time.Millisecond)
	if len(engine.wake) != 0 || server.opened != 1 {
		t.Errorf("opened %d streams and asked for %d rounds, want one stream and no hurry", server.opened, len(engine.wake))
	}
}

// "Sync now" is a call of the window, over as soon as it answers; the stream it opened is the engine's.
func TestAStreamOutlivesTheCallThatOpenedIt(t *testing.T) {
	engine, _, server, _ := newLive(t)
	life, stop := context.WithCancel(t.Context())
	engine.life = life
	call, answered := context.WithCancel(t.Context())
	if _, err := engine.RunRound(call); err != nil {
		t.Fatal(err)
	}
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

func TestAPauseClosesTheStream(t *testing.T) {
	engine, _, server, _ := newLive(t)
	round(t, engine)
	<-server.called
	if _, err := engine.Pause(t.Context()); err != nil {
		t.Fatal(err)
	}
	round(t, engine)
	unwatched(t, engine)
}
