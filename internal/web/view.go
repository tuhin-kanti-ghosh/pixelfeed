package web

import "pixelfeed/internal/store"

type BaseView struct {
	Title       string
	User        *store.User
	CSRF        string
	CurrentPath string
}
