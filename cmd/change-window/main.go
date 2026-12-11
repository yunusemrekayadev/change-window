package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yunusemrekayadev/change-window/internal/schedule"
	"github.com/yunusemrekayadev/change-window/internal/web"
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == "probe" {
		client := &http.Client{Timeout: 3 * time.Second}
		response, err := client.Get("http://127.0.0.1:8080/healthz")
		if err != nil {
			os.Exit(1)
		}
		response.Body.Close()
		if response.StatusCode != 200 {
			os.Exit(1)
		}
		return
	}
	if err := serve(); err != nil {
		log.Fatal(err)
	}
}

func serve() error {
	requester, approver, origin := os.Getenv("CW_REQUESTER_PASSWORD"), os.Getenv("CW_APPROVER_PASSWORD"), os.Getenv("CW_ORIGIN")
	if requester == "" || requester == approver || origin == "" {
		return errors.New("set distinct staff passwords and CW_ORIGIN")
	}
	config, err := pgxpool.ParseConfig("")
	if err != nil {
		return err
	}
	config.MaxConns = 12
	config.ConnConfig.ConnectTimeout = 4 * time.Second
	init, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	db, err := schedule.Open(init, config)
	if err != nil {
		return err
	}
	defer db.Pool.Close()
	if err = db.Migrate(init); err != nil {
		return err
	}
	if err = db.EnsureUser(init, schedule.User{Name: "requester", Role: "requester"}, requester); err != nil {
		return err
	}
	if err = db.EnsureUser(init, schedule.User{Name: "approver", Role: "approver"}, approver); err != nil {
		return err
	}
	demo := os.Getenv("CW_DEMO") == "true"
	if demo {
		if err = db.Seed(init, time.Now()); err != nil {
			return err
		}
	}
	handler, err := web.New(db, origin, os.Getenv("CW_SECURE_COOKIES") != "false", demo)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				purge, cancel := context.WithTimeout(ctx, 5*time.Second)
				if err := db.PurgeSessions(purge); err != nil {
					log.Printf("session cleanup: %v", err)
				}
				cancel()
			}
		}
	}()
	server := &http.Server{Addr: ":8080", Handler: handler, ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 12 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10}
	go func() {
		<-ctx.Done()
		graceful, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(graceful); err != nil {
			log.Printf("server shutdown: %v", err)
		}
	}()
	log.Print("Change Window listening on :8080")
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
