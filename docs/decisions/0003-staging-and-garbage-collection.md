# ADR 0003: Upload staging and delayed chunk garbage collection

- Status: Accepted for the local single-node implementation
- Date: 2026-12-30

## Context

Chunk bytes are written before an object manifest commits. Failed uploads can leave orphaned bytes, and deleting an object can make shared chunks unreachable. Deleting immediately is unsafe because an upload or read may still be using a chunk.

## Decision

Create a durable upload session before writing chunks. For each digest, insert a session-chunk intent and chunk metadata before sending bytes to the storage node, then mark the intent verified after the node acknowledges the digest-checked write. The final transaction verifies the session and staged chunks, updates the object head and ordered manifest, then removes the session. Failed requests remove their session; crashed sessions expire after one hour.

The gateway collector removes expired sessions, marks chunks unreachable, waits five minutes, then locks each eligible chunk row, deletes its bytes from the storage node, and removes its metadata in one transaction. Staging and collection both lock the chunk metadata row, so a concurrent upload cannot race a deletion. The grace interval exceeds the current storage request timeout and gives active reads time to finish.

## Consequences

Failed uploads remain invisible, and orphaned chunks are reclaimed after the grace period. Collection can be delayed while PostgreSQL or the storage node is unavailable. The collector and metadata database remain single points of failure. The five-minute grace period is a local design value, not a universal safety proof for future distributed reads; distributed nodes will need stronger leases or read pinning and new failure tests.
