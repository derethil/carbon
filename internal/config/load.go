package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/knadh/koanf/parsers/toml"
	"github.com/knadh/koanf/providers/confmap"
	"github.com/knadh/koanf/providers/env"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/providers/structs"
	"github.com/knadh/koanf/v2"
	"github.com/urfave/cli/v3"
)

func DefaultConfigPath() string {
	return filepath.Join(ConfigDir, "config.toml")
}

func Load(cmd *cli.Command, path string) (Config, error) {
	return load(path, cmd.IsSet("config"), flagValues(cmd))
}

func load(path string, explicit bool, flags map[string]any) (Config, error) {
	configured := koanf.New(".")
	if _, err := os.Stat(path); err == nil {
		if err := configured.Load(file.Provider(path), toml.Parser()); err != nil {
			return Config{}, fmt.Errorf("read config %q: %w", path, err)
		}
		if err := applyFlatKeys(configured); err != nil {
			return Config{}, err
		}
	} else if explicit || !errors.Is(err, fs.ErrNotExist) {
		return Config{}, fmt.Errorf("read config %q: %w", path, err)
	}

	if err := configured.Load(env.ProviderWithValue("CARBON_", ".", envValues()), nil); err != nil {
		return Config{}, err
	}
	if err := configured.Load(confmap.Provider(flags, "."), nil); err != nil {
		return Config{}, err
	}

	settings := koanf.New(".")
	if err := settings.Load(structs.Provider(defaultConfig, "key"), nil); err != nil {
		return Config{}, err
	}
	if err := settings.Merge(configured); err != nil {
		return Config{}, err
	}

	var cfg Config
	err := settings.UnmarshalWithConf("", &cfg, koanf.UnmarshalConf{Tag: "key"})
	return cfg, err
}

// Accept the flat TOML keys from the initial CLI alongside the sectioned schema.
func applyFlatKeys(configured *koanf.Koanf) error {
	aliases := make(map[string]any)
	walkSchema(reflect.ValueOf(defaultConfig), "", "", func(field schemaField) {
		if configured.Exists(field.Leaf) && !configured.Exists(field.Key) {
			aliases[field.Key] = configured.Get(field.Leaf)
		}
	})
	return configured.Load(confmap.Provider(aliases, "."), nil)
}

func envValues() func(string, string) (string, any) {
	keys := make(map[string]string)
	walkSchema(reflect.ValueOf(defaultConfig), "", "", func(field schemaField) {
		name := field.envName()
		keys[name] = field.Key
		if _, set := os.LookupEnv(name); !set {
			keys["CARBON_"+strings.ToUpper(field.Leaf)] = field.Key
		}
	})
	return func(name, value string) (string, any) {
		return keys[name], value
	}
}
