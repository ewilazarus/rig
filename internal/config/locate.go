package config

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// ErrNoConfig means no config matches a repo.
var ErrNoConfig = errors.New("no config for this repo")

// Locate returns the directory of the repo's config under configHome. A config
// naming the repo's origin wins; otherwise a directory with the repo's name is
// used, as long as it doesn't claim a different remote.
func Locate(configHome, origin, repoDir string) (string, error) {
	entries, err := os.ReadDir(configHome)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}

	want, name := NormalizeRemote(origin), RepoName(origin, repoDir)
	var byRemote []string
	byName := ""
	for _, entry := range entries {
		dir := filepath.Join(configHome, entry.Name())
		if _, err := os.Stat(filepath.Join(dir, FileName)); err != nil {
			continue
		}
		// A broken file has no readable remote. Load reports it if it's ours.
		var head struct {
			Remote string `toml:"remote"`
		}
		_, _ = toml.DecodeFile(filepath.Join(dir, FileName), &head)

		switch remote := NormalizeRemote(head.Remote); {
		case remote != "" && strings.EqualFold(remote, want):
			byRemote = append(byRemote, dir)
		case remote == "" && entry.Name() == name:
			byName = dir
		}
	}

	switch {
	case len(byRemote) > 1:
		return "", fmt.Errorf("several configs claim %s: %s", want, strings.Join(byRemote, ", "))
	case len(byRemote) == 1:
		return byRemote[0], nil
	case byName != "":
		return byName, nil
	}
	return "", ErrNoConfig
}

// NormalizeRemote reduces a git URL to host/path, so that the SSH and HTTPS
// forms of one remote compare equal.
func NormalizeRemote(remote string) string {
	remote = strings.TrimSpace(remote)
	if strings.Contains(remote, "://") {
		if u, err := url.Parse(remote); err == nil {
			remote = strings.ToLower(u.Hostname()) + u.Path
		}
	} else if host, rest, ok := strings.Cut(remote, ":"); ok && !strings.Contains(host, "/") {
		host = host[strings.LastIndex(host, "@")+1:]
		remote = strings.ToLower(host) + "/" + strings.TrimPrefix(rest, "/")
	}
	return strings.TrimSuffix(strings.TrimRight(remote, "/"), ".git")
}

// RepoName is the last part of the origin, or else the repo's folder name.
func RepoName(origin, repoDir string) string {
	if name := path.Base(NormalizeRemote(origin)); name != "." && name != "/" {
		return name
	}
	return strings.TrimSuffix(filepath.Base(repoDir), ".git")
}
