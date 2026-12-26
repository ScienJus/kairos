package repository

import (
	"context"
	"database/sql"

	"github.com/ScienJus/kairos/internal/daemonobs"
)

func dispatchResult(e daemonobs.Event) any {
	if e.Kind == "dispatch_ended" {
		return e.Result()
	}
	return nil
}

// Read the previous immutable payloads in bounded batches. Both the upgrade
// and the live ingest path must use the same outcome classification.
func backfillDaemonEvents(ctx context.Context, tx *sql.Tx, d dialect) error {
	var id string
	var seq int64
	for {
		rows, err := tx.QueryContext(ctx, rebind(d, `SELECT instance_id, sequence, payload FROM daemon_events
   WHERE (instance_id,sequence) > (?,?) ORDER BY instance_id,sequence LIMIT 256`), id, seq)
		if err != nil {
			return err
		}
		type row struct {
			instance string
			sequence int64
			event    daemonobs.Event
		}
		var batch []row
		for rows.Next() {
			var raw string
			if err := rows.Scan(&id, &seq, &raw); err != nil {
				rows.Close()
				return err
			}
			event, err := decodeJSON[daemonobs.Event](raw)
			if err != nil {
				rows.Close()
				return err
			}
			batch = append(batch, row{id, seq, event})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(batch) == 0 {
			return nil
		}
		for _, r := range batch {
			if r.event.DispatchID == nil && r.event.Kind != "dispatch_ended" {
				continue
			}
			if _, err := tx.ExecContext(ctx, rebind(d, `UPDATE daemon_events SET dispatch_id=?, dispatch_result=? WHERE instance_id=? AND sequence=?`),
				optionalString(r.event.DispatchID), dispatchResult(r.event), r.instance, r.sequence); err != nil {
				return err
			}
		}
	}
}

// Registrations predating 010 kept capacity only in the immutable snapshot.
func backfillDaemonSlots(ctx context.Context, tx *sql.Tx, d dialect) error {
	type capacity struct {
		id    string
		slots int
	}
	var id string
	for {
		rows, err := tx.QueryContext(ctx, rebind(d, "SELECT id,payload FROM daemon_instances WHERE id > ? ORDER BY id LIMIT 256"), id)
		if err != nil {
			return err
		}
		var batch []capacity
		for rows.Next() {
			var raw string
			if err := rows.Scan(&id, &raw); err != nil {
				rows.Close()
				return err
			}
			v, err := decodeJSON[struct{ Slots int }](raw)
			if err != nil {
				rows.Close()
				return err
			}
			batch = append(batch, capacity{id, v.Slots})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, c := range batch {
			if _, err := tx.ExecContext(ctx, rebind(d, "UPDATE daemon_instances SET slots=? WHERE id=?"), c.slots, c.id); err != nil {
				return err
			}
		}
		if len(batch) < 256 {
			return nil
		}
	}
}
