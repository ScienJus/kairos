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

// Compute totals and the selected page in one database snapshot. Keep the
// full instance payload out of the aggregation and load it only for page IDs.
func (r *SQLRepository) ListDaemons(ctx context.Context, f daemonobs.ListFilter) (daemonobs.OverviewPage, error) {
	args := []any{databaseTime(f.AsOf.Add(-24 * time.Hour)), databaseTime(f.AsOf),
		databaseTime(f.AsOf.Add(-daemonobs.EventRetention)), databaseTime(f.AsOf.Add(-daemonobs.StaleAfter))}
	query := `WITH stats AS (
   SELECT instance_id, COUNT(*) AS dispatches,
    COUNT(*) FILTER (WHERE dispatch_result='incident') AS incidents
   FROM daemon_events e WHERE e.kind='dispatch_ended' AND e.received_at >= ? AND e.received_at <= ?
    AND ` + firstEnd + ` GROUP BY e.instance_id
  ), fleet AS (
   SELECT i.id,i.last_report_at,i.active_count,i.slots,
    CASE WHEN i.lifecycle='stopped' THEN 'stopped'
         WHEN i.last_report_at < ? THEN 'stale' ELSE 'reporting' END AS connectivity,
    (i.lifecycle='running' AND i.health='paused') AS paused,
    COALESCE(stats.dispatches,0) AS dispatches, COALESCE(stats.incidents,0) AS incidents
   FROM daemon_instances i LEFT JOIN stats ON stats.instance_id=i.id WHERE 1=1`
	if f.AgentID != "" {
		query += " AND i.agent_id=?"
		args = append(args, f.AgentID)
	}
	if !f.IncludeHistory {
		query += " AND i.last_report_at>=?"
		args = append(args, databaseTime(f.Since))
	}
	rank := "0"
	if f.Attention {
		rank = `CASE WHEN connectivity='stopped' THEN 3 WHEN connectivity='stale' THEN 1
			WHEN paused OR incidents>0 THEN 0 ELSE 2 END`
	}
	// Two individually valid capacities can overflow a signed SQL SUM.
	// Use the console's numeric range for these display-only totals.
	query += `), totals AS (
   SELECT COUNT(*) AS total,
    COUNT(*) FILTER (WHERE connectivity='reporting') AS reporting,
    COUNT(*) FILTER (WHERE connectivity='reporting' AND paused) AS paused,
    COUNT(*) FILTER (WHERE connectivity='stale') AS stale,
    COUNT(*) FILTER (WHERE connectivity='stopped') AS stopped,
    COUNT(*) FILTER (WHERE incidents>0) AS affected,
    COALESCE(SUM(CAST(active_count AS DOUBLE PRECISION)) FILTER (WHERE connectivity='reporting'),0) AS used_slots,
    COALESCE(SUM(CAST(slots AS DOUBLE PRECISION)) FILTER (WHERE connectivity='reporting'),0) AS capacity
   FROM fleet
  ), ranked AS (
   SELECT *, ` + rank + ` AS priority FROM fleet WHERE 1=1`
	switch f.Status {
	case "paused":
		query += " AND connectivity='reporting' AND paused"
	case "incidents":
		query += " AND incidents>0"
	case "reporting", "stale", "stopped":
		query += " AND connectivity=?"
		args = append(args, f.Status)
	}
	query += "), page AS (SELECT id AS page_id,priority,dispatches,incidents FROM ranked WHERE 1=1"
	if c := f.Before; c != nil {
		query += " AND (priority>? OR (priority=? AND (last_report_at<? OR (last_report_at=? AND id>?))))"
		at := databaseTime(c.LastReportAt)
		args = append(args, c.Priority, c.Priority, at, at, c.ID)
	}
	query += ` ORDER BY priority,last_report_at DESC,id LIMIT ?)
  SELECT ` + daemonColumns + `, COALESCE(page.dispatches,0),COALESCE(page.incidents,0),COALESCE(page.priority,0),
    totals.total,totals.reporting,totals.paused,totals.stale,totals.stopped,totals.affected,totals.used_slots,totals.capacity
  FROM totals LEFT JOIN page ON TRUE LEFT JOIN daemon_instances i ON i.id=page.page_id
  ORDER BY page.priority,i.last_report_at DESC,i.id`
	rows, err := r.db.QueryContext(ctx, rebind(r.dialect, query), append(args, f.Limit+1)...)
	if err != nil {
		return daemonobs.OverviewPage{}, normalizeError(err)
	}
	defer rows.Close()
	var page daemonobs.OverviewPage
	s := &page.Summary
	for rows.Next() {
		var v daemonobs.Overview
		v.Instance, err = scanDaemon(rows, &v.Dispatches, &v.Incidents, &v.Priority,
			&s.Total, &s.Reporting, &s.Paused, &s.Stale, &s.Stopped, &s.Incidents, &s.ActiveCount, &s.Slots)
		if err != nil {
			return daemonobs.OverviewPage{}, err
		}
		if v.ID != "" {
			page.Data = append(page.Data, v)
		}
	}
	return page, rows.Err()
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
