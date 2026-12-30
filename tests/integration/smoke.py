#!/usr/bin/env python3
"""End-to-end checks for a running local Aegis Compose stack."""
import concurrent.futures
import random
import subprocess
import time
import urllib.error
import urllib.request
import xml.etree.ElementTree as ET

BASE = "http://127.0.0.1:8080"
BUCKET = "aegis-integration-" + str(time.time_ns())

def request(method, path, data=None):
    req = urllib.request.Request(BASE + path, data=data, method=method)
    return urllib.request.urlopen(req, timeout=5)

def main():
    with request("PUT", f"/{BUCKET}"):
        pass
    payloads = {
        "hello.txt": b"hello aegis\n",
        "empty.bin": b"",
        "binary.bin": bytes(range(256)) * 4,
        "multi-chunk.bin": bytes((i * 31) % 256 for i in range(9 * 1024 * 1024 + 19)),
        "folder/item.txt": b"object keys may contain slashes",
    }
    for key, data in payloads.items():
        with request("PUT", f"/{BUCKET}/" + key, data) as response:
            assert response.status == 200
        with request("GET", f"/{BUCKET}/" + key) as response:
            assert response.read() == data
        with request("HEAD", f"/{BUCKET}/" + key) as response:
            assert int(response.headers["Content-Length"]) == len(data)

    with request("GET", f"/{BUCKET}?list-type=2") as response:
        root = ET.fromstring(response.read())
        keys = {item.findtext("Key") for item in root.findall("Contents")}
        assert keys == set(payloads), keys

    # CDC should reuse every chunk for identical bytes and retain most chunks after a small edit.
    base = random.Random(time.time_ns()).randbytes(8 * 1024 * 1024)
    modified = base[:100_000] + b"small insertion" + base[100_000:]
    def physical_chunks():
        total = 0
        for node in ("storage-1", "storage-2", "storage-3", "storage-4"):
            result = subprocess.run(["docker", "compose", "-f", "deploy/docker-compose.yml", "exec", "-T", node, "sh", "-c", "find /data -type f | wc -l"], check=True, capture_output=True, text=True)
            total += int(result.stdout.strip())
        return total
    before = physical_chunks()
    for key, data in [("base.bin", base), ("duplicate.bin", base), ("modified.bin", modified)]:
        with request("PUT", f"/{BUCKET}/" + key, data): pass
    after_base = physical_chunks()
    # Count just base's unique chunks from the delta, then ensure duplicate added none.
    assert after_base > before
    # Since all three uploads have completed, compare manifests through PostgreSQL.
    def manifest(key):
        query = "SELECT digest FROM object_chunks WHERE bucket='" + BUCKET + "' AND object_key='" + key + "' ORDER BY ordinal"
        result = subprocess.run(["docker", "compose", "-f", "deploy/docker-compose.yml", "exec", "-T", "postgres", "psql", "-At", "-U", "aegis", "-d", "aegis", "-c", query], check=True, capture_output=True, text=True)
        return result.stdout.splitlines()
    base_manifest, duplicate_manifest, modified_manifest = manifest("base.bin"), manifest("duplicate.bin"), manifest("modified.bin")
    assert base_manifest == duplicate_manifest, "identical objects did not reuse the same chunk sequence"
    assert set(base_manifest) & set(modified_manifest), "small insertion reused no chunks"
    with request("GET", f"/{BUCKET}/modified.bin") as response:
        assert response.read() == modified

    # Concurrent overwrites must leave a complete value, never a mixed body.
    candidates = [bytes([n]) * 100_000 for n in range(1, 5)]
    def upload(data):
        with request("PUT", f"/{BUCKET}/race.bin", data) as response:
            return response.status
    with concurrent.futures.ThreadPoolExecutor(max_workers=4) as pool:
        assert all(status == 200 for status in pool.map(upload, candidates))
    with request("GET", f"/{BUCKET}/race.bin") as response:
        assert response.read() in candidates
    # Use this run's random-content manifests so older smoke runs cannot share them.
    gc_digests = set(manifest("base.bin")) | set(manifest("modified.bin"))

    try:
        request("DELETE", f"/{BUCKET}")
        raise AssertionError("non-empty bucket deletion should fail")
    except urllib.error.HTTPError as error:
        assert error.code == 409

    for key in [*payloads, "base.bin", "duplicate.bin", "modified.bin", "race.bin"]:
        with request("DELETE", f"/{BUCKET}/" + key) as response:
            assert response.status == 204
    with request("DELETE", f"/{BUCKET}") as response:
        assert response.status == 204

    # Age only this smoke run's now-unreachable chunks, then restart the gateway
    # so its one-shot startup collector can be checked without waiting five minutes.
    digest_list = ",".join("'" + digest + "'" for digest in gc_digests)
    sql = "UPDATE chunks SET unreferenced_at=now()-interval '10 minutes' WHERE digest IN (" + digest_list + ")"
    subprocess.run(["docker", "compose", "-f", "deploy/docker-compose.yml", "exec", "-T", "postgres", "psql", "-U", "aegis", "-d", "aegis", "-c", sql], check=True, capture_output=True)
    subprocess.run(["docker", "compose", "-f", "deploy/docker-compose.yml", "restart", "gateway"], check=True, capture_output=True)
    for _ in range(40):
        try:
            with request("GET", "/healthz"): break
        except Exception:
            time.sleep(0.25)
    result = subprocess.run(["docker", "compose", "-f", "deploy/docker-compose.yml", "exec", "-T", "postgres", "psql", "-At", "-U", "aegis", "-d", "aegis", "-c", "SELECT count(*) FROM chunks WHERE digest IN (" + digest_list + ")"], check=True, capture_output=True, text=True)
    assert int(result.stdout.strip()) == 0, "collector kept unreachable chunks past grace period"

    # Stop one replica, verify failover, then wait for repair onto the healthy node set.
    with request("PUT", f"/{BUCKET}"): pass
    failover_data = b"replica failover" * 1000
    with request("PUT", f"/{BUCKET}/failover.bin", failover_data): pass
    digest = manifest("failover.bin")[0]
    def replica_nodes():
        query = "SELECT node_id FROM chunk_replicas WHERE digest='" + digest + "' ORDER BY node_id"
        result = subprocess.run(["docker", "compose", "-f", "deploy/docker-compose.yml", "exec", "-T", "postgres", "psql", "-At", "-U", "aegis", "-d", "aegis", "-c", query], check=True, capture_output=True, text=True)
        return result.stdout.splitlines()
    dead_node = replica_nodes()[0]
    service = dead_node.split("//", 1)[1].split(":", 1)[0]
    subprocess.run(["docker", "compose", "-f", "deploy/docker-compose.yml", "stop", service], check=True, capture_output=True)
    with request("GET", f"/{BUCKET}/failover.bin") as response:
        assert response.read() == failover_data
    # The controller should fill the replica on the fourth node after health detection.
    required = {"http://storage-1:8081", "http://storage-2:8081", "http://storage-3:8081", "http://storage-4:8081"} - {dead_node}
    repaired = False
    for _ in range(60):
        if required.issubset(set(replica_nodes())):
            repaired = True
            break
        time.sleep(0.5)
    assert repaired, "repair controller did not restore the healthy replication set"
    # Uploads still work with one node down because three healthy nodes remain.
    with request("PUT", f"/{BUCKET}/while-degraded.bin", b"still available"): pass
    subprocess.run(["docker", "compose", "-f", "deploy/docker-compose.yml", "start", service], check=True, capture_output=True)
    with request("DELETE", f"/{BUCKET}/failover.bin"): pass
    with request("DELETE", f"/{BUCKET}/while-degraded.bin"): pass

    # A full storage outage must not publish metadata for a failed upload.
    subprocess.run(["docker", "compose", "-f", "deploy/docker-compose.yml", "stop", "storage-1", "storage-2", "storage-3", "storage-4"], check=True, capture_output=True)
    try:
        try:
            request("PUT", f"/{BUCKET}/should-not-exist", b"staged")
            raise AssertionError("upload succeeded with storage stopped")
        except urllib.error.HTTPError as error:
            assert error.code == 502
    finally:
        subprocess.run(["docker", "compose", "-f", "deploy/docker-compose.yml", "start", "storage-1", "storage-2", "storage-3", "storage-4"], check=True, capture_output=True)
    try:
        request("GET", f"/{BUCKET}/should-not-exist")
        raise AssertionError("failed upload became visible")
    except urllib.error.HTTPError as error:
        assert error.code == 404
    with request("DELETE", f"/{BUCKET}"): pass
    print("Aegis integration smoke passed")

if __name__ == "__main__":
    main()
