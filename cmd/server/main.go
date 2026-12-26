// Command server runs the whole app on one machine: the API, plus the built
// front end if web/dist exists. Checks are kept in memory unless TABLE_NAME is
// set.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/Kushaghra/card-preapproval/internal/setup"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	handler, err := setup.Handler(context.Background(), log)
	if err != nil {
		log.Error("could not start", "error", err)
		os.Exit(1)
	}
	mux := http.NewServeMux()
	mux.Handle("/api/", handler)
	mux.Handle("/", http.FileServer(http.Dir("web/dist")))

	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = "localhost:8080"
	}
	log.Info("listening", "url", "http://"+addr)
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	log.Error("stopped", "error", srv.ListenAndServe())
	os.Exit(1)
}
