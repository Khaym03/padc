package desktop

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/github"
)

const (
	repository = "Khaym03/padc"

	// ReleasesURL is where a version can be downloaded by hand.
	ReleasesURL = "https://github.com/" + repository + "/releases/latest"

	checksumAsset = "checksums.txt"
)

// updateBaseURL replaces the GitHub API address when testing updates against a local server:
//
//	go build -ldflags "-X github.com/Khaym03/padc/internal/desktop.updateBaseURL=http://127.0.0.1:9000"
var updateBaseURL = ""

// ReleaseSource returns the provider that finds new versions of the app in GitHub Releases.
func ReleaseSource() (updater.Provider, error) {
	// The provider's default client limits a whole download to 30 seconds, too little for slow
	// connections. Limit the wait for each answer instead; callers bound the total time.
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 30 * time.Second
	p, err := github.New(github.Config{
		Repository:    repository,
		BaseURL:       updateBaseURL,
		ChecksumAsset: checksumAsset,
		AssetMatcher:  matchAppAsset,
		HTTPClient:    &http.Client{Transport: transport},
	})
	if err != nil {
		return nil, err
	}
	return verifiedSource{p}, nil
}

// matchAppAsset picks the app's executable by its exact name. Releases also carry the CLI, whose name
// has the same platform and architecture, so matching on those would install the CLI over the app.
func matchAppAsset(req updater.CheckRequest, assets []github.ReleaseAsset) int {
	suffix := fmt.Sprintf("-%s-%s.exe", req.Platform, req.Arch)
	return slices.IndexFunc(assets, func(a github.ReleaseAsset) bool {
		version, ok := strings.CutPrefix(a.Name, "padc-desktop-")
		if !ok {
			return false
		}
		version, ok = strings.CutSuffix(version, suffix)
		return ok && IsReleaseVersion(version)
	})
}

// verifiedSource rejects releases without a checksum for the app: the provider would install them
// without checking anything.
type verifiedSource struct{ updater.Provider }

func (s verifiedSource) Check(ctx context.Context, req updater.CheckRequest) (*updater.Release, error) {
	rel, err := s.Provider.Check(ctx, req)
	if err != nil || rel == nil {
		return nil, err
	}
	if rel.Verification == nil || len(rel.Verification.Digest) == 0 {
		return nil, errors.New("version " + rel.Version + " has no checksum for the app in " + checksumAsset)
	}
	return rel, nil
}
