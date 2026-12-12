# Nero Sandbox Benchmark Results

All numbers below were measured directly using [`scripts/run-benchmarks.sh`](../scripts/run-benchmarks.sh) with no synthetic estimates.

## Test Environment
- **Date**: 2026-12-10 UTC
- **OS / Kernel**: Linux 5.4.289 `aarch64` (Android container host)
- **CPUs**: 6 available to Go runtime (`GOMAXPROCS=6`)
- **Go Version**: `go1.27.5 android/arm64`
- **Build Flags**: `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w"`
- **Binary Size (including embedded React + TypeScript SPA & pure-Go SQLite)**: `16 MB`

## Measured Runtime Metrics

| Metric | Target | Measured | Status |
|--------|--------|----------|--------|
| Cold startup to `/api/v1/health` HTTP 200 | < 2,000 ms | **180 ms** | Met |
| Idle RSS (`VmRSS`) | < 50 MB | **16.1 MB** (`16,488 kB`) | Met |
| Threads at idle | — | **8** | — |

## Go Microbenchmarks (`go test -bench=. -benchmem -benchtime=2s ./benchmarks`)

### Latest Post-Optimization Results (2026-12-12, `GOMAXPROCS=8`, `android/arm64`)

Measured after adding SQLite v4 composite indexes, single-write `CreateMessageWithPayload` / `CreateUpdateWithPayload`, shallow-copy hot bot auth cache, SQL pushdown for `getUpdates`, zero-alloc UTF-16 `ExtractEntities`, fast-path token redaction, and event-driven assertion wakeups:

| Benchmark | Iterations | Latency | Throughput | Alloc / op | Allocs / op |
|-----------|------------|---------|------------|------------|-------------|
| `BenchmarkSendMessageAPI-8` (full HTTP POST `/bot<TOKEN>/sendMessage` + permission check + single-write SQLite WAL + Inspector record + Event Bus) | 2,419 | **0.93 ms/op** (`933,051 ns/op`) | ~1,072 req/s | 30,990 B | 381 |
| `BenchmarkListMessagesPagination-8` (50-message page over 2,000 persisted SQLite messages with `idx_messages_proj_chat_id`) | 3,091 | **0.75 ms/op** (`752,977 ns/op`) | ~1,328 queries/s | 77,501 B | 634 |
| `BenchmarkExtractEntities-8` (commands, mentions, hashtags, cashtags, URLs, emails with UTF-16 offsets) | 1,603,212 | **1.53 µs/op** (`1,531 ns/op`) | ~653,000 ops/s | 1,392 B | 4 |

### Baseline Results (2026-12-10, `GOMAXPROCS=6`)

| Benchmark | Iterations | Latency | Throughput | Alloc / op | Allocs / op |
|-----------|------------|---------|------------|------------|-------------|
| `BenchmarkSendMessageAPI-6` (full HTTP POST `/bot<TOKEN>/sendMessage` + permission check + SQLite WAL write + Inspector record + Event Bus) | 811 | **2.74 ms/op** | ~365 req/s | 36,220 B | 515 |
| `BenchmarkListMessagesPagination-6` (50-message page over 2,000 persisted SQLite messages) | 490 | **5.09 ms/op** | ~196 queries/s | 72,805 B | 628 |

## Reproducing Locally

```bash
./scripts/run-benchmarks.sh
```
