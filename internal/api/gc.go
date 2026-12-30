package api

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"
)

const gcGracePeriod = 5 * time.Minute

// RunGarbageCollector periodically reclaims chunk files only after their metadata
// has been unreachable for the grace period and no live upload session can use them.
func (g *Gateway) RunGarbageCollector(ctx context.Context, interval time.Duration) {
	if n, err := g.collectGarbage(ctx); err != nil {
		log.Printf("initial aegis gc failed: %v", err)
	} else if n > 0 {
		log.Printf("initial aegis gc removed %d unreferenced chunks", n)
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			n, err := g.collectGarbage(ctx)
			if err != nil {
				log.Printf("aegis gc failed: %v", err)
			} else if n > 0 {
				log.Printf("aegis gc removed %d unreferenced chunks", n)
			}
		}
	}
}

func (g *Gateway) collectGarbage(ctx context.Context) (int, error) {
	if len(g.NodeURLs) == 0 {
		return 0, fmt.Errorf("no storage nodes configured")
	}
	tx, err := g.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `DELETE FROM upload_sessions WHERE expires_at<=now()`); err != nil {
		return 0, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE chunks c SET unreferenced_at=COALESCE(unreferenced_at,now()) WHERE NOT EXISTS (SELECT 1 FROM object_chunks o WHERE o.digest=c.digest) AND NOT EXISTS (SELECT 1 FROM upload_session_chunks u JOIN upload_sessions s ON s.id=u.session_id WHERE u.digest=c.digest AND s.expires_at>now())`); err != nil {
		return 0, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT digest FROM chunks c WHERE unreferenced_at<now()-($1::interval) AND NOT EXISTS (SELECT 1 FROM object_chunks o WHERE o.digest=c.digest) AND NOT EXISTS (SELECT 1 FROM upload_session_chunks u JOIN upload_sessions s ON s.id=u.session_id WHERE u.digest=c.digest AND s.expires_at>now()) FOR UPDATE OF c SKIP LOCKED`, fmt.Sprintf("%f seconds", gcGracePeriod.Seconds()))
	if err != nil {
		return 0, err
	}
	var digests []string
	for rows.Next() {
		var digest string
		if err := rows.Scan(&digest); err != nil {
			rows.Close()
			return 0, err
		}
		digests = append(digests, digest)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	removed := 0
	for _, digest := range digests {
		for _, nodeURL := range g.NodeURLs {
			req, err := http.NewRequestWithContext(ctx, http.MethodDelete, nodeURL+"/chunks/"+digest, nil)
			if err != nil {
				return 0, err
			}
			resp, err := g.Client.Do(req)
			if err != nil {
				return 0, err
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusNoContent {
				return 0, fmt.Errorf("storage node rejected chunk deletion with status %d", resp.StatusCode)
			}
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM chunks WHERE digest=$1 AND unreferenced_at IS NOT NULL AND NOT EXISTS (SELECT 1 FROM object_chunks WHERE digest=$1) AND NOT EXISTS (SELECT 1 FROM upload_session_chunks u JOIN upload_sessions s ON s.id=u.session_id WHERE u.digest=$1 AND s.expires_at>now())`, digest)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		removed += int(n)
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return removed, nil
}
