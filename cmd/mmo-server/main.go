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
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/server"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/mmo/town"
	"cozyfarm.local/golang/internal/realtime"
)

func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run() error {
	if _, set := os.LookupEnv("COZY_MMO_FARM_WS_V3_SERVER"); !set {
		_ = os.Setenv("COZY_MMO_FARM_WS_V3_SERVER", "1")
	}
	listen := flag.String("listen", "127.0.0.1:8080", "local loopback HTTP listen address")
	natureRoot := flag.String("nature-asset-root", "", "optional authorized local Nature art root (never uploaded)")
	flag.Parse()
	if flag.NArg() != 0 || !loopbackAddress(*listen) {
		return errors.New("MMO dev server requires an explicit loopback IP:port")
	}
	var nature domain.NatureReadiness
	if *natureRoot != "" {
		root, e := os.OpenRoot(*natureRoot)
		if e != nil {
			return domain.ErrNatureContent
		}
		nature, e = domain.VerifyNatureContent(root)
		root.Close()
		if e != nil || !nature.Ready() {
			return domain.ErrNatureContent
		}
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
	if _, err := repo.MigrateLegacyFarms(setup); err != nil {
		stop()
		return errors.New("legacy farm relational upgrade failed")
	}
	rooms, err := town.NewServiceChecked(town.RiverNavigator{})
	if err != nil {
		stop()
		return errors.New("could not initialize town lease generations")
	}
	townHTTP, err := server.NewCadenceTownHTTPWithNature(ctx, repo, realtime.SystemClock{}, auth.ServiceOptions{}, rooms, nature)
	stop()
	if err != nil {
		return errors.New("could not initialize the MMO services")
	}
	defer townHTTP.Close()
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		return errors.New("could not open the local HTTP listener")
	}
	defer ln.Close()
	srv := server.HTTPServer(*listen, townHTTP)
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
