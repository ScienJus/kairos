ALTER TABLE daemon_events ADD COLUMN dispatch_id TEXT;
-- +kairos StatementBreak
ALTER TABLE daemon_events ADD COLUMN dispatch_result TEXT;
-- +kairos StatementBreak
CREATE INDEX daemon_events_health_idx ON daemon_events (instance_id, received_at DESC, sequence DESC)
    WHERE kind IN ('dispatch_ended', 'admission_paused', 'candidate_quarantined');
-- +kairos StatementBreak
CREATE INDEX daemon_events_dispatch_idx ON daemon_events (instance_id, dispatch_id, sequence);
