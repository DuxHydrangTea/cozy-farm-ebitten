// mmo-server is the local development server. It intentionally refuses public
// listeners and remote/production databases; distribution is a later gate.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/server"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/realtime"
)

func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run() error {
	listen := flag.String("listen", "127.0.0.1:8080", "local loopback HTTP listen address")
	perfJSON := flag.Bool("perf-json", false, "write aggregate dev HTTP performance JSON to stdout on graceful shutdown")
	flag.Parse()
	if flag.NArg() != 0 || !loopbackAddress(*listen) {
		return errors.New("MMO dev server requires an explicit loopback IP:port")
	}
	dsn := os.Getenv("COZYFARM_MMO_DEV_DSN")
	if !localDevDSN(dsn) {
		return errors.New("set COZYFARM_MMO_DEV_DSN to the local cozyfarm_mmo_dev PostgreSQL database")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	setup, stop := context.WithTimeout(ctx, 15*time.Second)
	db, err := storage.Open(setup, dsn)
	if err != nil {
		stop()
		return errors.New("could not connect to the development database")
	}
	defer db.Close()
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(10)
	db.SetConnMaxLifetime(15 * time.Minute)
	repo := storage.New(db)
	if err := repo.Migrate(setup); err != nil {
		stop()
		return errors.New("development database migration failed")
	}
	handler, err := server.NewIntegratedHandler(repo, realtime.SystemClock{}, auth.ServiceOptions{})
	stop()
	if err != nil {
		return errors.New("could not initialize the MMO services")
	}
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		return errors.New("could not open the local HTTP listener")
	}
	defer ln.Close()
	var observed http.Handler = handler
	var diagnostics *devDiagnostics
	if *perfJSON {
		diagnostics = newDevDiagnostics(db)
		observed = diagnostics.wrap(observed)
	}
	srv := server.HTTPServer(*listen, observed)
	log.Printf("Cozy Farm MMO development server on %s (loopback only)", ln.Addr())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	select {
	case err := <-done:
		if !errors.Is(err, http.ErrServerClosed) {
			return errors.New("HTTP server stopped unexpectedly")
		}
		return nil
	case <-ctx.Done():
		shutdown, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if err := srv.Shutdown(shutdown); err != nil {
			_ = srv.Close()
			return errors.New("HTTP server shutdown timed out")
		}
		if diagnostics != nil {
			if err := diagnostics.report(os.Stdout, db); err != nil {
				return errors.New("could not write development performance report")
			}
		}
		return nil
	}
}

func loopbackAddress(s string) bool {
	host, port, err := net.SplitHostPort(s)
	ip := net.ParseIP(host)
	return err == nil && ip != nil && ip.IsLoopback() && port != ""
}

func localDevDSN(dsn string) bool {
	if dsn == "" {
		return false
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil || cfg.Database != "cozyfarm_mmo_dev" {
		return false
	}
	hostOK := func(host string) bool { ip := net.ParseIP(host); return ip != nil && ip.IsLoopback() }
	if !hostOK(cfg.Host) {
		return false
	}
	for _, fb := range cfg.Fallbacks {
		if fb == nil || !hostOK(fb.Host) {
			return false
		}
	}
	return true
}
