package section

type CostpointConfig struct {
	WorkforceCustomer string `key:"workforce_customer"`
	Project           string `key:"project"`
	Location          string `key:"location"`
	Description       string `key:"description"`
	URL               string `key:"url" flag:"costpoint-url" usage:"Costpoint timesheet URL"`
	BrowserProfile    string `key:"browser_profile" flag:"costpoint-profile" usage:"Chromium user data directory for Costpoint"`
}
