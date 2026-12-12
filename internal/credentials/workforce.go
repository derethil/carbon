package credentials

import (
	_ "embed"
	"errors"
	"fmt"
	"os/user"

	secretspec "github.com/cachix/secretspec/secretspec-go"
	"github.com/derethil/carbon/internal/config"
	"github.com/zalando/go-keyring"
)

const (
	WorkforceEmail    = "WORKFORCE_EMAIL"
	WorkforcePassword = "WORKFORCE_PASSWORD"
	profile           = "default"
)

//go:embed secretspec.toml
var manifest []byte

type Workforce struct {
	Email    string
	Password string
	pending  []secret
}

type secret struct {
	key   string
	value string
}

func LoadWorkforce(ask func(string) (string, error)) (Workforce, error) {
	resolver, err := workforceSecretResolver()
	if err != nil {
		return Workforce{}, err
	}

	var login Workforce
	for _, key := range []string{WorkforceEmail, WorkforcePassword} {
		value, err := resolveSecret(resolver, key)
		if err != nil {
			return Workforce{}, err
		}
		if value == "" {
			value, err = ask(key)
			if err != nil {
				return Workforce{}, err
			}
			login.pending = append(login.pending, secret{key: key, value: value})
		}
		if key == WorkforceEmail {
			login.Email = value
		} else {
			login.Password = value
		}
	}
	return login, nil
}

func LoadWorkforceEmail() (string, error) {
	resolver, err := workforceSecretResolver()
	if err != nil {
		return "", err
	}
	return resolveSecret(resolver, WorkforceEmail)
}

func workforceSecretResolver() (*secretspec.Builder, error) {
	path, err := ensureManifest(config.ConfigDir)
	if err != nil {
		return nil, err
	}
	return secretspec.New().
		WithPath(path).
		WithProfile(profile).
		WithReason("Sign in to QuickBooks Workforce"), nil
}

func resolveSecret(resolver *secretspec.Builder, key string) (string, error) {
	resolved, err := resolver.WithScope(key).Load()
	var missing *secretspec.MissingRequiredError
	switch {
	case errors.As(err, &missing):
		return "", nil
	case err != nil:
		return "", fmt.Errorf("resolve %s from Carbon's Secretspec manifest: %w", key, err)
	default:
		return resolved.Secrets[key].Get(), nil
	}
}

func (login Workforce) Save() error {
	return storeSecrets(login.pending)
}

func PromptWorkforce(ask func(string) (string, error)) (Workforce, error) {
	email, err := ask(WorkforceEmail)
	if err != nil {
		return Workforce{}, err
	}
	password, err := ask(WorkforcePassword)
	if err != nil {
		return Workforce{}, err
	}
	return Workforce{Email: email, Password: password}, nil
}

func (login Workforce) Replace() error {
	account, err := user.Current()
	if err != nil {
		return fmt.Errorf("find the current system keyring account: %w", err)
	}

	emailService := keyringService(WorkforceEmail)
	previousEmail, readErr := keyring.Get(emailService, account.Username)
	if readErr != nil && !errors.Is(readErr, keyring.ErrNotFound) {
		return fmt.Errorf("read the current Workforce email: %w", readErr)
	}
	if err := keyring.Set(emailService, account.Username, login.Email); err != nil {
		return fmt.Errorf("replace the Workforce email: %w", err)
	}
	if err := keyring.Set(keyringService(WorkforcePassword), account.Username, login.Password); err != nil {
		restoreErr := restoreEmail(emailService, account.Username, previousEmail, readErr == nil)
		return errors.Join(fmt.Errorf("replace the Workforce password: %w", err), restoreErr)
	}
	return nil
}

func restoreEmail(service, account, previous string, existed bool) error {
	var err error
	if existed {
		err = keyring.Set(service, account, previous)
	} else {
		err = keyring.Delete(service, account)
	}
	if err != nil {
		return fmt.Errorf("restore the previous Workforce email: %w", err)
	}
	return nil
}

func storeSecrets(values []secret) error {
	if len(values) == 0 {
		return nil
	}
	account, err := user.Current()
	if err != nil {
		return fmt.Errorf("find the current system keyring account: %w", err)
	}

	for _, value := range values {
		if err := keyring.Set(keyringService(value.key), account.Username, value.value); err != nil {
			return fmt.Errorf("store %s in the system keyring: %w", value.key, err)
		}
	}
	return nil
}

func keyringService(key string) string {
	// Match Secretspec's default keyring coordinates. Its Go SDK only reads.
	return "secretspec/carbon/" + profile + "/" + key
}
