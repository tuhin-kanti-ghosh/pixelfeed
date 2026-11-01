package web

import (
	"bytes"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"pixelfeed/internal/store"
	"pixelfeed/templates"
)

func templateFuncs() template.FuncMap {
	return template.FuncMap{
		"mediaURL":  mediaURL,
		"avatarURL": avatarURL,
		"timeAgo":   timeAgo,
		"plural": func(n int, one, many string) string {
			if n == 1 {
				return one
			}
			return many
		},
		"likeButton": func(postID int64, liked bool, count int, csrf string) likeButton {
			return likeButton{PostID: postID, Liked: liked, Count: count, CSRF: csrf}
		},
		"postCard": func(post store.Post, csrf string) postCard {
			return postCard{Post: post, CSRF: csrf}
		},
	}
}

func mediaURL(p string) string {
	p = strings.TrimPrefix(p, "/")
	if p == "" {
		return ""
	}
	return "/media/" + p
}

func avatarURL(p string) string {
	if p == "" {
		return "/static/avatar.svg"
	}
	return mediaURL(p)
}

func timeAgo(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 7*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	default:
		return t.Format("Jan 2, 2006")
	}
}

func (s *Server) cachedTemplate(key string, build func() (*template.Template, error)) (*template.Template, error) {
	s.tplMu.RLock()
	t := s.tpl[key]
	s.tplMu.RUnlock()
	if t != nil {
		return t, nil
	}

	t, err := build()
	if err != nil {
		return nil, err
	}
	s.tplMu.Lock()
	if existing := s.tpl[key]; existing != nil {
		t = existing
	} else {
		s.tpl[key] = t
	}
	s.tplMu.Unlock()
	return t, nil
}

func (s *Server) templateFor(page string) (*template.Template, error) {
	return s.cachedTemplate("page:"+page, func() (*template.Template, error) {
		files := []string{"layout.html", page}
		partials, err := fs.Glob(templates.FS, "partials/*.html")
		if err != nil {
			return nil, err
		}
		files = append(files, partials...)
		t, err := template.New("layout").Funcs(templateFuncs()).ParseFS(templates.FS, files...)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", page, err)
		}
		return t, nil
	})
}

func (s *Server) partialsTemplate() (*template.Template, error) {
	return s.cachedTemplate("partials", func() (*template.Template, error) {
		files, err := fs.Glob(templates.FS, "partials/*.html")
		if err != nil {
			return nil, err
		}
		if len(files) == 0 {
			return nil, fmt.Errorf("no partial templates")
		}
		t, err := template.New("partials").Funcs(templateFuncs()).ParseFS(templates.FS, files...)
		if err != nil {
			return nil, fmt.Errorf("parse partials: %w", err)
		}
		return t, nil
	})
}

func (s *Server) render(w http.ResponseWriter, name string, data any) {
	s.renderStatus(w, name, data, http.StatusOK)
}

func (s *Server) renderStatus(w http.ResponseWriter, name string, data any, status int) {
	t, err := s.templateFor(name)
	if err != nil {
		s.logger.Error("load template", "template", name, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "layout", data); err != nil {
		s.logger.Error("render template", "template", name, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

func (s *Server) renderPartial(w http.ResponseWriter, name string, data any) {
	t, err := s.partialsTemplate()
	if err != nil {
		s.logger.Error("load partials", "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	if t.Lookup(name) == nil {
		s.logger.Error("missing partial", "template", name)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, name, data); err != nil {
		s.logger.Error("render partial", "template", name, "error", err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(buf.Bytes())
}

func (s *Server) renderError(w http.ResponseWriter, r *http.Request, status int, title string) {
	page := "500.html"
	if status == http.StatusNotFound {
		page = "404.html"
		title = "Page not found"
	}
	s.renderStatus(w, page, BaseView{
		Title:       title,
		User:        currentUser(r),
		CSRF:        csrfToken(r),
		CurrentPath: r.URL.Path,
	}, status)
}
