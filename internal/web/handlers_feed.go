package web

import (
	"net/http"
	"strings"

	"pixelfeed/internal/store"
)

const pageSize = 20

func (s *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	if user == nil {
		s.handleLanding(w, r)
		return
	}

	cursor, err := store.DecodeCursor(r.URL.Query().Get("cursor"))
	if err != nil {
		s.renderError(w, r, http.StatusBadRequest, "Invalid page")
		return
	}
	posts, err := s.store.Feed(r.Context(), user.ID, cursor, pageSize+1)
	if err != nil {
		s.logger.Error("load feed", "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "Something went wrong")
		return
	}
	posts, next := trimPage(posts)
	s.render(w, "feed.html", feedView{
		BaseView:   s.baseView(r, "Your feed"),
		Posts:      posts,
		NextCursor: next,
	})
}

func (s *Server) handleExplore(w http.ResponseWriter, r *http.Request) {
	var viewerID int64
	if user := currentUser(r); user != nil {
		viewerID = user.ID
	}

	cursor, err := store.DecodeCursor(r.URL.Query().Get("cursor"))
	if err != nil {
		s.renderError(w, r, http.StatusBadRequest, "Invalid page")
		return
	}
	posts, err := s.store.Explore(r.Context(), viewerID, cursor, pageSize+1)
	if err != nil {
		s.logger.Error("load explore", "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "Something went wrong")
		return
	}
	posts, next := trimPage(posts)
	s.render(w, "explore.html", feedView{
		BaseView:   s.baseView(r, "Explore"),
		Posts:      posts,
		NextCursor: next,
	})
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	var users []store.User
	if q != "" {
		found, err := s.store.SearchUsers(r.Context(), q, 20)
		if err != nil {
			s.logger.Error("search users", "error", err)
			s.renderError(w, r, http.StatusInternalServerError, "Something went wrong")
			return
		}
		users = found
	}
	s.render(w, "search.html", searchView{
		BaseView: s.baseView(r, "Search"),
		Query:    q,
		Users:    users,
	})
}

func trimPage(posts []store.Post) ([]store.Post, string) {
	if len(posts) <= pageSize {
		return posts, ""
	}
	last := posts[pageSize-1]
	return posts[:pageSize], store.EncodeCursor(store.Cursor{CreatedAt: last.CreatedAt, ID: last.ID})
}
