package web

import (
	"errors"
	"net/http"

	"pixelfeed/internal/store"
)

func (s *Server) handleProfile(w http.ResponseWriter, r *http.Request) {
	profile, err := s.store.UserByUsername(r.Context(), r.PathValue("username"))
	if errors.Is(err, store.ErrNotFound) {
		s.renderError(w, r, http.StatusNotFound, "Page not found")
		return
	}
	if err != nil {
		s.logger.Error("load profile", "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "Something went wrong")
		return
	}

	cursor, err := store.DecodeCursor(r.URL.Query().Get("cursor"))
	if err != nil {
		s.renderError(w, r, http.StatusBadRequest, "Invalid page")
		return
	}
	posts, err := s.store.UserPosts(r.Context(), profile.Username, currentViewerID(r), cursor, pageSize+1)
	if err != nil {
		s.logger.Error("load profile posts", "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "Something went wrong")
		return
	}
	posts, next := trimPage(posts)

	followers, following, err := s.store.FollowCounts(r.Context(), profile.ID)
	if err != nil {
		s.logger.Error("load follow counts", "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "Something went wrong")
		return
	}
	postCount, err := s.store.CountUserPosts(r.Context(), profile.ID)
	if err != nil {
		s.logger.Error("count profile posts", "error", err)
		s.renderError(w, r, http.StatusInternalServerError, "Something went wrong")
		return
	}

	var isFollowing bool
	view := profileView{
		BaseView:   s.baseView(r, profile.DisplayName+" (@"+profile.Username+")"),
		Profile:    profile,
		Posts:      posts,
		Followers:  followers,
		Following:  following,
		PostCount:  postCount,
		NextCursor: next,
	}
	if viewer := currentUser(r); viewer != nil && viewer.ID != profile.ID {
		isFollowing, err = s.store.IsFollowing(r.Context(), viewer.ID, profile.ID)
		if err != nil {
			s.logger.Error("check following", "error", err)
			s.renderError(w, r, http.StatusInternalServerError, "Something went wrong")
			return
		}
		view.IsFollowing = isFollowing
		view.FollowButton = followButton{
			Username:  profile.Username,
			Following: isFollowing,
			CSRF:      csrfToken(r),
		}
	}

	s.render(w, "profile.html", view)
}

func currentViewerID(r *http.Request) int64 {
	if user := currentUser(r); user != nil {
		return user.ID
	}
	return 0
}
