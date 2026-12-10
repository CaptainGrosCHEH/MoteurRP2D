// Package client contient le client web (Phaser), intégré à l'exécutable.
package client

import "embed"

// Files contient index.html, les scripts, les styles et Phaser.
//
//go:embed index.html style.css js vendor
var Files embed.FS
