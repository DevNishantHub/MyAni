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

	"myani/backend"
)

func main() {
	backupDir := env("MYANI_BACKUP_DIR", "data/backups")
	if backupDir == "off" {
		backupDir = ""
	}
	app, err := backend.New(backend.Config{
		DatabaseURL:   os.Getenv("DATABASE_URL"),
		Email:         os.Getenv("MYANI_EMAIL"),
		Password:      os.Getenv("MYANI_PASSWORD"),
		SecureCookie:  os.Getenv("MYANI_SECURE_COOKIE") == "true",
		ScheduleToken: os.Getenv("ANIMESCHEDULE_TOKEN"),
		MALToken:      os.Getenv("MYANI_MAL_TOKEN"),
		KitsuToken:    os.Getenv("MYANI_KITSU_TOKEN"),
		BangumiToken:  os.Getenv("MYANI_BANGUMI_TOKEN"),
		BackupDir:     backupDir,
		TrustProxy:    os.Getenv("MYANI_TRUST_PROXY") == "true",
		ResetPassword: os.Getenv("MYANI_RESET_PASSWORD") == "true",
	})
	if err != nil {
		log.Fatal(err)
	}
	defer app.Close()

	addr := env("MYANI_ADDR", "127.0.0.1:8080")
	frontend := os.DirFS(env("MYANI_FRONTEND_DIR", "frontend/dist"))
	server := &http.Server{
		Addr: addr, Handler: app.Handler(frontend),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second,
	}
	log.Printf("MyAni listening on %s", addr)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	shutdown := make(chan struct{})
	go func() {
		defer close(shutdown)
		<-ctx.Done()
		limit, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := server.Shutdown(limit); err != nil {
			log.Printf("shutdown: %v", err)
		}
	}()
	// Returning, rather than log.Fatal, lets the deferred Close run.
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Print(err)
		return
	}
	<-shutdown
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
