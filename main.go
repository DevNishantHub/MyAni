package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"myani/backend"
)

func main() {
	app, err := backend.New(backend.Config{
		DatabaseURL:   os.Getenv("DATABASE_URL"),
		Email:         os.Getenv("MYANI_EMAIL"),
		Password:      os.Getenv("MYANI_PASSWORD"),
		SecureCookie:  os.Getenv("MYANI_SECURE_COOKIE") == "true",
		ScheduleToken: os.Getenv("ANIMESCHEDULE_TOKEN"),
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
	log.Fatal(server.ListenAndServe())
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
