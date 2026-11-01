package web

import (
	"net/http"

	"pixelfeed/internal/store"
)

type BaseView struct {
	Title       string
	User        *store.User
	CSRF        string
	CurrentPath string
}

func (s *Server) baseView(r *http.Request, title string) BaseView {
	return BaseView{
		Title:       title,
		User:        currentUser(r),
		CSRF:        csrfToken(r),
		CurrentPath: r.URL.Path,
	}
}
