package web

import (
	"net/http"
	"time"

	"pixelfeed/internal/config"
)

const (
	devCSRFCookie     = "csrf"
	devSessionCookie  = "pixelfeed_session"
	prodCSRFCookie    = "__Host-csrf"
	prodSessionCookie = "__Host-pixelfeed"
)

func csrfCookieName(cfg config.Config) string {
	if cfg.AppEnv == "production" {
		return prodCSRFCookie
	}
	return devCSRFCookie
}

func sessionCookieName(cfg config.Config) string {
	if cfg.AppEnv == "production" {
		return prodSessionCookie
	}
	return devSessionCookie
}

func cookieSecure(cfg config.Config) bool {
	return cfg.AppEnv == "production"
}

func setCSRFCookie(w http.ResponseWriter, cfg config.Config, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     csrfCookieName(cfg),
		Value:    token,
		Path:     "/",
		MaxAge:   30 * 24 * 60 * 60,
		HttpOnly: true,
		Secure:   cookieSecure(cfg),
		SameSite: http.SameSiteLaxMode,
	})
}

func setSessionCookie(w http.ResponseWriter, cfg config.Config, token string, ttl time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName(cfg),
		Value:    token,
		Path:     "/",
		MaxAge:   int(ttl.Seconds()),
		HttpOnly: true,
		Secure:   cookieSecure(cfg),
		SameSite: http.SameSiteLaxMode,
	})
}

func clearSessionCookie(w http.ResponseWriter, cfg config.Config) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName(cfg),
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(1, 0),
		HttpOnly: true,
		Secure:   cookieSecure(cfg),
		SameSite: http.SameSiteLaxMode,
	})
}
