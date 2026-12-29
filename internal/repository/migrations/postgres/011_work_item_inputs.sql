ALTER TABLE artifacts
    ALTER COLUMN task_id DROP NOT NULL,
    ALTER COLUMN claim_id DROP NOT NULL,
    ADD CONSTRAINT artifacts_provenance CHECK (
        (task_id IS NOT NULL AND claim_id IS NOT NULL) OR
        (task_id IS NULL AND claim_id IS NULL AND submission_id IS NULL)
    );
-- +kairos StatementBreak
CREATE UNIQUE INDEX artifacts_input_name_idx ON artifacts (work_item_id, name) WHERE task_id IS NULL;
