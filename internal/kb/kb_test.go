package kb

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLoadEmbedded(t *testing.T) {
	idx, err := LoadEmbedded()
	if err != nil {
		t.Fatalf("LoadEmbedded() error = %v", err)
	}
	info := idx.Info()
	if info.Source != "embedded" {
		t.Fatalf("Source = %q, want embedded", info.Source)
	}
	if info.ActionCount != 1135 {
		t.Fatalf("ActionCount = %d, want 1135", info.ActionCount)
	}
	if info.ModuleCount != 46 {
		t.Fatalf("ModuleCount = %d, want 46", info.ModuleCount)
	}
	if info.TypeCount != 44 {
		t.Fatalf("TypeCount = %d, want 44", info.TypeCount)
	}
	if info.Version != "3.5.1" {
		t.Fatalf("Version = %q, want 3.5.1", info.Version)
	}
	if _, ok := idx.Get("access.closeaccess"); !ok {
		t.Fatal("Get(access.closeaccess) returned false")
	}
	if !idx.HasModule("Excel") {
		t.Fatal("HasModule(Excel) returned false")
	}
	if len(idx.Modules()) != 46 {
		t.Fatalf("Modules() len = %d, want 46", len(idx.Modules()))
	}
	if strings.TrimSpace(idx.Prompt()) == "" {
		t.Fatal("Prompt() is empty")
	}
}

func TestSearchAndSuggestions(t *testing.T) {
	idx, err := LoadEmbedded()
	if err != nil {
		t.Fatalf("LoadEmbedded() error = %v", err)
	}

	hits := idx.Search("Access.CloseAccess", SearchOptions{Limit: 5})
	if len(hits) == 0 || hits[0].ActionID != "Access.CloseAccess" {
		t.Fatalf("expected exact top hit Access.CloseAccess, got %+v", hits)
	}

	modHits := idx.Search("", SearchOptions{Module: "Excel", Limit: 5})
	if len(modHits) != 5 {
		t.Fatalf("module browse returned %d hits, want 5", len(modHits))
	}
	for _, h := range modHits {
		if h.Module != "Excel" {
			t.Fatalf("expected Excel module hit, got %+v", h)
		}
	}

	sugg := idx.SuggestActionIDs("Access.CloseAcces", 3)
	if len(sugg) == 0 || sugg[0] != "Access.CloseAccess" {
		t.Fatalf("unexpected suggestions: %v", sugg)
	}
}

func TestUpdateAndLoadFromCache(t *testing.T) {
	fakeKB := ActionKB{
		Name:     "test-kb",
		Version:  "9.9.9",
		PADBuild: "9.99.0",
		Modules:  []string{"Text"},
		Actions: []Action{
			{
				ActionID: "Text.Trim",
				Module:   "Text",
				Kind:     "Action",
				Template: "Text.Trim Text: `` Result=> Trimmed",
			},
		},
	}
	fakeTR := TypeReference{
		Version:    "9.9.9",
		TotalTypes: 1,
		Types:      []TypeEntry{{Type: "String", Category: "value", Format: "$'''...'''", Example: "$'''hi'''", Description: "Text"}},
	}
	kbBytes, _ := json.Marshal(fakeKB)
	trBytes, _ := json.Marshal(fakeTR)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/PAD_Robin_ActionKB.json"):
			_, _ = w.Write(kbBytes)
		case strings.HasSuffix(r.URL.Path, "/PAD_Robin_TypeReference.json"):
			_, _ = w.Write(trBytes)
		case strings.HasSuffix(r.URL.Path, "/PROMPT.md"):
			_, _ = w.Write([]byte("Custom prompt"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cacheDir := t.TempDir()
	res, err := Update(context.Background(), UpdateOptions{
		CacheDir: cacheDir,
		Tag:      "v9.9.9",
		BaseURL:  srv.URL,
	})
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if res.NewVersion != "9.9.9" || res.ActionCount != 1 {
		t.Fatalf("unexpected UpdateResult: %+v", res)
	}

	loaded, err := Load(cacheDir)
	if err != nil {
		t.Fatalf("Load(cacheDir) error = %v", err)
	}
	if loaded.Info().Source != "cache" || loaded.Info().Version != "9.9.9" {
		t.Fatalf("expected cached v9.9.9, got %+v", loaded.Info())
	}
	if loaded.Prompt() != "Custom prompt" {
		t.Fatalf("unexpected cached prompt: %q", loaded.Prompt())
	}
}

func TestUpdateRejectsInvalidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("{not valid json"))
	}))
	defer srv.Close()

	if _, err := Update(context.Background(), UpdateOptions{
		CacheDir: t.TempDir(),
		BaseURL:  srv.URL,
	}); err == nil {
		t.Fatal("Update() error = nil, want invalid JSON error")
	}
}

func TestBuildContext(t *testing.T) {
	idx, err := LoadEmbedded()
	if err != nil {
		t.Fatalf("LoadEmbedded() error = %v", err)
	}
	pack := idx.BuildContext(ContextInput{
		FlowName:        "Orders",
		FlowID:          "guid-1",
		Modules:         []string{"Access"},
		SummaryMarkdown: "appmask['Win']['Btn']",
	})
	if pack.ActionCount == 0 || pack.Bytes == 0 {
		t.Fatalf("unexpected ContextPack metadata: %+v", pack)
	}
	if !strings.Contains(pack.Markdown, "Access.CloseAccess") || !strings.Contains(pack.Markdown, "appmask['Win']['Btn']") {
		t.Fatalf("ContextPack missing expected sections:\n%s", pack.Markdown)
	}
}
