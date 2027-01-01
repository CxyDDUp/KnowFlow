package config_test

import (
	"strings"
	"testing"
	"time"

	"github.com/CxyDDUp/KnowFlow/internal/platform/config"
)

func env(values map[string]string) config.Lookup {
	return func(name string) (string, bool) {
		v, ok := values[name]
		return v, ok
	}
}

func TestConfigDefaults(t *testing.T) {
	got, err := config.Load(env(nil))
	want := config.Config{
		Store:             "mysql",
		Addr:              "127.0.0.1:8080",
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      5 * time.Second,
		IdleTimeout:       time.Minute,
		DrainDelay:        0,
		ShutdownTimeout:   10 * time.Second,
	}
	if err != nil || got != want {
		t.Fatalf("defaults = %+v, err = %v, want %+v", got, err, want)
	}
}

func TestConfigOverrides(t *testing.T) {
	got, err := config.Load(env(map[string]string{
		"KNOWFLOW_HTTP_ADDR":           "[::1]:9090",
		"KNOWFLOW_READ_HEADER_TIMEOUT": "800ms",
		"KNOWFLOW_READ_TIMEOUT":        "2.5s",
		"KNOWFLOW_WRITE_TIMEOUT":       "4s",
		"KNOWFLOW_IDLE_TIMEOUT":        "2m",
		"KNOWFLOW_DRAIN_DELAY":         "300ms",
		"KNOWFLOW_SHUTDOWN_TIMEOUT":    "12s",
	}))
	want := config.Config{
		Store:             "mysql",
		Addr:              "[::1]:9090",
		ReadHeaderTimeout: 800 * time.Millisecond,
		ReadTimeout:       2500 * time.Millisecond,
		WriteTimeout:      4 * time.Second,
		IdleTimeout:       2 * time.Minute,
		DrainDelay:        300 * time.Millisecond,
		ShutdownTimeout:   12 * time.Second,
	}
	if err != nil || got != want {
		t.Fatalf("overrides = %+v, err = %v, want %+v", got, err, want)
	}
}

func TestConfigInvalid(t *testing.T) {
	for key, values := range map[string][]string{
		"KNOWFLOW_HTTP_ADDR":           {"", "localhost:80", ":9090", "127.0.0.1", "127.0.0.1:0", "127.0.0.1:65536", "PRIVATE-value"},
		"KNOWFLOW_READ_HEADER_TIMEOUT": {"", "-1s", "0s", "6s"},
		"KNOWFLOW_READ_TIMEOUT":        {"0", "5", "PRIVATE-value"},
		"KNOWFLOW_WRITE_TIMEOUT":       {"0s", "-1s"},
		"KNOWFLOW_IDLE_TIMEOUT":        {"0", "999999999999999999999h"},
		"KNOWFLOW_DRAIN_DELAY":         {"-1ms", " ", ""},
		"KNOWFLOW_SHUTDOWN_TIMEOUT":    {"", "0s", "-1s", "10", "PRIVATE-value"},
	} {
		for _, value := range values {
			_, err := config.Load(env(map[string]string{key: value}))
			if err == nil || !strings.Contains(err.Error(), key) || strings.Contains(err.Error(), "PRIVATE-") {
				t.Fatalf("%s=%q: expected safe field-specific error, got %v", key, value, err)
			}
		}
	}
}

func TestConfigZeroDelayAndEqualBudgets(t *testing.T) {
	cfg, err := config.Load(env(map[string]string{
		"KNOWFLOW_HTTP_ADDR":           "127.0.0.1:65535",
		"KNOWFLOW_DRAIN_DELAY":         "0s",
		"KNOWFLOW_READ_HEADER_TIMEOUT": "5s",
	}))
	if err != nil || cfg.DrainDelay != 0 || cfg.Addr != "127.0.0.1:65535" || cfg.ReadHeaderTimeout != cfg.ReadTimeout {
		t.Fatalf("valid boundary rejected: %+v, %v", cfg, err)
	}
}

func TestStorageMode(t *testing.T) {
	cfg, err := config.Load(env(map[string]string{"KNOWFLOW_STORE": "memory", "KNOWFLOW_MYSQL_DSN": "private"}))
	if err != nil || cfg.Store != "memory" || cfg.MySQLDSN != "" {
		t.Fatal("memory must ignore DSN")
	}
	for _, bad := range []string{"", "auto", "typo"} {
		if _, err := config.Load(env(map[string]string{"KNOWFLOW_STORE": bad})); err == nil {
			t.Fatal("invalid store accepted")
		}
	}
}
