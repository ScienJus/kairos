package repository

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/ScienJus/kairos/internal/daemonobs"
)

// A retransmission is already deduplicated by (instance_id, sequence).
// If more than one terminal event was reported for the same dispatch, use
// its first retained terminal sequence. Nil references never join each other.
const firstEnd = `NOT EXISTS (SELECT 1 FROM daemon_events prior
 WHERE prior.instance_id=e.instance_id AND prior.dispatch_id=e.dispatch_id
 AND prior.kind='dispatch_ended' AND prior.sequence<e.sequence AND prior.received_at>=?)`

func (r *SQLRepository) ListDaemons(ctx context.Context, f daemonobs.ListFilter) ([]daemonobs.Overview, error) {
	rank := "0"
	args := []any{databaseTime(f.AsOf.Add(-24 * time.Hour)), databaseTime(f.AsOf), databaseTime(f.AsOf.Add(-daemonobs.EventRetention))}
	if f.Attention {
		rank = `CASE WHEN i.lifecycle='stopped' THEN 3
    WHEN i.last_report_at < ? THEN 1
    WHEN i.health='paused' OR stats.incidents > 0 THEN 0 ELSE 2 END`
		args = append(args, databaseTime(f.AsOf.Add(-daemonobs.StaleAfter)))
	}
	query := `WITH stats AS (
   SELECT instance_id, COUNT(*) AS dispatches,
    SUM(CASE WHEN dispatch_result='incident' THEN 1 ELSE 0 END) AS incidents
   FROM daemon_events e WHERE e.kind='dispatch_ended' AND e.received_at >= ? AND e.received_at <= ?
    AND ` + firstEnd + ` GROUP BY e.instance_id
  ), ranked AS (
   SELECT i.*,
    COALESCE(stats.dispatches,0) AS dispatches, COALESCE(stats.incidents,0) AS incidents, ` + rank + ` AS priority
   FROM daemon_instances i LEFT JOIN stats ON stats.instance_id=i.id
  ) SELECT ` + daemonColumns + `,dispatches,incidents,priority FROM ranked WHERE 1=1`
	if f.AgentID != "" {
		query += " AND agent_id=?"
		args = append(args, f.AgentID)
	}
	if !f.IncludeHistory {
		query += " AND last_report_at>=?"
		args = append(args, databaseTime(f.Since))
	}
	if c := f.Before; c != nil {
		query += " AND (priority>? OR (priority=? AND (last_report_at<? OR (last_report_at=? AND id>?))))"
		at := databaseTime(c.LastReportAt)
		args = append(args, c.Priority, c.Priority, at, at, c.ID)
	}
	query += " ORDER BY priority,last_report_at DESC,id LIMIT ?"
	args = append(args, f.Limit+1)
	rows, err := r.db.QueryContext(ctx, rebind(r.dialect, query), args...)
	if err != nil {
		return nil, normalizeError(err)
	}
	defer rows.Close()
	var values []daemonobs.Overview
	for rows.Next() {
		var value daemonobs.Overview
		value.Instance, err = scanDaemon(rows, &value.Dispatches, &value.Incidents, &value.Priority)
		if err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

func scopePredicate(scope daemonobs.Scope) (string, string) {
	if scope.InstanceID != "" {
		return "i.id=?", scope.InstanceID
	}
	return "i.agent_id=?", scope.AgentID
}

func (r *SQLRepository) ListDaemonRuns(ctx context.Context, scope daemonobs.Scope, since time.Time, limit int, before *daemonobs.RunCursor) ([]daemonobs.Run, error) {
	predicate, id := scopePredicate(scope)
	query := `SELECT e.instance_id,e.payload,e.received_at,e.dispatch_result FROM daemon_events e
 JOIN daemon_instances i ON i.id=e.instance_id
 WHERE e.kind='dispatch_ended' AND ` + predicate + " AND e.received_at>=? AND " + firstEnd
	args := []any{id, databaseTime(since), databaseTime(since)}
	if before != nil {
		query += " AND (e.received_at,e.instance_id,e.sequence)<(?,?,?)"
		args = append(args, databaseTime(before.ReceivedAt), before.InstanceID, before.Sequence)
	}
	query += " ORDER BY e.received_at DESC,e.instance_id DESC,e.sequence DESC LIMIT ?"
	rows, err := r.db.QueryContext(ctx, rebind(r.dialect, query), append(args, limit+1)...)
	if err != nil {
		return nil, normalizeError(err)
	}
	defer rows.Close()
	var runs []daemonobs.Run
	for rows.Next() {
		var raw string
		var received scannedTime
		var run daemonobs.Run
		if err := rows.Scan(&run.InstanceID, &raw, &received, &run.Result); err != nil {
			return nil, err
		}
		run.End, err = decodeJSON[daemonobs.Event](raw)
		if err != nil {
			return nil, err
		}
		run.End.ReceivedAt = &received.Time
		runs = append(runs, run)
	}
	return runs, rows.Err()
}

func (r *SQLRepository) WalkDaemonHealth(ctx context.Context, scope daemonobs.Scope, start, end time.Time, visit func(daemonobs.Event, string)) (bool, error) {
	predicate, id := scopePredicate(scope)
	gaps, err := r.daemonGaps(ctx, predicate, id)
	if err != nil {
		return false, err
	}
	query := `SELECT e.payload,e.received_at,COALESCE(e.dispatch_result,'') FROM daemon_events e
 JOIN daemon_instances i ON i.id=e.instance_id WHERE ` + predicate + `
 AND e.received_at>=? AND e.received_at<=?
 AND e.kind IN ('dispatch_ended','admission_paused','candidate_quarantined')
 AND (e.kind!='dispatch_ended' OR ` + firstEnd + `)
 ORDER BY e.received_at DESC,e.instance_id DESC,e.sequence DESC`
	rows, err := r.db.QueryContext(ctx, rebind(r.dialect, query), id, databaseTime(start), databaseTime(end), databaseTime(end.Add(-daemonobs.EventRetention)))
	if err != nil {
		return false, normalizeError(err)
	}
	defer rows.Close()
	for rows.Next() {
		var raw, result string
		var received scannedTime
		if err := rows.Scan(&raw, &received, &result); err != nil {
			return false, err
		}
		event, err := decodeJSON[daemonobs.Event](raw)
		if err != nil {
			return false, err
		}
		event.ReceivedAt = &received.Time
		visit(event, result)
	}
	return gaps, rows.Err()
}

// dropped_events is cumulative for the lifetime of a process. The exact
// time of a gap is unknown, including for an older instance of this agent.
func (r *SQLRepository) daemonGaps(ctx context.Context, predicate, id string) (bool, error) {
	rows, err := r.db.QueryContext(ctx, rebind(r.dialect, "SELECT i.payload FROM daemon_instances i WHERE "+predicate), id)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return false, err
		}
		v, err := decodeJSON[daemonobs.Instance](raw)
		if err != nil {
			return false, err
		}
		if v.DroppedEvents > 0 {
			return true, nil
		}
	}
	return false, rows.Err()
}

// Resolve titles in batches for Human reads only. References are supplied
// by the reporter, so never associate a Task with an unrelated WorkItem.
func (r *SQLRepository) LoadDaemonTitles(ctx context.Context, refs map[daemonobs.WorkRef]daemonobs.Titles) error {
	var batch []daemonobs.WorkRef
	for ref := range refs {
		batch = append(batch, ref)
		if len(batch) == 200 {
			if err := r.loadTitleBatch(ctx, refs, batch); err != nil {
				return err
			}
			batch = batch[:0]
		}
	}
	if len(batch) > 0 {
		return r.loadTitleBatch(ctx, refs, batch)
	}
	return nil
}

func (r *SQLRepository) loadTitleBatch(ctx context.Context, refs map[daemonobs.WorkRef]daemonobs.Titles, batch []daemonobs.WorkRef) error {
	args := make([]any, 0, len(batch)*2)
	for _, ref := range batch {
		args = append(args, ref.WorkID, ref.TaskID)
	}
	values := strings.TrimSuffix(strings.Repeat("(?,?),", len(batch)), ",")
	query := fmt.Sprintf(`WITH refs(wid,tid) AS (VALUES %s)
  SELECT refs.wid,refs.tid,w.payload,t.payload
  FROM refs JOIN work_items w ON w.id=refs.wid
  LEFT JOIN tasks t ON t.id=refs.tid AND t.work_item_id=w.id`, values)
	rows, err := r.db.QueryContext(ctx, rebind(r.dialect, query), args...)
	if err != nil {
		return normalizeError(err)
	}
	defer rows.Close()
	for rows.Next() {
		var ref daemonobs.WorkRef
		var work string
		var task sql.NullString
		if err := rows.Scan(&ref.WorkID, &ref.TaskID, &work, &task); err != nil {
			return err
		}
		type title struct{ Title string }
		w, err := decodeJSON[title](work)
		if err != nil {
			return err
		}
		labels := daemonobs.Titles{WorkItemTitle: &w.Title}
		if task.Valid {
			t, err := decodeJSON[title](task.String)
			if err != nil {
				return err
			}
			labels.TaskTitle = &t.Title
		}
		refs[ref] = labels
	}
	return rows.Err()
}
