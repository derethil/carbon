package config

import (
	"path/filepath"

	"github.com/adrg/xdg"
)

var ConfigDir = filepath.Join(xdg.ConfigHome, "carbon")
var StateDir = filepath.Join(xdg.StateHome, "carbon")
