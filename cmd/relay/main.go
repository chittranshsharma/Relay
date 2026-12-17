package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/chittranshsharma/Relay/internal/api"
	"github.com/chittranshsharma/Relay/internal/postgres"
	"github.com/chittranshsharma/Relay/internal/relay"
	"github.com/jackc/pgx/v5/pgxpool"
)

const localDB = "postgres://relay:local_only@127.0.0.1:55432/relay?sslmode=disable"

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, os.Args[1:]); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) != 1 || (args[0] != "demo" && args[0] != "serve" && args[0] != "migrate") {
		return errors.New("usage: relay demo | migrate | serve")
	}
	if args[0] == "demo" {
		demo(os.Stdout)
		return nil
	}
	url := os.Getenv("RELAY_DATABASE_URL")
	if url == "" {
		url = localDB
	}
	startup, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	pool, err := pgxpool.New(startup, url)
	if err != nil {
		return errors.New("invalid RELAY_DATABASE_URL")
	}
	defer pool.Close()
	if err = pool.Ping(startup); err != nil {
		return errors.New("database unreachable, check PostgreSQL and RELAY_DATABASE_URL")
	}
	store := postgres.Store{Pool: pool}
	if args[0] == "migrate" {
		if err = store.Migrate(startup); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
		log.Print("database schema is current")
		return nil
	}
	if err = store.Ready(startup); err != nil {
		return errors.New("intake schema unavailable, run relay migrate first")
	}
	cancel()
	srv := &http.Server{
		Addr: "127.0.0.1:8080", Handler: api.New(store),
		ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 8 * time.Second,
		WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second,
	}
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	log.Print("local intake at http://127.0.0.1:8080")
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
		stop, finish := context.WithTimeout(context.Background(), 8*time.Second)
		defer finish()
		return srv.Shutdown(stop)
	}
}

// Each scenario starts from the same ambiguous local state. The simulated
// provider reveals its row count only when a trustworthy lookup exists.
func demo(w io.Writer) {
	fmt.Fprintln(w, "Synthetic CRM | the worker has no acknowledgement")
	fmt.Fprintln(w, "case                     blind retry   relay decision   final rows")
	for _, c := range []struct {
		name      string
		rows      int
		canVerify bool
	}{
		{"write then timeout", 1, true},
		{"never written", 0, true},
		{"lookup unavailable", 1, false},
	} {
		e := relay.Evidence{}
		if c.canVerify {
			e = relay.Evidence{Authoritative: true, Settled: true, Matches: c.rows}
		}
		decision := relay.Decide(e)
		after := c.rows
		if decision == relay.Retry {
			after++
		}
		fmt.Fprintf(w, "%-24s %-13d %-16s %d\n", c.name, c.rows+1, decision, after)
	}
	fmt.Fprintln(w, "Rows are visible to the simulator. Review never writes to the CRM.")
}
