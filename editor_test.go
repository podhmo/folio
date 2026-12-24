package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Use a real editor in silent Ex mode, with no user configuration, swap
// or viminfo. Write just the current line to a temporary file for inspection.
func TestVimLocation(t *testing.T) {
	vim, err := exec.LookPath("vim")
	if err != nil {
		vim, err = exec.LookPath("vim.tiny")
	}
	if err != nil {
		t.Skip("Vim unavailable")
	}
	dir := t.TempDir()
	p := write(t, dir, "読み方 メモ.md", "# heading\n本文\n\t注目する行 🎯\nend\n")
	c := openCatalog(t, p)
	doc := runView(t, c, query{Grep: "注目"}).Docs[0]
	a := app{catalog: c, commands: map[string][]string{
		"edit": {vim, "-Nu", "NONE", "-i", "NONE", "-n", "-es", "+{line}", "-c", ".write! observed", "-c", "qa!", "--", "{path}"},
	}}
	cmd, err := a.command(action{Path: doc.Path, Line: doc.Chunks[0].Start + 1, Command: "edit"})
	if err != nil {
		t.Fatal(err)
	}
	cmd.Dir = dir
	if log, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Vim: %v: %s", err, log)
	}
	got, err := os.ReadFile(filepath.Join(dir, "observed"))
	if err != nil || string(got) != "\t注目する行 🎯\n" {
		t.Fatalf("current line %q, err %v", got, err)
	}
}
