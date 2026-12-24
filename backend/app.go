package backend

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

type Config struct {
	DatabaseURL   string
	Email         string
	Password      string
	SecureCookie  bool
	ScheduleToken string
	MALToken      string
	KitsuToken    string
	BangumiToken  string
	BackupDir     string
	TrustProxy    bool
	ResetPassword bool
}

type App struct {
	db           *sql.DB
	owner        owner
	secureCookie bool
	catalog      catalog
	schedules    schedules
	push         pushConfig
	stop         context.CancelFunc
	logins       loginLimiter
	session      atomic.Int64
	trustProxy   bool
	worker       context.Context
	jobs         sync.WaitGroup
	malToken     string
	kitsuToken   string
	bangumiToken string
	backupDir    string
	syncMu       sync.Mutex
	backupMu     sync.Mutex
}

func New(cfg Config) (*App, error) {
	if cfg.DatabaseURL == "" {
		return nil, errors.New("set DATABASE_URL to your PostgreSQL connection string")
	}
	db, err := sql.Open("pgx", cfg.DatabaseURL)
	if err != nil {
		return nil, errors.New("invalid PostgreSQL connection string in DATABASE_URL")
	}
	db.SetMaxOpenConns(8)
	app := &App{db: db, secureCookie: cfg.SecureCookie, trustProxy: cfg.TrustProxy, catalog: catalog{
		base: "https://api.tenrai.org/v1", client: &http.Client{Timeout: 8 * time.Second},
	}}
	app.schedules.token = cfg.ScheduleToken
	app.malToken, app.backupDir = cfg.MALToken, cfg.BackupDir
	app.kitsuToken, app.bangumiToken = cfg.KitsuToken, cfg.BangumiToken
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := app.initialize(ctx, cfg); err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize MyAni: %w", err)
	}
	worker, stop := context.WithCancel(context.Background())
	app.stop, app.worker = stop, worker
	app.start(app.runNotifications)
	app.start(app.runSync)
	app.start(app.runMetadata)
	app.start(app.runReminderSchedule)
	if app.backupDir != "" {
		app.start(app.runBackups)
	}
	return app, nil
}

func (a *App) initialize(ctx context.Context, cfg Config) error {
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Serialize schema creation and owner setup across simultaneous starts.
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(647721319)`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS owner (
		id INTEGER PRIMARY KEY CHECK (id = 1),
		email TEXT NOT NULL, password_hash BYTEA NOT NULL, jwt_key BYTEA NOT NULL
	)`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS watchlist (
		id BIGINT PRIMARY KEY,
		anime JSONB NOT NULL,
		status TEXT NOT NULL CHECK (status IN ('planned','watching','completed','on_hold','dropped')),
		progress INTEGER NOT NULL CHECK (progress >= 0),
		updated_at TIMESTAMPTZ NOT NULL
	)`); err != nil {
		return err
	}
	if err := a.setupFeatures(ctx, tx); err != nil {
		return err
	}
	if err := migrate(ctx, tx); err != nil {
		return err
	}
	var session int64
	err = tx.QueryRowContext(ctx, `SELECT email, password_hash, jwt_key, session_version FROM owner WHERE id = 1`).
		Scan(&a.owner.email, &a.owner.passwordHash, &a.owner.jwtKey, &session)
	if err == nil {
		if cfg.ResetPassword {
			reset, err := createOwner(a.owner.email, cfg.Password)
			if err != nil {
				return err
			}
			if err := tx.QueryRowContext(ctx, `UPDATE owner SET password_hash = $1, session_version = session_version + 1
				WHERE id = 1 RETURNING session_version`, reset.passwordHash).Scan(&session); err != nil {
				return err
			}
			a.owner.passwordHash = reset.passwordHash
		}
		a.session.Store(session)
		return tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	newOwner, err := createOwner(cfg.Email, cfg.Password)
	if err != nil {
		return err
	}
	newOwner.jwtKey = make([]byte, 32)
	rand.Read(newOwner.jwtKey)
	if _, err := tx.ExecContext(ctx, `INSERT INTO owner (id, email, password_hash, jwt_key) VALUES (1, $1, $2, $3)`,
		newOwner.email, newOwner.passwordHash, newOwner.jwtKey); err != nil {
		return err
	}
	a.owner = newOwner
	return tx.Commit()
}

func (a *App) start(job func(context.Context)) {
	a.jobs.Add(1)
	go func() {
		defer a.jobs.Done()
		job(a.worker)
	}()
}

func (a *App) Close() error {
	a.stop()
	a.jobs.Wait()
	return a.db.Close()
}

func (a *App) Handler(frontend fs.FS) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServerFS(frontend))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		problem(w, http.StatusNotFound, "Endpoint not found.")
	})
	mux.HandleFunc("POST /api/auth/login", a.login)
	mux.HandleFunc("POST /api/auth/logout", a.auth(a.logout))
	mux.HandleFunc("GET /api/auth/me", a.auth(a.me))
	mux.HandleFunc("GET /api/settings", a.auth(a.getPreferences))
	mux.HandleFunc("PUT /api/settings", a.auth(a.savePreferences))
	mux.HandleFunc("GET /api/profile", a.auth(a.getProfile))
	mux.HandleFunc("PUT /api/profile", a.auth(a.saveProfile))
	mux.HandleFunc("GET /api/profile/preview", a.auth(a.previewProfile))
	mux.HandleFunc("POST /api/profile/preview", a.auth(a.previewProfile))
	mux.HandleFunc("GET /api/shared/{key}", a.sharedProfile)
	mux.HandleFunc("GET /api/backup", a.auth(a.downloadBackup))
	mux.HandleFunc("POST /api/backup/restore", a.auth(a.restoreBackup))
	mux.HandleFunc("GET /api/sync", a.auth(a.syncStatus))
	mux.HandleFunc("PUT /api/sync/{provider}", a.auth(a.configureSync))
	mux.HandleFunc("POST /api/sync/{provider}/refresh", a.auth(a.refreshSync))
	mux.HandleFunc("GET /api/sync/{provider}/items", a.auth(a.syncedItems))
	mux.HandleFunc("POST /api/sync/{provider}/copy", a.auth(a.copySyncedItem))
	mux.HandleFunc("GET /api/anime", a.auth(a.search))
	mux.HandleFunc("GET /api/anime/{id}/sources", a.auth(a.animeSources))
	mux.HandleFunc("GET /api/reading/catalog", a.auth(a.searchReading))
	mux.HandleFunc("POST /api/reading/catalog", a.auth(a.saveCatalogReading))
	mux.HandleFunc("PUT /api/reading/{id}", a.auth(a.updateReading))
	mux.HandleFunc("GET /api/franchises", a.auth(a.franchises))
	mux.HandleFunc("GET /api/watchlist", a.auth(a.list))
	mux.HandleFunc("POST /api/watchlist", a.auth(a.add))
	mux.HandleFunc("POST /api/watchlist/custom", a.auth(a.addCustomAnimation))
	mux.HandleFunc("PUT /api/watchlist/{id}", a.auth(a.update))
	mux.HandleFunc("DELETE /api/watchlist/{id}", a.auth(a.remove))
	mux.HandleFunc("GET /api/watchlist/{id}/episodes", a.auth(a.episodes))
	mux.HandleFunc("PUT /api/watchlist/{id}/episodes/{episode}", a.auth(a.setEpisode))
	mux.HandleFunc("POST /api/watchlist/{id}/episodes/next", a.auth(a.nextEpisode))
	mux.HandleFunc("PUT /api/watchlist/{id}/audio", a.auth(a.setAudio))
	mux.HandleFunc("GET /api/diary", a.auth(a.listDiary))
	mux.HandleFunc("GET /api/diary/titles", a.auth(a.listDiaryTitles))
	mux.HandleFunc("POST /api/diary/titles", a.auth(a.addReadingTitle))
	mux.HandleFunc("DELETE /api/diary/titles/{id}/bookmark", a.auth(a.removeReadingBookmark))
	mux.HandleFunc("POST /api/diary", a.auth(a.saveDiary))
	mux.HandleFunc("PUT /api/diary/{id}", a.auth(a.saveDiary))
	mux.HandleFunc("DELETE /api/diary/{id}", a.auth(a.removeDiary))
	mux.HandleFunc("GET /api/schedule", a.auth(a.schedule))
	mux.HandleFunc("GET /api/push", a.auth(a.pushKey))
	mux.HandleFunc("POST /api/push", a.auth(a.subscribe))
	mux.HandleFunc("DELETE /api/push", a.auth(a.unsubscribe))
	mux.HandleFunc("GET /api/reminders", a.auth(a.listReminders))
	mux.HandleFunc("POST /api/reminders", a.auth(a.addReminder))
	mux.HandleFunc("DELETE /api/reminders/{id}", a.auth(a.removeReminder))
	protected := http.NewCrossOriginProtection().Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' https:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		protected.ServeHTTP(w, r)
	})
}

func respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("write response: %v", err)
	}
}

func problem(w http.ResponseWriter, status int, message string) {
	respond(w, status, map[string]string{"error": message})
}

func internalError(w http.ResponseWriter, err error) {
	log.Printf("request failed: %v", err)
	problem(w, http.StatusInternalServerError, "Something went wrong. Please try again.")
}

func decode(w http.ResponseWriter, r *http.Request, value any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err == nil && decoder.Decode(new(any)) == io.EOF {
		return true
	}
	problem(w, http.StatusBadRequest, "Invalid request body.")
	return false
}

func pathID(w http.ResponseWriter, r *http.Request) (int, bool) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id < 1 {
		problem(w, http.StatusBadRequest, "Invalid anime ID.")
		return 0, false
	}
	return id, true
}
