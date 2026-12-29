CREATE TABLE artifacts_new (
    id TEXT PRIMARY KEY,
    work_item_id TEXT NOT NULL REFERENCES work_items (id),
    task_id TEXT REFERENCES tasks (id),
    claim_id TEXT REFERENCES claims (id),
    submission_id TEXT,
    name TEXT NOT NULL,
    uri TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    CONSTRAINT artifacts_provenance CHECK (
        (task_id IS NOT NULL AND claim_id IS NOT NULL) OR
        (task_id IS NULL AND claim_id IS NULL AND submission_id IS NULL)
    ),
    UNIQUE (submission_id, name)
);
-- +kairos StatementBreak
INSERT INTO artifacts_new (id, work_item_id, task_id, claim_id, submission_id, name, uri, created_at, updated_at)
SELECT id, work_item_id, task_id, claim_id, submission_id, name, uri, created_at, updated_at FROM artifacts;
-- +kairos StatementBreak
DROP TABLE artifacts;
-- +kairos StatementBreak
ALTER TABLE artifacts_new RENAME TO artifacts;
-- +kairos StatementBreak
CREATE INDEX artifacts_work_item_time_idx ON artifacts (work_item_id, created_at, id);
-- +kairos StatementBreak
CREATE INDEX artifacts_task_time_idx ON artifacts (task_id, created_at, id);
-- +kairos StatementBreak
CREATE INDEX artifacts_claim_submission_idx ON artifacts (claim_id, submission_id, id);
-- +kairos StatementBreak
CREATE INDEX artifacts_gc_idx
    ON artifacts (submission_id, created_at, claim_id, id);
-- +kairos StatementBreak
CREATE INDEX artifacts_uri_idx ON artifacts (uri);
-- +kairos StatementBreak
CREATE UNIQUE INDEX artifacts_input_name_idx ON artifacts (work_item_id, name) WHERE task_id IS NULL;
