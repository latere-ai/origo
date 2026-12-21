// SPDX-FileCopyrightText: 2026 Latere AI
// SPDX-License-Identifier: MIT

package wal

import (
	"maps"
	"strings"
)

// RefError refuses a reference update git would refuse on every copy of
// the repository. An index carrying one is an index no node can apply,
// so the update is refused before its entry is written.
type RefError struct {
	Ref string
	// Beside is the reference in the way of a name git cannot hold beside
	// it, empty when that is not the reason.
	Beside string
	Reason string
}

func (e *RefError) Error() string { return e.Ref + " " + e.Reason }

// DirectoryConflict refuses the creation of name beside held when git
// cannot hold both: a reference under name as a directory
// (refs/heads/topic/x when refs/heads/topic is being created) or one that
// is a parent directory of name (refs/heads/topic when refs/heads/topic/x
// is). It names the smallest such reference, so the answer is stable, and
// is nil when there is none.
func DirectoryConflict(held map[string]string, name string) *RefError {
	conflict := ""
	prefix := name + "/"
	for existing := range held {
		if strings.HasPrefix(existing, prefix) && (conflict == "" || existing < conflict) {
			conflict = existing
		}
	}
	for dir := range parents(name) {
		if _, ok := held[dir]; ok && (conflict == "" || dir < conflict) {
			conflict = dir
		}
	}
	if conflict == "" {
		return nil
	}
	return &RefError{
		Ref: name, Beside: conflict,
		Reason: "cannot be created beside " + conflict + ": a reference and a directory cannot share a name",
	}
}

// parents yields the directories a reference name lies in, the longest
// first.
func parents(name string) func(yield func(string) bool) {
	return func(yield func(string) bool) {
		for i := len(name) - 1; i > 0; i-- {
			if name[i] == '/' && !yield(name[:i]) {
				return
			}
		}
	}
}

// checkNames refuses a transaction whose references git cannot store: a
// name created beside one that shares it as a directory, and the deletion
// of the branch HEAD names. The updates are taken in their order, the way
// git applies the commands of a push, so a name freed by an earlier
// update of the same transaction can be used.
func checkNames(base map[string]string, refs []RefUpdate) error {
	held := maps.Clone(base)
	if held == nil {
		held = map[string]string{}
	}
	// under counts the references below each directory, so a creation is
	// checked without a pass over every reference the repository holds.
	under := map[string]int{}
	for name := range held {
		for dir := range parents(name) {
			under[dir]++
		}
	}
	for _, u := range refs {
		_, exists := held[u.Ref]
		switch {
		case u.New == ZeroSHA:
			delete(held, u.Ref)
			for dir := range parents(u.Ref) {
				under[dir]--
			}
			continue
		case !exists:
			blocked := under[u.Ref] > 0
			for dir := range parents(u.Ref) {
				_, taken := held[dir]
				blocked = blocked || taken
				under[dir]++
			}
			if blocked {
				return DirectoryConflict(held, u.Ref)
			}
		}
		held[u.Ref] = u.New
	}
	head := strings.TrimPrefix(held["HEAD"], "ref: ")
	for _, u := range refs {
		if u.New == ZeroSHA && u.Ref == head {
			return &RefError{Ref: u.Ref, Reason: "cannot be deleted: it is the default branch"}
		}
	}
	return nil
}
