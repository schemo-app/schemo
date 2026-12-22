package cloud

import (
	"context"
	"log"
	"schemo/internal/domain"
)

// maxPages bounds one round; the next round continues from the cursor.
const maxPages = 50

// pull reads what the workspace missed, until there is nothing more or the round has had enough. A
// page is applied whole with its cursor in one transaction, so a half-applied batch cannot skip changes.
func (s *Sync) pull(ctx context.Context, workspace domain.SyncWorkspace) error {
	cursor := workspace.Cursor
	started := false

	for range maxPages {
		answer, err := s.server.Pull(ctx, workspace.RemoteID, cursor, pullLimit)
		if err != nil {
			return err
		}

		if answer.Resync {
			// The server cannot answer from here (a reset, or changes long gone): start over, as a
			// manual resync does. Only once per round, so a server that refuses cursor zero too does
			// not empty the outbox in a loop.
			if started {
				return domain.Refuse(domain.CodeServerRefused, nil,
					domain.Args{"reason": "resync"})
			}
			started = true
			if err := s.store.Reset(ctx, workspace.ID); err != nil {
				return err
			}
			cursor = 0
			continue
		}

		if len(answer.Changes) > 0 {
			// Map the server's workspace id onto the local one, as the live stream does.
			for at := range answer.Changes {
				answer.Changes[at].WorkspaceID = workspace.ID
			}
			// The protocol says to skip an entity this build cannot store and keep the cursor moving;
			// one foreign row must not stop this device syncing.
			skipped, err := s.store.ApplyPage(ctx, workspace.ID, answer.Changes, answer.Cursor)
			if err != nil {
				return err
			}
			if skipped > 0 {
				log.Printf("[sync] %d changes of %s were not applied", skipped, workspace.ID)
			}
			s.addProgress(0, len(answer.Changes)-skipped)
		}

		cursor = answer.Cursor
		if !answer.HasMore {
			if workspace.ReadOnly {
				return nil
			}
			return s.store.ReviveParents(ctx, workspace.ID)
		}
	}
	return nil
}

const maxCatchUp = 500

// clearHistory makes a clearing of the whole history on the server, which holds records this device
// never read. It runs before anything is sent, so what was recorded after the clearing stays.
func (s *Sync) clearHistory(ctx context.Context, workspace domain.SyncWorkspace) error {
	cleared, err := s.store.HistoryCleared(ctx, workspace.RemoteID)
	if err != nil || cleared == 0 {
		return err
	}
	for {
		// The first page every time: the one before it is gone. The upper bound is exclusive.
		list, err := s.server.ListRecords(ctx, workspace.RemoteID, 0, cleared+1, pullLimit, "")
		if err != nil {
			return err
		}
		if len(list.Records) == 0 {
			return s.store.HistoryClearedRemotely(ctx, workspace.RemoteID, cleared)
		}
		ids := make([]string, 0, len(list.Records))
		for _, record := range list.Records {
			ids = append(ids, record.ID)
		}
		gone, err := s.server.Retract(ctx, workspace.RemoteID, ids)
		if err != nil {
			return err
		}
		if gone == 0 {
			return domain.Refuse(domain.CodeServerRefused, nil, domain.Args{"reason": "historyKept"})
		}
		s.addProgress(gone, 0)
	}
}

// pullHistory reads history changes until it catches up or reaches the page limit.
func (s *Sync) pullHistory(
	ctx context.Context,
	workspace domain.SyncWorkspace,
) error {
	if workspace.HistoryCursor == 0 {
		peek, err := s.server.PullRecords(ctx, workspace.RemoteID, 0, 1)
		if err != nil {
			return err
		}
		if peek.Head == 0 {
			return nil
		}
		return s.snapshotHistory(ctx, workspace)
	}

	cursor := workspace.HistoryCursor

	for page := range maxPages {
		answer, err := s.server.PullRecords(ctx, workspace.RemoteID, cursor, pullLimit)
		if err != nil {
			return err
		}
		if page == 0 && answer.HasMore && answer.Head-cursor > maxCatchUp {
			return s.snapshotHistory(ctx, workspace)
		}

		moved := max(cursor, answer.Floor, answer.Cursor)

		applied := len(answer.Changes)
		if len(answer.Changes) > 0 || moved > workspace.HistoryCursor {
			skipped, err := s.store.ApplyHistoryPage(ctx, workspace.ID, answer.Changes, moved)
			if err != nil {
				return err
			}
			if skipped > 0 {
				// A row this build cannot read is skipped so that the cursor keeps moving, as on the
				// content side, and it is lost here: the count is said out loud rather than dropped.
				log.Printf("[sync] %d history changes of %s were not applied", skipped, workspace.ID)
				applied -= skipped
			}
		}
		if applied > 0 {
			s.addProgress(0, applied)
		}

		cursor = moved
		if !answer.HasMore {
			break
		}
	}
	return nil
}

// snapshotHistory reads the newest records within the configured history window.
func (s *Sync) snapshotHistory(
	ctx context.Context,
	workspace domain.SyncWorkspace,
) error {
	retention, err := s.store.Retention(ctx)
	if err != nil {
		return err
	}
	age := retention.Age()
	keep := domain.HistoryKeepCount

	var from int64
	if age > 0 {
		from = s.now().Add(-age).UnixMilli()
	}

	var (
		records []domain.Record
		head    int64
		token   string
	)

	for len(records) < keep {
		list, err := s.server.ListRecords(ctx, workspace.RemoteID, from, 0,
			keep-len(records), token)
		if err != nil {
			return err
		}
		if token == "" {
			head = list.Head
		}

		records = append(records, list.Records...)
		if token = list.Next; token == "" {
			break
		}
	}

	return s.store.ApplyHistorySnapshot(ctx, workspace.ID, records, from, head)
}

// Older reads a page of history older than the given timestamp.
//
//wails:ignore
func (s *Sync) Older(
	ctx context.Context,
	workspaceID string,
	before int64,
	limit int,
) ([]domain.Record, error) {
	found, err := s.exchanged(ctx, workspaceID)
	if err != nil || found == nil {
		return nil, err
	}

	// A clearing the server has not made yet leaves only what came after it to read.
	cleared, err := s.store.HistoryCleared(ctx, found.RemoteID)
	if err != nil {
		return nil, err
	}
	var from int64
	if cleared > 0 {
		from = cleared + 1
	}
	if from >= before {
		return nil, nil
	}

	list, err := s.server.ListRecords(ctx, found.RemoteID, from, before, limit, "")
	if err != nil {
		return nil, err
	}

	for at := range list.Records {
		list.Records[at].WorkspaceID = workspaceID
	}

	return list.Records, nil
}
