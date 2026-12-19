package remote

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
)

const (
	// maxLinks is how many symlinks are followed to reach one path. Each
	// takes a few git processes, and a loop of links takes all of them.
	maxLinks = 10
	// maxLinkTarget is the longest symlink target followed, in bytes: what
	// Linux allows a path.
	maxLinkTarget = 4096
)

// treeEntry is what a commit holds at path. Its mode and oid are empty when
// git listed nothing there.
type treeEntry struct {
	path, mode, oid string
}

func (e treeEntry) regular() bool { return e.mode == "100644" || e.mode == "100755" }
func (e treeEntry) link() bool    { return e.mode == "120000" }

// fileID is the object id of a regular file, "" for anything else.
func (e treeEntry) fileID() string {
	if e.regular() {
		return e.oid
	}
	return ""
}

// lsTree lists what commit holds at each of paths, or with recursive, at
// them and below, by path. It reads trees only, and takes paths literally,
// never as patterns. A directory is not listed along with a path below it.
func (c *Client) lsTree(ctx context.Context, repoURL, dir, commit string, recursive bool, paths []string) (map[string]treeEntry, error) {
	entries := make(map[string]treeEntry, len(paths))
	if len(paths) == 0 {
		return entries, nil // git would list the root
	}
	args := []string{"--literal-pathspecs", "ls-tree", "-z"}
	if recursive {
		args = append(args, "-r")
	}
	out, err := c.cacheGit(ctx, repoURL, dir, append(append(args, commit, "--"), paths...)...)
	if err != nil {
		return nil, fmt.Errorf("git ls-tree: %w", err)
	}
	for _, entry := range strings.Split(out, "\x00") {
		meta, p, ok := strings.Cut(entry, "\t")
		f := strings.Fields(meta) // mode, type, id
		if !ok || len(f) != 3 || !hexSHA.MatchString(f[2]) {
			continue
		}
		entries[p] = treeEntry{path: p, mode: f[0], oid: f[2]}
	}
	return entries, nil
}

// follow finds what commit holds at each of paths, following symlinks in any
// part of them as a checkout would, and returns it by the path asked for. A
// path is left out when it leads out of root (a directory, "." for the whole
// repository) or through more than maxLinks links. Without a link, it takes
// one listing.
func (c *Client) follow(ctx context.Context, repoURL, dir, commit, root string, paths []string) (map[string]treeEntry, error) {
	found := make(map[string]treeEntry, len(paths))
	at := make(map[string]string, len(paths)) // where each path not settled yet leads so far
	for _, p := range paths {
		at[p] = p
	}
	for hops := 0; hops <= maxLinks && len(at) > 0; hops++ {
		var look []string
		for _, p := range at {
			look = append(look, steps(p)...)
		}
		slices.Sort(look)
		entries, err := c.lsTree(ctx, repoURL, dir, commit, false, slices.Compact(look))
		if err != nil {
			return nil, err
		}
		links := map[string]treeEntry{} // the first link on the way, by path asked for
		for asked, p := range at {
			if i := slices.IndexFunc(steps(p), func(s string) bool { return entries[s].link() }); i >= 0 {
				links[asked] = entries[steps(p)[i]]
				continue
			}
			if _, ok := below(root, p); ok {
				e := entries[p]
				e.path = p
				found[asked] = e
			}
			delete(at, asked)
		}
		targets, err := c.linkTargets(ctx, repoURL, dir, links)
		if err != nil {
			return nil, err
		}
		for asked, l := range links {
			if next, ok := throughLink(at[asked], l.path, targets[l.oid]); ok {
				at[asked] = next
			} else {
				delete(at, asked)
			}
		}
	}
	return found, nil
}

// linkTargets reads where each of links points, by the link's object id,
// leaving out a target longer than maxLinkTarget.
func (c *Client) linkTargets(ctx context.Context, repoURL, dir string, links map[string]treeEntry) (map[string]string, error) {
	var oids []string
	for _, l := range links {
		oids = append(oids, l.oid)
	}
	slices.Sort(oids)
	oids = slices.Compact(oids)
	sizes, err := c.blobSizes(ctx, repoURL, dir, oids)
	if err != nil {
		return nil, err
	}
	oids = slices.DeleteFunc(oids, func(oid string) bool { return sizes[oid] > maxLinkTarget })
	content, err := c.readBlobs(ctx, repoURL, dir, oids)
	if err != nil {
		return nil, err
	}
	targets := make(map[string]string, len(content))
	for oid, b := range content {
		targets[oid] = string(b)
	}
	return targets, nil
}

// throughLink is where p leads once its leading part link, a symlink to
// target, is followed. It reports false for a target out of the repository,
// and for one that is no usable path. A ".." in target is resolved by name,
// which differs from a checkout only after another symlink in target.
func throughLink(p, link, target string) (string, bool) {
	if target == "" || path.IsAbs(target) {
		return "", false
	}
	next := path.Join(path.Dir(link), target, strings.TrimPrefix(p, link))
	return next, next == "." || validatePath(next) == nil
}

// steps lists the paths leading to p, from its first part to p itself, and
// nothing for ".", the repository's root.
func steps(p string) []string {
	if p == "." {
		return nil
	}
	var out []string
	for i, r := range p {
		if r == '/' {
			out = append(out, p[:i])
		}
	}
	return append(out, p)
}

// below returns p relative to the directory dir, and whether it is below it.
// Everything is below ".".
func below(dir, p string) (rel string, ok bool) {
	if dir == "." {
		return p, true
	}
	return strings.CutPrefix(p, dir+"/")
}
