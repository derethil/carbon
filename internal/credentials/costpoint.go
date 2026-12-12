package credentials

import (
	"errors"
	"fmt"

	secretspec "github.com/cachix/secretspec/secretspec-go"
	"github.com/derethil/carbon/internal/config"
	"github.com/knadh/koanf/parsers/toml"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"
)

const (
	CostpointUsername = "COSTPOINT_USERNAME"
	CostpointPassword = "COSTPOINT_PASSWORD"
)

type Costpoint struct {
	Username string
	Password string
	pending  []secret
}

func LoadCostpoint(replacePassword bool, ask func(string) (string, error)) (Costpoint, error) {
	path, err := ensureManifest(config.ConfigDir)
	if err != nil {
		return Costpoint{}, err
	}
	settings := koanf.New(".")
	if err := settings.Load(file.Provider(path), toml.Parser()); err != nil {
		return Costpoint{}, fmt.Errorf("read Carbon's Secretspec manifest: %w", err)
	}
	project, _ := settings.Get("project.name").(string)

	var login Costpoint
	for _, field := range []struct {
		key   string
		value *string
	}{{CostpointUsername, &login.Username}, {CostpointPassword, &login.Password}} {
		resolved, err := loadCostpointSecret(path, field.key)
		if err != nil {
			return Costpoint{}, err
		}
		secretValue := resolved.Secrets[field.key]
		if secretValue.AsPath {
			return Costpoint{}, fmt.Errorf("%s must be a secret value in Secretspec", field.key)
		}
		// The shared keyring writer uses Carbon's default project and key name.
		managed := project == "carbon" && !settings.Exists("project.extends") &&
			!settings.Exists("profiles."+profile+"."+field.key+".ref") &&
			isDefaultKeyring(resolved.Provider) &&
			(secretValue.SourceProvider == nil || isDefaultKeyring(*secretValue.SourceProvider))

		replace := replacePassword && field.key == CostpointPassword
		if replace && !managed {
			return Costpoint{}, fmt.Errorf("update %s in your Secretspec provider to replace the Costpoint password", field.key)
		}
		value := secretValue.Get()
		if value == "" || replace {
			value, err = ask(field.key)
			if err != nil {
				return Costpoint{}, err
			}
			if managed {
				login.pending = append(login.pending, secret{key: field.key, value: value})
			}
		}
		*field.value = value
	}
	return login, nil
}

func loadCostpointSecret(path, key string) (*secretspec.Resolved, error) {
	resolver := secretspec.New().WithPath(path).WithProfile(profile).
		WithReason("Sign in to Deltek Costpoint").WithScope(key)
	resolved, err := resolver.Load()
	var missing *secretspec.MissingRequiredError
	if errors.As(err, &missing) {
		return &secretspec.Resolved{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("resolve %s from Carbon's Secretspec manifest: %w", key, err)
	}
	return resolved, nil
}

func isDefaultKeyring(provider string) bool {
	return provider == "keyring" || provider == "keyring://"
}

func (login Costpoint) Save() error {
	return storeSecrets(login.pending)
}
