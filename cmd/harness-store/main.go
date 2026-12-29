// Command harness-store serves the standards store: the protobuf API and its HTML
// view on one port, with one SQLite file behind them.
package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/devex/harness/store"
)

// migrate is `harness-store migrate --from <db> --to <db> [--apply]`: move the store to another database.
func migrate(args []string) {
	fs := flag.NewFlagSet("migrate", flag.ExitOnError)
	from := fs.String("from", "", "source: a Postgres URL or a SQLite file")
	to := fs.String("to", "", "target: an empty Postgres URL or SQLite file")
	apply := fs.Bool("apply", false, "copy the rows (without it, only count them)")
	fs.Parse(args)
	if err := store.Migrate(*from, *to, *apply, os.Stdout); err != nil {
		log.Fatal("harness-store migrate: ", err)
	}
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "migrate" {
		migrate(os.Args[2:])
		return
	}
	addr := env("HARNESS_STORE_ADDR", "127.0.0.1:4480")
	// Postgres when a URL is given (Vercel's Neon integration sets POSTGRES_URL), else a SQLite file.
	dsn := env("HARNESS_STORE_DB", env("POSTGRES_URL", env("DATABASE_URL", "harness-store.db")))
	if !strings.HasPrefix(dsn, "postgres") {
		if err := os.MkdirAll(filepath.Dir(dsn), 0o700); err != nil {
			log.Fatal(err)
		}
	}
	s, err := store.New(dsn, os.Getenv("HARNESS_STORE_TOKEN"))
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
	log.Printf("harness-store on http://%s. In a browser, sign in with any user name and your HARNESS_STORE_TOKEN as the password.", addr)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		log.Fatal(err)
	}
	<-done
	if err := s.Close(); err != nil {
		log.Print(err)
	}
}
