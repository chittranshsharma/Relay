package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/chittranshsharma/Relay/internal/api"
	"github.com/chittranshsharma/Relay/internal/crm"
	"github.com/chittranshsharma/Relay/internal/fakecrm"
	"github.com/chittranshsharma/Relay/internal/postgres"
	"github.com/chittranshsharma/Relay/internal/relay"
	"github.com/chittranshsharma/Relay/internal/snapshot"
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

func validateArgs(args []string) error {
	arity := map[string]int{
		"site": 1, "serve": 1, "demo": 1, "migrate": 1, "fake-crm": 1,
		"stats": 2, "work": 2, "send": 3, "recover": 3,
		"backfill": 3, "timeline": 3, "recheck": 4,
	}
	if len(args) == 0 || arity[args[0]] != len(args) {
		return errors.New("usage: relay site | demo | migrate | serve | fake-crm | stats TENANT | work TENANT | send TENANT LEAD | recover TENANT LEAD | backfill TENANT FILE | timeline TENANT LEAD | recheck TENANT LEAD ACTOR")
	}
	for i, arg := range args[1:] {
		if args[0] == "backfill" && i == 1 {
			continue
		}
		if !relay.ValidID(arg) {
			return relay.ErrInvalid
		}
	}
	return nil
}

func run(ctx context.Context, args []string) error {
	const crmAddr = "127.0.0.1:18081"
	if err := validateArgs(args); err != nil {
		return err
	}
	if args[0] == "site" {
		return serveLocal(ctx, "Relay", api.Site())
	}
	if args[0] == "fake-crm" {
		return serve(ctx, crmAddr, "fake CRM (drops first reply)", fakecrm.New(fakecrm.Drop))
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
	switch args[0] {
	case "stats":
		stats, err := store.Stats(startup, args[1])
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(stats)
	case "backfill":
		return backfill(startup, store, args[1], args[2])
	case "timeline":
		entries, err := store.Timeline(startup, args[1], args[2])
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(entries)
	case "recheck":
		decision, err := relay.Recheck(startup, store, crm.New("http://"+crmAddr), args[1], args[2], args[3])
		if err != nil {
			return err
		}
		fmt.Println(decision)
		return nil
	case "work", "send", "recover":
		queue := args[0] == "work"
		w := relay.Worker{Ledger: store, Provider: crm.New("http://" + crmAddr)}
		var lead string
		if queue {
			var worked bool
			lead, worked, err = w.Step(startup, args[1])
			if err != nil {
				return fmt.Errorf("queue: %w", err)
			}
			if !worked {
				fmt.Println("idle")
				return nil
			}
		} else {
			lead = args[2]
			runOnce := w.Send
			if args[0] == "recover" {
				runOnce = w.Recover
			}
			if err = runOnce(startup, args[1], lead); err != nil {
				return fmt.Errorf("worker: %w", err)
			}
		}
		a, err := store.Lookup(startup, args[1], lead)
		if err != nil {
			return err
		}
		if queue {
			fmt.Println(lead, a.State)
		} else {
			fmt.Println(a.State)
		}
		return nil
	}
	if err = store.Ready(startup); err != nil {
		return errors.New("intake schema unavailable, run relay migrate first")
	}
	cancel()
	handler, err := intakeHandler(store)
	if err != nil {
		return err
	}
	return serveLocal(ctx, "local intake", handler)
}

func serveLocal(ctx context.Context, name string, handler http.Handler) error {
	port := os.Getenv("RELAY_HTTP_PORT")
	if port == "" {
		port = "8080"
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return errors.New("RELAY_HTTP_PORT must be 1–65535")
	}
	return serve(ctx, "127.0.0.1:"+port, name, handler)
}

func backfill(ctx context.Context, store relay.IntakeLedger, tenant, path string) error {
	file, err := os.Open(path)
	if err != nil {
		return errors.New("cannot open snapshot")
	}
	defer file.Close()
	source, err := snapshot.Read(file)
	if err != nil {
		return err
	}
	p, err := relay.Backfill(ctx, store, tenant, source, 2)
	if err != nil {
		return err
	}
	fmt.Printf("position=%d total=%d scanned=%d new_events=%d new_actions=%d complete=%t\n",
		p.Position, source.ID().Total, p.Scanned, p.NewEvents, p.NewActions, p.Complete)
	return nil
}

func intakeHandler(store api.Store) (http.Handler, error) {
	tenant, hasTenant := os.LookupEnv("RELAY_HTTP_TENANT")
	token, hasToken := os.LookupEnv("RELAY_HTTP_TOKEN")
	if !hasTenant && !hasToken {
		return api.New(store), nil
	}
	return api.ForTenant(store, tenant, token)
}

func serve(ctx context.Context, addr, name string, handler http.Handler) error {
	srv := &http.Server{
		Addr: addr, Handler: handler,
		ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 8 * time.Second,
		WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second,
	}
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	log.Printf("%s at http://%s", name, addr)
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
	for _, c := range relay.Scenarios() {
		fmt.Fprintf(w, "%-24s %-13d %-16s %d\n", c.Name, c.Blind, c.Decision, c.Rows)
	}
	fmt.Fprintln(w, "Rows are visible to the simulator. Review never writes to the CRM.")
}
