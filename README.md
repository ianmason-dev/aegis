# Aegis

![Go 1.25+](https://img.shields.io/badge/Go-1.25%2B-00ADD8?logo=go&logoColor=white)
![Project status](https://img.shields.io/badge/status-in%20development-yellow)
[![GitHub stars](https://img.shields.io/github/stars/ianmason-dev/aegis?style=social)](https://github.com/ianmason-dev/aegis/stargazers)

Aegis is a Go object-storage project exploring content-defined chunking, deduplication, replication, and repair. It exposes a small S3-style HTTP API and stores chunk bytes on separate storage-node processes.

> **Status:** active portfolio project. The local object API, chunking, upload staging, and garbage collection have passed earlier Compose smoke checks. The current four-node placement and repair changes still need a fresh end-to-end run; Docker Desktop on the development Mac is out of disk space. This project is not production storage and does not claim full S3 compatibility or machine-level durability.

## 🏗️ Architecture

```mermaid
flowchart LR
    Client[HTTP client / S3-style requests] --> Gateway[Aegis gateway<br/>Go]
    Gateway --> Meta[(PostgreSQL<br/>object heads and manifests)]
    Gateway --> N1[Storage node 1]
    Gateway --> N2[Storage node 2]
    Gateway --> N3[Storage node 3]
    Gateway --> N4[Storage node 4]
    N1 -. health and repair .-> Gateway
    N2 -. health and repair .-> Gateway
    N3 -. health and repair .-> Gateway
    N4 -. health and repair .-> Gateway
```

The gateway chunks uploads with FastCDC, identifies each chunk with SHA-256, and stores an ordered manifest in PostgreSQL. The local configuration has four storage nodes and a target replication factor of three. Uploads are designed to wait for three selected healthy replicas before committing the object. The gateway also tracks staged uploads and delays garbage collection of unreachable chunks for five minutes.

The four nodes run on one Docker host. They help test process failures, but they are not independent machine or disk failure domains. PostgreSQL and the gateway are single points of failure.

See the [architecture overview](docs/architecture/overview.md) and [decision records](docs/decisions/) for design details and trade-offs.

## 🚀 Quick start

Requirements: Go 1.25 or newer, Docker Desktop, and Docker Compose.

```sh
git clone https://github.com/ianmason-dev/aegis.git
cd aegis
docker compose -f deploy/docker-compose.yml up --build -d
```

The gateway binds to `127.0.0.1:8080`.

```sh
# Create a bucket
curl -i -X PUT http://127.0.0.1:8080/demo

# Upload and download an object
printf 'hello aegis\n' | curl -i -X PUT --data-binary @- \
  http://127.0.0.1:8080/demo/hello.txt
curl -i http://127.0.0.1:8080/demo/hello.txt

# List and delete
curl -i 'http://127.0.0.1:8080/demo?list-type=2'
curl -i -X DELETE http://127.0.0.1:8080/demo/hello.txt
curl -i -X DELETE http://127.0.0.1:8080/demo
```

Stop the services with `docker compose -f deploy/docker-compose.yml down`. Named volumes remain, so local data is preserved.

## ✅ Supported API subset

| Operation | Request | Notes |
| --- | --- | --- |
| Create bucket | `PUT /{bucket}` | Local bucket-name validation |
| List buckets | `GET /` | XML response |
| List objects | `GET /{bucket}?list-type=2` | Basic ListObjectsV2 response; no pagination yet |
| Upload object | `PUT /{bucket}/{key}` | 64 MiB limit; staged metadata commit |
| Read object | `GET /{bucket}/{key}` | Verifies chunk and whole-object digests |
| Check object | `HEAD /{bucket}/{key}` | Metadata and ETag |
| Delete object | `DELETE /{bucket}/{key}` | Physical chunk cleanup is delayed |
| Delete bucket | `DELETE /{bucket}` | Fails while objects remain |

The API does not implement AWS Signature Version 4. It is not suitable for network exposure. Multipart uploads, range reads, versioning, ACLs, encryption, and full S3 compatibility are not implemented.

## 🧪 Development checks

Unit tests run without Docker:

```sh
go test -race ./...
go vet ./...
```

With the Compose stack running, exercise round trips, deduplication, concurrent overwrites, replica failover, repair, garbage collection, and failed-upload visibility:

```sh
python3 tests/integration/smoke.py
```

Compare chunking and small-edit reuse with the deterministic Go benchmark:

```sh
go test ./benchmarks/chunking -run '^$' -bench . -benchmem -count 5
```

No benchmark results are claimed yet. See [benchmark methodology](benchmarks/README.md).

## ⚠️ Current limitations

- Four Compose nodes share one host and one Docker daemon.
- The target replication factor is fixed at three; placement changes and automatic removal of extra replicas are not implemented.
- Repair and corruption recovery need fresh verification and broader failure tests.
- The gateway and PostgreSQL are single points of failure.
- The local database password is for development only; there is no request authentication, TLS, encryption at rest, or secret management.
- A successful replica write is not a proof of long-term durability.
- Local multi-process tests do not demonstrate independent-machine resilience or internet-scale performance.

The running implementation checklist is in [docs/implementation-checklist.md](docs/implementation-checklist.md).
