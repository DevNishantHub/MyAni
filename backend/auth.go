package backend

import (
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

const sessionCookie = "myani_session"
const sessionLifetime = 24 * time.Hour

type owner struct {
	email        string
	passwordHash []byte
	jwtKey       []byte
}

func createOwner(email, password string) (owner, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || address.Name != "" {
		return owner{}, errors.New("set MYANI_EMAIL to a valid email for first-time setup")
	}
	if len(password) < 12 || len(password) > 72 {
		return owner{}, errors.New("set MYANI_PASSWORD to a password of 12 to 72 UTF-8 bytes for first-time setup")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	return owner{email: email, passwordHash: hash}, err
}

func (a *App) login(w http.ResponseWriter, r *http.Request) {
	var input struct{ Email, Password string }
	if !decode(w, r, &input) {
		return
	}
	now := time.Now()
	a.loginMu.Lock()
	if !now.Before(a.loginWindow.Add(time.Minute)) {
		a.loginWindow, a.loginCount = now, 0
	}
	if a.loginCount >= 12 {
		a.loginMu.Unlock()
		w.Header().Set("Retry-After", "60")
		problem(w, http.StatusTooManyRequests, "Too many sign-in attempts. Try again in a minute.")
		return
	}
	a.loginCount++
	a.loginMu.Unlock()

	if bcrypt.CompareHashAndPassword(a.owner.passwordHash, []byte(input.Password)) != nil ||
		!strings.EqualFold(a.owner.email, strings.TrimSpace(input.Email)) {
		problem(w, http.StatusUnauthorized, "Email or password is incorrect.")
		return
	}
	claims := jwt.RegisteredClaims{
		Issuer: "myani", Subject: a.owner.email, IssuedAt: jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(sessionLifetime)),
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(a.owner.jwtKey)
	if err != nil {
		internalError(w, err)
		return
	}
	a.setSession(w, r, token, int(sessionLifetime.Seconds()))
	a.me(w, r)
}

func (a *App) setSession(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: a.secureCookie || r.TLS != nil, SameSite: http.SameSiteStrictMode,
	})
}

func (a *App) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookie)
		if err == nil {
			claims := &jwt.RegisteredClaims{}
			token, err := jwt.ParseWithClaims(cookie.Value, claims, func(*jwt.Token) (any, error) {
				return a.owner.jwtKey, nil
			}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired(),
				jwt.WithIssuer("myani"), jwt.WithSubject(a.owner.email))
			if err == nil && token.Valid {
				next(w, r)
				return
			}
		}
		problem(w, http.StatusUnauthorized, "Sign in to continue.")
	}
}

func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	a.setSession(w, r, "", -1)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (a *App) me(w http.ResponseWriter, _ *http.Request) {
	respond(w, http.StatusOK, map[string]string{"email": a.owner.email})
}
