package api

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/ian/aegis/internal/placement"
)

func (g *Gateway) healthyNodeURLs(ctx context.Context) ([]string, error) {
	var healthy []string
	for _, node := range g.NodeURLs {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, node+"/healthz", nil)
		if err != nil {
			return nil, err
		}
		resp, err := g.Client.Do(req)
		status, lastErr := "healthy", ""
		if err != nil {
			status = "unavailable"
			lastErr = err.Error()
		} else {
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				status = "unavailable"
				lastErr = fmt.Sprintf("health status %d", resp.StatusCode)
			}
		}
		_, dbErr := g.DB.ExecContext(ctx, `INSERT INTO storage_nodes(node_id,status,checked_at,last_success_at,last_error) VALUES($1,$2,now(),CASE WHEN $2='healthy' THEN now() ELSE NULL END,NULLIF($3,'')) ON CONFLICT(node_id) DO UPDATE SET status=EXCLUDED.status,checked_at=now(),last_success_at=CASE WHEN EXCLUDED.status='healthy' THEN now() ELSE storage_nodes.last_success_at END,last_error=EXCLUDED.last_error`, node, status, lastErr)
		if dbErr != nil {
			return nil, dbErr
		}
		if status == "healthy" {
			healthy = append(healthy, node)
		}
	}
	return healthy, nil
}

func (g *Gateway) RunRepairController(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := g.repairOnce(ctx); err != nil {
			log.Printf("aegis repair controller failed: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (g *Gateway) repairOnce(ctx context.Context) error {
	healthy, err := g.healthyNodeURLs(ctx)
	if err != nil {
		return err
	}
	rows, err := g.DB.QueryContext(ctx, `SELECT c.digest,c.size FROM chunks c WHERE EXISTS (SELECT 1 FROM object_chunks o WHERE o.digest=c.digest) OR EXISTS (SELECT 1 FROM upload_session_chunks u JOIN upload_sessions s ON s.id=u.session_id WHERE u.digest=c.digest AND s.expires_at>now())`)
	if err != nil {
		return err
	}
	type item struct {
		digest string
		size   int64
	}
	var chunks []item
	for rows.Next() {
		var c item
		if err := rows.Scan(&c.digest, &c.size); err != nil {
			rows.Close()
			return err
		}
		chunks = append(chunks, c)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, chunk := range chunks {
		if err := g.repairChunk(ctx, chunk.digest, chunk.size, healthy); err != nil {
			log.Printf("repair %s: %v", chunk.digest, err)
		}
	}
	return nil
}

func (g *Gateway) repairChunk(ctx context.Context, digest string, size int64, healthy []string) error {
	rows, err := g.DB.QueryContext(ctx, `SELECT node_id FROM chunk_replicas WHERE digest=$1`, digest)
	if err != nil {
		return err
	}
	existing := map[string]bool{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return err
		}
		existing[n] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	live := 0
	for _, n := range healthy {
		if existing[n] {
			live++
		}
	}
	if live >= g.ReplicationFactor {
		_, err := g.DB.ExecContext(ctx, `UPDATE repair_tasks SET state='complete',last_error=NULL,updated_at=now() WHERE digest=$1`, digest)
		return err
	}
	if _, err := g.DB.ExecContext(ctx, `INSERT INTO repair_tasks(digest,state,attempts,updated_at) VALUES($1,'pending',0,now()) ON CONFLICT(digest) DO UPDATE SET state='running',attempts=repair_tasks.attempts+1,updated_at=now()`, digest); err != nil {
		return err
	}
	if live == 0 || len(healthy) < g.ReplicationFactor {
		return g.finishRepair(ctx, digest, false, "insufficient healthy replicas")
	}
	data, err := g.readChunk(ctx, digest, size)
	if err != nil {
		return g.finishRepair(ctx, digest, false, err.Error())
	}
	for _, node := range placement.Select(digest, healthy, g.ReplicationFactor) {
		if existing[node] {
			continue
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, node+"/chunks/"+digest, bytes.NewReader(data))
		if err != nil {
			return g.finishRepair(ctx, digest, false, err.Error())
		}
		resp, err := g.Client.Do(req)
		if err != nil {
			return g.finishRepair(ctx, digest, false, err.Error())
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusCreated {
			return g.finishRepair(ctx, digest, false, fmt.Sprintf("node status %d", resp.StatusCode))
		}
		if err := g.recordReplica(ctx, digest, node); err != nil {
			return g.finishRepair(ctx, digest, false, err.Error())
		}
		existing[node] = true
	}
	live = 0
	for _, n := range healthy {
		if existing[n] {
			live++
		}
	}
	return g.finishRepair(ctx, digest, live >= g.ReplicationFactor, "under-replicated after repair")
}
func (g *Gateway) finishRepair(ctx context.Context, digest string, complete bool, detail string) error {
	state := "pending"
	var msg any = detail
	if complete {
		state = "complete"
		msg = nil
	}
	_, err := g.DB.ExecContext(ctx, `UPDATE repair_tasks SET state=$2,last_error=$3,updated_at=now() WHERE digest=$1`, digest, state, msg)
	return err
}
