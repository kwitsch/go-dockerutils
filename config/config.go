// Package config fills a struct from environment variables and Docker secrets.
package config

import (
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/creasty/defaults"
	"github.com/knadh/koanf/providers/env/v2"
	"github.com/knadh/koanf/v2"
)

const secretsDir = "/run/secrets"

// Load fills config, a pointer to a struct, with three layers: the values of the
// default tags, the environment variables that start with prefix, and the files
// in /run/secrets whose names start with prefix. A later layer replaces an
// earlier one.
//
// The name of a variable is the prefix, an underscore and the path of koanf tags
// joined with underscores: with the prefix APP, the field tagged port in a struct
// tagged redis is APP_REDIS_PORT. Upper and lower case are the same after the
// prefix. A tag must not contain an underscore, because every underscore starts
// the next level.
//
// Load also sets the content of every secret as an environment variable of the process.
func Load(prefix string, config any) error {
	return load(prefix, config, os.DirFS(secretsDir))
}

func load(prefix string, config any, secrets fs.FS) error {
	if err := defaults.Set(config); err != nil {
		return fmt.Errorf("set defaults: %w", err)
	}

	if !strings.HasSuffix(prefix, "_") {
		prefix += "_"
	}

	if err := loadSecrets(prefix, secrets); err != nil {
		return fmt.Errorf("read secrets: %w", err)
	}

	k := koanf.New(".")

	provider := env.Provider(".", env.Opt{
		Prefix: prefix,
		TransformFunc: func(key, value string) (string, any) {
			return strings.ReplaceAll(strings.ToLower(strings.TrimPrefix(key, prefix)), "_", "."), value
		},
	})
	if err := k.Load(provider, nil); err != nil {
		return fmt.Errorf("read environment: %w", err)
	}

	if err := k.Unmarshal("", config); err != nil {
		return fmt.Errorf("parse %s* environment variables: %w", prefix, err)
	}

	return nil
}

// loadSecrets copies all secrets with prefix to the environment.
func loadSecrets(prefix string, secrets fs.FS) error {
	// Without secrets there is no directory. Outside of a container it can
	// belong to something else and be unreadable, which is not an error either.
	entries, _ := fs.ReadDir(secrets, ".")

	for _, entry := range entries {
		name, ok := strings.CutPrefix(entry.Name(), prefix)
		if !ok || entry.IsDir() {
			continue
		}

		content, err := fs.ReadFile(secrets, entry.Name())
		if err != nil {
			return err
		}

		if len(content) == 0 {
			continue
		}

		if err := os.Setenv(prefix+strings.ToUpper(name), strings.TrimSpace(string(content))); err != nil {
			return err
		}
	}

	return nil
}
