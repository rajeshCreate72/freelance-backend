-- Keep only confirmed funding records. Unfunded jobs have no row here.
CREATE TABLE IF NOT EXISTS funded_jobs (
    job_id UUID PRIMARY KEY REFERENCES jobs(id),
    funded_amount_lamports BIGINT NOT NULL CHECK (funded_amount_lamports > 0),
    funded_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Preserve any funding already recorded in the old table.
DO $$
BEGIN
    IF to_regclass('public.job_escrows') IS NOT NULL THEN
        INSERT INTO funded_jobs (job_id, funded_amount_lamports)
        SELECT job_id, funded_amount_lamports
        FROM job_escrows
        WHERE funded_amount_lamports IS NOT NULL
        ON CONFLICT (job_id) DO NOTHING;

        DROP TABLE job_escrows;
    END IF;
END $$;
