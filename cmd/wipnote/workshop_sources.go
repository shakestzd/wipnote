package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/shakestzd/wipnote/core/paths"
	"github.com/shakestzd/wipnote/internal/registry"
	"github.com/shakestzd/wipnote/internal/workshop"
)

// scratchSources is the folder of saved scratch copies of the store in use. With
// all, it is that of every store wipnote knows: each app-owned store and each
// registered project with a store in its own folder. The error names a list
// that could not be read; the folders beside it are good.
func scratchSources(all bool) ([]workshop.Scratch, error) {
	var owners []string
	var problems []error
	if wipnoteDir, err := findExistingWipnoteDir(); err == nil {
		owners = append(owners, filepath.Dir(wipnoteDir))
	} else if !errors.Is(err, paths.ErrNoStore) {
		problems = append(problems, err)
	}
	if all {
		others, err := allStoreOwners()
		owners, problems = append(owners, others...), append(problems, err)
	}

	var sources []workshop.Scratch
	seen := map[string]bool{}
	for _, owner := range owners {
		dir := filepath.Join(owner, ".wipnote", "scratch")
		if fi, err := os.Stat(dir); seen[dir] || err != nil || !fi.IsDir() {
			continue // most stores have saved no draft
		}
		seen[dir] = true
		sources = append(sources, workshop.Scratch{Project: paths.CodeRoot(owner), Dir: dir})
	}
	return sources, errors.Join(problems...)
}

// allStoreOwners lists the shadow roots and the registered projects.
func allStoreOwners() ([]string, error) {
	owners, err := appStoreOwners()
	reg, regErr := registry.Load(defaultRegistryPath())
	if regErr != nil {
		return owners, errors.Join(err, regErr)
	}
	for _, e := range reg.List() {
		owners = append(owners, e.ProjectDir)
	}
	return owners, err
}

// appStoreOwners lists the shadow roots under ~/.wipnote/projects.
func appStoreOwners() ([]string, error) {
	items, err := os.ReadDir(paths.ProjectsDir())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list the app stores: %w", err)
	}
	var owners []string
	for _, item := range items {
		if item.IsDir() {
			owners = append(owners, filepath.Join(paths.ProjectsDir(), item.Name()))
		}
	}
	return owners, nil
}
