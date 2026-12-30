package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/ian/aegis/internal/chunker"
	"github.com/ian/aegis/internal/placement"
	_ "github.com/jackc/pgx/v5/stdlib"
)

const maxObject = 64 << 20

var errStorageUnavailable = errors.New("storage node unavailable")
var errObjectTooLarge = errors.New("object exceeds 64 MiB limit")

var bucketPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)

type Gateway struct {
	DB                *sql.DB
	NodeURLs          []string
	Client            *http.Client
	Chunking          string
	ReplicationFactor int
}

func New(db *sql.DB, nodeURLs []string, mode string, replicationFactor int) *Gateway {
	clean := make([]string, 0, len(nodeURLs))
	for _, node := range nodeURLs {
		if node = strings.TrimRight(strings.TrimSpace(node), "/"); node != "" {
			clean = append(clean, node)
		}
	}
	if replicationFactor < 1 {
		replicationFactor = 1
	}
	return &Gateway{DB: db, NodeURLs: clean, Client: &http.Client{Timeout: 15 * time.Second}, Chunking: mode, ReplicationFactor: replicationFactor}
}
func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/healthz" {
		if g.DB.PingContext(r.Context()) != nil {
			http.Error(w, "metadata unavailable", 503)
			return
		}
		w.WriteHeader(200)
		return
	}
	bucket, key, ok := splitPath(r.URL.EscapedPath())
	if !ok {
		if r.URL.Path == "/" && r.Method == http.MethodGet {
			g.listBuckets(w, r)
			return
		}
		http.Error(w, "expected /bucket or /bucket/key", 400)
		return
	}
	if key == "" {
		g.bucket(w, r, bucket)
		return
	}
	g.object(w, r, bucket, key)
}
func splitPath(p string) (string, string, bool) {
	p = strings.TrimPrefix(p, "/")
	if p == "" {
		return "", "", false
	}
	a, b, has := strings.Cut(p, "/")
	bucket, e := url.PathUnescape(a)
	if e != nil {
		return "", "", false
	}
	key := ""
	if has {
		key, e = url.PathUnescape(b)
		if e != nil {
			return "", "", false
		}
	}
	return bucket, key, true
}
func (g *Gateway) bucket(w http.ResponseWriter, r *http.Request, b string) {
	if !bucketPattern.MatchString(b) {
		http.Error(w, "invalid bucket name", 400)
		return
	}
	switch r.Method {
	case http.MethodPut:
		_, err := g.DB.ExecContext(r.Context(), `INSERT INTO buckets(name) VALUES($1) ON CONFLICT DO NOTHING`, b)
		if err != nil {
			http.Error(w, "metadata unavailable", 503)
			return
		}
		w.WriteHeader(200)
	case http.MethodGet:
		if r.URL.Query().Get("list-type") != "2" {
			http.Error(w, "only ListObjectsV2 is supported", 400)
			return
		}
		g.listObjects(w, r, b)
	case http.MethodDelete:
		res, err := g.DB.ExecContext(r.Context(), `DELETE FROM buckets WHERE name=$1 AND NOT EXISTS(SELECT 1 FROM objects WHERE bucket=$1)`, b)
		if err != nil {
			http.Error(w, "metadata unavailable", 503)
			return
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			http.Error(w, "bucket missing or not empty", 409)
			return
		}
		w.WriteHeader(204)
	default:
		w.Header().Set("Allow", "PUT, GET, DELETE")
		http.Error(w, "method not allowed", 405)
	}
}
func (g *Gateway) object(w http.ResponseWriter, r *http.Request, b, k string) {
	if !bucketPattern.MatchString(b) || strings.Contains(k, "\x00") {
		http.Error(w, "invalid bucket or key", 400)
		return
	}
	switch r.Method {
	case http.MethodPut:
		sessionID, err := g.beginUpload(r.Context(), b, k)
		if err != nil {
			http.Error(w, "metadata unavailable", 503)
			return
		}
		finished := false
		defer func() {
			if !finished {
				_ = g.abortUpload(context.Background(), sessionID)
			}
		}()
		etag, total, chunks, err := g.storeBody(r.Context(), sessionID, r.Body)
		if err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, errStorageUnavailable) {
				status = http.StatusBadGateway
			}
			if errors.Is(err, errObjectTooLarge) {
				status = http.StatusRequestEntityTooLarge
			}
			http.Error(w, err.Error(), status)
			return
		}
		if err := g.commit(r.Context(), sessionID, b, k, etag, total, chunks); err != nil {
			http.Error(w, "metadata commit failed", 503)
			return
		}
		finished = true
		w.Header().Set("ETag", `"`+etag+`"`)
		w.WriteHeader(200)
	case http.MethodGet, http.MethodHead:
		var etag string
		var size int64
		err := g.DB.QueryRowContext(r.Context(), `SELECT digest,size FROM objects WHERE bucket=$1 AND object_key=$2`, b, k).Scan(&etag, &size)
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, "metadata unavailable", 503)
			return
		}
		w.Header().Set("ETag", `"`+etag+`"`)
		w.Header().Set("Content-Length", fmt.Sprint(size))
		if r.Method == http.MethodHead {
			w.WriteHeader(200)
			return
		}
		body, err := g.readObject(r.Context(), b, k, etag, size)
		if err != nil {
			http.Error(w, "stored object unavailable or corrupt", 502)
			return
		}
		_, _ = w.Write(body)
	case http.MethodDelete:
		res, err := g.DB.ExecContext(r.Context(), `DELETE FROM objects WHERE bucket=$1 AND object_key=$2`, b, k)
		if err != nil {
			http.Error(w, "metadata unavailable", 503)
			return
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(204)
	default:
		w.Header().Set("Allow", "PUT, GET, HEAD, DELETE")
		http.Error(w, "method not allowed", 405)
	}
}

type manifestChunk struct {
	digest string
	size   int64
}

func (g *Gateway) storeBody(ctx context.Context, sessionID string, body io.Reader) (string, int64, []manifestChunk, error) {
	if len(g.NodeURLs) == 0 {
		return "", 0, nil, fmt.Errorf("%w: no storage nodes configured", errStorageUnavailable)
	}
	healthy, err := g.healthyNodeURLs(ctx)
	if err != nil {
		return "", 0, nil, err
	}
	if len(healthy) < g.ReplicationFactor {
		return "", 0, nil, fmt.Errorf("%w: need %d healthy nodes, have %d", errStorageUnavailable, g.ReplicationFactor, len(healthy))
	}
	limited := io.LimitReader(body, maxObject+1)
	c, err := chunker.New(limited, g.Chunking)
	if err != nil {
		return "", 0, nil, err
	}
	whole := sha256.New()
	var total int64
	var chunks []manifestChunk
	for {
		part, nextErr := c.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			return "", 0, nil, nextErr
		}
		data := part.Data
		if total+int64(len(data)) > maxObject {
			return "", 0, nil, errObjectTooLarge
		}
		_, _ = whole.Write(data)
		total += int64(len(data))
		sum := sha256.Sum256(data)
		digest := hex.EncodeToString(sum[:])
		ordinal := len(chunks)
		if err := g.stageChunk(ctx, sessionID, ordinal, digest, int64(len(data))); err != nil {
			return "", 0, nil, err
		}
		for _, nodeURL := range placement.Select(digest, healthy, g.ReplicationFactor) {
			req, reqErr := http.NewRequestWithContext(ctx, http.MethodPut, nodeURL+"/chunks/"+digest, bytes.NewReader(data))
			if reqErr != nil {
				return "", 0, nil, reqErr
			}
			resp, reqErr := g.Client.Do(req)
			if reqErr != nil {
				return "", 0, nil, fmt.Errorf("%w: %v", errStorageUnavailable, reqErr)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusCreated {
				return "", 0, nil, fmt.Errorf("%w: rejected chunk", errStorageUnavailable)
			}
			if err := g.recordReplica(ctx, digest, nodeURL); err != nil {
				return "", 0, nil, err
			}
		}
		if err := g.verifyStagedChunk(ctx, sessionID, ordinal); err != nil {
			return "", 0, nil, err
		}
		chunks = append(chunks, manifestChunk{digest: digest, size: int64(len(data))})
	}
	return hex.EncodeToString(whole.Sum(nil)), total, chunks, nil
}

func (g *Gateway) beginUpload(ctx context.Context, b, k string) (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	id := hex.EncodeToString(raw[:])
	_, err := g.DB.ExecContext(ctx, `INSERT INTO upload_sessions(id,bucket,object_key,expires_at) VALUES($1,$2,$3,now()+interval '1 hour')`, id, b, k)
	return id, err
}
func (g *Gateway) abortUpload(ctx context.Context, id string) error {
	_, err := g.DB.ExecContext(ctx, `DELETE FROM upload_sessions WHERE id=$1`, id)
	return err
}
func (g *Gateway) stageChunk(ctx context.Context, session string, ordinal int, digest string, size int64) error {
	tx, err := g.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO chunks(digest,size,unreferenced_at) VALUES($1,$2,NULL) ON CONFLICT(digest) DO UPDATE SET unreferenced_at=NULL WHERE chunks.size=EXCLUDED.size`, digest, size)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errors.New("digest is already registered with a different size")
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO upload_session_chunks(session_id,ordinal,digest,chunk_size) VALUES($1,$2,$3,$4)`, session, ordinal, digest, size); err != nil {
		return err
	}
	return tx.Commit()
}
func (g *Gateway) recordReplica(ctx context.Context, digest, nodeURL string) error {
	_, err := g.DB.ExecContext(ctx, `INSERT INTO chunk_replicas(digest,node_id) VALUES($1,$2) ON CONFLICT(digest,node_id) DO UPDATE SET verified_at=now()`, digest, nodeURL)
	return err
}
func (g *Gateway) verifyStagedChunk(ctx context.Context, session string, ordinal int) error {
	res, err := g.DB.ExecContext(ctx, `UPDATE upload_session_chunks SET verified=true WHERE session_id=$1 AND ordinal=$2`, session, ordinal)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return errors.New("staged upload record disappeared")
	}
	return nil
}
func (g *Gateway) commit(ctx context.Context, sessionID, b, k, etag string, size int64, manifest []manifestChunk) error {
	tx, err := g.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var session string
	if err = tx.QueryRowContext(ctx, `SELECT id FROM upload_sessions WHERE id=$1 AND bucket=$2 AND object_key=$3 AND expires_at>now() FOR UPDATE`, sessionID, b, k).Scan(&session); err != nil {
		return err
	}
	var staged int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM upload_session_chunks WHERE session_id=$1 AND verified=true`, sessionID).Scan(&staged); err != nil {
		return err
	}
	if staged != len(manifest) {
		return errors.New("not all upload chunks were verified")
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO objects(bucket,object_key,digest,size) VALUES($1,$2,$3,$4) ON CONFLICT(bucket,object_key) DO UPDATE SET digest=EXCLUDED.digest,size=EXCLUDED.size,updated_at=now()`, b, k, etag, size); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM object_chunks WHERE bucket=$1 AND object_key=$2`, b, k); err != nil {
		return err
	}
	for i, chunk := range manifest {
		if _, err = tx.ExecContext(ctx, `UPDATE chunks SET unreferenced_at=NULL WHERE digest=$1 AND size=$2`, chunk.digest, chunk.size); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO object_chunks(bucket,object_key,ordinal,digest,chunk_size) VALUES($1,$2,$3,$4,$5)`, b, k, i, chunk.digest, chunk.size); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM upload_sessions WHERE id=$1`, sessionID); err != nil {
		return err
	}
	return tx.Commit()
}

func (g *Gateway) readObject(ctx context.Context, b, k, etag string, size int64) ([]byte, error) {
	rows, err := g.DB.QueryContext(ctx, `SELECT digest,chunk_size FROM object_chunks WHERE bucket=$1 AND object_key=$2 ORDER BY ordinal`, b, k)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	data := make([]byte, 0, size)
	whole := sha256.New()
	for rows.Next() {
		var digest string
		var chunkLen int64
		if err := rows.Scan(&digest, &chunkLen); err != nil {
			return nil, err
		}
		chunk, err := g.readChunk(ctx, digest, chunkLen)
		if err != nil {
			return nil, err
		}
		_, _ = whole.Write(chunk)
		data = append(data, chunk...)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if int64(len(data)) != size || hex.EncodeToString(whole.Sum(nil)) != etag {
		return nil, errors.New("object manifest integrity check failed")
	}
	return data, nil
}

func (g *Gateway) readChunk(ctx context.Context, digest string, expected int64) ([]byte, error) {
	rows, err := g.DB.QueryContext(ctx, `SELECT node_id FROM chunk_replicas WHERE digest=$1 ORDER BY node_id`, digest)
	if err != nil {
		return nil, err
	}
	var nodes []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return nil, err
		}
		nodes = append(nodes, n)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	if len(nodes) == 0 {
		nodes = g.NodeURLs
	}
	var lastErr error
	for _, nodeURL := range nodes {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, nodeURL+"/chunks/"+digest, nil)
		if err != nil {
			return nil, err
		}
		resp, err := g.Client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(resp.Body, chunker.MaxSize+1))
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Errorf("node %s status %d", nodeURL, resp.StatusCode)
			_ = g.markReplicaBad(ctx, digest, nodeURL, lastErr.Error())
			continue
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != digest || int64(len(data)) != expected {
			lastErr = errors.New("replica digest or length mismatch")
			_ = g.markReplicaBad(ctx, digest, nodeURL, lastErr.Error())
			continue
		}
		return data, nil
	}
	if lastErr == nil {
		lastErr = errors.New("no replicas recorded")
	}
	return nil, lastErr
}

type bucketXML struct {
	XMLName xml.Name      `xml:"ListAllMyBucketsResult"`
	Buckets []bucketEntry `xml:"Buckets>Bucket"`
}
type bucketEntry struct {
	Name    string `xml:"Name"`
	Created string `xml:"CreationDate"`
}

func (g *Gateway) markReplicaBad(ctx context.Context, digest, node, reason string) error {
	_, err := g.DB.ExecContext(ctx, `DELETE FROM chunk_replicas WHERE digest=$1 AND node_id=$2`, digest, node)
	if err != nil {
		return err
	}
	_, err = g.DB.ExecContext(ctx, `INSERT INTO repair_tasks(digest,state,attempts,last_error,updated_at) VALUES($1,'pending',0,$2,now()) ON CONFLICT(digest) DO UPDATE SET state='pending',last_error=EXCLUDED.last_error,updated_at=now()`, digest, reason)
	return err
}

func (g *Gateway) listBuckets(w http.ResponseWriter, r *http.Request) {
	rows, err := g.DB.QueryContext(r.Context(), `SELECT name,created_at FROM buckets ORDER BY name`)
	if err != nil {
		http.Error(w, "metadata unavailable", 503)
		return
	}
	defer rows.Close()
	out := bucketXML{}
	for rows.Next() {
		var b bucketEntry
		var t time.Time
		if err = rows.Scan(&b.Name, &t); err != nil {
			http.Error(w, "metadata unavailable", 503)
			return
		}
		b.Created = t.UTC().Format(time.RFC3339)
		out.Buckets = append(out.Buckets, b)
	}
	w.Header().Set("Content-Type", "application/xml")
	_ = xml.NewEncoder(w).Encode(out)
}

type listXML struct {
	XMLName  xml.Name      `xml:"ListBucketResult"`
	Name     string        `xml:"Name"`
	KeyCount int           `xml:"KeyCount"`
	Contents []objectEntry `xml:"Contents"`
}
type objectEntry struct {
	Key      string `xml:"Key"`
	ETag     string `xml:"ETag"`
	Size     int64  `xml:"Size"`
	Modified string `xml:"LastModified"`
}

func (g *Gateway) listObjects(w http.ResponseWriter, r *http.Request, b string) {
	rows, err := g.DB.QueryContext(r.Context(), `SELECT object_key,digest,size,updated_at FROM objects WHERE bucket=$1 ORDER BY object_key`, b)
	if err != nil {
		http.Error(w, "metadata unavailable", 503)
		return
	}
	defer rows.Close()
	out := listXML{Name: b}
	for rows.Next() {
		var o objectEntry
		var t time.Time
		if err = rows.Scan(&o.Key, &o.ETag, &o.Size, &t); err != nil {
			http.Error(w, "metadata unavailable", 503)
			return
		}
		o.ETag = `"` + o.ETag + `"`
		o.Modified = t.UTC().Format(time.RFC3339)
		out.Contents = append(out.Contents, o)
	}
	out.KeyCount = len(out.Contents)
	w.Header().Set("Content-Type", "application/xml")
	_ = xml.NewEncoder(w).Encode(out)
}
