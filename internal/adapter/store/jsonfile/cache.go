package jsonfile

import (
	"context"
	"encoding/json"
	"os"
	"time"

	"github.com/ibrahimsn98/artio/internal/app/port"
	"github.com/ibrahimsn98/artio/internal/domain"
)

var _ port.UpdateCache = (*UpdateCache)(nil)

// UpdateCache persists the last update report as a disposable JSON file.
type UpdateCache struct {
	path string
}

// NewUpdateCache returns a cache backed by the file at path.
func NewUpdateCache(path string) *UpdateCache { return &UpdateCache{path: path} }

type cacheFile struct {
	Version   int         `json:"version"`
	CheckedAt time.Time   `json:"checked_at"`
	Items     []cacheItem `json:"items"`
}

type cacheItem struct {
	Tool      string    `json:"tool"`
	Kind      string    `json:"kind"`
	Ref       string    `json:"ref"`
	Current   string    `json:"current,omitempty"`
	Latest    string    `json:"latest,omitempty"`
	State     string    `json:"state"`
	CheckedAt time.Time `json:"checked_at"`
	Error     string    `json:"error,omitempty"`
}

// Load returns the cached report. A missing, corrupt or wrong-version file
// yields an empty report and no error, since the cache is disposable.
func (c *UpdateCache) Load(ctx context.Context) (domain.UpdateReport, error) {
	if err := ctx.Err(); err != nil {
		return domain.UpdateReport{}, err
	}
	data, err := os.ReadFile(c.path)
	if err != nil {
		return domain.UpdateReport{}, nil
	}
	var f cacheFile
	if json.Unmarshal(data, &f) != nil || f.Version != fileVersion {
		return domain.UpdateReport{}, nil
	}
	r := domain.UpdateReport{CheckedAt: f.CheckedAt}
	for _, it := range f.Items {
		r.Items = append(r.Items, domain.UpdateStatus{
			Tool: domain.ToolID(it.Tool), Kind: domain.ResourceKind(it.Kind), Ref: it.Ref,
			Current: it.Current, Latest: it.Latest, State: domain.UpdateState(it.State),
			CheckedAt: it.CheckedAt, Error: it.Error,
		})
	}
	return r, nil
}

// Save writes the report atomically.
func (c *UpdateCache) Save(ctx context.Context, r domain.UpdateReport) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f := cacheFile{Version: fileVersion, CheckedAt: r.CheckedAt, Items: make([]cacheItem, 0, len(r.Items))}
	for _, it := range r.Items {
		f.Items = append(f.Items, cacheItem{
			Tool: string(it.Tool), Kind: string(it.Kind), Ref: it.Ref,
			Current: it.Current, Latest: it.Latest, State: string(it.State),
			CheckedAt: it.CheckedAt, Error: it.Error,
		})
	}
	return writeJSON(c.path, f)
}
