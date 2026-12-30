package main

import (
	"log"
	"net/http"
	"os"

	"github.com/ian/aegis/internal/storage"
)

func main() {
	root := env("AEGIS_DATA_DIR", "/data")
	addr := env("AEGIS_LISTEN", ":8081")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.Handle("/chunks/", http.StripPrefix("/chunks/", storage.Node{Root: root}))
	log.Printf("storage node listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}
func env(k, fallback string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return fallback
}
