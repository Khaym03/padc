package kb

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/Khaym03/padc/internal/workspace"
)

// DefaultBaseURL is the upstream GitHub raw base URL for JoeG592/pad-robin-action-kb.
const DefaultBaseURL = "https://raw.githubusercontent.com/JoeG592/pad-robin-action-kb"

// UpdateOptions configures downloading a newer Action KB into the local cache directory.
type UpdateOptions struct {
	CacheDir   string
	Tag        string // Empty fetches "main"
	BaseURL    string // Optional override for tests/mirrors
	HTTPClient *http.Client
}

// UpdateResult summarizes the outcome of a KB cache update.
type UpdateResult struct {
	Ref             string `json:"ref"`
	PreviousVersion string `json:"previous_version"`
	NewVersion      string `json:"new_version"`
	PADBuild        string `json:"pad_build"`
	ActionCount     int    `json:"action_count"`
	CacheDir        string `json:"cache_dir"`
	Updated         bool   `json:"updated"`
}

// Update downloads, validates, gzip-compresses, and atomically caches the Classic Robin KB.
func Update(ctx context.Context, opts UpdateOptions) (UpdateResult, error) {
	cacheDir := strings.TrimSpace(opts.CacheDir)
	if cacheDir == "" {
		cacheDir = DefaultCacheDir()
	}
	if cacheDir == "" {
		return UpdateResult{}, fmt.Errorf("cannot resolve KB cache directory")
	}

	ref := strings.TrimSpace(opts.Tag)
	if ref == "" {
		ref = "main"
	}
	baseURL := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}

	prevIdx, _ := Load(cacheDir)
	prevVer := ""
	if prevIdx != nil {
		prevVer = prevIdx.Info().Version
	}

	kbURL := fmt.Sprintf("%s/%s/PAD_Robin_ActionKB.json", baseURL, ref)
	trURL := fmt.Sprintf("%s/%s/PAD_Robin_TypeReference.json", baseURL, ref)
	promptURL := fmt.Sprintf("%s/%s/PROMPT.md", baseURL, ref)

	kbRaw, err := fetchURL(ctx, client, kbURL)
	if err != nil {
		return UpdateResult{}, fmt.Errorf("download Action KB: %w", err)
	}
	var parsedKB ActionKB
	if err := json.Unmarshal(kbRaw, &parsedKB); err != nil {
		return UpdateResult{}, fmt.Errorf("downloaded Action KB is invalid JSON: %w", err)
	}
	if len(parsedKB.Actions) == 0 {
		return UpdateResult{}, fmt.Errorf("downloaded Action KB contains zero actions")
	}

	trRaw, err := fetchURL(ctx, client, trURL)
	if err != nil {
		return UpdateResult{}, fmt.Errorf("download TypeReference: %w", err)
	}
	var parsedTR TypeReference
	if err := json.Unmarshal(trRaw, &parsedTR); err != nil {
		return UpdateResult{}, fmt.Errorf("downloaded TypeReference is invalid JSON: %w", err)
	}

	promptRaw, err := fetchURL(ctx, client, promptURL)
	if err != nil {
		return UpdateResult{}, fmt.Errorf("download PROMPT.md: %w", err)
	}

	kbGZ, err := gzipBytes(kbRaw)
	if err != nil {
		return UpdateResult{}, fmt.Errorf("compress Action KB: %w", err)
	}
	trGZ, err := gzipBytes(trRaw)
	if err != nil {
		return UpdateResult{}, fmt.Errorf("compress TypeReference: %w", err)
	}

	if err := workspace.WriteFileAtomic(filepath.Join(cacheDir, "action_kb.json.gz"), kbGZ, 0o644); err != nil {
		return UpdateResult{}, err
	}
	if err := workspace.WriteFileAtomic(filepath.Join(cacheDir, "type_ref.json.gz"), trGZ, 0o644); err != nil {
		return UpdateResult{}, err
	}
	if err := workspace.WriteFileAtomic(filepath.Join(cacheDir, "prompt_classic.md"), promptRaw, 0o644); err != nil {
		return UpdateResult{}, err
	}

	return UpdateResult{
		Ref:             ref,
		PreviousVersion: prevVer,
		NewVersion:      parsedKB.Version,
		PADBuild:        parsedKB.PADBuild,
		ActionCount:     len(parsedKB.Actions),
		CacheDir:        cacheDir,
		Updated:         true,
	}, nil
}

func fetchURL(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, url)
	}
	return io.ReadAll(resp.Body)
}

func gzipBytes(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	gw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := gw.Write(data); err != nil {
		_ = gw.Close()
		return nil, err
	}
	if err := gw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
