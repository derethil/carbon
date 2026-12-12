package config

import (
	"path/filepath"

	"github.com/derethil/carbon/internal/config/section"
)

type Config struct {
	Entry     section.EntryConfig     `key:"entry" category:"ENTRY DEFAULTS"`
	Workforce section.WorkforceConfig `key:"workforce" category:"WORKFORCE OPTIONS"`
	Costpoint section.CostpointConfig `key:"costpoint" category:"COSTPOINT OPTIONS"`
}

var defaultConfig = Config{
	Entry: section.EntryConfig{
		Hours:   "8",
		Service: "Direct Labor",
	},
	Workforce: section.WorkforceConfig{
		Browser:            "chromium",
		Profile:            filepath.Join(StateDir, "chromium"),
		VerificationMethod: "text",
	},
	Costpoint: section.CostpointConfig{
		BrowserProfile: filepath.Join(StateDir, "costpoint-chromium"),
	},
}
