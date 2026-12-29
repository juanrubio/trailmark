package index

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"time"
)

// Snapshot is the index at one moment. What a scan writes meanwhile is
// not in it.
type Snapshot struct{ tx *sql.Tx }

// Snapshot starts reading at the present moment. Close ends it.
func (ix *Index) Snapshot(ctx context.Context) (*Snapshot, error) {
	tx, err := ix.reader.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("read index: %w", err)
	}
	// SQLite fixes the moment with the first read, not at the start.
	var any int
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sessions)`).Scan(&any); err != nil {
		tx.Rollback()
		return nil, fmt.Errorf("read index: %w", err)
	}
	return &Snapshot{tx: tx}, nil
}

// Close ends the snapshot.
func (s *Snapshot) Close() error { return s.tx.Rollback() }

// Sessions returns every session, newest activity first.
func (s *Snapshot) Sessions(ctx context.Context) ([]SessionRow, error) {
	return listSessions(ctx, s.tx, math.MaxInt32)
}

// Messages hands the messages of one session to visit, in order.
func (s *Snapshot) Messages(ctx context.Context, sourcePath string, visit func(TranscriptMessage) error) error {
	rows, err := s.tx.QueryContext(ctx, `SELECT seq, role, kind, text, ts, line, record_id FROM messages
		WHERE source_path = ? ORDER BY seq`, sourcePath)
	if err != nil {
		return fmt.Errorf("read session %s: %w", sourcePath, err)
	}
	defer rows.Close()
	for rows.Next() {
		var m TranscriptMessage
		var ts sql.NullInt64
		if err := rows.Scan(&m.Seq, &m.Role, &m.Kind, &m.Text, &ts, &m.Line, &m.RecordID); err != nil {
			return fmt.Errorf("read session %s: %w", sourcePath, err)
		}
		if ts.Valid {
			at := time.Unix(ts.Int64, 0)
			m.Timestamp = &at
		}
		if err := visit(m); err != nil {
			return err
		}
	}
	return rows.Err()
}
