# ADR 0004: Synchronous all-node replication for the local cluster

- Status: Accepted for the first multi-node slice
- Date: 2026-12-30

## Context

Aegis now runs three local storage-node processes. An object should remain readable when one process stops, and the metadata must say which replicas were actually verified.

## Decision

The gateway uses rendezvous hashing to choose three healthy nodes from the configured set per chunk. It records a replica only after that node confirms the digest-checked write. The object is committed only after all three selected nodes acknowledge every chunk. Reads try recorded replicas until one returns bytes whose size and digest match. Garbage collection deletes the chunk from every configured node before deleting the metadata row.

## Consequences

This gives a clear local success rule and supports read failover after one node stops. It reduces write availability because one unavailable node blocks uploads. The four Compose nodes share one laptop, one Docker daemon, and one host failure domain. The fixed replication factor is three; it does not prove durable storage.
