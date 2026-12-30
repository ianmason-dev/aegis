# ADR 0004: Synchronous all-node replication for the local cluster

- Status: Accepted for the first multi-node slice
- Date: 2026-12-30

## Context

Aegis now runs three local storage-node processes. An object should remain readable when one process stops, and the metadata must say which replicas were actually verified.

## Decision

The gateway writes each SHA-256 chunk to every configured node and records a replica only after that node confirms the digest-checked write. The object is committed only after all configured nodes have acknowledged every chunk. Reads try recorded replicas until one returns bytes whose size and digest match. Garbage collection deletes the chunk from every configured node before deleting the metadata row.

## Consequences

This gives a clear local success rule and supports read failover after one node stops. It reduces write availability because one unavailable node blocks uploads. The three Compose nodes share one laptop, one Docker daemon, and one host failure domain. There is no automatic repair or node replacement yet, and all-replica replication is not a proof of durable storage.
