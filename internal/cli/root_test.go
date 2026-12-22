package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Khaym03/padc/internal/version"
)

func TestVersionFlag(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Execute([]string{"--version"}, &stdout, &stderr)
	if code != ExitOK {
		t.Fatalf("exit code = %d, want %d (stderr=%q)", code, ExitOK, stderr.String())
	}
	want := version.Get().String()
	if !strings.Contains(stdout.String(), want) {
		t.Fatalf("stdout = %q, want substring %q", stdout.String(), want)
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty", stderr.String())
	}
}

func TestVersionSubcommandText(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Execute([]string{"version"}, &stdout, &stderr)
	if code != ExitOK {
		t.Fatalf("exit code = %d, want %d (stderr=%q)", code, ExitOK, stderr.String())
	}
	if got := strings.TrimSpace(stdout.String()); got != version.Get().String() {
		t.Fatalf("stdout = %q, want %q", got, version.Get().String())
	}
}

func TestVersionSubcommandJSON(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Execute([]string{"version", "--json"}, &stdout, &stderr)
	if code != ExitOK {
		t.Fatalf("exit code = %d, want %d (stderr=%q)", code, ExitOK, stderr.String())
	}
	if strings.Contains(stdout.String(), "\x1b") {
		t.Fatalf("stdout contains ANSI escape sequences: %q", stdout.String())
	}

	var got version.Info
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("stdout is not valid JSON: %v (raw=%q)", err, stdout.String())
	}
	if got.Version == "" || got.GoVersion == "" {
		t.Fatalf("unexpected JSON version payload: %+v", got)
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty", stderr.String())
	}
}

func TestRootJSONWithoutSubcommandReturnsUsageError(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Execute([]string{"--json"}, &stdout, &stderr)
	if code != ExitUsage {
		t.Fatalf("exit code = %d, want %d", code, ExitUsage)
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q, want empty", stdout.String())
	}

	var env jsonErrorEnvelope
	if err := json.Unmarshal(stderr.Bytes(), &env); err != nil {
		t.Fatalf("stderr is not valid JSON: %v (raw=%q)", err, stderr.String())
	}
	if env.Error.Code != "usage_error" || env.Error.Message == "" {
		t.Fatalf("unexpected JSON error payload: %+v", env)
	}
}

func TestUnknownFlagReturnsUsageError(t *testing.T) {
	t.Run("text", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := Execute([]string{"--does-not-exist"}, &stdout, &stderr)
		if code != ExitUsage {
			t.Fatalf("exit code = %d, want %d", code, ExitUsage)
		}
		if !strings.Contains(stderr.String(), "Error:") {
			t.Fatalf("stderr = %q, want Error prefix", stderr.String())
		}
	})

	t.Run("json", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := Execute([]string{"--json", "--does-not-exist"}, &stdout, &stderr)
		if code != ExitUsage {
			t.Fatalf("exit code = %d, want %d", code, ExitUsage)
		}
		if stdout.Len() != 0 {
			t.Fatalf("stdout = %q, want empty", stdout.String())
		}
		var env jsonErrorEnvelope
		if err := json.Unmarshal(stderr.Bytes(), &env); err != nil {
			t.Fatalf("stderr is not valid JSON: %v (raw=%q)", err, stderr.String())
		}
		if env.Error.Code != "usage_error" {
			t.Fatalf("error code = %q, want usage_error", env.Error.Code)
		}
	})
}

func TestUnknownSubcommandReturnsUsageError(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Execute([]string{"nope", "--json"}, &stdout, &stderr)
	if code != ExitUsage {
		t.Fatalf("exit code = %d, want %d", code, ExitUsage)
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q, want empty", stdout.String())
	}
	var env jsonErrorEnvelope
	if err := json.Unmarshal(stderr.Bytes(), &env); err != nil {
		t.Fatalf("stderr is not valid JSON: %v (raw=%q)", err, stderr.String())
	}
	if env.Error.Code != "usage_error" {
		t.Fatalf("error code = %q, want usage_error", env.Error.Code)
	}
}
