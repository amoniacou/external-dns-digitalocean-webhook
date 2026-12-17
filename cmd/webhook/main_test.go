package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var optionEnvKeys = []string{
	"LOG_LEVEL",
	"LOG_FORMAT",
	"WEBHOOK_HOST",
	"WEBHOOK_PORT",
	"HEALTH_HOST",
	"HEALTH_PORT",
	"DO_DRY_RUN",
	"DO_HTTP_RETRY_MAX",
	"DO_HTTP_RETRY_WAIT_MAX",
}

func clearOptionEnv(t *testing.T) {
	t.Helper()
	for _, key := range optionEnvKeys {
		t.Setenv(key, "")
	}
}

func TestParseOptionsDefaults(t *testing.T) {
	clearOptionEnv(t)

	o, err := parseOptions(nil)
	require.NoError(t, err)

	assert.Equal(t, "info", o.logLevel)
	assert.Equal(t, "text", o.logFormat)
	assert.Equal(t, "127.0.0.1", o.host)
	assert.Equal(t, 8888, o.port)
	assert.Equal(t, "0.0.0.0", o.healthHost)
	assert.Equal(t, 8080, o.healthPort)
	assert.False(t, o.dryRun)
	assert.Equal(t, 3, o.retryMax)
	assert.Equal(t, 30*time.Second, o.retryWaitMax)
}

func TestParseOptionsFromEnv(t *testing.T) {
	clearOptionEnv(t)
	t.Setenv("LOG_LEVEL", "debug")
	t.Setenv("LOG_FORMAT", "json")
	t.Setenv("WEBHOOK_HOST", "10.0.0.1")
	t.Setenv("WEBHOOK_PORT", "1234")
	t.Setenv("HEALTH_HOST", "10.0.0.2")
	t.Setenv("HEALTH_PORT", "9")
	t.Setenv("DO_DRY_RUN", "true")
	t.Setenv("DO_HTTP_RETRY_MAX", "0")
	t.Setenv("DO_HTTP_RETRY_WAIT_MAX", "45s")

	o, err := parseOptions(nil)
	require.NoError(t, err)

	assert.Equal(t, "debug", o.logLevel)
	assert.Equal(t, "json", o.logFormat)
	assert.Equal(t, "10.0.0.1", o.host)
	assert.Equal(t, 1234, o.port)
	assert.Equal(t, "10.0.0.2", o.healthHost)
	assert.Equal(t, 9, o.healthPort)
	assert.True(t, o.dryRun)
	assert.Equal(t, 0, o.retryMax)
	assert.Equal(t, 45*time.Second, o.retryWaitMax)
}

func TestParseOptionsPortFromEnv(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  int
	}{
		{name: "single zero digit", value: "0", want: 0},
		{name: "single nine digit", value: "9", want: 9},
		{name: "two digits ending in zero", value: "10", want: 10},
		{name: "four digits", value: "8443", want: 8443},
		{name: "five digits", value: "65535", want: 65535},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearOptionEnv(t)
			t.Setenv("WEBHOOK_PORT", tt.value)

			o, err := parseOptions(nil)
			require.NoError(t, err)

			assert.Equal(t, tt.want, o.port)
		})
	}
}

func TestParseOptionsInvalidIntFromEnvKeepsDefault(t *testing.T) {
	tests := []struct {
		name  string
		key   string
		value string
		read  func(options) int
		want  int
	}{
		{name: "webhook port letters", key: "WEBHOOK_PORT", value: "abc", read: func(o options) int { return o.port }, want: 8888},
		{name: "webhook port digits then letter", key: "WEBHOOK_PORT", value: "88a", read: func(o options) int { return o.port }, want: 8888},
		{name: "health port with space", key: "HEALTH_PORT", value: "80 80", read: func(o options) int { return o.healthPort }, want: 8080},
		{name: "retry max word", key: "DO_HTTP_RETRY_MAX", value: "many", read: func(o options) int { return o.retryMax }, want: 3},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearOptionEnv(t)
			t.Setenv(tt.key, tt.value)

			o, err := parseOptions(nil)
			require.NoError(t, err)

			assert.Equal(t, tt.want, tt.read(*o))
		})
	}
}

func TestParseOptionsDryRunFromEnv(t *testing.T) {
	tests := []struct {
		value string
		want  bool
	}{
		{value: "true", want: true},
		{value: "1", want: true},
		{value: "false", want: false},
		{value: "0", want: false},
		{value: "yes", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.value, func(t *testing.T) {
			clearOptionEnv(t)
			t.Setenv("DO_DRY_RUN", tt.value)

			o, err := parseOptions(nil)
			require.NoError(t, err)

			assert.Equal(t, tt.want, o.dryRun)
		})
	}
}

func TestParseOptionsRetryWaitMaxFromEnv(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  time.Duration
	}{
		{name: "valid duration", value: "2m", want: 2 * time.Minute},
		{name: "invalid duration keeps default", value: "soon", want: 30 * time.Second},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearOptionEnv(t)
			t.Setenv("DO_HTTP_RETRY_WAIT_MAX", tt.value)

			o, err := parseOptions(nil)
			require.NoError(t, err)

			assert.Equal(t, tt.want, o.retryWaitMax)
		})
	}
}

func TestParseOptionsFlagsOverrideEnv(t *testing.T) {
	clearOptionEnv(t)
	t.Setenv("WEBHOOK_PORT", "1111")
	t.Setenv("DO_DRY_RUN", "true")

	o, err := parseOptions([]string{"--port=2222", "--dry-run=false"})
	require.NoError(t, err)

	assert.Equal(t, 2222, o.port)
	assert.False(t, o.dryRun)
}

func TestParseOptionsUnknownFlag(t *testing.T) {
	clearOptionEnv(t)

	_, err := parseOptions([]string{"--bogus"})

	assert.Error(t, err)
}

func TestParseOptionsHealthFlagsWiredToServerConfig(t *testing.T) {
	o, err := parseOptions([]string{
		"--port=8080",
		"--host=localhost",
		"--health-port=8888",
		"--health-host=0.0.0.0",
		"--log-level=info",
	})
	require.NoError(t, err)

	cfg := o.serverConfig()

	assert.Equal(t, "localhost", cfg.Host)
	assert.Equal(t, 8080, cfg.Port)
	assert.Equal(t, "0.0.0.0", cfg.HealthHost)
	assert.Equal(t, 8888, cfg.HealthPort)
	assert.NotEqual(t, cfg.Port, cfg.HealthPort, "health server must listen on a separate port from the webhook API")
}

func TestOptionsServerConfigTimeouts(t *testing.T) {
	clearOptionEnv(t)

	o, err := parseOptions(nil)
	require.NoError(t, err)

	cfg := o.serverConfig()

	assert.Equal(t, 30*time.Second, cfg.ReadTimeout)
	assert.Equal(t, 30*time.Second, cfg.WriteTimeout)
}

func TestMainProcess(t *testing.T) {
	if os.Getenv("WEBHOOK_TEST_RUN_MAIN") != "1" {
		t.Skip("runs only as a child process of runMain")
	}
	for i, arg := range os.Args {
		if arg == "--" {
			os.Args = append([]string{"webhook"}, os.Args[i+1:]...)
			break
		}
	}
	main()
}

func runMain(t *testing.T, env []string, args ...string) (int, string) {
	t.Helper()

	cmd := exec.Command(os.Args[0], append([]string{"-test.run=^TestMainProcess$", "--"}, args...)...)
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(key, "DO_") || strings.HasPrefix(key, "WEBHOOK_") ||
			strings.HasPrefix(key, "HEALTH_") || strings.HasPrefix(key, "LOG_") {
			continue
		}
		cmd.Env = append(cmd.Env, kv)
	}
	cmd.Env = append(cmd.Env, "WEBHOOK_TEST_RUN_MAIN=1")
	cmd.Env = append(cmd.Env, env...)

	out, err := cmd.CombinedOutput()
	if err == nil {
		return 0, string(out)
	}
	var exitErr *exec.ExitError
	require.True(t, errors.As(err, &exitErr), "unexpected error running main: %v", err)
	return exitErr.ExitCode(), string(out)
}

func TestMainExitsWithUsageErrorOnUnknownFlag(t *testing.T) {
	code, out := runMain(t, nil, "--bogus")

	assert.Equal(t, 2, code, out)
	assert.Contains(t, out, "flag provided but not defined: -bogus")
	assert.NotContains(t, out, "panic")
}

func TestMainFailsWithoutToken(t *testing.T) {
	code, out := runMain(t, nil)

	assert.Equal(t, 1, code, out)
	assert.Contains(t, out, "Failed to load configuration")
	assert.NotContains(t, out, "panic")
}

func TestMainFailsWhenWebhookPortIsTaken(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = taken.Close() })
	port := taken.Addr().(*net.TCPAddr).Port

	code, out := runMain(t,
		[]string{"DO_TOKEN=test-token"},
		"--host=127.0.0.1",
		"--port="+strconv.Itoa(port),
		"--health-host=127.0.0.1",
		"--health-port=0",
	)

	assert.Equal(t, 1, code, out)
	assert.Contains(t, out, "Server error")
	assert.Contains(t, out, "failed to listen on 127.0.0.1:"+strconv.Itoa(port))
	assert.NotContains(t, out, "Shutdown complete")
}

func TestSetupLoggingFormat(t *testing.T) {
	tests := []struct {
		name     string
		format   string
		wantJSON bool
	}{
		{name: "json", format: "json", wantJSON: true},
		{name: "text", format: "text", wantJSON: false},
		{name: "empty falls back to text", format: "", wantJSON: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logger := log.StandardLogger()
			prevFormatter, prevLevel, prevOut := logger.Formatter, logger.GetLevel(), logger.Out
			t.Cleanup(func() {
				logger.SetFormatter(prevFormatter)
				logger.SetLevel(prevLevel)
				logger.SetOutput(prevOut)
			})

			var buf bytes.Buffer
			setupLogging("info", tt.format)
			logger.SetOutput(&buf)
			log.Info("hello")

			line := bytes.TrimSpace(buf.Bytes())
			assert.Equal(t, tt.wantJSON, json.Valid(line), string(line))
			if !tt.wantJSON {
				assert.Contains(t, string(line), "msg=hello")
			}
		})
	}
}
