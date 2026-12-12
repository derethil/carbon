package section

type CostpointConfig struct {
	URL            string `key:"url" flag:"costpoint-url" usage:"Costpoint timesheet URL"`
	BrowserProfile string `key:"browser_profile" flag:"costpoint-profile" usage:"Chromium user data directory for Costpoint"`
}
