package web

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"pixelfeed/internal/store"
)

func (s *Server) handleNewPostGet(w http.ResponseWriter, r *http.Request) {
	s.render(w, "new_post.html", newPostView{
		BaseView: s.baseView(r, "New post"),
		Errors:   map[string]string{},
		Values:   map[string]string{},
	})
}

func (s *Server) handleNewPostPost(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	if !s.actionLimiter.Allow("post:" + user.Username) {
		s.tooMany(w, r)
		return
	}

	if err := r.ParseMultipartForm(32 << 20); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			s.renderError(w, r, http.StatusRequestEntityTooLarge, "That photo is too large")
			return
		}
		s.renderNewPost(w, r, map[string]string{}, map[string]string{"form": "The form could not be read."})
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}

	values := map[string]string{
		"caption":  strings.TrimSpace(r.FormValue("caption")),
		"alt_text": strings.TrimSpace(r.FormValue("alt_text")),
	}
	errs := ValidatePost(values["caption"], values["alt_text"])

	file, _, fileErr := r.FormFile("image")
	if fileErr != nil {
		errs["image"] = "Choose a JPEG or PNG image."
	}
	if file != nil {
		defer file.Close()
	}
	if len(errs) > 0 {
		s.renderNewPost(w, r, values, errs)
		return
	}

	images, err := s.media.ProcessPost(file)
	if err != nil {
		errs["image"] = "Choose a JPEG or PNG image up to 8 MiB."
		s.renderNewPost(w, r, values, errs)
		return
	}

	id, err := s.store.CreatePost(r.Context(), user.ID, values["caption"], values["alt_text"], images.DisplayPath, images.ThumbPath)
	if err != nil {
		_ = s.media.Delete(images.DisplayPath, images.ThumbPath)
		s.logger.Error("create post", "error", err, "user_id", user.ID)
		s.renderError(w, r, http.StatusInternalServerError, "Something went wrong")
		return
	}
	s.redirect(w, r, fmt.Sprintf("/posts/%d", id))
}

func (s *Server) handlePostDetail(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePostID(r)
	if !ok {
		s.renderError(w, r, http.StatusNotFound, "Page not found")
		return
	}
	s.renderPostDetail(w, r, id, nil, nil)
}

func (s *Server) renderPostDetail(w http.ResponseWriter, r *http.Request, id int64, commentErrors, commentValues map[string]string) {
	post, err := s.store.PostByID(r.Context(), id, currentViewerID(r))
	if errors.Is(err, store.ErrNotFound) {
		s.renderError(w, r, http.StatusNotFound, "Page not found")
		return
	}
	if err != nil {
		s.logger.Error("load post", "error", err, "post_id", id)
		s.renderError(w, r, http.StatusInternalServerError, "Something went wrong")
		return
	}

	comments, err := s.store.Comments(r.Context(), id, 100)
	if err != nil {
		s.logger.Error("load comments", "error", err, "post_id", id)
		s.renderError(w, r, http.StatusInternalServerError, "Something went wrong")
		return
	}

	base := s.baseView(r, post.Author.DisplayName+" on PixelFeed")
	s.render(w, "post.html", postView{
		BaseView: base,
		Post:     post,
		Comments: comments,
		CommentSection: commentsView{
			BaseView: base,
			PostID:   id,
			Comments: comments,
			Errors:   commentErrors,
			Values:   commentValues,
		},
		LikeButton: likeButton{
			PostID: id,
			Liked:  post.LikedByMe,
			Count:  post.LikeCount,
			CSRF:   csrfToken(r),
		},
	})
}

func (s *Server) handleDeletePost(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	id, ok := parsePostID(r)
	if !ok {
		s.renderError(w, r, http.StatusNotFound, "Page not found")
		return
	}

	imagePath, thumbPath, err := s.store.DeletePost(r.Context(), id, user.ID)
	if errors.Is(err, store.ErrNotFound) {
		s.renderError(w, r, http.StatusNotFound, "Page not found")
		return
	}
	if err != nil {
		s.logger.Error("delete post", "error", err, "post_id", id, "user_id", user.ID)
		s.renderError(w, r, http.StatusInternalServerError, "Something went wrong")
		return
	}
	if err := s.media.Delete(imagePath, thumbPath); err != nil {
		s.logger.Warn("delete post media", "error", err, "post_id", id)
	}
	s.redirect(w, r, "/users/"+user.Username)
}

func (s *Server) renderNewPost(w http.ResponseWriter, r *http.Request, values, errs map[string]string) {
	s.render(w, "new_post.html", newPostView{
		BaseView: s.baseView(r, "New post"),
		Errors:   errs,
		Values:   values,
	})
}

func parsePostID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}
