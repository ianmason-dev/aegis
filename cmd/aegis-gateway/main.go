package main

import (
	"context"
	"database/sql"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ian/aegis/internal/api"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
	dsn := env("AEGIS_DATABASE_URL", "postgres://aegis:aegis-local-only@localhost:5432/aegis?sslmode=disable")
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(12)
	db.SetConnMaxLifetime(5 * time.Minute)
	if err := db.Ping(); err != nil {
		log.Fatalf("connect to metadata database: %v", err)
	}
	for _, name := range []string{"001_init.sql", "002_manifest_chunk_sizes.sql", "003_upload_sessions.sql", "004_chunk_replicas.sql", "005_nodes_and_repairs.sql"} {
		migration, err := os.ReadFile(env("AEGIS_MIGRATION_DIR", "migrations") + "/" + name)
		if err != nil {
			log.Fatal(err)
		}
		if _, err := db.Exec(string(migration)); err != nil {
			log.Fatalf("apply %s: %v", name, err)
		}
	}
	addr := env("AEGIS_LISTEN", ":8080")
	gateway := api.New(db, strings.Split(env("AEGIS_STORAGE_URLS", "http://localhost:8081"), ","), env("AEGIS_CHUNKING", "fastcdc"), intEnv("AEGIS_REPLICATION_FACTOR", 3))
	ctx := context.Background()
	go gateway.RunGarbageCollector(ctx, 30*time.Second)
	go gateway.RunRepairController(ctx, 10*time.Second)
	log.Printf("Aegis gateway listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, gateway))
}
func env(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}

func intEnv(k string, fallback int) int {
	v, err := strconv.Atoi(os.Getenv(k))
	if err != nil || v < 1 {
		return fallback
	}
	return v
}
