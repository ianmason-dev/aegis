# ADR 0002: FastCDC boundaries with SHA-256 chunk identity

- Status: Accepted for the chunking milestone
- Date: 2026-12-30

## Context

Fixed-size chunks are easy to implement, but an insertion near the beginning shifts all subsequent boundaries. Aegis needs repeatable chunk boundaries that allow unchanged regions to retain their identities after small edits.

## Decision

Use `github.com/jotfs/fastcdc-go` v0.2.0 for content-defined boundaries, configured with a 256 KiB minimum, 1 MiB average, and 4 MiB maximum. Keep SHA-256 over each chunk as the content identity and integrity check. Keep the whole-object SHA-256 as the user-facing ETag in this local API subset. Preserve a fixed-size mode with a 1 MiB chunk target as a controlled baseline. Chunk boundaries and content identity stay separate concerns.

## Alternatives

- Fixed-size chunks: retained as a baseline, but poor at finding unchanged regions after insertions/deletions.
- A custom rolling hash: rejected for now because implementing and validating a CDC algorithm would distract from the storage lifecycle; an established implementation is easier to review.
- Non-cryptographic identity hashes: rejected for object identity because they are not intended as integrity checks.

## Consequences and limits

FastCDC adds a dependency and makes chunk sizes variable. Chunking output depends on the configured parameters, so changing them later can affect deduplication and requires no assumption that old data will be rechunked automatically. This decision does not claim better performance or deduplication for all data; compressed or encrypted input may offer little reuse. Integration tests verify deterministic chunking, bounds, identical-object reuse, and reuse after a small insertion. A controlled benchmark will quantify the difference against fixed-size chunking later.
