CREATE INDEX IF NOT EXISTS jobs_store_created_id_idx ON jobs (store_id, created_at DESC, id DESC);
