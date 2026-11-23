package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shakestzd/wipnote/core/paths"
)

// A new store has an id, and the repo's local git config names it without
// changing anything git tracks.
func TestStoreID_MintedAndRecordedInTheRepo(t *testing.T) {
	p := newExternalProject(t)
	if _, err := runCLI(t, "init"); err != nil {
		t.Fatal(err)
	}
	root := paths.ExternalStoreFor(p.code)
	id := paths.StoreID(root)
	if !strings.HasPrefix(id, "st-") || len(id) != 19 {
		t.Fatalf("store id = %q", id)
	}
	if got := extGit(t, p.code, "config", "--local", "--get", "wipnote.storeId"); got != id {
		t.Errorf("repo config names %q, want %s", got, id)
	}
	p.assertCodeRepoClean(t)
}

// A repo whose folder moves keeps its store: the first command in the new
// place re-keys the store, records and all.
func TestStoreID_StoreFollowsAMovedRepo(t *testing.T) {
	p := newExternalProject(t)
	if _, err := runCLI(t, "init"); err != nil {
		t.Fatal(err)
	}
	old := paths.ExternalStoreFor(p.code)
	id := paths.StoreID(old)
	feat := newStoreFeature(t, old, "kept across the move")

	moved := filepath.Join(p.base, "elsewhere", "renamed")
	if err := os.MkdirAll(filepath.Dir(moved), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(p.base)
	if err := os.Rename(p.code, moved); err != nil {
		t.Fatal(err)
	}
	t.Chdir(moved)
	out, err := runCLI(t, "status")
	if err != nil {
		t.Fatalf("status: %v\n%s", err, out)
	}
	root := paths.ExternalStoreFor(moved)
	if root == "" || root == old || paths.StoreID(root) != id || paths.CodeRoot(root) != moved {
		t.Fatalf("the store did not follow: root=%q id=%q code=%q\n%s", root, paths.StoreID(root), paths.CodeRoot(root), out)
	}
	if _, err := os.Stat(filepath.Join(root, ".wipnote", "features", feat+".html")); err != nil {
		t.Errorf("the record is gone: %v", err)
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("the old store folder is still there")
	}
	if dirty := extGit(t, root, "status", "--porcelain", "--", paths.ProjectFileName); dirty != "" {
		t.Errorf("the store repo is dirty after the re-key:\n%s", dirty)
	}
}

// A copied repo carries the same git config. The original still exists, so
// the copy gets a store of its own and the original keeps its store.
func TestStoreID_ACopiedRepoDoesNotTakeTheStore(t *testing.T) {
	p := newExternalProject(t)
	if _, err := runCLI(t, "init"); err != nil {
		t.Fatal(err)
	}
	orig := paths.ExternalStoreFor(p.code)
	id := paths.StoreID(orig)
	clone := filepath.Join(p.base, "copy")
	extGit(t, p.base, "clone", "-q", p.code, clone)
	extGit(t, clone, "config", "--local", "wipnote.storeId", id)
	t.Chdir(clone)
	if _, err := runCLI(t, "init"); err != nil {
		t.Fatal(err)
	}
	mine := paths.ExternalStoreFor(clone)
	if mine == "" || mine == orig || paths.StoreID(mine) == id {
		t.Fatalf("the copy took the original's store: %q", mine)
	}
	if paths.ExternalStoreFor(p.code) != orig || paths.StoreID(orig) != id {
		t.Error("the original lost its store")
	}
	if got := extGit(t, clone, "config", "--local", "--get", "wipnote.storeId"); got != paths.StoreID(mine) {
		t.Errorf("the copy's config still names %q", got)
	}
}

// Outside git nothing in the folder can hold the id, so the owner names the
// store: by the path the project had, or by id.
func TestStoreAdopt_ByOldPathOutsideGit(t *testing.T) {
	p := newExternalProject(t)
	plain := filepath.Join(p.base, "plain")
	if err := os.MkdirAll(plain, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(plain)
	if _, err := runCLI(t, "init"); err != nil {
		t.Fatal(err)
	}
	old := paths.ExternalStoreFor(plain)
	id := paths.StoreID(old)
	moved := filepath.Join(p.base, "plain-moved")
	t.Chdir(p.base)
	if err := os.Rename(plain, moved); err != nil {
		t.Fatal(err)
	}
	t.Chdir(moved)

	out, err := runCLI(t, "store", "adopt")
	if err != nil || !strings.Contains(out, id) || !strings.Contains(out, plain) {
		t.Fatalf("the list of waiting stores lacks %s: %v\n%s", id, err, out)
	}
	if out, err = runCLI(t, "store", "adopt", plain); err != nil {
		t.Fatalf("adopt: %v\n%s", err, out)
	}
	if root := paths.ExternalStoreFor(moved); root == "" || paths.StoreID(root) != id {
		t.Fatalf("the store was not adopted: %q\n%s", root, out)
	}
	// A second project cannot take a store that serves a folder that exists.
	other := filepath.Join(p.base, "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(other)
	if _, err := runCLI(t, "store", "adopt", id); err == nil {
		t.Error("a store that serves a live folder was adopted")
	}
}

// A store made before ids existed gets one on the first command.
func TestStoreID_BackfilledForAnOlderStore(t *testing.T) {
	p := newExternalProject(t)
	if _, err := runCLI(t, "init"); err != nil {
		t.Fatal(err)
	}
	root := paths.ExternalStoreFor(p.code)
	pj := filepath.Join(root, paths.ProjectFileName)
	data, err := os.ReadFile(pj)
	if err != nil {
		t.Fatal(err)
	}
	stripped := strings.Replace(string(data), `"store_id": "`+paths.StoreID(root)+`"`, `"store_id": ""`, 1)
	if err := os.WriteFile(pj, []byte(stripped), 0o644); err != nil {
		t.Fatal(err)
	}
	extGit(t, p.code, "config", "--local", "--unset", "wipnote.storeId")
	if paths.StoreID(root) != "" {
		t.Fatal("fixture still has an id")
	}
	if _, err := runCLI(t, "status"); err != nil {
		t.Fatal(err)
	}
	id := paths.StoreID(root)
	if id == "" || extGit(t, p.code, "config", "--local", "--get", "wipnote.storeId") != id {
		t.Errorf("no id was given: %q", id)
	}
}
