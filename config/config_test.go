package config

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

type settings struct {
	Name     string            `koanf:"name"     default:"unnamed"`
	Port     int               `koanf:"port"     default:"53"`
	Verbose  bool              `koanf:"verbose"  default:"true"`
	Interval time.Duration     `koanf:"interval" default:"5m"`
	Redis    redis             `koanf:"redis"`
	Lists    map[int]string    `koanf:"lists"`
	Hosts    map[string]server `koanf:"hosts"`
}

type redis struct {
	Password     string `koanf:"password"`
	MaxLifetimes int    `koanf:"maxLifetimes" default:"3"`
}

type server struct {
	Mac map[int]string `koanf:"mac"`
}

func defaultSettings() settings {
	return settings{
		Name:     "unnamed",
		Port:     53,
		Verbose:  true,
		Interval: 5 * time.Minute,
		Redis:    redis{MaxLifetimes: 3},
	}
}

// writeSecret stores a secret in dir and restores the environment variable that Load sets for it after the test.
func writeSecret(t *testing.T, dir, name, content, variable string) {
	t.Helper()
	t.Setenv(variable, "")

	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDefaultsApplyWithoutVariables(t *testing.T) {
	t.Setenv("OTHER_NAME", "ignored")

	var got settings
	if err := Load("UTILTEST_", &got); err != nil {
		t.Fatal(err)
	}

	if want := defaultSettings(); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestVariablesReplaceTheDefaults(t *testing.T) {
	for name, value := range map[string]string{
		"NAME":               "a=b, c",
		"PORT":               "5353",
		"VERBOSE":            "false",
		"INTERVAL":           "90s",
		"REDIS_PASSWORD":     "0123",
		"REDIS_MAXLIFETIMES": "7",
		"LISTS_1":            "https://example.com/one",
		"LISTS_20":           "https://example.com/two",
		"HOSTS_NAS_MAC_0":    "00:00:5e:00:53:01",
		"UNKNOWN":            "ignored",
	} {
		t.Setenv("UTILTEST_"+name, value)
	}

	want := settings{
		Name:     "a=b, c",
		Port:     5353,
		Interval: 90 * time.Second,
		Redis:    redis{Password: "0123", MaxLifetimes: 7},
		Lists:    map[int]string{1: "https://example.com/one", 20: "https://example.com/two"},
		Hosts:    map[string]server{"nas": {Mac: map[int]string{0: "00:00:5e:00:53:01"}}},
	}

	// The underscore after the prefix is optional.
	for _, prefix := range []string{"UTILTEST_", "UTILTEST"} {
		var got settings
		if err := Load(prefix, &got); err != nil {
			t.Fatal(err)
		}

		if !reflect.DeepEqual(got, want) {
			t.Errorf("prefix %s: got %+v, want %+v", prefix, got, want)
		}
	}
}

// An empty variable is a value of its own: it replaces the default.
func TestEmptyVariables(t *testing.T) {
	t.Setenv("UTILTEST_NAME", "")
	t.Setenv("UTILTEST_PORT", "")
	t.Setenv("UTILTEST_VERBOSE", "")

	want := defaultSettings()
	want.Name = ""
	want.Port = 0
	want.Verbose = false

	var got settings
	if err := Load("UTILTEST_", &got); err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestInvalidValuesAreErrors(t *testing.T) {
	for _, entry := range []string{
		"PORT=many", "PORT=1.5",
		"INTERVAL=", "INTERVAL=3600",
		"VERBOSE=yes",
		"LISTS_ONE=https://example.com",
	} {
		t.Run(entry, func(t *testing.T) {
			name, value, _ := strings.Cut(entry, "=")
			t.Setenv("UTILTEST_"+name, value)

			if err := Load("UTILTEST_", new(settings)); err == nil {
				t.Error("no error")
			}
		})
	}
}

func TestLoadNeedsAPointer(t *testing.T) {
	if err := Load("UTILTEST_", settings{}); err == nil {
		t.Error("no error")
	}
}

func TestSecretsReplaceVariables(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("UTILTEST_NAME", "variable")
	t.Setenv("UTILTEST_PORT", "5353")
	writeSecret(t, dir, "UTILTEST_name", " secret name\n", "UTILTEST_NAME")
	writeSecret(t, dir, "UTILTEST_REDIS_PASSWORD", "p@ss=word\n", "UTILTEST_REDIS_PASSWORD")
	writeSecret(t, dir, "UTILTEST_PORT", "", "UTILTEST_UNUSED") // empty files are ignored
	writeSecret(t, dir, "OTHER_INTERVAL", "1s", "UTILTEST_UNUSED")

	if err := os.Mkdir(filepath.Join(dir, "UTILTEST_VERBOSE"), 0o700); err != nil {
		t.Fatal(err)
	}

	want := defaultSettings()
	want.Name = "secret name"
	want.Port = 5353
	want.Redis.Password = "p@ss=word"

	var got settings
	if err := load("UTILTEST_", &got, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}

	if got := os.Getenv("UTILTEST_REDIS_PASSWORD"); got != "p@ss=word" {
		t.Errorf("the environment has %q", got)
	}
}

func TestSecretsWithALowerCasePrefix(t *testing.T) {
	dir := t.TempDir()
	writeSecret(t, dir, "utiltest_redis_password", "secret", "utiltest_REDIS_PASSWORD")

	var got settings
	if err := load("utiltest_", &got, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}

	if got.Redis.Password != "secret" {
		t.Errorf("got %q", got.Redis.Password)
	}
}

func TestSecretThatCannotBeRead(t *testing.T) {
	if os.Geteuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("this user can read every file")
	}

	dir := t.TempDir()
	writeSecret(t, dir, "UTILTEST_REDIS_PASSWORD", "secret", "UTILTEST_REDIS_PASSWORD")

	if err := os.Chmod(filepath.Join(dir, "UTILTEST_REDIS_PASSWORD"), 0); err != nil {
		t.Fatal(err)
	}

	err := load("UTILTEST_", new(settings), os.DirFS(dir))
	if err == nil || !strings.Contains(err.Error(), "UTILTEST_REDIS_PASSWORD") {
		t.Errorf("got error %v", err)
	}
}

func TestSecretsDirectoryIsOptional(t *testing.T) {
	if err := load("UTILTEST_", new(settings), os.DirFS(filepath.Join(t.TempDir(), "missing"))); err != nil {
		t.Error(err)
	}
}
