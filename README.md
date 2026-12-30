# Aegis

Aegis is an educational object-storage project in Go. The first milestone is a local HTTP service backed by PostgreSQL and four disk-backed storage-node processes with a fixed replication factor of three. It is not production storage and does not claim full S3 compatibility or machine-level durability.

## Current slice

Implemented so far: local bucket create/delete, object PUT/GET/HEAD/DELETE, bucket and object listing, SHA-256 verification at the storage node and gateway, PostgreSQL metadata, and a 64 MiB request limit. Objects use FastCDC by default (256 KiB minimum, 1 MiB average, 4 MiB maximum; set `AEGIS_CHUNKING=fixed` in Compose to use the 1 MiB comparison baseline) with ordered manifests and SHA-256 chunk identity/integrity. Identical chunks are stored once by digest; deduplicated chunks are tracked by the manifest; unreachable chunks are held for a five-minute grace period before the gateway garbage collector reclaims them. The endpoint does not implement AWS Signature Version 4. Bindings are restricted to localhost by the Compose file.

## Run locally

Install and start Docker Desktop, then from this directory:

```sh
docker compose -f deploy/docker-compose.yml up --build
```

The gateway listens on `http://127.0.0.1:8080`. Basic smoke commands:

```sh
curl -i -X PUT http://127.0.0.1:8080/demo
printf 'hello aegis' | curl -i -X PUT --data-binary @- http://127.0.0.1:8080/demo/hello.txt
curl -i http://127.0.0.1:8080/demo/hello.txt
curl -i 'http://127.0.0.1:8080/demo?list-type=2'
curl -i -X DELETE http://127.0.0.1:8080/demo/hello.txt
```

Unit tests that do not need Docker:

```sh
go test ./...
```

With the Compose stack running, run the end-to-end HTTP checks:

```sh
python3 tests/integration/smoke.py
```

## Limitations

This is a local single-gateway, single-database system with four storage-node processes. Writes require the three rendezvous-selected healthy nodes to acknowledge each chunk. Reads can fall back to another verified replica. Replication factor is fixed at three for the local deployment. The gateway records node health and runs a durable repair-task loop that refills missing replicas onto healthy nodes. The four nodes share one host and are not independent failure domains. Object versioning, range reads, multipart upload, and SigV4 authentication are also not implemented. The fixed development database password is only for local Compose. Do not expose this service to a network.

CI runs Go formatting, race-enabled unit tests, `go vet`, and the local multi-node integration/failure checks.
