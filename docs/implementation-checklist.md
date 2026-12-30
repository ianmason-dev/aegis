# Aegis implementation checklist

## Milestone 0 — architecture and feasibility

- [x] Inspect repository and development environment.
- [x] Define initial components, data model, consistency behavior, and failure model.
- [x] Compare chunking, hashing, and placement choices.
- [x] Record initial architecture decisions.
- [x] Confirm Docker Desktop and the CLI are installed; stable CLI and Compose links work.
- [ ] Confirm the Docker engine responds before Compose integration work.

## Milestone 1 — local object storage vertical slice

- [x] Create Go module and gateway/storage-node commands.
- [x] Add initial PostgreSQL schema for buckets, current object heads, whole-object chunks, and ordered manifests.
- [ ] Add generations, upload-session tracking, and replica metadata as later milestones require.
- [x] Implement one-node fixed-size chunk store with SHA-256 verification and ordered manifests.
- [x] Implement local bucket create/list/delete and PUT, GET, HEAD, DELETE, ListObjectsV2 subset.
- [x] Keep object metadata invisible until storage write succeeds and manifest metadata commits.
- [x] Add unit tests for digest validation, corruption detection, path validation, and path parsing.
- [x] Add a runnable end-to-end smoke test including concurrent overwrites and non-empty bucket deletion.
- [ ] Add automated PostgreSQL failure and corruption recovery tests.
- [x] Add Docker Compose setup.
- [x] Run Compose integration smoke checks.
- [ ] Verify with an AWS SDK/CLI.
- [x] Document supported operations and current security limitations.

## Milestone 2 — content-defined chunking and deduplication

- [x] Integrate FastCDC with 256 KiB minimum, 1 MiB average, 4 MiB maximum, plus a fixed-size comparison mode.
- [x] Add ordered chunk manifests and deduplication by SHA-256 digest.
- [x] Add durable upload-session staging references and delayed reachability-based chunk garbage collection with a five-minute grace period.
- [ ] Add direct collector fault tests for a node outage during deletion and a session/GC race.
- [x] Test deterministic bounds, insertion/deletion reuse, identical uploads, binary/empty files, concurrent overwrites, storage outage, and delete.
- [ ] Test concurrent overlapping uploads and garbage-collection races.
- [ ] Compare CDC with fixed-size chunking on controlled inputs.

## Later milestones

- [x] Three local storage-node processes with verified replica metadata.
- [x] Synchronous all-node replication and alternate-replica reads.
- [x] Deterministic rendezvous placement for a fixed replication factor of three.
- [x] Persist node health and durable repair tasks; refill under-replicated chunks onto healthy nodes.
- [ ] Add suspect-state hysteresis, bounded repair retries, and complete replacement-node failure tests.
- [x] Health checks and durable re-replication task loop.
- [ ] Test repair retries and restoration of a recovered node.
- [ ] Broader S3 compatibility and optional SigV4.
- [ ] Metrics, reproducible benchmarks, and portfolio documentation.
