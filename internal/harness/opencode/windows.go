package opencode

import (
	"encoding/json"
	"io"
	"path/filepath"

	"github.com/nchandar/rex-agent-status/internal/harness/regular"
)

// models.json is the model catalog OpenCode already caches; 8 MiB holds the
// current file with room to spare while still bounding an untrusted read.
const maxModelsFile = 8 << 20

// contextWindow joins the session model to the catalog's limit.context. The
// catalog is keyed by provider then model id, so the join is exact when the
// session row carries a providerID and a best effort by id otherwise.
func (p *Provider) contextWindow(provider, modelName string) int64 {
	if modelName == "" {
		return 0
	}
	path := filepath.Join(p.home, ".cache", "opencode", "models.json")
	fi, err := regular.Stat(path)
	if err != nil {
		return 0
	}
	p.modelsMu.Lock()
	defer p.modelsMu.Unlock()
	if !p.modelsReady || !fi.ModTime().Equal(p.modelsMod) || fi.Size() != p.modelsSize {
		p.windows, p.byID = readModels(path)
		p.modelsMod, p.modelsSize, p.modelsReady = fi.ModTime(), fi.Size(), true
	}
	if provider != "" {
		if w := p.windows[provider+"\x00"+modelName]; w > 0 {
			return w
		}
	}
	return p.byID[modelName]
}

func readModels(path string) (map[string]int64, map[string]int64) {
	windows := make(map[string]int64)
	byID := make(map[string]int64)
	f, err := regular.Open(path)
	if err != nil {
		return windows, byID
	}
	defer f.Close()
	var raw map[string]struct {
		Models map[string]struct {
			ID    string `json:"id"`
			Limit struct {
				Context int64 `json:"context"`
			} `json:"limit"`
		} `json:"models"`
	}
	if err := json.NewDecoder(io.LimitReader(f, maxModelsFile)).Decode(&raw); err != nil {
		return windows, byID
	}
	for provider, entry := range raw {
		for key, m := range entry.Models {
			if m.Limit.Context <= 0 {
				continue
			}
			id := m.ID
			if id == "" {
				id = key
			}
			windows[provider+"\x00"+id] = m.Limit.Context
			if _, ok := byID[id]; !ok {
				byID[id] = m.Limit.Context
			}
		}
	}
	return windows, byID
}

func contextPct(used, window int64) int {
	if window <= 0 {
		return 0
	}
	return int((used*100 + window/2) / window)
}
