-- Track whether each application is assigned to its freelancer.
ALTER TABLE applications
    ADD COLUMN IF NOT EXISTS assigned_ty BOOLEAN NOT NULL DEFAULT FALSE;

-- Backfill existing assignments by matching both the job and freelancer.
UPDATE applications AS a
SET assigned_ty = EXISTS (
    SELECT 1
    FROM job_assignments AS ja
    WHERE ja.job_id = a.job_id
      AND ja.freelancer_id = a.freelancer_id
);
