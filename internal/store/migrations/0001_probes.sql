-- One row per timed request. Times are unix milliseconds, durations are
-- microseconds. NULL phase durations mean the phase never ran.
CREATE TABLE probes (
    id            INTEGER PRIMARY KEY,
    target        TEXT    NOT NULL,
    region        TEXT    NOT NULL,
    started_at    INTEGER NOT NULL, -- probe's wall clock
    received_at   INTEGER NOT NULL, -- collector's wall clock
    dns_us        INTEGER,
    tcp_us        INTEGER,
    tls_us        INTEGER,
    ttfb_us       INTEGER,
    download_us   INTEGER,
    total_us      INTEGER NOT NULL,
    status        INTEGER NOT NULL,
    ok            INTEGER NOT NULL,
    proto         TEXT    NOT NULL,
    tls_version   TEXT    NOT NULL,
    remote_ip     TEXT    NOT NULL,
    bytes         INTEGER NOT NULL,
    error_phase   TEXT,
    error_timeout INTEGER,
    error_message TEXT,
    probe_version TEXT    NOT NULL,
    -- A retried delivery of the same batch must not double-count.
    UNIQUE (target, region, started_at)
) STRICT;

CREATE INDEX probes_started_at ON probes (started_at);
