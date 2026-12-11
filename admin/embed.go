// Package admin contient la page web d'administration, intégrée à
// l'exécutable.
package adminui

import "embed"

// Files contient index.html, admin.js, editeur.js et admin.css.
//
//go:embed index.html admin.js admin.css editeur.js
var Files embed.FS
