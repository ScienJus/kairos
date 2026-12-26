package daemonobs

import "testing"

func TestDispatchExecutionSignal(t *testing.T) {
	applied, notApplied, claim := true, false, "c"
	for _, tt := range []struct {
		name    string
		claim   *string
		details EventDetails
		want    string
	}{
		{"work failed", &claim, EventDetails{Outcome: "work_item_failure", Applied: &applied}, "applied"},
		{"needs human", &claim, EventDetails{Outcome: "human_intervention_required", Applied: &applied}, "applied"},
		{"retry requested", &claim, EventDetails{Outcome: "retryable_failure", Applied: &applied}, "applied"},
		{"missing acknowledgement", &claim, EventDetails{Outcome: "completed", Applied: &notApplied}, "unconfirmed"},
		{"incomplete", nil, EventDetails{}, "unconfirmed"},
		{"claim race", nil, EventDetails{Reason: "core_rejected"}, "declined"},
		{"declined", &claim, EventDetails{Outcome: "candidate_declined"}, "declined"},
		{"result rejected", &claim, EventDetails{Reason: "core_rejected"}, "incident"},
		{"requested stop", &claim, EventDetails{Reason: "requested"}, "stopped"},
		{"stop after Core acceptance", &claim, EventDetails{Reason: "requested", State: "finished", Outcome: "accept_completion", Applied: &applied}, "applied"},
		{"stop before confirmation", &claim, EventDetails{Reason: "requested", Outcome: "completed", Applied: &notApplied}, "stopped"},
		{"lost during shutdown", &claim, EventDetails{Reason: "requested", State: "lost"}, "incident"},
		{"lost", &claim, EventDetails{State: "lost"}, "incident"},
		{"protocol", &claim, EventDetails{Reason: "protocol_error"}, "incident"},
		{"lease", &claim, EventDetails{Reason: "lease_lost"}, "incident"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			event := Event{Kind: "dispatch_ended", ClaimID: tt.claim, Details: tt.details}
			if got := event.Result(); got != tt.want {
				t.Fatalf("result=%s want %s", got, tt.want)
			}
		})
	}
}
