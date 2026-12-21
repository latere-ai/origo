// SPDX-FileCopyrightText: 2026 Latere AI
// SPDX-License-Identifier: MIT

package httpgit

import (
	"maps"
	"strings"
	"testing"

	"latere.ai/x/origo/internal/wal"
)

// TestPushRefusesWhatGitCannotStore: git moves the references of a push
// after the hook said ok, so an update it refuses there is refused before
// the entry is written. The log stays where it was, the client reads the
// reference and the reason, and a node with no copy still serves the
// repository.
func TestPushRefusesWhatGitCannotStore(t *testing.T) {
	store := wal.NewMemStore()
	n := newNode(t, store)
	n.create(repoA, "acme", "app")
	url := n.url("/r/" + repoA + ".git")
	w := clone(t, url)
	mustGit(t, w, "checkout", "-q", "-B", "main")
	mustGit(t, w, "commit", "-q", "--allow-empty", "-m", "one")
	mustGit(t, w, "tag", "-a", "v1", "-m", "v1")
	mustGit(t, w, "push", "-q", "origin", "main", "main:refs/heads/topic", "main:refs/heads/dir/x")
	head := func() *wal.Index {
		t.Helper()
		ix, _, err := n.log.Newest(t.Context(), repoA, 0, false)
		if err != nil {
			t.Fatal(err)
		}
		return ix
	}
	before := head()
	for i, tc := range []struct {
		name string
		push []string
		want string
	}{
		{"a name under a branch", []string{"main:refs/heads/topic/x"}, "refs/heads/topic/x cannot be created beside refs/heads/topic"},
		{"a name over a branch", []string{"main:refs/heads/dir"}, "refs/heads/dir cannot be created beside refs/heads/dir/x"},
		{"two new names in one push", []string{"main:refs/heads/new", "main:refs/heads/new/x"}, "refs/heads/new/x cannot be created beside refs/heads/new"},
		{"an atomic rename into a directory of the old name", []string{"--atomic", ":refs/heads/topic", "main:refs/heads/topic/x"}, "refs/heads/topic/x cannot be created beside refs/heads/topic"},
		{"a name directly under refs", []string{"main:refs/loose"}, "refs/loose cannot be created: "},
		{"an annotated tag on a branch", []string{"v1:refs/heads/release"}, "refs/heads/release cannot be set to "},
		{"a tree on a branch that exists", []string{"+main^{tree}:refs/heads/topic"}, "refs/heads/topic cannot be set to "},
		{"the default branch", []string{":refs/heads/main"}, "refs/heads/main cannot be deleted: it is the default branch"},
	} {
		out, err := git(t, w, append([]string{"push", "origin"}, tc.push...)...)
		if err == nil || !strings.Contains(out, "remote: origo: "+tc.want) {
			t.Errorf("%s: %v\n%s", tc.name, err, out)
		}
		if ix := head(); ix.Seq != before.Seq || !maps.Equal(ix.Refs, before.Refs) {
			t.Fatalf("%s: the log moved to %d with %v", tc.name, ix.Seq, ix.Refs)
		}
		if got := n.h.rejected.Value(nil); got != uint64(i+1) { //nolint:gosec // a test's own index
			t.Errorf("%s: %d pushes counted as rejected, want %d", tc.name, got, i+1)
		}
	}
	// What git does accept still lands: a rename into a directory of the
	// old name, and a deletion beside a creation.
	mustGit(t, w, "push", "-q", "origin", ":refs/heads/topic", "main:refs/heads/topic/x")
	mustGit(t, w, "push", "-q", "origin", "main:refs/heads/dir/y", ":refs/heads/dir/x")
	want := head().Refs
	if _, ok := want["refs/heads/topic/x"]; !ok || len(want) != 4 {
		t.Fatalf("the references after the renames: %v", want)
	}
	cold := newNode(t, store)
	out := mustGit(t, w, "ls-remote", cold.url("/r/"+repoA+".git"))
	for name, sha := range want {
		if name != "HEAD" && !strings.Contains(out, sha+"\t"+name+"\n") {
			t.Fatalf("a node with no copy does not list %s at %s:\n%s", name, sha, out)
		}
	}
}
