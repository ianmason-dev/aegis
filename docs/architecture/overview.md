# Aegis architecture (initial design)

## What Aegis is

Aegis is a small object store. A user sends bytes with a bucket and object key, such as `photos/summer.jpg`. Aegis stores the bytes and lets the user retrieve or delete them later. The first goal is a correct local service with a documented subset of the S3 HTTP API. Later, separate storage-node processes will hold redundant copies and a controller will repair missing copies.

S3 is an HTTP API and object model, not a requirement to use Amazon's storage internals. “S3-compatible” here means that documented operations work with an AWS client; it does not mean every S3 feature is supported.

## Milestone 0 recommendation

Use Go for the gateway and storage-node processes, PostgreSQL for metadata, and ordinary files for chunk bytes. Run PostgreSQL and the nodes with Docker Compose for repeatable local development. Do not add gRPC, a monitoring stack, a dashboard, authentication, or multi-gateway coordination until the first object can be stored and read correctly.

The first vertical slice should support bucket creation, PUT, GET, list, and DELETE through a small documented HTTP API. Use one storage-node process; the first version began with fixed-size chunks, then the implementation advanced to FastCDC after its round-trip path passed. Keep the API handlers and chunk/storage logic in Go packages that can be tested without Docker; use PostgreSQL integration tests for transaction behavior. Then replace fixed-size chunk boundaries with FastCDC and add deduplication in the next milestone.

This plan favors a real end-to-end result over implementing all of S3 or distributed repair before we have a correct object lifecycle.

## Components and responsibilities

- **Gateway (`cmd/aegis-gateway`)** accepts HTTP requests, validates names and sizes, and coordinates uploads and reads. It is the only public service in the local deployment.
- **Object coordinator (`internal/coordinator`)** stages an upload, chunks and hashes data, asks nodes to store chunks, and commits the object manifest in PostgreSQL only when the required writes have succeeded.
- **Metadata (`internal/metadata`)** owns buckets, current object generations, ordered manifests, upload sessions, nodes, replica records, and repair jobs. PostgreSQL transactions protect visible object state.
- **Chunker and hashing (`internal/chunker`, `internal/hashing`)** turn a byte stream into chunk boundaries and SHA-256 identities. Boundary detection and identity are separate: FastCDC chooses boundaries; SHA-256 names and verifies chunk contents.
- **Storage node (`cmd/aegis-storage`, `internal/storage`)** stores and returns chunks by digest. It verifies that bytes match the requested digest. Its internal endpoint is not exposed to the host's public network.
- **Repair controller (`cmd/aegis-controller`, `internal/repair`)**, added after replication, checks node health and restores missing replicas from a verified copy.

The initial deployment has one gateway and one metadata database. Those are single points of failure. Three Dockerized storage-node processes on one laptop are useful for process and read-failover tests, but they are not three independent machines or failure domains.

## Data model

| Entity | Initial meaning |
| --- | --- |
| Bucket | A validated namespace for object keys. |
| Object key | A user-visible name scoped to a bucket. Never used directly as a host path. |
| Object generation | One immutable successful upload. Overwrite creates a new generation and atomically changes the current head. |
| Object manifest | Ordered list of chunk digests and lengths that reconstructs one generation. Empty objects have an empty manifest. |
| Chunk | Immutable bytes identified by SHA-256 digest and length. A digest match must still be checked against the actual bytes on read/write. |
| Upload session | Durable record of in-progress work with a lease/expiry, so incomplete uploads are invisible and can be cleaned up. |
| Storage node | Stable node ID, endpoint, and health state (`healthy`, `suspect`, `unavailable`, `recovering`). |
| Replica | A chunk's location on a node, plus write/verification state. Desired replicas and verified healthy replicas are counted separately. |
| Repair task | Durable, retryable work to restore a chunk's desired replica count. |

Physical chunks are stored bytes; a logical object is a manifest that points to chunks in order. An object ETag is an HTTP/client-facing value and is not automatically the SHA-256 of the whole object or any one chunk. A staged upload is not visible as an object. Deleting a logical object removes its current head; reclaiming chunk files happens later after reachability is checked.

## Upload, overwrite, delete, and garbage collection

An upload first creates an expiring upload session, then writes and verifies chunks, then commits the immutable generation and switches the object head in one PostgreSQL transaction. Until that transaction commits, GET and list do not expose the new generation. If a write or metadata commit fails, the previous head remains visible. Any chunk files left behind are harmless orphans, removed later by garbage collection.

For the local slice, the one storage node must confirm each chunk before metadata commit. With replication added, the initial policy should require all configured replicas to be written and verified before reporting success. This is strict and can reduce availability; a later quorum policy would need a separate, explicit durability argument. A node acknowledgement is not a permanent durability guarantee: a node can fail after acknowledging, which is why replica metadata, health checks, integrity checks, and repair are needed.

Concurrent overwrites are serialized by locking the `(bucket, key)` head row during the final transaction. A successful transaction wins; readers see either the old complete generation or the new complete generation, never a partially replaced manifest. An upload session and staged-chunk records protect in-flight chunks from garbage collection. The gateway runs a collector that removes expired sessions, marks chunks unreachable, waits five minutes, then deletes unreferenced chunk bytes and metadata while locking the chunk row. The grace period protects in-flight reads and allows safe retry behavior. A dedicated fault test for collector/node interruption remains outstanding. Do not maintain a naive mutable reference counter as the sole safety mechanism. Derive reachability from committed manifests and unexpired upload sessions, then delete only after a grace period and a transactionally claimed GC pass. This is slower than counters but easier to reason about for the first implementation.

Deleting an object removes its head transactionally. Existing chunk data may remain shared by another object or protected by an active upload, so physical deletion is asynchronous. GC rechecks reachability before deleting a file and replica row.

## Chunking and identity choices

- **Fixed-size chunks** are easy to implement and test. Inserting bytes near the start shifts later boundaries, so they often deduplicate poorly for edited files.
- **Content-defined chunking (CDC)** uses content-dependent boundaries. A small edit usually changes only nearby chunks, improving reuse, but it requires more implementation and test care.
- **Recommendation:** start with FastCDC for current content-defined chunking, with fixed-size chunking retained as the comparison baseline when the benchmark harness is added. Define min/target/max sizes and benchmark it against fixed-size chunking using the same inputs.
- **SHA-256** is slower than a non-cryptographic hash but is widely available and appropriate for chunk identity and integrity checks. Use SHA-256 to identify chunks. A faster rolling/non-cryptographic hash can later help choose CDC boundaries, but it must not become the integrity identity.
- **Content-addressed storage** names immutable chunk data by digest, so identical chunks share a physical copy. Hashes are not a substitute for verification: calculate the digest from bytes before accepting/storing them, and verify bytes when reading.

## Placement and replication

The current local slice writes synchronously to every configured storage node and records each verified replica. When configurable replication factors and changing topologies are added, use deterministic rendezvous (highest-random-weight) hashing over `(chunk digest, node ID)` to select the configured number of nodes. It is straightforward to implement and test, and adding a node tends to move fewer chunk assignments than modulo placement. Consistent hashing is also viable but adds ring/virtual-node concepts; modulo placement is simplest but reshuffles most assignments when the node count changes.

Any placement change can cause network traffic, temporary under-replication, duplicate work, and load imbalance. Start with a fixed node set and no automatic rebalancing. Persist the replica locations actually confirmed, not just the nodes the placement function wanted. Use bounded timeouts/retries and idempotent `put(digest, bytes)` operations.

## Consistency and failure model

Initial failure model: a process can stop, a request can time out, a node can be unreachable temporarily, bytes can be corrupted, and the gateway or PostgreSQL can be unavailable. The first local version does not claim to tolerate host, disk, or database loss. A timeout means “no response in time,” not proof that a node is permanently dead.

The gateway is single-writer for object operations. PostgreSQL is the authority for committed object heads and manifests. After a successful upload response, a subsequent GET through the same gateway sees the committed generation (read-after-write). Concurrent overwrite commits are serialized on the object head. If PostgreSQL is unavailable, operations requiring metadata fail; chunks on disk alone are not enough to serve an object. If one node is down, reads try another verified replica. The current replication factor is fixed at three. Writes fail unless all three configured nodes acknowledge each chunk. Automatic repair does not exist yet.

The current all-node policy only calls an upload successful after all configured nodes confirm each chunk and the manifest transaction commits. If one node acknowledges then fails before the commit, the coordinator may not know whether its write completed; retrying the same digest is safe, and unreferenced staged bytes can be garbage-collected. Replication improves availability but does not by itself prove durability. Local Docker Compose tests demonstrate process behavior, not machine-level resilience.

## S3 API scope

Initial documented subset: create/list buckets as needed for the demo, PUT Object, GET Object, HEAD Object, DELETE Object, and ListObjectsV2. Start without AWS Signature Version 4; bind locally and use explicit development credentials or no auth only in the local Compose network, documenting that this is not production security. Add official AWS SDK/CLI compatibility checks after the local API works. Unsupported features (multipart uploads, versioning, ACLs, policies, encryption, range requests, and full SigV4) must be listed explicitly until implemented and tested.

## Main correctness and security risks

1. Publishing an object before all its chunks and metadata are ready.
2. Garbage-collecting a shared chunk while an upload or overwrite is in flight.
3. Treating a digest as proof without hashing the actual bytes.
4. Path traversal or symlink attacks when mapping digests to files; paths must be derived only from validated digests and storage operations must avoid following attacker-controlled paths.
5. Acknowledging success before the stated replica policy is satisfied.
6. Retrying a timed-out write in a way that creates inconsistent replica metadata; writes and repair tasks must be idempotent.
7. Calling a transiently slow node dead and launching conflicting repairs.
8. Overstating what local containers, replication, or benchmarks demonstrate.

## Verification and next milestone

The Compose deployment now includes a gateway, PostgreSQL, and three storage nodes. It uses ordered FastCDC chunks with SHA-256 identity; integration checks cover identical-object chunk reuse and reuse after a small insertion. Docker Desktop and the CLI are installed on this Mac, and the Compose stack has passed live HTTP round trips. Unit tests that do not require Docker run on macOS with Go.

The local three-node slice now passes its current correctness tests. The next milestone is node health and durable repair; topology changes and cross-machine durability remain out of scope until that path is tested.
