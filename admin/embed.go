// Package admin embeds the built admin console (admin/dist, produced by
// `npm run build` in admin/). It is a front end of its own, served under
// /admin/: the player (web/) carries none of it.
package admin

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// FS returns the built console rooted at dist/.
func FS() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
