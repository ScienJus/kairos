package daemonobs

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"
)

// Result is the execution signal, independent of the business outcome.
func (e Event) Result() string {
	d := e.Details
	confirmed := d.Applied != nil && *d.Applied && d.Outcome != ""
	switch {
	case d.State == "lost":
		return "incident"
	case d.Reason == "core_rejected" && e.ClaimID == nil:
		return "declined"
	// Shutdown can race with reconciliation after Core committed the outcome.
	case d.Reason == "requested" && !confirmed:
		return "stopped"
	case d.Reason != "" && d.Reason != "requested":
		return "incident"
	case d.Outcome == "candidate_declined":
		return "declined"
	case confirmed:
		return "applied"
	default:
		return "unconfirmed"
	}
}

type Titles struct {
	WorkItemTitle *string `json:"work_item_title"`
	TaskTitle     *string `json:"task_title"`
}

type WorkRef struct{ WorkID, TaskID string }

type ActiveTitle struct {
	DispatchID string `json:"dispatch_id"`
	Titles
}

type View struct {
	Instance
	ActiveTitles []ActiveTitle `json:"active_titles"`
}

type Overview struct {
	View
	Dispatches int `json:"dispatches_24h"`
	Incidents  int `json:"incidents_24h"`
	Priority   int `json:"-"`
}

type Scope struct {
	InstanceID string
	AgentID    string
}

type Run struct {
	InstanceID string `json:"instance_id"`
	End        Event  `json:"end"`
	Result     string `json:"result"`
	Titles
}

func (r Run) Cursor() RunCursor {
	return RunCursor{ReceivedAt: *r.End.ReceivedAt, InstanceID: r.InstanceID, Sequence: r.End.Sequence}
}

type RunCursor struct {
	ReceivedAt time.Time `json:"received_at"`
	InstanceID string    `json:"instance_id"`
	Sequence   int64     `json:"sequence"`
}

type Bucket struct {
	Start      time.Time `json:"start"`
	Dispatches int       `json:"dispatches"`
	Incidents  int       `json:"incidents"`
}

type IncidentReason struct {
	Reason string `json:"reason"`
	Count  int    `json:"count"`
}

type Health struct {
	AsOf        time.Time        `json:"as_of"`
	Buckets     []Bucket         `json:"buckets"`
	Dispatches  int              `json:"dispatches"`
	Incidents   int              `json:"incidents"`
	Applied     int              `json:"applied"`
	Retried     int              `json:"retried"`
	Pauses      int              `json:"pauses"`
	Quarantined int              `json:"quarantined"`
	Consecutive int              `json:"consecutive_incidents"`
	LastApplied *time.Time       `json:"last_applied_at"`
	Reasons     []IncidentReason `json:"reasons"`
	HasGaps     bool             `json:"has_gaps"`
}

func (s *Service) titles(ctx context.Context, views []*View, runs []Run) error {
	refs := map[WorkRef]Titles{}
	for _, v := range views {
		for _, d := range v.ActiveDispatches {
			refs[workRef(&d.WorkItemID, d.TaskID)] = Titles{}
		}
	}
	for _, r := range runs {
		if r.End.WorkItemID != nil {
			refs[workRef(r.End.WorkItemID, r.End.TaskID)] = Titles{}
		}
	}
	if len(refs) > 0 {
		if err := s.store.LoadDaemonTitles(ctx, refs); err != nil {
			return err
		}
	}
	for _, v := range views {
		v.ActiveTitles = make([]ActiveTitle, 0, len(v.ActiveDispatches))
		for _, d := range v.ActiveDispatches {
			v.ActiveTitles = append(v.ActiveTitles, ActiveTitle{d.ID, refs[workRef(&d.WorkItemID, d.TaskID)]})
		}
	}
	for i, r := range runs {
		runs[i].Titles = refs[workRef(r.End.WorkItemID, r.End.TaskID)]
	}
	return nil
}

func workRef(work, task *string) WorkRef {
	ref := WorkRef{}
	if work != nil {
		ref.WorkID = *work
	}
	if task != nil {
		ref.TaskID = *task
	}
	return ref
}

func (s *Service) scope(ctx context.Context, id, scope string) (Scope, error) {
	if !uuidPattern.MatchString(id) || (scope != "instance" && scope != "agent") {
		return Scope{}, fmt.Errorf("%w: invalid instance or scope", ErrInvalid)
	}
	instance, err := s.store.GetDaemon(ctx, id)
	if err != nil {
		return Scope{}, err
	}
	if scope == "agent" {
		return Scope{AgentID: instance.AgentID}, nil
	}
	return Scope{InstanceID: id}, nil
}

func (s *Service) Runs(ctx context.Context, id, scope string, limit int, before *RunCursor) ([]Run, error) {
	if limit < 1 || limit > MaxPageLimit {
		return nil, fmt.Errorf("%w: invalid limit", ErrInvalid)
	}
	filter, err := s.scope(ctx, id, scope)
	if err != nil {
		return nil, err
	}
	since := s.now().UTC().Truncate(time.Microsecond).Add(-EventRetention)
	runs, err := s.store.ListDaemonRuns(ctx, filter, since, limit, before)
	if err != nil {
		return nil, err
	}
	if runs == nil {
		runs = []Run{}
	}
	return runs, s.titles(ctx, nil, runs)
}

func (s *Service) Health(ctx context.Context, id, scope, window string) (Health, error) {
	count, width := 24, time.Hour
	switch window {
	case "24h":
	case "7d":
		count, width = 7, 24*time.Hour
	default:
		return Health{}, fmt.Errorf("%w: window must be 24h or 7d", ErrInvalid)
	}
	filter, err := s.scope(ctx, id, scope)
	if err != nil {
		return Health{}, err
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	start := now.Add(-time.Duration(count) * width)
	h := Health{AsOf: now, Buckets: make([]Bucket, count), Reasons: []IncidentReason{}}
	counts := map[string]int{}
	for i := range h.Buckets {
		h.Buckets[i].Start = start.Add(time.Duration(i) * width)
	}
	// The store streams newest first. A simultaneous batch is ordered by sequence.
	h.HasGaps, err = s.store.WalkDaemonHealth(ctx, filter, start, now, func(e Event, result string) {
		switch e.Kind {
		case "admission_paused":
			h.Pauses++
		case "candidate_quarantined":
			h.Quarantined++
		case "dispatch_ended":
			b := &h.Buckets[min(count-1, int(e.ReceivedAt.Sub(start)/width))]
			b.Dispatches++
			if e.Details.Attempts != nil && *e.Details.Attempts > 1 {
				h.Retried++
			}
			if result == "incident" {
				if h.Dispatches == h.Consecutive {
					h.Consecutive++
				}
				b.Incidents++
				h.Incidents++
				reason := e.Details.Reason
				if reason == "" || reason == "requested" {
					reason = "lost"
				}
				counts[reason]++
			}
			if result == "applied" {
				h.Applied++
				if h.LastApplied == nil {
					h.LastApplied = e.ReceivedAt
				}
			}
			h.Dispatches++
		}
	})
	for reason, count := range counts {
		h.Reasons = append(h.Reasons, IncidentReason{reason, count})
	}
	slices.SortFunc(h.Reasons, func(a, b IncidentReason) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Reason, b.Reason))
	})
	return h, err
}

func (s *Service) Inspect(ctx context.Context, id string) (View, error) {
	instance, err := s.Get(ctx, id)
	if err != nil {
		return View{}, err
	}
	v := View{Instance: instance}
	err = s.titles(ctx, []*View{&v}, nil)
	return v, err
}
