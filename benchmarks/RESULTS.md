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

| Benchmark | Iterations | Latency | Throughput | Alloc / op | Allocs / op |
|-----------|------------|---------|------------|------------|-------------|
| `BenchmarkSendMessageAPI-6` (full HTTP POST `/bot<TOKEN>/sendMessage` + permission check + SQLite WAL write + Inspector record + Event Bus) | 811 | **2.74 ms/op** | ~365 req/s | 36,220 B | 515 |
| `BenchmarkListMessagesPagination-6` (50-message page over 2,000 persisted SQLite messages) | 490 | **5.09 ms/op** | ~196 queries/s | 72,805 B | 628 |

## Reproducing Locally

```bash
./scripts/run-benchmarks.sh
```
