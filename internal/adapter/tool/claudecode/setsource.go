package claudecode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"github.com/ibrahimsn98/artio/internal/adapter/tool/shared"
	"github.com/ibrahimsn98/artio/internal/domain"
	"github.com/ibrahimsn98/artio/internal/platform/fsx"
	"github.com/ibrahimsn98/artio/internal/platform/jsonedit"
)

// settingsPath is Claude Code's user settings file.
func (a *Adapter) settingsPath() string { return filepath.Join(a.configDir, "settings.json") }

// SetSource moves a marketplace to src, keeping its plugins installed.
//
// Claude Code re-points a known marketplace that is added again from another
// source, but refuses while settings.json#extraKnownMarketplaces still
// declares the old one. So the declaration is removed first, and `claude
// plugin marketplace add` writes the new one. If the add fails, the
// declaration is put back: one that disagrees with Claude Code's own list
// makes it lose the marketplace. `marketplace remove` is never used, since it
// uninstalls the marketplace's plugins and deletes their data.
func (p marketplacePort) SetSource(ctx context.Context, name string, src domain.MarketplaceSource) (domain.OpResult, error) {
	if err := shared.CheckArg("marketplace name", name); err != nil {
		return domain.OpResult{}, err
	}
	arg, err := shared.MarketplaceSourceArg(src)
	if err != nil {
		return domain.OpResult{}, err
	}
	if src.Ref != "" {
		return domain.OpResult{}, fmt.Errorf("%w: moving a marketplace to ref %q", domain.ErrNotSupported, src.Ref)
	}
	cur, err := p.marketplace(name)
	if err != nil {
		return domain.OpResult{}, err
	}
	if err := shared.CheckMarketplaceName(ctx, p.o, name, src); err != nil {
		return domain.OpResult{}, err
	}

	settings := p.settingsPath()
	entry, err := dropDeclaration(settings, name)
	if err != nil {
		return domain.OpResult{}, err
	}
	res, err := p.claude(ctx, "", "plugin", "marketplace", "add", "--scope", "user", "--", arg)
	if err != nil {
		if entry != nil {
			if rerr := restoreDeclaration(settings, name, entry); rerr != nil {
				err = errors.Join(err, fmt.Errorf("put back extraKnownMarketplaces.%s in %s: %w (its copy from before is %s)",
					name, settings, rerr, settings+fsx.BackupSuffix))
			}
		}
		return res, err
	}
	if entry != nil {
		res.File = settings
	}
	if cur.AutoUpdate {
		res.Notes = append(res.Notes, fmt.Sprintf("Auto-update is now off for %s: Claude Code turns it off when a "+
			"marketplace moves. Turn it on again in Claude Code's /plugin menu.", name))
	}
	return res, nil
}

// marketplace returns the marketplace called name, or domain.ErrNotFound.
func (a *Adapter) marketplace(name string) (domain.Marketplace, error) {
	all, err := a.listMarketplaces()
	if err != nil {
		return domain.Marketplace{}, err
	}
	for _, m := range all {
		if m.Name == name {
			return m, nil
		}
	}
	return domain.Marketplace{}, fmt.Errorf("%w: marketplace %q", domain.ErrNotFound, name)
}

// dropDeclaration removes extraKnownMarketplaces.<name> from the settings
// file and returns it as it was, or nil when the file or the entry is absent.
func dropDeclaration(path, name string) (json.RawMessage, error) {
	ptr := jsonedit.Pointer("extraKnownMarketplaces", name)
	var entry json.RawMessage
	err := shared.EditJSON(path, fsx.EditOptions{}, func(d *jsonedit.Doc) error {
		ok, err := d.Get(ptr, &entry)
		if err != nil || !ok {
			entry = nil
			return err
		}
		return d.Remove(ptr)
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return entry, err
}

// restoreDeclaration puts an entry that dropDeclaration removed back.
func restoreDeclaration(path, name string, entry json.RawMessage) error {
	return shared.EditJSON(path, fsx.EditOptions{}, func(d *jsonedit.Doc) error {
		return d.Set(jsonedit.Pointer("extraKnownMarketplaces", name), entry)
	})
}
