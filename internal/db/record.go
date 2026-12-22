package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"schemo/internal/domain"
)

// SaveRecord persists a record and its bodies in a single transaction. It is not offered to the
// server here: the code around it has not reported yet, and `QueueRecord` offers it after.
func (s *Store) SaveRecord(ctx context.Context, workspaceID string, rec domain.Record) error {
	writes, err := json.Marshal(domain.OrEmpty(rec.CookieWrites))
	if err != nil {
		return fmt.Errorf("saving record %s: %w", rec.ID, err)
	}
	at := now()
	columns, err := recordRow(workspaceID, rec, string(writes), at, at)
	if err != nil {
		return fmt.Errorf("saving record %s: %w", rec.ID, err)
	}
	query, args := insertRow("records", columns)
	return s.inTx(ctx, fmt.Sprintf("saving record %s", rec.ID), func(tx *writeTx) error {
		if _, err := tx.ExecContext(ctx, query, args...); err != nil {
			if isUniqueViolation(err) {
				return domain.ErrConflict
			}
			return err
		}
		bodies := map[domain.BodySide]*domain.BodyRef{
			domain.SideRequest: rec.RequestBody, domain.SideResponse: rec.ResponseBody,
		}
		for side, body := range bodies {
			if body == nil {
				continue
			}
			if err := putBody(ctx, tx, rec.ID, side, *body); err != nil {
				return err
			}
		}
		return nil
	})
}

func recordRow(workspaceID string, rec domain.Record, writes string, finishedAt, updatedAt int64) ([]column, error) {
	request, err := json.Marshal(domain.OrEmpty(rec.RequestHeaders))
	if err != nil {
		return nil, err
	}
	response, err := json.Marshal(domain.OrEmpty(rec.ResponseHeaders))
	if err != nil {
		return nil, err
	}
	protocol, err := json.Marshal(rec.ProtocolRecord)
	if err != nil {
		return nil, err
	}
	return []column{
		{"id", rec.ID},
		{"workspace_id", workspaceID},
		{"source", string(rec.Source)},
		{"method", rec.Method},
		{"url", rec.URL},
		{"status", rec.Status},
		{"status_text", rec.StatusText},
		{"content_type", rec.ContentType},
		{"error", rec.Error},
		{"cancelled", rec.Cancelled},
		{"duration_us", rec.DurationUs},
		{"dns_us", rec.DNSUs},
		{"connect_us", rec.ConnectUs},
		{"tls_us", rec.TLSUs},
		{"wait_us", rec.WaitUs},
		{"download_us", rec.DownloadUs},
		{"request_bytes", rec.RequestBytes},
		{"response_bytes", rec.ResponseBytes},
		{"request_headers_json", string(request)},
		{"response_headers_json", string(response)},
		{"cookie_writes_json", writes},
		{"started_at", rec.StartedAt},
		{"finished_at", finishedAt},
		{"node_id", rec.NodeID},
		{"run_id", nullIfEmpty(rec.RunID)},
		{"agent", rec.Agent},
		{"tab_id", nullIfZero(rec.TabID)},
		{"tab_title", nullIfEmpty(rec.TabTitle)},
		{"tab_url", nullIfEmpty(rec.TabURL)},
		{"favicon_url", nullIfEmpty(rec.FavIconURL)},
		{"protocol_json", string(protocol)},
		{"sender_id", rec.SenderID},
		{"updated_at", updatedAt},
	}, nil
}

// putBody keeps a body once: a record's bodies never change after it is saved.
func putBody(ctx context.Context, tx *writeTx, id string, side domain.BodySide, body domain.BodyRef) error {
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO record_bodies (record_id, side, size, truncated, is_binary, content)
		 VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT(record_id, side) DO NOTHING`,
		id, string(side), body.Size, body.Truncated, body.Binary, []byte(body.Content())); err != nil {
		return fmt.Errorf("saving the %s body of %s: %w", side, id, err)
	}
	return nil
}

// recordColumns defines the common SQL projection list for record metadata queries.
const recordColumns = `id, workspace_id, source, method, url, status, status_text,
	       content_type, error, cancelled, duration_us, dns_us, connect_us, tls_us, wait_us,
	       download_us, request_bytes, response_bytes, request_headers_json,
	       response_headers_json, cookie_writes_json, started_at, node_id, ifnull(run_id, ''),
	       ifnull(tab_id, 0), ifnull(tab_title, ''), ifnull(tab_url, ''),
	       ifnull(favicon_url, ''), is_remote, ifnull(agent, ''), protocol_json, sender_id`

// scanRecord reads recordColumns, and the columns after them into extra.
func scanRecord(row rowScanner, extra ...any) (domain.Record, error) {
	var (
		rec                                               domain.Record
		requestHeaders, responseHeaders, writes, protocol string
	)
	if err := row.Scan(append([]any{&rec.ID, &rec.WorkspaceID, &rec.Source, &rec.Method, &rec.URL,
		&rec.Status, &rec.StatusText, &rec.ContentType, &rec.Error, &rec.Cancelled, &rec.DurationUs,
		&rec.DNSUs, &rec.ConnectUs, &rec.TLSUs, &rec.WaitUs, &rec.DownloadUs, &rec.RequestBytes,
		&rec.ResponseBytes, &requestHeaders, &responseHeaders, &writes, &rec.StartedAt,
		&rec.NodeID, &rec.RunID, &rec.TabID, &rec.TabTitle, &rec.TabURL, &rec.FavIconURL,
		&rec.IsRemote, &rec.Agent, &protocol, &rec.SenderID}, extra...)...); err != nil {
		return domain.Record{}, err
	}
	for _, part := range []struct {
		raw  string
		into any
		what string
	}{
		{requestHeaders, &rec.RequestHeaders, "request headers"},
		{responseHeaders, &rec.ResponseHeaders, "response headers"},
		{writes, &rec.CookieWrites, "cookie writes"},
		{protocol, &rec.ProtocolRecord, "protocol metadata"},
	} {
		if err := json.Unmarshal([]byte(part.raw), part.into); err != nil {
			return domain.Record{}, fmt.Errorf("reading the %s of %s: %w", part.what, rec.ID, err)
		}
	}
	return rec, nil
}

// listedRecords reads records with the size and kind of each body, never the body itself.
const listedRecords = `SELECT ` + recordColumns + `,
	       request.size, request.truncated, request.is_binary,
	       response.size, response.truncated, response.is_binary
	  FROM records
	  LEFT JOIN record_bodies request ON request.record_id = id AND request.side = 'request'
	  LEFT JOIN record_bodies response ON response.record_id = id AND response.side = 'response'`

type bodyColumns struct {
	size              sql.NullInt64
	truncated, binary sql.NullBool
}

// ref falls back to the declared size for a remote record, whose bodies are fetched on demand.
func (b bodyColumns) ref(declared int64, remote bool) *domain.BodyRef {
	switch {
	case b.size.Valid:
		return &domain.BodyRef{Size: b.size.Int64, Truncated: b.truncated.Bool, Binary: b.binary.Bool}
	case remote && declared > 0:
		return &domain.BodyRef{Size: declared}
	}
	return nil
}

func (s *Store) listRecords(ctx context.Context, scope string, args ...any) ([]domain.Record, error) {
	return queryAll(ctx, s.conn(ctx), scanListedRecord, listedRecords+scope, args...)
}

func scanListedRecord(row rowScanner) (domain.Record, error) {
	var request, response bodyColumns
	rec, err := scanRecord(row, &request.size, &request.truncated, &request.binary,
		&response.size, &response.truncated, &response.binary)
	rec.RequestBody = request.ref(rec.RequestBytes, rec.IsRemote)
	rec.ResponseBody = response.ref(rec.ResponseBytes, rec.IsRemote)
	return rec, err
}

// Records lists workspace records matching the given source filter without inline body payloads.
func (s *Store) Records(
	ctx context.Context,
	workspaceID string,
	source domain.RecordSource,
	limit int,
) ([]domain.Record, error) {
	scope := ` WHERE workspace_id = ? AND deleted_at IS NULL AND cached_at IS NULL`
	args := []any{workspaceID}
	if source != "" {
		scope += ` AND source = ?`
		args = append(args, string(source))
	}
	scope += ` ORDER BY started_at DESC, seq DESC`
	if limit > 0 {
		scope += ` LIMIT ?`
		args = append(args, limit)
	}
	records, err := s.listRecords(ctx, scope, args...)
	if err != nil {
		return nil, fmt.Errorf("listing records: %w", err)
	}
	return records, nil
}

// Record reads a single record by ID including its body references.
func (s *Store) Record(ctx context.Context, id string) (domain.Record, error) {
	records, err := s.listRecords(ctx, ` WHERE id = ? AND deleted_at IS NULL`, id)
	if err != nil {
		return domain.Record{}, fmt.Errorf("reading record %s: %w", id, err)
	}
	if len(records) == 0 {
		return domain.Record{}, fmt.Errorf("record %s: %w", id, domain.ErrNotFound)
	}
	return records[0], nil
}

// RecordsBefore retrieves a paginated set of records created prior to a given timestamp.
func (s *Store) RecordsBefore(
	ctx context.Context,
	workspaceID string,
	before int64,
	limit int,
) ([]domain.Record, error) {
	records, err := s.listRecords(ctx, ` WHERE workspace_id = ? AND deleted_at IS NULL AND started_at < ?
		ORDER BY started_at DESC, seq DESC LIMIT ?`, workspaceID, before, limit)
	if err != nil {
		return nil, fmt.Errorf("listing older records: %w", err)
	}
	return records, nil
}

// SaveCached stores remote records fetched on demand and marks them with a cached timestamp.
func (s *Store) SaveCached(ctx context.Context, workspaceID string, records []domain.Record) error {
	return s.inTx(ctx, "keeping older records read from the server", func(tx *writeTx) error {
		at := now()
		for _, record := range records {
			if err := writeRecord(ctx, tx, workspaceID, record, 0, &at); err != nil {
				return err
			}
		}
		return nil
	})
}

// ReadBody retrieves the string content of a single record body by record ID and side.
func (s *Store) ReadBody(ctx context.Context, id string, side domain.BodySide) (string, error) {
	var content []byte
	err := s.conn(ctx).QueryRowContext(ctx,
		`SELECT content FROM record_bodies WHERE record_id = ? AND side = ?`,
		id, string(side)).Scan(&content)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("the %s body of %s: %w", side, id, domain.ErrNotFound)
	}
	if err != nil {
		return "", fmt.Errorf("reading the %s body of %s: %w", side, id, err)
	}
	return string(content), nil
}

// QueueRecord offers a record to the server, once the code around it has reported: a push that
// went out before would send the record without the reports that hang off it.
func (s *Store) QueueRecord(ctx context.Context, workspaceID, id string) error {
	return s.inTx(ctx, fmt.Sprintf("offering record %s", id), func(tx *writeTx) error {
		return enqueue(ctx, tx, workspaceID, entityRecord, id, actionCreate)
	})
}

// SaveCookieWrites updates cookie write metadata for a record and enqueues an outbox update.
func (s *Store) SaveCookieWrites(
	ctx context.Context,
	workspaceID, id string,
	writes []domain.CookieWrite,
) error {
	encoded, err := json.Marshal(domain.OrEmpty(writes))
	if err != nil {
		return fmt.Errorf("saving the cookie writes of %s: %w", id, err)
	}
	return s.inTx(ctx, fmt.Sprintf("saving the cookie writes of %s", id), func(tx *writeTx) error {
		res, err := tx.ExecContext(ctx,
			`UPDATE records SET cookie_writes_json = ?, updated_at = ? WHERE id = ?`,
			string(encoded), now(), id)
		if err != nil {
			return err
		}
		changed, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if changed == 0 {
			return nil
		}
		return enqueue(ctx, tx, workspaceID, entityRecord, id, actionUpdate)
	})
}

// DeleteRecords soft-deletes records, removes associated bodies/scripts, and enqueues deletions.
func (s *Store) DeleteRecords(ctx context.Context, workspaceID string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return s.inTx(ctx, "deleting records", func(tx *writeTx) error {
		for _, id := range ids {
			gone, err := deleteRecord(ctx, tx, id)
			if err != nil {
				return err
			}
			if !gone {
				continue
			}
			if err := enqueue(ctx, tx, workspaceID, entityRecord, id, actionDelete); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteAllRecords hard-deletes all records of a workspace. The server holds more of them than this
// device does, so nothing is queued row by row: the moment is kept, and a round clears the server up
// to it.
func (s *Store) DeleteAllRecords(ctx context.Context, workspaceID string) (int, error) {
	var count int64
	err := s.inTx(ctx, "clearing the history of "+workspaceID, func(tx *writeTx) error {
		workspace, err := rightsIn(ctx, tx, workspaceID)
		if err != nil {
			return err
		}
		if workspace.remote != "" && workspace.access.Write {
			key := clearedKey(workspace.account, workspace.remote)
			err := saveSettingIn(ctx, tx, key, strconv.FormatInt(now(), 10))
			if err != nil {
				return err
			}
			tx.workspaces[workspaceID] = struct{}{}
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM records WHERE workspace_id = ?`, workspaceID)
		if err != nil {
			return err
		}
		tx.touched(entityRecord, workspaceID)
		count, err = res.RowsAffected()
		return err
	})
	if err != nil {
		return 0, err
	}
	if count > 0 {
		if _, err := s.conn(ctx).ExecContext(ctx, vacuum); err != nil {
			return int(count), fmt.Errorf("reclaiming workspace: %w", err)
		}
	}
	return int(count), nil
}

// clearedKey names the workspace by its remote id: a local id may be linked anew to another workspace,
// whose history nobody cleared. The account is in it, as only the one that cleared may ask the server to.
func clearedKey(account, remoteID string) string {
	return domain.SettingHistoryCleared + account + "/" + remoteID
}

// HistoryCleared is when a person cleared the whole history of a remote workspace, zero once the server
// has been told.
func (s *Store) HistoryCleared(ctx context.Context, workspace domain.SyncWorkspace) (int64, error) {
	value, _, err := s.Setting(ctx, clearedKey(workspace.RemoteAccount, workspace.RemoteID))
	if err != nil || value == "" {
		return 0, err
	}
	return strconv.ParseInt(value, 10, 64)
}

// HistoryClearedRemotely forgets a clearing the server has made too, unless a later one waits.
func (s *Store) HistoryClearedRemotely(ctx context.Context, workspace domain.SyncWorkspace, at int64) error {
	_, err := s.conn(ctx).ExecContext(ctx, `
	DELETE FROM settings
	WHERE key = ? AND value = ?`, clearedKey(workspace.RemoteAccount, workspace.RemoteID), strconv.FormatInt(at, 10))
	if err != nil {
		return fmt.Errorf("settling the cleared history of %s: %w", workspace.ID, err)
	}
	return nil
}

// HistoryStats returns total active records count and aggregate body size in bytes for a workspace.
func (s *Store) HistoryStats(ctx context.Context, workspaceID string) (domain.HistoryStats, error) {
	var stats domain.HistoryStats
	err := s.conn(ctx).QueryRowContext(ctx, `
		SELECT (SELECT count(*) FROM records
		         WHERE workspace_id = ? AND deleted_at IS NULL AND cached_at IS NULL),
		       (SELECT coalesce(sum(b.size), 0) FROM record_bodies b
		          JOIN records r ON r.id = b.record_id
		         WHERE r.workspace_id = ? AND r.deleted_at IS NULL)`, workspaceID, workspaceID).
		Scan(&stats.Count, &stats.Bytes)
	if err != nil {
		return domain.HistoryStats{}, fmt.Errorf("weighing the history of %s: %w", workspaceID, err)
	}
	return stats, nil
}

// Prune purges records and cached entries exceeding age or count retention limits. A row whose upload
// or deletion is still queued stays, whatever its age: the queue only names it, so without the row
// the server would never hear of either.
func (s *Store) Prune(
	ctx context.Context,
	workspaceID string,
	opts domain.PruneOptions,
) (int, error) {
	rules := []struct {
		apply bool
		where string
		limit any
	}{
		{opts.MaxAge > 0, `cached_at IS NULL AND started_at < :limit`, now() - opts.MaxAge.Milliseconds()},
		// Deleted rows come last, so they do not take the places of the ones still shown.
		{opts.MaxCount > 0, `seq IN (
			SELECT seq
			FROM (
				SELECT seq, row_number() OVER (
					PARTITION BY source
					ORDER BY deleted_at IS NOT NULL, started_at DESC, seq DESC) AS place
				FROM records
				WHERE workspace_id = :workspace AND cached_at IS NULL)
			WHERE place > :limit)`,
			opts.MaxCount},
		{opts.CacheAge > 0, `cached_at < :limit`, now() - opts.CacheAge.Milliseconds()},
		{opts.CacheCount > 0, `seq IN (
			SELECT seq
			FROM records
			WHERE workspace_id = :workspace AND cached_at IS NOT NULL
			ORDER BY cached_at DESC, seq DESC
			LIMIT -1 OFFSET :limit)`,
			opts.CacheCount},
	}
	total := 0
	for _, rule := range rules {
		if !rule.apply {
			continue
		}
		res, err := s.conn(ctx).ExecContext(ctx, `
		DELETE FROM records
		WHERE workspace_id = :workspace
		  AND id NOT IN (
			SELECT entity_id
			FROM sync_queue
			WHERE workspace_id = :workspace AND entity_type = :kind)
		  AND `+rule.where,
			sql.Named("workspace", workspaceID),
			sql.Named("kind", string(entityRecord)),
			sql.Named("limit", rule.limit))
		if err != nil {
			return total, fmt.Errorf("pruning the history of %s: %w", workspaceID, err)
		}
		count, err := res.RowsAffected()
		if err != nil {
			return total, fmt.Errorf("pruning the history of %s: %w", workspaceID, err)
		}
		total += int(count)
	}
	if total > 0 {
		if _, err := s.conn(ctx).ExecContext(ctx, vacuum); err != nil {
			return total, fmt.Errorf("reclaiming workspace: %w", err)
		}
	}
	return total, nil
}

// SaveFetched writes fetched remote record body payloads into the database on conflict ignore.
func (s *Store) SaveFetched(
	ctx context.Context,
	workspaceID, id string,
	fetched domain.RecordFetched,
) error {
	return s.inTx(ctx, fmt.Sprintf("keeping a fetched record %s", id), func(tx *writeTx) error {
		for side, body := range fetched.Bodies {
			if err := putBody(ctx, tx, id, side, body); err != nil {
				return err
			}
		}
		for _, report := range fetched.Scripts {
			if err := writeScriptRun(ctx, tx, workspaceID, report); err != nil {
				return err
			}
		}
		if fetched.Run != nil {
			if err := writeRun(ctx, tx, *fetched.Run); err != nil {
				return err
			}
		}
		return nil
	})
}
