package main

import (
	"database/sql"
	"log"
	"net/http"
	"os"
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
	for _, name := range []string{"001_init.sql", "002_manifest_chunk_sizes.sql"} {
		migration, err := os.ReadFile(env("AEGIS_MIGRATION_DIR", "migrations") + "/" + name)
		if err != nil {
			log.Fatal(err)
		}
		if _, err := db.Exec(string(migration)); err != nil {
			log.Fatalf("apply %s: %v", name, err)
		}
	}
	addr := env("AEGIS_LISTEN", ":8080")
	log.Printf("Aegis gateway listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, api.New(db, env("AEGIS_STORAGE_URL", "http://localhost:8081"), env("AEGIS_CHUNKING", "fastcdc"))))
}
func env(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}
