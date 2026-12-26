package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func main() {
	ctx := context.Background()
	origin := env("ORIGIN", "http://localhost:8787")
	require(validOrigin(origin), "Set HTTPS or loopback ORIGIN")
	require(os.Getenv("EXECUTE_ORIGIN") == "" || validOrigin(os.Getenv("EXECUTE_ORIGIN")), "Set a valid Execute origin")
	file := os.Getenv("DEV_FILE")
	require(file == "" || strings.HasPrefix(origin, "http://") && os.Getenv("DATABASE_URL") == "", "DEV_FILE is loopback only")
	if strings.HasPrefix(origin, "https://") {
		vault(env("KEY_VERSION", "1"))
		require(os.Getenv("EXECUTE_ORIGIN") == "" || strings.HasPrefix(os.Getenv("EXECUTE_ORIGIN"), "https://"), "Execute needs HTTPS")
	}
	s := openStore(file)
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "invite":
			fmt.Println(origin + "/#invite=" + s.invite())
		case "migrate":
			require(os.Getenv("SKIP_MIGRATE") != "1", "Run migrations with the migration account")
		case "rotate":
			require(s.db != nil, "PostgreSQL required")
			rows, e := s.db.QueryContext(ctx, "SELECT name FROM users")
			check(e)
			defer rows.Close()
			for rows.Next() {
				var u string
				check(rows.Scan(&u))
				c, k := s.load(ctx, u)
				for kind, val := range k {
					k[kind] = seal(u, kind, reveal(u, kind, val))
				}
				require(s.save(ctx, u, "rotate", &c, k, receipt{}), "Concurrent edit during rotation")
			}
			check(rows.Err())
		default:
			panic("invite | migrate | rotate")
		}
		return
	}
	a := &server{s: s, origin: origin, log: logger()}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/", a.api)
	mux.HandleFunc("GET /health", a.ready)
	mux.HandleFunc("GET /ready", a.ready)
	mux.HandleFunc("GET /live", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "ok") })
	mux.HandleFunc("GET /metrics", a.metrics)
	mux.Handle("/", http.FileServer(http.Dir("dist")))
	srv := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; object-src 'none'; base-uri 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(w, r)
	}), Addr: env("LISTEN", "127.0.0.1:8787"), ReadHeaderTimeout: 5 * time.Second, MaxHeaderBytes: 32768, ReadTimeout: 10 * time.Second, WriteTimeout: 90 * time.Second, IdleTimeout: 60 * time.Second}
	require(file == "" || strings.HasPrefix(srv.Addr, "127.0.0.1:"), "Loopback required")
	a.log.Info("listening", "origin", origin)
	stop, cancel := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer cancel()
	done := make(chan struct{})
	go func() {
		<-stop.Done()
		defer close(done)
		drain, release := context.WithTimeout(context.Background(), 25*time.Second)
		defer release()
		if srv.Shutdown(drain) != nil {
			srv.Close()
		}
	}()
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		check(err)
	}
	<-done
	if s.db != nil {
		s.db.Close()
	}
}
