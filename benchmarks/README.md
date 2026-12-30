# Aegis benchmarks

Do not treat a benchmark as a product claim. Retain the environment, command, raw output, and workload description with every result.

## Chunking and reuse baseline

The Go benchmark compares fixed-size 1 MiB chunks with FastCDC using a deterministic 32 MiB random corpus and a 64-byte insertion. It includes chunk-boundary calculation and SHA-256 fingerprinting, but excludes PostgreSQL, disk writes, network traffic, and compression. It reports throughput, chunk count, and bytes whose chunk digest appears in the unmodified input.

Run from the Aegis directory:

```sh
go test ./benchmarks/chunking -run '^$' -bench . -benchmem -count 5 | tee benchmarks/results/chunking-$(date +%Y%m%d-%H%M%S).txt
```

The first result has not been recorded. Do not compare runs from different machines or Go versions without labeling the environment.
