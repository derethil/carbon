package workforce

import (
	"context"
	"github.com/derethil/carbon/internal/chromium"
	"github.com/derethil/carbon/internal/config"
)

const TimeURL = "https://workforce.intuit.com/app/payroll-employee-portal-ui/portal/time"

type Browser struct {
	executable         string
	profile            string
	verificationMethod string
}

func FromConfig(cfg config.Config) Browser {
	return Browser{
		executable:         cfg.Workforce.Browser,
		profile:            cfg.Workforce.Profile,
		verificationMethod: cfg.Workforce.VerificationMethod,
	}
}

func (b Browser) open(ctx context.Context, visible bool) (context.Context, func(), error) {
	return chromium.Open(ctx, b.executable, b.profile, visible)
}
