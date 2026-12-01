package db

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	historyv1 "github.com/schemo-app/proto/go/history/v1"
	"github.com/schemo-app/proto/secret"

	"schemo/internal/domain"
)

// A sent request as history/v1 carries it: the record JSON, both bodies, and script reports when allowed.

// historyEntry reads a record and everything that hangs off it.
func historyEntry(
	ctx context.Context,
	q querier,
	record domain.Record,
	scopes domain.SyncScopes,
) (*historyv1.RecordEntry, error) {
	bodies, err := bodiesOf(ctx, q, record.ID)
	if err != nil {
		return nil, err
	}
	data, secrets, withheld, err := domain.RecordDocument(record)
	if err != nil {
		return nil, err
	}
	if !scopes.Secrets {
		var more []string
		if data, more, err = secret.Withhold(data, secrets); err != nil {
			return nil, fmt.Errorf("withholding the secrets of record %s: %w", record.ID, err)
		}
		withheld = append(withheld, more...)
	}

	entry := historyv1.RecordEntry_builder{
		Record: historyv1.Record_builder{
			Id:        record.ID,
			Source:    RecordSource(string(record.Source)),
			NodeId:    record.NodeID,
			RunId:     record.RunID,
			StartedAt: moment(record.StartedAt),
			Data:      data,
			Secrets:   secrets,
			Withheld:  withheld,
		}.Build(),
		Bodies: bodies,
	}
	// What the scripts reported is what a person lets out or keeps: the request itself is the record,
	// and it travels either way.
	if scopes.Runs {
		reports, err := scriptRuns(ctx, q, record.ID)
		if err != nil {
			return nil, err
		}
		for i := range reports {
			reports[i].RecordID = ""
		}
		if len(reports) > 0 {
			if entry.Scripts, err = json.Marshal(reports); err != nil {
				return nil, fmt.Errorf("encoding the reports of record %s: %w", record.ID, err)
			}
		}
	}
	return entry.Build(), nil
}

// runEntity is one collection run as `history/v1` carries it, once by its id however many records
// name it. Its rows name the records the run produced, and the records name it back.
func runEntity(
	ctx context.Context,
	q querier,
	id string,
	scopes domain.SyncScopes,
) (domain.SyncEntity, bool, error) {
	if !scopes.Runs {
		// A device that keeps its runs at home owes the server nothing about them.
		return domain.SyncEntity{}, false, nil
	}

	run, err := scanRun(q.QueryRowContext(ctx, selectRuns+` WHERE id = ?`, id))
	if err != nil {
		return absent(err, "run", id)
	}
	if run.Results, err = resultsOf(ctx, q, id); err != nil {
		return domain.SyncEntity{}, false, err
	}
	data, err := json.Marshal(run)
	if err != nil {
		return domain.SyncEntity{}, false, fmt.Errorf("encoding run %s: %w", id, err)
	}
	payload, err := proto.Marshal(historyv1.Run_builder{
		Id:           id,
		CollectionId: run.CollectionID,
		StartedAt:    moment(run.StartedAt),
		Data:         data,
	}.Build())
	if err != nil {
		return domain.SyncEntity{}, false, fmt.Errorf("encoding run %s: %w", id, err)
	}
	return envelope(domain.EntityRun, id, "", "run of "+run.CollectionID, 0, 0, false,
		run.StartedAt, run.StartedAt, payload), true, nil
}

// bodiesOf reads the two sides of a record. A body too large to keep whole was never kept whole,
// and the size beside it says what it really weighed.
func bodiesOf(ctx context.Context, q querier, recordID string) ([]*historyv1.RecordBody, error) {
	bodies, err := queryAll(ctx, q, func(row rowScanner) (*historyv1.RecordBody, error) {
		var (
			side      string
			content   []byte
			size      int64
			truncated bool
		)
		err := row.Scan(&side, &content, &size, &truncated)
		return historyv1.RecordBody_builder{
			Side: BodySide(side), Content: content, Size: size, Truncated: truncated,
		}.Build(), err
	}, `SELECT side, content, size, truncated FROM record_bodies WHERE record_id = ?`, recordID)
	if err != nil {
		return nil, fmt.Errorf("reading the bodies of %s: %w", recordID, err)
	}
	return bodies, nil
}

// moment is a moment kept as Unix milliseconds, as the contract carries it. A zero is left out
// rather than sent as 1970.
func moment(millis int64) *timestamppb.Timestamp {
	if millis == 0 {
		return nil
	}
	return timestamppb.New(time.UnixMilli(millis))
}
