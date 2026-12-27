package main

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

type change uint8

const (
	unstaged change = 1 << iota
	staged
	untracked
)

var gitModes = map[string]change{
	"changes":   unstaged | staged | untracked,
	"unstaged":  unstaged,
	"staged":    staged,
	"untracked": untracked,
}

func (v change) label() string {
	switch v {
	case staged | untracked:
		return "ステージ済み削除＋未追跡"
	case staged | unstaged:
		return "ステージ済み＋未ステージ"
	case staged:
		return "ステージ済み"
	case unstaged:
		return "未ステージ"
	case untracked:
		return "未追跡"
	}
	return ""
}

// Publish one complete set per generation so paging never mixes Git states.
func (s *snapshot) gitChanges(ctx context.Context, root string) (map[string]change, error) {
	s.gitMu.Lock()
	defer s.gitMu.Unlock()
	if s.changes != nil {
		return s.changes, nil
	}
	changes := make(map[string]change)
	collect := func(kind change, args ...string) error {
		cmd := exec.CommandContext(ctx, "git", append([]string{"--no-optional-locks", "-c", "core.fsmonitor=false"}, args...)...)
		cmd.Dir = root
		data, err := cmd.Output()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if cmd.ProcessState == nil {
				return fmt.Errorf("Git を起動できません。「全ファイル」に戻すか Git をインストールしてください")
			}
			return fmt.Errorf("Git の変更を取得できません。作業ツリー内で起動するか「全ファイル」に戻してください: %w", err)
		}
		for p := range strings.SplitSeq(string(data), "\x00") {
			if s.allowed[p] {
				changes[p] |= kind
			}
		}
		return nil
	}
	diff := []string{"diff", "--relative", "--name-only", "-z", "--no-renames", "--no-ext-diff", "--no-textconv", "--ignore-submodules=all"}
	if err := collect(unstaged, append(diff, "--", ".")...); err != nil {
		return nil, err
	}
	if err := collect(staged, append(diff, "--cached", "--", ".")...); err != nil {
		return nil, err
	}
	others := []string{"ls-files", "--others", "--exclude-standard", "-z"}
	paths := []string{"--", "."}
	for _, name := range s.options.Exclude {
		glob, err := exclusion(name)
		if err != nil {
			return nil, err
		}
		// Pathspecs are relative to the launch directory, unlike anchored ignore rules.
		if dir, ok := strings.CutPrefix(glob, "!/"); ok {
			paths = append(paths, ":(exclude,literal)"+dir)
		} else {
			others = append(others, "--exclude="+glob[1:])
		}
	}
	if err := collect(untracked, append(others, paths...)...); err != nil {
		return nil, err
	}
	s.changes = changes
	return changes, nil
}

// The first path in git log order is the newest commit touching that file.
// Store a 1-based history position rather than a timestamp so equal commit times keep log order.
func (s *snapshot) commitOrder(ctx context.Context, root string) (map[string]int64, error) {
	s.gitMu.Lock()
	defer s.gitMu.Unlock()
	if s.commits != nil {
		return s.commits, nil
	}
	args := []string{
		"--no-optional-locks", "-c", "core.fsmonitor=false",
		"log", "--format=%x00T%x00", "--name-only", "-z",
		"--no-renames", "--diff-filter=AM", "--relative", "--", ".",
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = root
	data, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if cmd.ProcessState == nil {
			return nil, fmt.Errorf("Git を起動できません。別の並び順を選ぶか Git をインストールしてください")
		}
		return nil, fmt.Errorf("Git の履歴を取得できません。作業ツリー内で起動するか別の並び順を選んでください: %w", err)
	}
	commits := make(map[string]int64)
	var order int64
	for token := range strings.SplitSeq(string(data), "\x00") {
		if token == "" {
			continue
		}
		if token == "T" {
			order++
			continue
		}
		if order == 0 {
			continue
		}
		p := strings.TrimPrefix(token, "\n")
		if p == "" || !s.allowed[p] {
			continue
		}
		if _, seen := commits[p]; !seen {
			commits[p] = order
		}
	}
	s.commits = commits
	return commits, nil
}
