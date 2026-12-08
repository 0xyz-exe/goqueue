-- +goose Up
CREATE TABLE queues (
    id text PRIMARY KEY,
    paused boolean NOT NULL DEFAULT false,
    max_attempts integer NOT NULL DEFAULT 5 CHECK (max_attempts BETWEEN 1 AND 100),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE workers (
    id text PRIMARY KEY,
    last_heartbeat_at timestamptz NOT NULL DEFAULT now(),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE jobs (
    id uuid PRIMARY KEY,
    queue_id text NOT NULL REFERENCES queues(id),
    task_type text NOT NULL CHECK (length(task_type) BETWEEN 1 AND 200),
    payload jsonb NOT NULL,
    payload_hash bytea NOT NULL CHECK (octet_length(payload_hash) = 32),
    priority integer NOT NULL DEFAULT 0 CHECK (priority BETWEEN -1000 AND 1000),
    status text NOT NULL CHECK (status IN ('pending','scheduled','running','retry_wait','completed','failed','cancelled','dead_lettered')),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    max_attempts integer NOT NULL CHECK (max_attempts BETWEEN 1 AND 100),
    run_at timestamptz NOT NULL DEFAULT now(),
    idempotency_scope text,
    idempotency_key text,
    worker_id text REFERENCES workers(id),
    generation bigint NOT NULL DEFAULT 0 CHECK (generation >= 0),
    lease_expires_at timestamptz,
    result jsonb,
    error_summary text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    started_at timestamptz,
    completed_at timestamptz,
    CHECK ((idempotency_scope IS NULL) = (idempotency_key IS NULL)),
    CHECK ((status = 'running') = (worker_id IS NOT NULL AND lease_expires_at IS NOT NULL))
);
CREATE UNIQUE INDEX jobs_idempotency_key_uq ON jobs(idempotency_scope, idempotency_key) WHERE idempotency_key IS NOT NULL;
CREATE INDEX jobs_claim_idx ON jobs(queue_id, priority DESC, run_at, created_at) WHERE status IN ('pending','scheduled','retry_wait');
CREATE INDEX jobs_lease_expiry_idx ON jobs(lease_expires_at) WHERE status = 'running';
CREATE INDEX jobs_history_idx ON jobs(queue_id, created_at DESC, id DESC);

CREATE TABLE job_attempts (
    id bigserial PRIMARY KEY,
    job_id uuid NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    generation bigint NOT NULL,
    worker_id text NOT NULL REFERENCES workers(id),
    status text NOT NULL CHECK (status IN ('running','completed','retry_wait','failed','cancelled','dead_lettered')),
    started_at timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    error_summary text,
    result jsonb,
    UNIQUE(job_id, generation)
);
CREATE INDEX job_attempts_job_idx ON job_attempts(job_id, generation);

-- +goose Down
DROP TABLE job_attempts;
DROP TABLE jobs;
DROP TABLE workers;
DROP TABLE queues;
