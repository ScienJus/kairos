package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/ScienJus/kairos/internal/daemonobs"
)

var _ daemonobs.Store = (*SQLRepository)(nil)

func (r *SQLRepository) RegisterDaemon(ctx context.Context, value daemonobs.Instance) (daemonobs.Instance, bool, error) {
	value.ProcessStartedAt = normalizeTime(value.ProcessStartedAt)
	value.RegisteredAt = normalizeTime(value.RegisteredAt)
	value.LastReportAt = normalizeTime(value.LastReportAt)
	if value.Tags == nil {
		value.Tags = []string{}
	}
	if value.ActiveDispatches == nil {
		value.ActiveDispatches = []daemonobs.Dispatch{}
	}
	var result daemonobs.Instance
	var created bool
	err := r.withWriteTransaction(ctx, func(store *sqlStore) error {
		payload, err := json.Marshal(value)
		if err != nil {
			return err
		}
		query := rebind(r.dialect, `INSERT INTO daemon_instances
			(id, agent_id, registered_at, last_report_at, last_revision, lifecycle, health, active_count, slots, payload)
			VALUES (?, ?, ?, ?, 0, 'running', 'unknown', 0, ?, ?) ON CONFLICT (id) DO NOTHING`)
		res, err := store.tx.ExecContext(ctx, query, value.ID, value.AgentID, databaseTime(value.RegisteredAt), databaseTime(value.LastReportAt), value.Slots, string(payload))
		if err != nil {
			return normalizeError(err)
		}
		count, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if count == 1 {
			result, created = value, true
			return nil
		}
		existing, err := loadDaemon(ctx, store.tx, r.dialect, value.ID)
		if err != nil {
			return err
		}
		if existing.AgentID != value.AgentID || existing.Name != value.Name || existing.DaemonVersion != value.DaemonVersion ||
			existing.Adapter != value.Adapter || existing.Slots != value.Slots ||
			!existing.ProcessStartedAt.Equal(value.ProcessStartedAt) || !slices.Equal(existing.Tags, value.Tags) {
			return daemonobs.ErrConflict
		}
		result = existing
		return nil
	})
	return result, created, err
}

func (r *SQLRepository) SaveDaemonReport(ctx context.Context, agentID, id string, report daemonobs.Report, now time.Time) error {
	err := r.withWriteTransaction(ctx, func(store *sqlStore) error {
		query := "SELECT " + daemonColumns + " FROM daemon_instances WHERE id = ?"
		if r.dialect == dialectPostgres {
			query += " FOR UPDATE"
		}
		value, err := scanDaemon(store.tx.QueryRowContext(ctx, rebind(r.dialect, query), id))
		if err != nil {
			return err
		}
		if value.AgentID != agentID {
			return daemonobs.ErrForbidden
		}
		if report.ActiveCount > value.Slots || (value.Lifecycle == "stopped" && report.Lifecycle != "stopped" && report.Revision > value.LastRevision) {
			return daemonobs.ErrConflict
		}
		for _, event := range report.Events {
			event.ReceivedAt = nil
			payload, err := json.Marshal(event)
			if err != nil {
				return err
			}
			insert := rebind(r.dialect, `INSERT INTO daemon_events
				(instance_id, sequence, kind, occurred_at, received_at, work_item_id, task_id, claim_id, dispatch_id, dispatch_result, payload)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (instance_id, sequence) DO NOTHING`)
			_, err = store.tx.ExecContext(ctx, insert, id, event.Sequence, event.Kind, databaseTime(event.OccurredAt), databaseTime(now),
				optionalString(event.WorkItemID), optionalString(event.TaskID), optionalString(event.ClaimID), optionalString(event.DispatchID), dispatchResult(event), string(payload))
			if err != nil {
				return normalizeError(err)
			}
		}
		if report.Revision <= value.LastRevision {
			return nil
		}
		value.LastRevision = report.Revision
		value.LastReportAt = normalizeTime(now)
		value.Lifecycle = report.Lifecycle
		value.Health = report.Health
		value.ActiveCount = report.ActiveCount
		value.ActiveDispatches = append([]daemonobs.Dispatch{}, report.ActiveDispatches...)
		value.OmittedActiveCount = report.OmittedActiveCount
		// The counter describes the process lifetime, even when a later snapshot omits it.
		value.DroppedEvents = max(value.DroppedEvents, report.DroppedEvents)
		if report.Lifecycle == "stopped" && value.StoppedAt == nil {
			stopped := normalizeTime(now)
			value.StoppedAt = &stopped
		}
		payload, err := json.Marshal(value)
		if err != nil {
			return err
		}
		update := rebind(r.dialect, `UPDATE daemon_instances SET last_report_at = ?, stopped_at = ?, last_revision = ?, lifecycle = ?, health = ?, active_count = ?, payload = ? WHERE id = ?`)
		_, err = store.tx.ExecContext(ctx, update, databaseTime(value.LastReportAt), optionalTime(value.StoppedAt), value.LastRevision,
			value.Lifecycle, value.Health, value.ActiveCount, string(payload), id)
		return normalizeError(err)
	})
	return err
}

func optionalString(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func optionalTime(value *time.Time) any {
	if value == nil {
		return nil
	}
	return databaseTime(*value)
}

const daemonColumns = "id,agent_id,registered_at,last_report_at,stopped_at,last_revision,lifecycle,health,active_count,slots,payload"

// Keep the snapshot consistent with the columns used for ownership, ordering
// and lifecycle decisions on both reads and subsequent reports.
func scanDaemon(row interface{ Scan(...any) error }, extra ...any) (daemonobs.Instance, error) {
	// The overview left join yields one row with no instance when only the
	// summary matches. Single-instance reads still use sql.ErrNoRows.
	var id, agentID, lifecycle, health, raw sql.NullString
	var registered, last, stopped nullableScannedTime
	var revision, active, slots sql.NullInt64
	fields := []any{&id, &agentID, &registered, &last, &stopped, &revision, &lifecycle, &health, &active, &slots, &raw}
	err := row.Scan(append(fields, extra...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return daemonobs.Instance{}, daemonobs.ErrNotFound
	}
	if err != nil || !id.Valid {
		return daemonobs.Instance{}, normalizeError(err)
	}
	value, err := decodeJSON[daemonobs.Instance](raw.String)
	if err != nil {
		return daemonobs.Instance{}, err
	}
	value.ID, value.AgentID = id.String, agentID.String
	value.RegisteredAt, value.LastReportAt = registered.Time, last.Time
	value.StoppedAt = nil
	if stopped.Valid {
		value.StoppedAt = &stopped.Time
	}
	value.LastRevision, value.Lifecycle = revision.Int64, lifecycle.String
	value.Health, value.ActiveCount, value.Slots = health.String, int(active.Int64), int(slots.Int64)
	return value, nil
}

func loadDaemon(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, dialect dialect, id string) (daemonobs.Instance, error) {
	query := rebind(dialect, "SELECT "+daemonColumns+" FROM daemon_instances WHERE id = ?")
	return scanDaemon(db.QueryRowContext(ctx, query, id))
}

func (r *SQLRepository) GetDaemon(ctx context.Context, id string) (daemonobs.Instance, error) {
	return loadDaemon(ctx, r.db, r.dialect, id)
}

func (r *SQLRepository) ListDaemonEvents(ctx context.Context, id string, since time.Time, limit int, before int64, dispatchID string) ([]daemonobs.Event, error) {
	if _, err := r.GetDaemon(ctx, id); err != nil {
		return nil, err
	}
	query := "SELECT payload, received_at FROM daemon_events WHERE instance_id = ? AND received_at >= ?"
	args := []any{id, databaseTime(since)}
	if dispatchID != "" {
		query += " AND dispatch_id = ?"
		args = append(args, dispatchID)
	}
	if before > 0 {
		query += " AND sequence < ?"
		args = append(args, before)
	}
	query += " ORDER BY sequence DESC LIMIT ?"
	args = append(args, limit+1)
	rows, err := r.db.QueryContext(ctx, rebind(r.dialect, query), args...)
	if err != nil {
		return nil, normalizeError(err)
	}
	defer rows.Close()
	result := []daemonobs.Event{}
	for rows.Next() {
		var raw string
		var received scannedTime
		if err := rows.Scan(&raw, &received); err != nil {
			return nil, err
		}
		var value daemonobs.Event
		if err := json.Unmarshal([]byte(raw), &value); err != nil {
			return nil, err
		}
		value.ReceivedAt = &received.Time
		result = append(result, value)
	}
	return result, normalizeError(rows.Err())
}

func (r *SQLRepository) PruneDaemonObservations(ctx context.Context, now time.Time) error {
	for _, target := range []struct {
		query  string
		cutoff time.Time
	}{
		{"DELETE FROM daemon_events WHERE (instance_id, sequence) IN (SELECT instance_id, sequence FROM daemon_events WHERE received_at < ? ORDER BY received_at LIMIT 500)", now.Add(-daemonobs.EventRetention)},
		{"DELETE FROM daemon_instances WHERE id IN (SELECT id FROM daemon_instances WHERE last_report_at < ? ORDER BY last_report_at LIMIT 100)", now.Add(-90 * 24 * time.Hour)},
	} {
		for {
			var deleted int64
			err := r.withWriteTransaction(ctx, func(store *sqlStore) error {
				result, err := store.tx.ExecContext(ctx, rebind(r.dialect, target.query), databaseTime(target.cutoff))
				if err != nil {
					return normalizeError(err)
				}
				deleted, err = result.RowsAffected()
				return err
			})
			if err != nil {
				return fmt.Errorf("prune daemon observations: %w", err)
			}
			if deleted == 0 {
				break
			}
		}
	}
	return nil
}
