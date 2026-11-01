package web

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"pixelfeed/internal/auth"
	"pixelfeed/internal/store"
)

const dummyPasswordHash = "$2a$12$49WGNP7OJxpRtNgquG55C.M.59TQLRAAr5P2ruiDphAChEexZALN."

const genericLoginError = "Invalid username or password"

type loginView struct {
	BaseView
	Errors map[string]string
	Values map[string]string
}

type signupView struct {
	BaseView
	Errors map[string]string
	Values map[string]string
}

func (s *Server) handleSignupGet(w http.ResponseWriter, r *http.Request) {
	if currentUser(r) != nil {
		s.redirect(w, r, "/")
		return
	}
	s.renderSignup(w, r, map[string]string{}, map[string]string{})
}

func (s *Server) handleSignupPost(w http.ResponseWriter, r *http.Request) {
	if !s.signupLimiter.Allow(clientIP(r)) {
		s.tooMany(w, r)
		return
	}
	if !s.cfg.SignupsEnabled {
		s.renderError(w, r, http.StatusForbidden, "Signups are closed")
		return
	}

	values := signupValues(r)
	username := values["username"]
	email := values["email"]
	password := r.FormValue("password")
	displayName := values["display_name"]

	errs := ValidateSignup(username, email, password, displayName)
	if len(errs) > 0 {
		s.renderSignup(w, r, values, errs)
		return
	}

	passwordHash, err := auth.HashPassword(password)
	if err != nil {
		s.logger.Error("hash password", "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "Something went wrong")
		return
	}

	user, err := s.store.CreateUser(r.Context(), username, email, passwordHash, displayName)
	if errors.Is(err, store.ErrConflict) {
		errs = s.signupConflictErrors(r, username, email)
		if len(errs) == 0 {
			errs["form"] = "That username or email is already in use."
		}
		s.renderSignup(w, r, values, errs)
		return
	}
	if err != nil {
		s.logger.Error("create user", "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "Something went wrong")
		return
	}

	if err := s.startSession(w, r, user.ID); err != nil {
		s.logger.Error("start session", "error", err, "user_id", user.ID)
		s.renderError(w, r, http.StatusInternalServerError, "Something went wrong")
		return
	}
	s.redirect(w, r, "/")
}

func (s *Server) handleLoginGet(w http.ResponseWriter, r *http.Request) {
	if currentUser(r) != nil {
		s.redirect(w, r, "/")
		return
	}
	next := safeNext(r.URL.Query().Get("next"))
	values := map[string]string{"next": next}
	if next == "/" {
		values["next"] = ""
	}
	s.renderLogin(w, r, values, map[string]string{})
}

func (s *Server) handleLoginPost(w http.ResponseWriter, r *http.Request) {
	if !s.loginLimiter.Allow(clientIP(r)) {
		s.tooMany(w, r)
		return
	}

	values := map[string]string{
		"username": strings.ToLower(strings.TrimSpace(r.FormValue("username"))),
		"next":     safeNext(r.FormValue("next")),
	}
	password := r.FormValue("password")

	user, err := s.store.UserByUsername(r.Context(), values["username"])
	if errors.Is(err, store.ErrNotFound) {
		// Always spend the same bcrypt work when the username is unknown.
		auth.CheckPassword(dummyPasswordHash, password)
		s.renderLogin(w, r, values, map[string]string{"form": genericLoginError})
		return
	}
	if err != nil {
		s.logger.Error("lookup user", "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "Something went wrong")
		return
	}
	if !auth.CheckPassword(user.PasswordHash, password) {
		s.renderLogin(w, r, values, map[string]string{"form": genericLoginError})
		return
	}

	if _, err := s.store.DeleteExpiredSessions(r.Context()); err != nil {
		s.logger.Warn("delete expired sessions", "error", err)
	}
	if err := s.startSession(w, r, user.ID); err != nil {
		s.logger.Error("start session", "error", err, "user_id", user.ID)
		s.renderError(w, r, http.StatusInternalServerError, "Something went wrong")
		return
	}
	s.redirect(w, r, values["next"])
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.clearSession(w, r)
	s.redirect(w, r, "/")
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, userID int64) error {
	token, hash, err := auth.NewSessionToken()
	if err != nil {
		return err
	}
	if _, err := s.store.CreateSession(
		r.Context(), userID, hash, time.Now().Add(s.cfg.SessionTTL), r.UserAgent(), clientIP(r),
	); err != nil {
		return err
	}
	setSessionCookie(w, s.cfg, token, s.cfg.SessionTTL)
	return nil
}

func (s *Server) clearSession(w http.ResponseWriter, r *http.Request) {
	if id := currentSessionID(r); id != 0 {
		if err := s.store.DeleteSession(r.Context(), id); err != nil && !errors.Is(err, store.ErrNotFound) {
			s.logger.Warn("delete session", "error", err, "session_id", id)
		}
	}
	clearSessionCookie(w, s.cfg)
}

func (s *Server) renderLogin(w http.ResponseWriter, r *http.Request, values, errs map[string]string) {
	s.render(w, "login.html", loginView{
		BaseView: s.baseView(r, "Log in"),
		Errors:   errs,
		Values:   values,
	})
}

func (s *Server) renderSignup(w http.ResponseWriter, r *http.Request, values, errs map[string]string) {
	s.render(w, "signup.html", signupView{
		BaseView: s.baseView(r, "Create account"),
		Errors:   errs,
		Values:   values,
	})
}

func (s *Server) signupConflictErrors(r *http.Request, username, email string) map[string]string {
	errs := make(map[string]string)
	if _, err := s.store.UserByUsername(r.Context(), username); err == nil {
		errs["username"] = "That username is taken."
	}
	if _, err := s.store.UserByEmail(r.Context(), email); err == nil {
		errs["email"] = "That email is already registered."
	}
	return errs
}

func (s *Server) tooMany(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Retry-After", "60")
	s.renderError(w, r, http.StatusTooManyRequests, "Too many attempts")
}

func signupValues(r *http.Request) map[string]string {
	return map[string]string{
		"username":     strings.ToLower(strings.TrimSpace(r.FormValue("username"))),
		"email":        strings.ToLower(strings.TrimSpace(r.FormValue("email"))),
		"display_name": strings.TrimSpace(r.FormValue("display_name")),
	}
}

func safeNext(next string) string {
	next = strings.TrimSpace(next)
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.Contains(next, `\`) {
		return "/"
	}
	u, err := url.Parse(next)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil {
		return "/"
	}
	return next
}
