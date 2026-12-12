// Package-level file for the online store (VariantStore).
package scaffold

import (
	"fmt"
	"path/filepath"
	"regexp"

	"github.com/krewire/krewire/templates"
)

// storeNamePattern is the slug accepted by templates.New.
var storeNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,38}$`)

// NewStore renders the store starter of the Krewire core into a new directory
// and returns the created paths relative to it. The starter is owned by
// github.com/krewire/krewire/templates, so nothing is templated here.
//
// Unlike the other variants it does not go through New and Equip: the starter
// brings its own go.mod, main.go and anchored .gitignore, and its name rules
// are stricter (a lower-case slug), so they are checked before any write.
func NewStore(opts Options) ([]string, error) {
	if opts.Name == "" {
		return nil, fmt.Errorf("project name is required")
	}
	target := filepath.Clean(opts.Name)
	if !filepath.IsAbs(target) {
		target = filepath.Join(opts.Dir, target)
	}
	target, err := filepath.Abs(target)
	if err != nil {
		return nil, err
	}
	name := filepath.Base(target)
	if !storeNamePattern.MatchString(name) {
		return nil, ErrInvalidStoreName
	}
	empty, err := targetEmpty(target)
	if err != nil {
		return nil, err
	}
	if !empty {
		return nil, ErrProjectExists
	}

	created, err := templates.New(templates.Store, target, templates.Data{Name: name, Module: opts.Module})
	if err != nil {
		return nil, err
	}
	// Init keeps the starter's .gitignore and only adds the git repository.
	if _, err := Init(InitOptions{Dir: target, Name: name}); err != nil {
		return nil, err
	}
	return created, nil
}
