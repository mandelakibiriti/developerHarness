// Command harness-store serves the standards store: the protobuf API and its HTML
// view on one port, with one SQLite file behind them.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/devex/harness/internal/store"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	addr := env("HARNESS_STORE_ADDR", "127.0.0.1:4480")
	path := env("HARNESS_STORE_DB", "harness-store.db")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		log.Fatal(err)
	}
	s, err := store.New(path, os.Getenv("HARNESS_STORE_TOKEN"))
	if err != nil {
		log.Fatal("harness-store: ", err, " (set HARNESS_STORE_TOKEN, e.g. to `openssl rand -hex 24`)")
	}
	srv := &http.Server{Addr: addr, Handler: s, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second}
	srv.Protocols = new(http.Protocols) // HTTP/2 without TLS too: gRPC clients need it behind a proxy
	srv.Protocols.SetHTTP1(true)
	srv.Protocols.SetUnencryptedHTTP2(true)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(c)
	}()
	log.Printf("harness-store on http://%s, database %s. In a browser, sign in with any user name and your HARNESS_STORE_TOKEN as the password.", addr, path)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		log.Fatal(err)
	}
	<-done
	if err := s.Close(); err != nil {
		log.Print(err)
	}
}
