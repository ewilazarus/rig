package state

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const idFile = "rig-id"

var validID = regexp.MustCompile(`^[0-9a-f]{8}$`)

// Claim returns the ID of the worktree whose git directory is gitDir, giving
// it one if needed.
func (s *Store) Claim(gitDir string) (string, error) {
	id, err := readID(gitDir)
	if err != nil {
		return "", err
	}
	if id == "" {
		return createID(gitDir)
	}
	r, ok, err := s.Load(id)
	if err != nil {
		return "", err
	}
	if ok && copied(r, gitDir) {
		if err := os.Remove(filepath.Join(gitDir, idFile)); err != nil {
			return "", err
		}
		return createID(gitDir)
	}
	return id, nil
}

// copied reports whether gitDir got r's ID because someone copied the clone r
// describes, rather than moving it.
func copied(r Record, gitDir string) bool {
	if sameFile(r.GitDir, gitDir) {
		return false
	}
	id, err := readID(r.GitDir)
	return err == nil && id == r.ID
}

// sameFile compares the folders rather than their names, which can differ in
// case on macOS.
func sameFile(a, b string) bool {
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

// readID returns "" if the worktree has no ID.
func readID(gitDir string) (string, error) {
	path := filepath.Join(gitDir, idFile)
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(string(b))
	if !validID.MatchString(id) {
		return "", fmt.Errorf("%s is damaged; delete it and run rig up again", path)
	}
	return id, nil
}

func createID(gitDir string) (string, error) {
	var b [4]byte
	rand.Read(b[:]) // never fails
	tmp, err := os.CreateTemp(gitDir, idFile+"-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(hex.EncodeToString(b[:]) + "\n")
	if err = errors.Join(err, tmp.Close()); err != nil {
		return "", err
	}
	// Linking fails if the file exists, so whoever gets here first wins and
	// nobody ever sees a half-written ID.
	err = os.Link(tmp.Name(), filepath.Join(gitDir, idFile))
	if err != nil && !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	return readID(gitDir)
}

// Adopt gives a new worktree the ID of a deleted one it takes the place of.
func (s *Store) Adopt(gitDir, id string) error {
	return WriteFile(filepath.Join(gitDir, idFile), []byte(id+"\n"), 0o644)
}
