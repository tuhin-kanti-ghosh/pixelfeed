package web

import (
	"errors"
	"net/http"
	"strings"

	"pixelfeed/internal/store"
)

func (s *Server) handleSettingsGet(w http.ResponseWriter, r *http.Request) {
	s.renderSettings(w, r, settingsValues(currentUser(r)), map[string]string{})
}

func (s *Server) handleSettingsProfilePost(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	values := map[string]string{
		"display_name": strings.TrimSpace(r.FormValue("display_name")),
		"bio":          strings.TrimSpace(r.FormValue("bio")),
	}
	errs := ValidateProfile(values["display_name"], values["bio"])
	if len(errs) > 0 {
		s.renderSettings(w, r, values, errs)
		return
	}

	if err := s.store.UpdateProfile(r.Context(), user.ID, values["display_name"], values["bio"]); err != nil {
		s.logger.Error("update profile", "error", err, "user_id", user.ID)
		s.renderError(w, r, http.StatusInternalServerError, "Something went wrong")
		return
	}
	s.redirect(w, r, "/settings/profile")
}

func (s *Server) handleSettingsAvatarPost(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			s.renderError(w, r, http.StatusRequestEntityTooLarge, "That image is too large")
			return
		}
		s.renderSettings(w, r, settingsValues(user), map[string]string{"avatar": "The form could not be read."})
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}

	file, _, err := r.FormFile("avatar")
	if err != nil {
		s.renderSettings(w, r, settingsValues(user), map[string]string{"avatar": "Choose a JPEG or PNG image."})
		return
	}
	defer file.Close()

	path, err := s.media.ProcessAvatar(file)
	if err != nil {
		s.renderSettings(w, r, settingsValues(user), map[string]string{"avatar": "Choose a JPEG or PNG image up to 8 MiB."})
		return
	}

	oldPath, err := s.store.SetAvatar(r.Context(), user.ID, path)
	if err != nil {
		_ = s.media.Delete(path)
		s.logger.Error("set avatar", "error", err, "user_id", user.ID)
		s.renderError(w, r, http.StatusInternalServerError, "Something went wrong")
		return
	}
	if oldPath != "" {
		if err := s.media.Delete(oldPath); err != nil {
			s.logger.Warn("delete old avatar", "error", err, "user_id", user.ID)
		}
	}
	s.redirect(w, r, "/settings/profile")
}

func (s *Server) renderSettings(w http.ResponseWriter, r *http.Request, values, errs map[string]string) {
	s.render(w, "settings.html", settingsView{
		BaseView: s.baseView(r, "Settings"),
		Errors:   errs,
		Values:   values,
	})
}

func settingsValues(user *store.User) map[string]string {
	if user == nil {
		return map[string]string{}
	}
	return map[string]string{
		"display_name": user.DisplayName,
		"bio":          user.Bio,
	}
}
