package web

import (
	"context"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"pixelfeed/static"
)

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.handleHome)
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /metrics", s.handleMetrics)
	mux.HandleFunc("GET /explore", s.handleExplore)
	mux.HandleFunc("GET /search", s.handleSearch)
	mux.HandleFunc("GET /users/{username}", s.handleProfile)
	mux.HandleFunc("GET /posts/new", s.requireUser(s.handleNewPostGet))
	mux.HandleFunc("POST /posts/new", s.requireUser(s.handleNewPostPost))
	mux.HandleFunc("GET /posts/{id}", s.handlePostDetail)
	mux.HandleFunc("POST /posts/{id}/delete", s.requireUser(s.handleDeletePost))
	mux.HandleFunc("POST /posts/{id}/like", s.requireUser(s.handleLike))
	mux.HandleFunc("POST /posts/{id}/comments", s.requireUser(s.handleComment))
	mux.HandleFunc("POST /users/{username}/follow", s.requireUser(s.handleFollow))
	mux.HandleFunc("GET /settings/profile", s.requireUser(s.handleSettingsGet))
	mux.HandleFunc("POST /settings/profile", s.requireUser(s.handleSettingsProfilePost))
	mux.HandleFunc("POST /settings/avatar", s.requireUser(s.handleSettingsAvatarPost))
	mux.HandleFunc("GET /signup", s.handleSignupGet)
	mux.HandleFunc("POST /signup", s.handleSignupPost)
	mux.HandleFunc("GET /login", s.handleLoginGet)
	mux.HandleFunc("POST /login", s.handleLoginPost)
	mux.HandleFunc("POST /logout", s.handleLogout)
	mux.Handle("GET /static/", http.StripPrefix("/static", noDirectoryListing(static.FS)))
	mux.Handle("GET /media/", http.StripPrefix("/media", noDirectoryListing(os.DirFS(s.cfg.MediaDir))))
	mux.HandleFunc("/", s.handleNotFound)
	return mux
}

func noDirectoryListing(fsys fs.FS) http.Handler {
	fileServer := http.FileServer(http.FS(fsys))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "" || name == "." {
			http.NotFound(w, r)
			return
		}
		f, err := fsys.Open(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		info, err := f.Stat()
		f.Close()
		if err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
		fileServer.ServeHTTP(w, r)
	})
}

func (s *Server) handleLanding(w http.ResponseWriter, r *http.Request) {
	s.render(w, "landing.html", BaseView{
		Title:       "PixelFeed",
		User:        currentUser(r),
		CSRF:        csrfToken(r),
		CurrentPath: r.URL.Path,
	})
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	w.Header().Set("Content-Type", "application/json")
	if err := s.store.Ping(ctx); err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, `{"status":"unhealthy"}`)
		return
	}
	_, _ = io.WriteString(w, `{"status":"ok"}`)
}

func (s *Server) handleNotFound(w http.ResponseWriter, r *http.Request) {
	s.renderError(w, r, http.StatusNotFound, "Page not found")
}
