package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"pixelfeed/internal/store"
)

func (s *Server) handleLike(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePostID(r)
	if !ok {
		s.renderError(w, r, http.StatusNotFound, "Page not found")
		return
	}
	user := currentUser(r)

	liked, count, err := s.store.ToggleLike(r.Context(), user.ID, id)
	if errors.Is(err, store.ErrNotFound) {
		s.renderError(w, r, http.StatusNotFound, "Page not found")
		return
	}
	if err != nil {
		s.logger.Error("toggle like", "error", err, "post_id", id, "user_id", user.ID)
		s.renderError(w, r, http.StatusInternalServerError, "Something went wrong")
		return
	}

	button := likeButton{
		PostID: id,
		Liked:  liked,
		Count:  count,
		CSRF:   csrfToken(r),
	}
	if isHTMX(r) {
		s.renderPartial(w, "like_button", button)
		return
	}
	s.redirect(w, r, backPath(r, "/"))
}

func (s *Server) handleComment(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	if !s.actionLimiter.Allow("comment:" + user.Username) {
		s.tooMany(w, r)
		return
	}
	id, ok := parsePostID(r)
	if !ok {
		s.renderError(w, r, http.StatusNotFound, "Page not found")
		return
	}

	body := strings.TrimSpace(r.FormValue("body"))
	errs := ValidateComment(body)
	if len(errs) > 0 {
		if isHTMX(r) {
			comments, err := s.store.Comments(r.Context(), id, 100)
			if err != nil {
				s.logger.Error("load comments", "error", err, "post_id", id)
				s.renderError(w, r, http.StatusInternalServerError, "Something went wrong")
				return
			}
			s.renderComments(w, r, id, comments, errs, map[string]string{"body": body})
			return
		}
		s.renderPostDetail(w, r, id, errs, map[string]string{"body": body})
		return
	}

	if _, err := s.store.AddComment(r.Context(), id, user.ID, body); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.renderError(w, r, http.StatusNotFound, "Page not found")
			return
		}
		s.logger.Error("add comment", "error", err, "post_id", id, "user_id", user.ID)
		s.renderError(w, r, http.StatusInternalServerError, "Something went wrong")
		return
	}

	if isHTMX(r) {
		comments, err := s.store.Comments(r.Context(), id, 100)
		if err != nil {
			s.logger.Error("load comments", "error", err, "post_id", id)
			s.renderError(w, r, http.StatusInternalServerError, "Something went wrong")
			return
		}
		s.renderComments(w, r, id, comments, nil, nil)
		return
	}
	s.redirect(w, r, fmt.Sprintf("/posts/%d#comments", id))
}

func (s *Server) handleFollow(w http.ResponseWriter, r *http.Request) {
	target, err := s.store.UserByUsername(r.Context(), r.PathValue("username"))
	if errors.Is(err, store.ErrNotFound) {
		s.renderError(w, r, http.StatusNotFound, "Page not found")
		return
	}
	if err != nil {
		s.logger.Error("load follow target", "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "Something went wrong")
		return
	}

	user := currentUser(r)
	if target.ID == user.ID {
		s.renderError(w, r, http.StatusBadRequest, "You cannot follow yourself")
		return
	}

	following, err := s.store.ToggleFollow(r.Context(), user.ID, target.ID)
	if err != nil {
		s.logger.Error("toggle follow", "error", err, "user_id", user.ID, "target_id", target.ID)
		s.renderError(w, r, http.StatusInternalServerError, "Something went wrong")
		return
	}

	button := followButton{
		Username:  target.Username,
		Following: following,
		CSRF:      csrfToken(r),
	}
	if isHTMX(r) {
		s.renderPartial(w, "follow_button", button)
		return
	}
	s.redirect(w, r, backPath(r, "/users/"+target.Username))
}

func (s *Server) renderComments(w http.ResponseWriter, r *http.Request, postID int64, comments []store.Comment, errs, values map[string]string) {
	s.renderPartial(w, "comments", commentsView{
		BaseView: s.baseView(r, "Comments"),
		PostID:   postID,
		Comments: comments,
		Errors:   errs,
		Values:   values,
	})
}

func backPath(r *http.Request, fallback string) string {
	ref := strings.TrimSpace(r.Header.Get("Referer"))
	if ref == "" {
		return fallback
	}
	u, err := url.Parse(ref)
	if err != nil {
		return fallback
	}
	if u.IsAbs() {
		if u.Host != r.Host || (u.Scheme != "http" && u.Scheme != "https") {
			return fallback
		}
	}
	if u.Path == "" || !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "//") {
		return fallback
	}
	return u.RequestURI()
}
