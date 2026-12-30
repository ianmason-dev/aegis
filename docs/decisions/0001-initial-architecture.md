# ADR 0001: Initial Aegis architecture

- Status: Accepted for the first implementation slice
- Date: 2026-12-30

## Context

Aegis needs a real, explainable object-storage core before distributed repair or broad S3 compatibility. The development host is macOS with Go and Docker Desktop installed. The Docker CLI was not initially on the shell PATH; a stable link now points to the installed app. The daemon is available and the first Compose stack has passed a live HTTP smoke check. The project must not confuse a local multi-process demonstration with independent-machine durability.

## Decisions

1. Use Go for the gateway and storage nodes.
2. Use PostgreSQL as the authority for committed metadata and Docker Compose for local reproducibility.
3. Store chunk bytes as files on storage nodes and store manifests/replica state in PostgreSQL.
4. Start with one gateway and one database; the current local cluster uses four storage-node processes with replication factor three, but all share one host failure domain.
5. Start with 4 MiB fixed-size chunks for correctness, SHA-256 for identity/integrity, then evaluate FastCDC in a later milestone.
6. Keep an object upload invisible until all required chunk writes are verified and one metadata transaction commits.
7. Use immutable object generations and an atomic object-head update for overwrite. Use reachability-based delayed garbage collection, not a mutable reference counter as the only safety mechanism.
8. Add rendezvous placement only when multiple nodes arrive; keep the initial node set fixed and avoid automatic rebalance.
9. Implement a small documented S3 subset and defer SigV4 until basic storage correctness is established.

## Consequences

This keeps the first slice small enough to test and explain while preserving a path to deduplication and replication. PostgreSQL and the gateway remain single points of failure. Fixed-size chunks initially have weaker deduplication after edits. Strict all-replica success in a later replicated mode can reduce write availability. These limits must be visible in docs and demos.

## Alternatives considered

- **Use MinIO or Ceph as the core:** rejected because that would not implement Aegis's storage path.
- **Build full S3 and distributed consensus first:** rejected as too broad and premature.
- **Use modulo placement:** simplest, but node-count changes remap most chunks.
- **Use a custom CDC algorithm immediately:** rejected until the basic upload/manifest lifecycle is correct; a maintained FastCDC implementation is the initial CDC candidate.
