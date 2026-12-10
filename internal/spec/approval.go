package spec

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
)

// Approvals are the specification origins a person has fetched explicitly,
// with 'facet spec update' or 'facet spec drift', per checkout. The automatic
// refresh at session start fetches only those: a URL a contributor commits to
// .facetrc.yaml is not contacted until someone who runs FACET in that checkout
// has fetched it on purpose. The list lives in the user's configuration
// directory, outside every repository, so a repository cannot approve itself.

type approval struct {
	Root string `json:"root"`
	Repo string `json:"repo"`
}

type approvalFile struct {
	Approved []approval `json:"approved"`
}

// ApprovalPath is the file holding the approved origins.
func ApprovalPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "facet", "spec-sources.json"), nil
}

func approvalKey(root string, source Source) (approval, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return approval{}, err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	return approval{Root: abs, Repo: source.gitURL()}, nil
}

func readApprovals() (approvalFile, string, error) {
	var file approvalFile
	path, err := ApprovalPath()
	if err != nil {
		return file, "", err
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return file, path, nil
	}
	if err != nil {
		return file, path, err
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return approvalFile{}, path, err
	}
	return file, path, nil
}

// Approve records that the checkout at root may fetch source automatically.
func Approve(root string, source Source) error {
	key, err := approvalKey(root, source)
	if err != nil {
		return err
	}
	file, path, err := readApprovals()
	if err != nil {
		return err
	}
	if slices.Contains(file.Approved, key) {
		return nil
	}
	file.Approved = append(file.Approved, key)
	raw, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".spec-sources-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Approved reports whether the checkout at root may fetch source
// automatically. An unreadable list approves nothing.
func Approved(root string, source Source) bool {
	key, err := approvalKey(root, source)
	if err != nil {
		return false
	}
	file, _, err := readApprovals()
	return err == nil && slices.Contains(file.Approved, key)
}
