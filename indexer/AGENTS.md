# Indexer Agents Guide

## Scope

This folder is the blockchain indexer. Prefer changes limited to `indexer/` unless an API contract or shared integration requires cross-service updates.

## What Lives Here

- `cmd/` - Cobra CLI entrypoints
- `api/` - HTTP API setup
- `internal/orchestrator/` - sync pipeline and reorg handling
- `internal/worker/` - block processing
- `internal/rpc/` - blockchain RPC client code
- `internal/storage/` - PostgreSQL access
- `internal/handlers/` - API handlers
- `internal/tools/postgres/` - SQL migrations

## Working Rules

- Keep `cmd/` thin; place business logic in `internal/`
- Preserve idempotent sparse block sync behavior: MMN omits finalized empty blocks, so `blocks.block_number` has gaps; never assume consecutive `+1` block numbers
- Persist sync progress in the PostgreSQL `cursors` table (`committer` and `poller` cursor types) rather than relying solely on `MAX(block_number)`
- `reorgHandler` is disabled by default for MMN (BFT finality + sparse non-empty blocks)
- Block detail API returns `prev_block_number` and `next_block_number` from nearest indexed non-empty blocks (`transaction_count > 0`) for explorer navigation
- When storage interfaces change, update mocks and affected tests
- When schema changes are made, include migrations and verify scans still match models
- Use structured logging with zerolog

## Commands

```bash
docker-compose up -d postgres
go build -o main -tags=production
./main migrate-postgres
./main orchestrator
./main api
./main sync-blocks
./main validate
./main validateAndFix
```

## Verify Before Finish

```bash
go test ./...
golangci-lint run
```
