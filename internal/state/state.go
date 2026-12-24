// Package state remembers what rig did to each worktree.
//
// A record belongs to an ID kept in the worktree's own git directory, not to a
// path: git deletes the ID along with the worktree, so a new worktree at the
// same path can't be mistaken for the old one.
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Status is how far rig got with a worktree. The two in-progress values mean
// an interrupted run if nobody holds the record's lock.
type Status string

const (
	SettingUp      Status = "setting up"
	Ready          Status = "ready"
	SetupFailed    Status = "setup failed"
	TearingDown    Status = "tearing down"
	TeardownFailed Status = "teardown failed"
)

// InProgress reports whether a rig process should be working on the record.
func (s Status) InProgress() bool { return s == SettingUp || s == TearingDown }

const schema = 1

// Record is everything rig knows about a worktree it has set up. Branch, As,
// Vars and Fingerprints are what setup used, so that teardown can use them too.
type Record struct {
	ID           string            `json:"id"`
	Worktree     string            `json:"worktree"`
	GitDir       string            `json:"git_dir"`
	RepoDir      string            `json:"repo_dir"`
	CommonDir    string            `json:"common_dir"`
	ConfigDir    string            `json:"config_dir"`
	Status       Status            `json:"status"`
	Error        string            `json:"error,omitempty"`
	Branch       string            `json:"branch"`
	As           string            `json:"as,omitempty"`
	Vars         map[string]string `json:"vars,omitempty"`
	Fingerprints map[string]string `json:"fingerprints,omitempty"`
	StartedAt    time.Time         `json:"started_at"`
	FinishedAt   time.Time         `json:"finished_at,omitzero"`
}

// Root returns where the worktree is now, following git worktree move, and
// whether it still exists. For a deleted worktree it is the last known path.
func (r Record) Root() (root string, live bool) {
	root = r.Worktree
	if id, err := readID(r.GitDir); err != nil || id != r.ID {
		return root, false
	}
	// Git keeps a linked worktree's location in a file called gitdir.
	if b, err := os.ReadFile(filepath.Join(r.GitDir, "gitdir")); err == nil {
		dotGit := strings.TrimSpace(string(b))
		if !filepath.IsAbs(dotGit) {
			dotGit = filepath.Join(r.GitDir, dotGit)
		}
		if _, err := os.Stat(dotGit); err != nil {
			return root, false
		}
		return filepath.Dir(dotGit), true
	}
	_, err := os.Stat(root)
	return root, err == nil
}

// Store keeps records, locks and logs under one directory.
type Store struct{ dir string }

// New returns a store in dir, which is created when first needed.
func New(dir string) *Store { return &Store{dir: dir} }

func (s *Store) recordPath(id string) string {
	return filepath.Join(s.dir, "worktrees", id+".json")
}

// LogPath is where hook output for a worktree goes.
func (s *Store) LogPath(id string) string { return filepath.Join(s.dir, "logs", id+".log") }

// Load returns the record for id. ok is false if there is none.
func (s *Store) Load(id string) (r Record, ok bool, err error) {
	path := s.recordPath(id)
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Record{}, false, nil
	}
	if err != nil {
		return Record{}, false, err
	}
	var stored struct {
		Schema int `json:"schema"`
		Record
	}
	if err := json.Unmarshal(b, &stored); err != nil {
		return Record{}, false, fmt.Errorf("damaged record %s: %w", path, err)
	}
	if stored.Schema != schema {
		return Record{}, false, fmt.Errorf("record %s has format %d; this rig reads %d", path, stored.Schema, schema)
	}
	return stored.Record, true, nil
}

// Save writes r in place of any earlier record with its ID.
func (s *Store) Save(r Record) error {
	b, err := json.MarshalIndent(struct {
		Schema int `json:"schema"`
		Record
	}{schema, r}, "", "  ")
	if err != nil {
		return err
	}
	return WriteFile(s.recordPath(r.ID), append(b, '\n'), 0o600)
}

// Delete forgets a worktree and its log. A missing record is not an error.
func (s *Store) Delete(id string) error {
	if err := os.Remove(s.recordPath(id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	// Windows can't delete a log that a background process still writes to.
	_ = os.Remove(s.LogPath(id))
	return nil
}

// List returns every readable record, along with an error describing the rest.
func (s *Store) List() ([]Record, error) {
	paths, err := filepath.Glob(filepath.Join(s.dir, "worktrees", "*.json"))
	if err != nil {
		return nil, err
	}
	var records []Record
	var problems []error
	for _, path := range paths {
		r, ok, err := s.Load(strings.TrimSuffix(filepath.Base(path), ".json"))
		if err != nil {
			problems = append(problems, err)
		} else if ok {
			records = append(records, r)
		}
	}
	return records, errors.Join(problems...)
}

// Find returns the record of the worktree whose git directory is gitDir.
func (s *Store) Find(gitDir string) (r Record, ok bool, err error) {
	id, err := readID(gitDir)
	if id == "" || err != nil {
		return Record{}, false, err
	}
	r, ok, err = s.Load(id)
	if err != nil || !ok || copied(r, gitDir) {
		return Record{}, false, err
	}
	return r, true, nil
}

// WriteFile replaces path in one step, creating its folder if needed.
func WriteFile(path string, content []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // fails harmlessly after the rename
	_, err = tmp.Write(content)
	if err = errors.Join(err, tmp.Chmod(mode), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
