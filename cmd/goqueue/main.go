package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/0xyz-exe/goqueue/internal/httpapi"
	"github.com/0xyz-exe/goqueue/internal/store/postgres"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func main() {
	if len(os.Args) < 2 {
		log.Fatal("usage: goqueue serve|worker|migrate")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL is required")
	}
	switch os.Args[1] {
	case "migrate":
		if err := migrate(ctx, dsn); err != nil {
			log.Fatal(err)
		}
	case "worker":
		if err := runWorker(ctx, os.Args[2:]); err != nil {
			log.Print(err)
			os.Exit(1)
		}
	case "serve":
		fs := flag.NewFlagSet("serve", flag.ExitOnError)
		addr := fs.String("addr", "127.0.0.1:8080", "HTTP listen address")
		_ = fs.Parse(os.Args[2:])
		key := os.Getenv("GOQUEUE_API_KEY")
		if len(key) < 32 {
			log.Fatal("GOQUEUE_API_KEY must be configured with at least 32 characters")
		}
		store, err := postgres.Open(ctx, dsn)
		if err != nil {
			log.Fatal(err)
		}
		defer store.Close()
		srv := &http.Server{Addr: *addr, Handler: httpapi.New(store, key), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20}
		errch := make(chan error, 1)
		go func() { errch <- srv.ListenAndServe() }()
		select {
		case err = <-errch:
			if !errors.Is(err, http.ErrServerClosed) {
				log.Fatal(err)
			}
		case <-ctx.Done():
			shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err = srv.Shutdown(shutdown); err != nil {
				log.Printf("graceful shutdown: %v", err)
			}
			if err = <-errch; !errors.Is(err, http.ErrServerClosed) {
				log.Printf("HTTP server: %v", err)
			}
		}
	default:
		log.Fatalf("unknown command %q", os.Args[1])
	}
}
func migrate(ctx context.Context, dsn string) error {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	if err = db.PingContext(ctx); err != nil {
		return err
	}
	goose.SetDialect("postgres")
	return goose.UpContext(ctx, db, "migrations")
}
