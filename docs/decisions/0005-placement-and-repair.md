# ADR 0005: Rendezvous placement and durable repair tasks

- Status: Accepted for the local four-node cluster
- Date: 2026-12-30

## Context

Replicating every chunk to every configured node makes replacement impossible without changing the replication rule. A fixed local replication factor needs deterministic placement and a path to restore missing copies after a node stops.

## Decision

Select three nodes per chunk with rendezvous hashing over the chunk digest and stable node URL. Health checks persist `healthy` or `unavailable` state. Uploads require three healthy selected nodes. The controller detects chunks with fewer than three verified replicas among healthy nodes, writes them from a verified source to selected healthy targets, and records durable repair-task state and attempts.

## Consequences

Adding a node can change desired placement for some chunks; the controller can copy those chunks, but automated removal of extra replicas and a full rebalance plan are still missing. A single gateway currently owns health checks and repair execution. Four Compose nodes still share one host. The repair path must be fault-tested for repeated outages and interrupted node writes before making stronger recovery claims.
