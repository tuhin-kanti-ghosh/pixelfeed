package web

import (
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"pixelfeed/internal/auth"
	"pixelfeed/internal/config"
	"pixelfeed/internal/media"
	"pixelfeed/internal/store"
)

type Server struct {
	cfg    config.Config
	store  *store.Store
	media  *media.Processor
	logger *slog.Logger

	loginLimiter  *auth.Limiter
	signupLimiter *auth.Limiter
	actionLimiter *auth.Limiter

	tplMu sync.RWMutex
	tpl   map[string]*template.Template
}

func New(cfg config.Config, st *store.Store, mp *media.Processor, logger *slog.Logger) (*Server, error) {
	if st == nil {
		return nil, errors.New("web: store is required")
	}
	if mp == nil {
		return nil, errors.New("web: media processor is required")
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{
		cfg:           cfg,
		store:         st,
		media:         mp,
		logger:        logger,
		loginLimiter:  auth.NewLimiter(10, time.Minute, nil),
		signupLimiter: auth.NewLimiter(10, time.Minute, nil),
		actionLimiter: auth.NewLimiter(30, time.Minute, nil),
		tpl:           make(map[string]*template.Template),
	}, nil
}

func (s *Server) Handler() http.Handler {
	return s.middleware(s.routes())
}

func (s *Server) middleware(next http.Handler) http.Handler {
	h := next
	h = s.sessionMiddleware(h)
	h = s.csrfMiddleware(h)
	h = s.bodyLimit(h)
	h = s.securityHeaders(h)
	h = s.accessLog(h)
	h = s.requestID(h)
	h = s.recover(h)
	return h
}

func (s *Server) redirect(w http.ResponseWriter, r *http.Request, path string) {
	if isHTMX(r) {
		w.Header().Set("HX-Redirect", path)
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, path, http.StatusSeeOther)
}
