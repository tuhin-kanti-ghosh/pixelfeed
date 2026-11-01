package migrations

import "embed"

//go:embed *.sql
var FS embed.FS

const LatestVersion int64 = 1
