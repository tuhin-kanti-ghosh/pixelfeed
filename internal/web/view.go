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

type feedView struct {
	BaseView
	Posts      []store.Post
	NextCursor string
}

type profileView struct {
	BaseView
	Profile     store.User
	Posts       []store.Post
	Followers   int
	Following   int
	PostCount   int
	IsFollowing bool
	NextCursor  string
}

type searchView struct {
	BaseView
	Query string
	Users []store.User
}

type newPostView struct {
	BaseView
	Errors map[string]string
	Values map[string]string
}

type postView struct {
	BaseView
	Post     store.Post
	Comments []store.Comment
}
