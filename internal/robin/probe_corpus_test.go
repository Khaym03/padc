package robin_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Khaym03/padc/internal/kb"
	"github.com/Khaym03/padc/internal/robin"
)

type probeCorpus struct {
	Probes []struct {
		ID      string `json:"id"`
		Round   int    `json:"round"`
		Desc    string `json:"desc"`
		Robin   string `json:"robin"`
		Outcome string `json:"outcome"` // "clean", "rejected", "errors"
	} `json:"probes"`
}

func TestProbeCorpusRegression(t *testing.T) {
	idx, err := kb.LoadEmbedded()
	if err != nil {
		t.Fatalf("kb.LoadEmbedded() error = %v", err)
	}

	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "probe-corpus.json"))
	if err != nil {
		t.Fatalf("read probe-corpus.json: %v", err)
	}
	var corpus probeCorpus
	if err := json.Unmarshal(raw, &corpus); err != nil {
		t.Fatalf("unmarshal probe-corpus.json: %v", err)
	}
	if len(corpus.Probes) != 456 {
		t.Fatalf("expected 456 probes, got %d", len(corpus.Probes))
	}

	var (
		rejectedTotal, rejectedCaught int
		errorsTotal, errorsCaught     int
		cleanTotal, cleanFP           int
	)

	for _, p := range corpus.Probes {
		res := robin.CheckUnit(p.Robin, idx, robin.CheckOptions{})
		hasErr := res.ErrorCount > 0

		switch p.Outcome {
		case "rejected":
			rejectedTotal++
			if hasErr {
				rejectedCaught++
			} else {
				t.Errorf("MISSED REJECTED probe %s (%s): %q", p.ID, p.Desc, p.Robin)
			}
		case "errors":
			errorsTotal++
			if hasErr {
				errorsCaught++
			} else {
				t.Logf("note: missed error probe %s (%s)", p.ID, p.Desc)
			}
		case "clean":
			cleanTotal++
			if hasErr {
				cleanFP++
				t.Logf("note: clean probe flagged %s (%s): %+v", p.ID, p.Desc, res.Diagnostics)
			}
		}
	}

	t.Logf("Probe corpus summary: rejected %d/%d, errors %d/%d, clean false-positives %d/%d",
		rejectedCaught, rejectedTotal, errorsCaught, errorsTotal, cleanFP, cleanTotal)

	if rejectedCaught != rejectedTotal {
		t.Fatalf("silent-rejection coverage = %d/%d, want 100%%", rejectedCaught, rejectedTotal)
	}
	if errorsCaught < 23 {
		t.Fatalf("error-paste coverage = %d/%d, want >= 23", errorsCaught, errorsTotal)
	}
	// 8 intentional runtime-safety detections on paste-only clean probes:
	// - backslash-percent (2): Q6-esc-pct, ES3-bs-pct-literal
	// - unsupported-unary-not (6): C09-not, EX6-not-bare, ES14-not-var, Y18-data-math, V-no-meta, V-no-meta-region-goto
	if cleanFP > 8 {
		t.Fatalf("clean false positives = %d/%d, want <= 8", cleanFP, cleanTotal)
	}
}
