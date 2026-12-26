# Performance evidence

These are local development measurements on Linux AMD64, Intel Core i7-14650HX, Go 1.27.5, GOMAXPROCS 4 for Go benchmarks. The machine exposes 24 logical CPUs. They are not Oracle ARM64 results. Each value below is the median of three short runs, not a production latency percentile. Data is synthetic. See [baseline](baseline.txt), [interval version](intervals.txt), [profile-guided version](results.txt) and [DOM observations](dom-results.txt).

|Workload|Baseline|After interval rewrite|After profiling|Final allocations per operation|
|---|---:|---:|---:|---:|
|Seven-day plan, 30 events|17.294 ms|0.253 ms|0.120 ms|401|
|Seven-day plan, 2,000 events|18.057 ms|0.979 ms|0.222 ms|401|
|366-day recurrence|0.121 ms|0.112 ms|0.107 ms|376|
|Decode 2,004 items|6.676 ms|5.698 ms|6.146 ms|2,057|
|Parallel file-store HTTP read|0.530 ms|0.171 ms|0.173 ms|153|
|Execute list, 500 fixture tasks|unmeasured|0.313 ms|0.387 ms|507|

The plan fixture has four 45-minute daily goals, one fixed event at the start and the remaining events in prior days. Historical size changes scanning cost. It does not simulate 2,000 simultaneous meetings. The parallel read runs four workers against 100 events and four goals, ignoring network and disk writes. Its ns/op is wall time divided by total operations. Execute uses in-memory RoundTripper responses. The small Execute difference between runs is not evidence of a regression by itself. Database timings and network costs remain unmeasured.

The initial planner allocated about 3.44 MB per plan. A profile after interval subtraction attributed roughly 56% of allocated bytes to Without and 56% of CPU samples to goalJobs. Avoiding reservation copies for new jobs, indexing linked sessions and tracking only possible generated-ID collisions reduced the larger fixture to about 105 KB allocated per operation. Bytes allocated over time do not measure resident memory.

```sh
. ./env.sh
go test -run '^$' -bench . -benchmem -benchtime=300ms -count=3 -cpu=4
go test -o .local-bench.test -run '^$' -bench '^BenchmarkPlan/2000$' -cpu=4 -benchtime=1s -memprofile=.local-alloc -cpuprofile=.local-cpu
go tool pprof -top -alloc_space .local-bench.test .local-alloc
go tool pprof -top .local-bench.test .local-cpu
LARGE_CALENDAR=1 npm run dom
```

The built React bundle in jsdom loaded the 2,004-item fixture in 113 ms at 1366px and 114 ms at 390px. Switching to month took 19 and 18 ms. Node heap readings were 37 and 30 MiB respectively. One sample per width, polling resolution 15 ms, includes in-process API and harness work. No layout, painting or iOS timing is implied. Main calendar and mini-calendar occurrence lists are memoized, and overlap widths are finalized once per connected group.

## Budgets to verify before public release

Keep this seven-day benchmark below 5 ms and 1 MB allocated per operation, and the gzipped initial JS under 180 KiB. Current build is about 148 KB gzipped. On the intended host target local API p95 below 250 ms, database read p95 below 100 ms at ten concurrent users, app RSS below 256 MiB at steady state and 95th percentile month switch below 150 ms on a physical phone. These are proposed acceptance thresholds. The host, database and phone thresholds have not been measured. If violated, inspect the full-state read and per-change snapshot size before replacing the placement heuristic.
