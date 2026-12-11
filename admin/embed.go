// Package admin contient la page web d'administration, intégrée à
// l'exécutable.
package adminui

import "embed"

// Files contient index.html, admin.js et admin.css.
//
//go:embed index.html admin.js admin.css
var Files embed.FS
