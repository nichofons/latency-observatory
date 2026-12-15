# latency-observatory

[![CI](https://github.com/nichofons/latency-observatory/actions/workflows/ci.yml/badge.svg)](https://github.com/nichofons/latency-observatory/actions/workflows/ci.yml)

An always-on service that times HTTPS requests **phase by phase** (DNS, TCP,
TLS, time to first byte, download) to a fixed set of public endpoints from
three cloud regions, every minute. It keeps the history, publishes a live
dashboard, and runs against an SLO with alerting and written incident
reports.

The timing comes from [reqtrace](https://github.com/nichofons/reqtrace), my
HTTP phase-timing CLI, whose `trace` package the probes import.

> **Status:** milestone 1 of 6. The probe and collector run locally with
> SQLite storage. The dashboard (M2) and deployment (M3) come next; the
> dashboard screenshot and live link will be added here then.

![Architecture after all milestones](docs/diagrams/m5-x1.svg)

## Why phases?

An uptime check reports one number. Splitting a request into phases shows
*where* the time goes. Slow DNS points at the resolver. A slow TCP connect
points at distance or routing. Slow TLS can mean CPU or an extra round
trip. Slow TTFB is the server. Comparing those phases across regions and
CDNs is the point of the observatory, for example TLS from Frankfurt
compared with Oregon.

## Milestones

| | Milestone | State |
| --- | --- | --- |
| M0 | reqtrace's timing code as a public package ([nichofons/reqtrace#1](https://github.com/nichofons/reqtrace/pull/1)) | PR open |
| M1 | Probe runner, signed ingest, SQLite storage, CI | ✅ |
| M2 | Dashboard: p50/p95 per phase, region and target | |
| M3 | Terraform: Lambda probes in 3 regions, Lightsail collector, Litestream to S3 | |
| M4 | SLO with burn-rate alerts, status page, incident reports | |
| M5 | X1: a quantile XGBoost model of each probe's normal range, with SHAP explanations | |

Each milestone has its own diagram in [`docs/diagrams`](docs/diagrams/).

## Run it locally

Needs Go 1.26+.

```sh
export OBS_INGEST_SECRET=$(openssl rand -hex 32)

# Collector: listens on 127.0.0.1:8080, writes data/observatory.db
go run ./cmd/collector

# In another shell with the same secret: one probe run, reporting as Frankfurt
go run ./cmd/probe -region eu-central-1

# Or print a batch without a collector
go run ./cmd/probe -region eu-central-1 -dry-run
```

## Layout

```text
cmd/probe            probe runner CLI (local loop; Lambda entry point in M3)
cmd/collector        ingest API (dashboard from M2)
internal/config      the fixed target allow-list (targets.yaml), validated
internal/probe       times each target with reqtrace/trace, sends signed batches
internal/wire        batch format and HMAC signing
internal/collector   ingest handler: auth, validation, clock-skew checks
internal/store       SQLite schema, migrations, idempotent inserts
docs/design.md       design decisions and trade-offs
docs/diagrams        one architecture diagram per milestone
```

## Design

[docs/design.md](docs/design.md) covers the trade-offs:

- **Storage:** SQLite and Litestream, compared with Postgres and DynamoDB.
- **Scheduling:** Lambda and EventBridge, compared with a VM per region.
- **Clock skew between regions:** why phase durations are immune to it,
  and how start times are checked.
- **The planned SLO and burn-rate alerts.**
- **Security:** a fixed allow-list (no SSRF) and HMAC-signed ingest.
- **Costs and the wind-down plan.**

Two of the findings came from measuring rather than guessing. Probing
targets in parallel skewed the TTFB and DNS numbers, so the probes now run
the targets one at a time. Windows development machines also show timer
and DNS-cache artifacts that production on Linux shouldn't have.

## Being a polite client

Every target is a small resource (`robots.txt`, a 204 endpoint, or a trace
page), requested once per region per minute. The User-Agent links back to
this repository. Targets can only be added by changing
[`targets.yaml`](internal/config/targets.yaml) in a reviewed commit.

## Development

```sh
go test ./...            # unit + integration tests against local httptest servers
go test -race ./...      # needs cgo
golangci-lint run        # config in .golangci.yml
python docs/diagrams/gen.py   # regenerate the diagrams
```

## License

MIT
