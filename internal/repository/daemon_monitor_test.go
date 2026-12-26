package repository

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/ScienJus/kairos/internal/application"
	"github.com/ScienJus/kairos/internal/daemonobs"
	"github.com/ScienJus/kairos/internal/domain"
)

func TestDaemonMonitor(t *testing.T) {
	forEachSQLRepository(t, func(t *testing.T, repo *SQLRepository, _ func(*testing.T) *SQLRepository) {
		ctx := context.Background()
		def := repositoryBlackboardDefinition()
		if err := repo.CreateBlackboardDefinition(ctx, def); err != nil {
			t.Fatal(err)
		}
		service := repositoryTestService(t, repo)
		actor := application.Identity{Actor: domain.ActorRef{Kind: domain.ActorAgent, ID: "writer"}, Role: "generalist"}
		work, err := service.CreateWorkItem(ctx, application.CreateWorkItemCommand{Definition: def.Binding(), Identity: actor, Title: "发布文档", Goal: "Verify monitoring"})
		if err != nil {
			t.Fatal(err)
		}
		task, err := createBlackboardTaskForTest(service, ctx, application.CreateBlackboardTaskCommand{WorkItemID: work.ID, Identity: actor, Title: "写第一版", Executor: domain.ExecutorAgent})
		if err != nil {
			t.Fatal(err)
		}
		wid, tid := string(work.ID), string(task.ID)
		final := time.Date(2026, 10, 12, 13, 45, 0, 0, time.UTC)
		now := final.Add(-7 * 24 * time.Hour)
		obs := daemonobs.New(repo, func() time.Time { return now })
		const old = "10000000-0000-0000-0000-000000000001"
		const current = "20000000-0000-0000-0000-000000000002"
		const other = "30000000-0000-0000-0000-000000000003"
		const active = "40000000-0000-0000-0000-000000000004"
		for _, id := range []string{old, current, other} {
			agent := "writer"
			if id == other {
				agent = "another"
			}
			if _, _, err := obs.Register(ctx, agent, daemonobs.Registration{ID: id, Name: "shared", ProcessStartedAt: now, DaemonVersion: "dev", Adapter: "local", Slots: 2}); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_, _ = repo.db.ExecContext(ctx, rebind(repo.dialect, "DELETE FROM daemon_instances WHERE id=?"), id)
			})
		}
		event := func(seq int64, kind, dispatch string, d daemonobs.EventDetails) daemonobs.Event {
			e := daemonobs.Event{Kind: kind, Sequence: seq, OccurredAt: final.Add(12 * time.Hour), Details: d}
			if dispatch != "" {
				e.DispatchID = &dispatch
				e.WorkItemID = &wid
				e.TaskID = &tid
			}
			return e
		}
		report := func(id string, rev int64, events ...daemonobs.Event) {
			r := daemonobs.Report{Revision: rev, Lifecycle: "running", Health: "healthy", Events: events}
			agent := "writer"
			switch id {
			case old:
				r.DroppedEvents = 1
			case current:
				r.ActiveCount = 1
				r.ActiveDispatches = []daemonobs.Dispatch{{ID: active, WorkItemID: wid, TaskID: &tid, CandidateKind: "task", ClaimStatus: "not_attempted", State: "prepared", StartedAt: now}}
			case other:
				agent = "another"
			}
			if err := obs.Report(ctx, agent, id, r); err != nil {
				t.Fatal(err)
			}
		}
		applied, attempts := true, 3
		business := daemonobs.EventDetails{Outcome: "work_item_failure", Applied: &applied}
		incident := daemonobs.EventDetails{Reason: "runtime_failure", Attempts: &attempts}
		report(old, 1, event(1, "dispatch_ended", "shared", incident))
		now = final.Add(-24*time.Hour - time.Microsecond)
		report(old, 2, event(2, "dispatch_ended", "older", business))
		now = now.Add(time.Microsecond)
		report(old, 3, event(3, "dispatch_ended", "boundary", business))
		now = final
		report(other, 1, event(1, "dispatch_ended", "shared", business))
		report(current, 1, event(1, "dispatch_ended", "handled", business),
			event(2, "claim_acquired", "shared", daemonobs.EventDetails{}), event(3, "dispatch_ended", "shared", incident),
			event(4, "dispatch_ended", "other", incident), event(5, "candidate_quarantined", "other", daemonobs.EventDetails{}),
			event(6, "admission_paused", "", daemonobs.EventDetails{}))
		// Replays, late reports and even duplicate end markers must not inflate the count.
		report(current, 1, event(4, "dispatch_ended", "other", incident), event(7, "dispatch_ended", "shared", business))
		// Force another migration batch before the final terminal events.
		for batch := int64(0); batch < 6; batch++ {
			var events []daemonobs.Event
			for i := int64(0); i < 50; i++ {
				events = append(events, event(2+50*batch+i, "harness_started", "shutdown", daemonobs.EventDetails{}))
			}
			report(other, 2+batch, events...)
		}
		report(other, 8,
			event(302, "dispatch_ended", "shutdown", daemonobs.EventDetails{Outcome: "completed", Applied: &applied, Reason: "requested"}),
			event(303, "dispatch_ended", "", daemonobs.EventDetails{State: "lost", Reason: "requested"}),
			event(304, "dispatch_ended", "", daemonobs.EventDetails{}))
		check := func() {
			t.Helper()
			page, err := obs.List(ctx, daemonobs.ListFilter{Attention: true, Limit: 10})
			values := page.Data
			if err != nil {
				t.Fatal(err)
			}
			if page.Summary != (daemonobs.Summary{Total: 3, Reporting: 2, Stale: 1, Incidents: 2, ActiveCount: 1, Slots: 4}) {
				t.Fatalf("fleet summary=%+v", page.Summary)
			}
			if len(values) != 3 || values[0].ID != current || values[0].Dispatches != 3 || values[0].Incidents != 2 || values[1].ID != other || values[2].ID != old {
				t.Fatalf("overview=%+v", values)
			}
			if len(values[0].ActiveTitles) != 1 || values[0].ActiveTitles[0].TaskTitle == nil || *values[0].ActiveTitles[0].TaskTitle != task.Title {
				t.Fatalf("titles=%+v", values[0].ActiveTitles)
			}
			h, err := obs.Health(ctx, current, "instance", "24h")
			if err != nil || h.Dispatches != 3 || h.Applied != 1 || h.Incidents != 2 || h.Retried != 2 || h.Consecutive != 2 ||
				len(h.Reasons) != 1 || h.Reasons[0] != (daemonobs.IncidentReason{Reason: "runtime_failure", Count: 2}) ||
				h.Pauses != 1 || h.Quarantined != 1 || h.HasGaps || h.LastApplied == nil || !h.LastApplied.Equal(final) ||
				len(h.Buckets) != 24 || h.Buckets[23].Dispatches != 3 {
				t.Fatalf("instance health=%+v err=%v", h, err)
			}
			h, err = obs.Health(ctx, current, "agent", "24h")
			if err != nil || h.Dispatches != 4 || h.Buckets[0].Dispatches != 1 || !h.HasGaps {
				t.Fatalf("24h agent health=%+v err=%v", h, err)
			}
			h, err = obs.Health(ctx, current, "agent", "7d")
			if err != nil || h.Dispatches != 6 || h.Incidents != 3 || len(h.Buckets) != 7 || h.Buckets[0].Incidents != 1 {
				t.Fatalf("7d agent health=%+v err=%v", h, err)
			}
			h, err = obs.Health(ctx, other, "instance", "24h")
			if err != nil || h.Dispatches != 4 || h.Applied != 2 || h.Incidents != 1 || len(h.Reasons) != 1 || h.Reasons[0].Reason != "lost" {
				t.Fatalf("shutdown and unlinked endings: health=%+v err=%v", h, err)
			}
			linked, err := obs.DispatchEvents(ctx, other, 1, 0, "shutdown")
			if err != nil || len(linked) == 0 || linked[0].Sequence != 302 {
				t.Fatalf("late batch missing dispatch reference: %v %v", linked, err)
			}
			var cursor *daemonobs.RunCursor
			for index, want := range []int64{4, 3, 1, 3, 2, 1} {
				runs, err := obs.Runs(ctx, current, "agent", 1, cursor)
				if err != nil || len(runs) == 0 || runs[0].End.Sequence != want ||
					runs[0].WorkItemTitle == nil || *runs[0].WorkItemTitle != work.Title ||
					runs[0].TaskTitle == nil || *runs[0].TaskTitle != task.Title || (index >= 3) != (runs[0].InstanceID == old) {
					t.Fatalf("page %d: %+v %v", index, runs, err)
				}
				next := runs[0].Cursor()
				cursor = &next
			}
			events, err := obs.DispatchEvents(ctx, current, 10, 0, "shared")
			if err != nil || len(events) != 3 || events[2].Sequence != 2 {
				t.Fatalf("events=%+v err=%v", events, err)
			}
		}
		check()
		// Restore the 008 schema while retaining its original payloads, then upgrade in place.
		for _, sql := range []string{"DROP INDEX daemon_events_dispatch_idx", "DROP INDEX daemon_events_health_idx", "ALTER TABLE daemon_events DROP COLUMN dispatch_id", "ALTER TABLE daemon_events DROP COLUMN dispatch_result", "ALTER TABLE daemon_instances DROP COLUMN slots", "DELETE FROM schema_migrations WHERE version IN ('009_daemon_monitor','010_daemon_slots')"} {
			if _, err := repo.db.ExecContext(ctx, sql); err != nil {
				t.Fatal(err)
			}
		}
		if err := repo.migrate(ctx); err != nil {
			t.Fatal(err)
		}
		check()
		now = final.Add(time.Microsecond)
		h, err := obs.Health(ctx, current, "agent", "7d")
		if err != nil || h.Dispatches != 5 {
			t.Fatalf("beyond boundary=%+v err=%v", h, err)
		}
	})
}

func TestDaemonMonitoringBoundaries(t *testing.T) {
	forEachSQLRepository(t, func(t *testing.T, repo *SQLRepository, _ func(*testing.T) *SQLRepository) {
		ctx := context.Background()
		const id = "60000000-0000-0000-0000-000000000006"
		start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		now := start
		obs := daemonobs.New(repo, func() time.Time { return now })
		if _, _, err := obs.Register(ctx, "runner", daemonobs.Registration{ID: id, Name: "runner", ProcessStartedAt: now, DaemonVersion: "dev", Adapter: "local", Slots: 1}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = repo.db.ExecContext(ctx, rebind(repo.dialect, "DELETE FROM daemon_instances WHERE id=?"), id)
		})
		dispatch := "same-id"
		report := daemonobs.Report{Revision: 1, Lifecycle: "running", Health: "healthy", DroppedEvents: 2, Events: []daemonobs.Event{
			{Sequence: 1, Kind: "dispatch_ended", OccurredAt: start, DispatchID: &dispatch, Details: daemonobs.EventDetails{Reason: "requested"}},
		}}
		if err := obs.Report(ctx, "runner", id, report); err != nil {
			t.Fatal(err)
		}
		list := func() daemonobs.Overview {
			t.Helper()
			page, err := obs.List(ctx, daemonobs.ListFilter{AgentID: "runner", Attention: true, Limit: 1})
			rows := page.Data
			if err != nil || len(rows) != 1 {
				t.Fatalf("list: %v %v", rows, err)
			}
			return rows[0]
		}
		for _, tt := range []struct {
			delta time.Duration
			want  string
		}{{0, "reporting"}, {time.Nanosecond, "reporting"}, {time.Microsecond, "stale"}} {
			now = start.Add(45*time.Second + tt.delta)
			v, err := obs.Get(ctx, id)
			row := list()
			if err != nil || v.Connectivity != tt.want || row.Connectivity != tt.want || !v.AsOf.Equal(row.AsOf) {
				t.Errorf("at 45s+%v: detail=%s list=%s err=%v", tt.delta, v.Connectivity, row.Connectivity, err)
			}
		}

		// No pruning job has run. The earliest retained ending changes exactly
		// when the old event falls out of the read window.
		now = start.Add(30 * 24 * time.Hour)
		report.Revision++
		report.DroppedEvents = 0
		report.Events[0].Sequence = 2
		report.Events[0].Details.Reason = "runtime_failure"
		if err := obs.Report(ctx, "runner", id, report); err != nil {
			t.Fatal(err)
		}
		for _, tt := range []struct {
			delta             time.Duration
			events, incidents int
			seq               int64
		}{{0, 2, 0, 1}, {time.Microsecond, 1, 1, 2}} {
			now = start.Add(30*24*time.Hour + tt.delta)
			runs, err := obs.Runs(ctx, id, "instance", 10, nil)
			if err != nil || len(runs) != 1 || runs[0].End.Sequence != tt.seq {
				t.Errorf("at 30d+%v: runs=%v err=%v", tt.delta, runs, err)
			}
			events, err := obs.DispatchEvents(ctx, id, 10, 0, dispatch)
			if err != nil || len(events) != tt.events {
				t.Errorf("at 30d+%v: events=%d err=%v", tt.delta, len(events), err)
			}
			row := list()
			h, err := obs.Health(ctx, id, "instance", "24h")
			if err != nil || row.Incidents != tt.incidents || h.Incidents != tt.incidents || !h.HasGaps || row.DroppedEvents != 2 {
				t.Errorf("at 30d+%v: incidents=%d/%d gaps=%v dropped=%d err=%v", tt.delta, row.Incidents, h.Incidents, h.HasGaps, row.DroppedEvents, err)
			}
		}
	})
}

func TestDaemonStatusFilters(t *testing.T) {
	forEachSQLRepository(t, func(t *testing.T, repo *SQLRepository, _ func(*testing.T) *SQLRepository) {
		ctx := context.Background()
		end := time.Date(2026, 12, 1, 1, 0, 0, 0, time.UTC)
		now := end
		svc := daemonobs.New(repo, func() time.Time { return now })
		const old = "10000000-0000-0000-0000-000000000010"
		const stale = "10000000-0000-0000-0000-000000000011"
		const paused = "10000000-0000-0000-0000-000000000012"
		const stopping = "10000000-0000-0000-0000-000000000013"
		const stopped = "10000000-0000-0000-0000-000000000014"
		const agent = "filter-agent"
		add := func(id, life string, age time.Duration, incident bool) {
			t.Helper()
			now = end.Add(-age)
			_, _, err := svc.Register(ctx, agent, daemonobs.Registration{ID: id, Name: "worker", Slots: 3, DaemonVersion: "test", Adapter: "local", ProcessStartedAt: now})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_, _ = repo.db.ExecContext(ctx, rebind(repo.dialect, "DELETE FROM daemon_instances WHERE id=?"), id)
			})
			r := daemonobs.Report{Revision: 1, Health: "paused", Lifecycle: life, ActiveCount: 1, OmittedActiveCount: 1}
			if incident {
				r.Events = []daemonobs.Event{{Sequence: 1, Kind: "dispatch_ended", OccurredAt: now, Details: daemonobs.EventDetails{Reason: "lease_lost"}}}
			}
			if err := svc.Report(ctx, agent, id, r); err != nil {
				t.Fatal(err)
			}
		}
		add(old, "running", daemonobs.EventRetention+time.Microsecond, false)
		add(stale, "running", daemonobs.StaleAfter+time.Microsecond, true)
		add(paused, "running", daemonobs.StaleAfter, false)
		add(stopping, "stopping", 0, false)
		add(stopped, "stopped", 0, true)
		now = end
		want := daemonobs.Summary{Total: 4, Reporting: 2, Paused: 1, Stale: 1, Stopped: 1, Incidents: 2, ActiveCount: 2, Slots: 6}
		for status, ids := range map[string][]string{
			"all": {paused, stale, stopping, stopped}, "reporting": {paused, stopping}, "stale": {stale}, "paused": {paused}, "stopped": {stopped}, "incidents": {stale, stopped},
		} {
			f := daemonobs.ListFilter{Status: status, AgentID: agent, Limit: 1, Attention: true}
			for i := 0; i <= len(ids); i++ {
				page, err := svc.List(ctx, f)
				if err != nil || page.Summary != want || !page.AsOf.Equal(end) {
					t.Fatalf("%s summary %v err=%v", status, page.Summary, err)
				}
				if i == len(ids) {
					if page.Data == nil || len(page.Data) != 0 {
						t.Fatalf("%s after last: %v", status, page.Data)
					}
					break
				}
				if len(page.Data) == 0 || page.Data[0].ID != ids[i] {
					t.Fatalf("%s[%d]: %v", status, i, page.Data)
				}
				row := page.Data[0]
				f.Before = &daemonobs.InstanceCursor{Priority: row.Priority, ID: row.ID, LastReportAt: row.LastReportAt}
			}
		}
		page, err := svc.List(ctx, daemonobs.ListFilter{AgentID: agent, IncludeHistory: true, Limit: 10, Status: "stale"})
		if err != nil || page.Summary.Total != 5 || page.Summary.Stale != 2 || len(page.Data) != 2 || page.Data[1].ID != old {
			t.Fatalf("include history: %+v %v", page, err)
		}
	})
}

func TestDaemonSummaryLargeCapacity(t *testing.T) {
	forEachSQLRepository(t, func(t *testing.T, repo *SQLRepository, _ func(*testing.T) *SQLRepository) {
		ctx := context.Background()
		now := time.Now().UTC()
		obs := daemonobs.New(repo, func() time.Time { return now })
		// On 64-bit systems the total exceeds the signed BIGINT range.
		const capacity = math.MaxInt/2 + 1
		for _, id := range []string{"20000000-0000-0000-0000-000000000010", "20000000-0000-0000-0000-000000000011"} {
			_, _, err := obs.Register(ctx, "large-fleet", daemonobs.Registration{ID: id, ProcessStartedAt: now, DaemonVersion: "test", Adapter: "local", Slots: capacity})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				_, _ = repo.db.ExecContext(ctx, rebind(repo.dialect, "DELETE FROM daemon_instances WHERE id=?"), id)
			})
		}
		page, err := obs.List(ctx, daemonobs.ListFilter{AgentID: "large-fleet", Limit: 1})
		if err != nil || page.Summary.Reporting != 2 || page.Summary.Slots != 2*float64(capacity) {
			t.Fatalf("capacity summary=%+v err=%v", page.Summary, err)
		}
	})
}
