package section

type WorkforceConfig struct {
	Browser            string `key:"browser" flag:"browser" usage:"Chromium executable"`
	Profile            string `key:"profile" flag:"profile" usage:"Carbon's Chromium user data directory"`
	VerificationMethod string `key:"verification_method" flag:"verification-method" usage:"Intuit verification delivery method: text, call, or email"`
}
