// SPDX-FileCopyrightText: 2026 Latere AI
// SPDX-License-Identifier: MIT

package wal

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	pkgmetrics "latere.ai/x/pkg/metrics"

	"latere.ai/x/origo/internal/metrics"
)

const repoA = "0f5c1d2e-3a4b-4c5d-8e6f-7a8b9c0d1e2f"

func sha(n int) string { return fmt.Sprintf("%040x", n) }

func noSleep(context.Context, time.Duration) {}

func newTestLog(t *testing.T, store Store) *Log {
	t.Helper()
	return New(Options{Store: store, Logger: slog.New(slog.DiscardHandler), Sleep: noSleep})
}

func createRepo(t *testing.T, l *Log, id string) *Index {
	t.Helper()
	ix, err := l.CreateRepo(context.Background(), Meta{ID: id, Owner: "acme", Slug: "app-" + id[:4]}, "main")
	if err != nil {
		t.Fatal(err)
	}
	return ix
}

func push(ref, old, new string) Entry {
	return Entry{Kind: KindPush, Subject: "alice", Refs: []RefUpdate{{Ref: ref, Old: old, New: new}}, Pack: BytesBody([]byte("PACK" + new))}
}

func noCatchUp(context.Context, *Index) error { return nil }

func TestCommitWritesOneEntryAndOneIndex(t *testing.T) {
	ctx := context.Background()
	store := NewMemStore()
	reg := pkgmetrics.NewRegistry()
	// The clock advances one second per call, so the entry's at and the
	// pushed_at it sets are told apart from the clock of a later commit.
	var ticks int
	now := func() time.Time { ticks++; return time.Date(2026, 9, 6, 12, 0, ticks, 0, time.UTC) }
	l := New(Options{Store: store, Metrics: metrics.Register(reg), Now: now})
	base := createRepo(t, l, repoA)
	if base.PushedAt != nil {
		t.Fatalf("index 0 carries pushed_at %v", base.PushedAt)
	}
	c, err := l.Commit(ctx, repoA, base, push("refs/heads/main", ZeroSHA, sha(1)), noCatchUp)
	if err != nil {
		t.Fatal(err)
	}
	if c.Index.Seq != 1 || c.Index.Refs["refs/heads/main"] != sha(1) || c.Index.Entry != c.Key || c.Index.SizeBytes != int64(len("PACK"+sha(1))) {
		t.Fatalf("index = %+v", c.Index)
	}
	keys := store.Keys()
	var entries, indexes int
	for _, k := range keys {
		if strings.Contains(k, "/wal/") {
			entries++
		}
		if strings.Contains(k, "/index/0") {
			indexes++
		}
	}
	if entries != 1 || indexes != 2 {
		t.Fatalf("keys = %v", keys)
	}
	// The entry round-trips: header, transaction, pack.
	rc, _, err := store.Get(ctx, l.key(repoA, c.Key), "")
	if err != nil {
		t.Fatal(err)
	}
	h, refs, pack, err := ReadEntryHead(rc)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(pack)
	_ = rc.Close()
	if h.Seq != 1 || h.Kind != KindPush || h.Subject != "alice" || h.PackBytes != int64(len(data)) || h.PackSHA256 != BytesBody(data).SHA256 || refs[0].New != sha(1) || string(data) != "PACK"+sha(1) {
		t.Fatalf("entry: %+v %+v %q", h, refs, data)
	}
	// A push sets pushed_at to its own entry's at.
	if c.Index.PushedAt == nil || !c.Index.PushedAt.Equal(h.At) {
		t.Fatalf("pushed_at %v, entry at %v", c.Index.PushedAt, h.At)
	}
	// The commit hands back the header as written, so spec 008 builds
	// the event without a second read, and the time each phase took.
	if c.Header.Seq != h.Seq || !c.Header.At.Equal(h.At) || c.Header.Subject != h.Subject || c.Header.PackSHA256 != h.PackSHA256 {
		t.Fatalf("committed header %+v, written %+v", c.Header, h)
	}
	if c.EntryDuration <= 0 || c.IndexDuration <= 0 {
		t.Fatalf("phase durations %v %v", c.EntryDuration, c.IndexDuration)
	}
	if hint, err := l.Hint(ctx, repoA); err != nil || hint != 1 {
		t.Fatalf("hint = %d, %v", hint, err)
	}
	if ix, err := l.ReadIndex(ctx, repoA, 1); err != nil || ix.Seq != 1 {
		t.Fatalf("read index: %+v, %v", ix, err)
	}
	if reg.Counter("origo_wal_commits_total", "").Value(nil) != 1 {
		t.Fatal("commit not counted")
	}
	// A second push builds on the first and lists both entries.
	c2, err := l.Commit(ctx, repoA, c.Index, push("refs/heads/dev", ZeroSHA, sha(2)), noCatchUp)
	if err != nil || c2.Index.Seq != 2 || len(c2.Index.Entries) != 2 || c2.Index.Entries[0].Key != c.Key {
		t.Fatalf("second commit: %+v, %v", c2, err)
	}
	// A delete of a reference removes it from the map; a delete entry
	// marks the repository; an entry with Deleted false clears it.
	c3, err := l.Commit(ctx, repoA, c2.Index, push("refs/heads/dev", sha(2), ZeroSHA), noCatchUp)
	if err != nil || c3.Index.Refs["refs/heads/dev"] != "" {
		t.Fatalf("ref delete: %+v, %v", c3, err)
	}
	c4, err := l.Commit(ctx, repoA, c3.Index, Entry{Kind: KindDelete, Deleted: true}, noCatchUp)
	if err != nil || c4.Index.DeletedAt == nil {
		t.Fatalf("delete: %+v, %v", c4, err)
	}
	// Three pushes carrying a pack each: size_bytes is their sum, and a
	// delete adds nothing to it.
	pushed := 3 * int64(len("PACK"+sha(1)))
	if c3.Index.SizeBytes != pushed || c4.Index.SizeBytes != pushed {
		t.Fatalf("size_bytes after three pushes %d and a delete %d, want %d", c3.Index.SizeBytes, c4.Index.SizeBytes, pushed)
	}
	// A delete copies pushed_at forward: the newest push is still c3's.
	if c4.Index.PushedAt == nil || !c4.Index.PushedAt.Equal(*c3.Index.PushedAt) || c4.Index.DeletedAt.Equal(*c4.Index.PushedAt) {
		t.Fatalf("delete: pushed_at %v, c3 %v, deleted_at %v", c4.Index.PushedAt, c3.Index.PushedAt, c4.Index.DeletedAt)
	}
	c5, err := l.Commit(ctx, repoA, c4.Index, Entry{Kind: KindPush}, noCatchUp)
	if err != nil || c5.Index.DeletedAt != nil || c5.Index.SizeBytes != pushed {
		t.Fatalf("undelete: %+v, %v", c5, err)
	}
	// Compaction replaces the pack list, folds the entries, and sets
	// size_bytes to the bytes of the packs it lists, which the writer
	// passes as PacksBytes: the figure falls to what the log holds.
	c6, err := l.Commit(ctx, repoA, c5.Index, Entry{Kind: KindCompact, Packs: []string{"packs/" + sha(9) + ".pack"}, PacksBytes: 77, CompactedThrough: 5}, noCatchUp)
	if err != nil || c6.Index.CompactedThrough != 5 || len(c6.Index.Entries) != 1 || len(c6.Index.Packs) != 1 {
		t.Fatalf("compact: %+v, %v", c6.Index, err)
	}
	if c6.Index.SizeBytes != 77 {
		t.Fatalf("size_bytes after compaction = %d, want the packs' 77 bytes", c6.Index.SizeBytes)
	}
	// The next push adds its own pack bytes to that, and PacksBytes on a
	// push is ignored.
	e7 := push("refs/heads/main", sha(1), sha(7))
	e7.PacksBytes = 1 << 40
	c7, err := l.Commit(ctx, repoA, c6.Index, e7, noCatchUp)
	if err != nil || c7.Index.SizeBytes != 77+int64(len("PACK"+sha(7))) {
		t.Fatalf("push after compaction: size_bytes %d, want %d, %v", c7.Index.SizeBytes, 77+len("PACK"+sha(7)), err)
	}
	// A compaction that claims negative bytes is refused by the index
	// parser before anything is created.
	if _, err := l.Commit(ctx, repoA, c7.Index, Entry{Kind: KindCompact, Packs: []string{"packs/" + sha(9) + ".pack"}, PacksBytes: -1, CompactedThrough: 7}, noCatchUp); err == nil || !strings.Contains(err.Error(), "size_bytes negative") {
		t.Fatalf("negative PacksBytes: %v", err)
	}
	if n := countKeys(store, IndexKey(8)); n != 0 {
		t.Fatal("a refused compaction created an index object")
	}
}

func TestCommitRefusesAMovedReference(t *testing.T) {
	ctx := context.Background()
	l := newTestLog(t, NewMemStore())
	base := createRepo(t, l, repoA)
	c, err := l.Commit(ctx, repoA, base, push("refs/heads/main", ZeroSHA, sha(1)), noCatchUp)
	if err != nil {
		t.Fatal(err)
	}
	var conflict *ConflictError
	_, err = l.Commit(ctx, repoA, c.Index, push("refs/heads/main", ZeroSHA, sha(2)), noCatchUp)
	if !errors.As(err, &conflict) || conflict.Ref != "refs/heads/main" || conflict.Actual != sha(1) || !strings.Contains(err.Error(), "expected 000000000000") {
		t.Fatalf("err = %v", err)
	}
	// Stale base: the writer holds index 0 while the log is at 1 on the
	// same reference. The retry applies the winner and then refuses.
	caught := 0
	_, err = l.Commit(ctx, repoA, base, push("refs/heads/main", ZeroSHA, sha(3)), func(_ context.Context, ix *Index) error { caught = int(ix.Seq); return nil })
	if !errors.As(err, &conflict) || caught != 1 {
		t.Fatalf("stale base: %v, caught %d", err, caught)
	}
	// Stale base on a different reference lands at the next sequence.
	c2, err := l.Commit(ctx, repoA, base, push("refs/heads/dev", ZeroSHA, sha(4)), func(context.Context, *Index) error { return nil })
	if err != nil || c2.Index.Seq != 2 || c2.Index.Refs["refs/heads/main"] != sha(1) || c2.Index.Refs["refs/heads/dev"] != sha(4) {
		t.Fatalf("retry: %+v, %v", c2, err)
	}
	// A catch-up that fails stops the commit.
	boom := errors.New("apply failed")
	if _, err := l.Commit(ctx, repoA, base, push("refs/heads/x", ZeroSHA, sha(5)), func(context.Context, *Index) error { return boom }); !errors.Is(err, boom) {
		t.Fatalf("catch-up failure: %v", err)
	}
}

// TestCommitRefusesWhatGitCannotStore: names git cannot hold beside each
// other and the deletion of the branch HEAD names are refused with no
// entry written, against the index the round is played on, so a writer
// that lost the round to the name in the way is refused as well.
func TestCommitRefusesWhatGitCannotStore(t *testing.T) {
	ctx := context.Background()
	store := NewMemStore()
	l := newTestLog(t, store)
	base := createRepo(t, l, repoA)
	held := base
	commit := func(refs ...RefUpdate) {
		t.Helper()
		c, err := l.Commit(ctx, repoA, held, Entry{Kind: KindPush, Refs: refs}, noCatchUp)
		if err != nil {
			t.Fatal(err)
		}
		held = c.Index
	}
	commit(RefUpdate{Ref: "refs/heads/a", Old: ZeroSHA, New: sha(1)})
	commit(RefUpdate{Ref: "refs/heads/d/x", Old: ZeroSHA, New: sha(1)}, RefUpdate{Ref: "refs/heads/main", Old: ZeroSHA, New: sha(1)})
	objects := len(store.Keys())
	for _, tc := range []struct {
		name        string
		base        *Index
		refs        []RefUpdate
		ref, beside string
	}{
		{"below a reference", held, []RefUpdate{{Ref: "refs/heads/a/b/c", Old: ZeroSHA, New: sha(2)}}, "refs/heads/a/b/c", "refs/heads/a"},
		{"over a directory", held, []RefUpdate{{Ref: "refs/heads/d", Old: ZeroSHA, New: sha(2)}}, "refs/heads/d", "refs/heads/d/x"},
		{"created before the other is deleted", held, []RefUpdate{{Ref: "refs/heads/d", Old: ZeroSHA, New: sha(2)}, {Ref: "refs/heads/d/x", Old: sha(1), New: ZeroSHA}}, "refs/heads/d", "refs/heads/d/x"},
		{"the default branch deleted", held, []RefUpdate{{Ref: "refs/heads/main", Old: sha(1), New: ZeroSHA}}, "refs/heads/main", ""},
		{"on a stale base", base, []RefUpdate{{Ref: "refs/heads/a/b", Old: ZeroSHA, New: sha(2)}}, "refs/heads/a/b", "refs/heads/a"},
	} {
		_, err := l.Commit(ctx, repoA, tc.base, Entry{Kind: KindPush, Refs: tc.refs}, func(context.Context, *Index) error { return nil })
		refused, ok := errors.AsType[*RefError](err)
		if !ok || refused.Ref != tc.ref || refused.Beside != tc.beside {
			t.Errorf("%s: %v", tc.name, err)
		}
		// The stale writer's one round wrote its entry before it lost.
		if tc.base == base {
			objects++
		}
		if n := len(store.Keys()); n != objects {
			t.Errorf("%s: %d objects, want %d", tc.name, n, objects)
		}
	}
	// A name is free once the transaction deleted what was in its way, and
	// a name that only starts like another is no directory of it.
	commit(RefUpdate{Ref: "refs/heads/d/x", Old: sha(1), New: ZeroSHA}, RefUpdate{Ref: "refs/heads/d", Old: ZeroSHA, New: sha(2)}, RefUpdate{Ref: "refs/heads/ab", Old: ZeroSHA, New: sha(2)})
	// HEAD and the branch it named move away together.
	commit(RefUpdate{Ref: "refs/heads/main", Old: sha(1), New: ZeroSHA}, RefUpdate{Ref: "HEAD", Old: "ref: refs/heads/main", New: "ref: refs/heads/d"})
	if held.DefaultBranch() != "d" || held.Refs["refs/heads/d"] != sha(2) || held.Refs["refs/heads/ab"] != sha(2) {
		t.Fatalf("references after the renames: %v", held.Refs)
	}
}

func TestCommitSurvivesALostResponse(t *testing.T) {
	ctx := context.Background()
	store := NewMemStore()
	l := newTestLog(t, store)
	base := createRepo(t, l, repoA)
	// The create of index/1 is applied but its response is lost: the
	// writer reads it back, finds its own entry, and reports success.
	store.Fault = func(op, key string) error {
		if op == "Create" && strings.HasSuffix(key, IndexKey(1)) {
			store.Fault = nil
			return ErrLostResponse
		}
		return nil
	}
	c, err := l.Commit(ctx, repoA, base, push("refs/heads/main", ZeroSHA, sha(1)), noCatchUp)
	if err != nil || c.Index.Seq != 1 {
		t.Fatalf("lost response: %+v, %v", c, err)
	}
	// A lost response on a create that was not applied, with nothing
	// stored, is reported as the transport failure it was.
	store.Fault = func(op, key string) error {
		if op == "Create" && strings.HasSuffix(key, IndexKey(2)) {
			store.Fault = nil
			return errors.New("connection reset")
		}
		return nil
	}
	if _, err := l.Commit(ctx, repoA, c.Index, push("refs/heads/dev", ZeroSHA, sha(2)), noCatchUp); err == nil || !strings.Contains(err.Error(), "connection reset") {
		t.Fatalf("unapplied lost create: %v", err)
	}
	// The orphaned entry stays behind for the sweeper.
	if n := countKeys(store, "/wal/"); n != 2 {
		t.Fatalf("%d entries, want the committed one and the orphan", n)
	}
	// A 412 whose object cannot be read is an error, not a retry.
	if _, err := store.Create(ctx, l.key(repoA, IndexKey(2)), BytesBody([]byte("garbage"))); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Commit(ctx, repoA, c.Index, push("refs/heads/dev", ZeroSHA, sha(2)), noCatchUp); err == nil || !strings.Contains(err.Error(), "cannot be read") {
		t.Fatalf("unreadable winner: %v", err)
	}
}

func countKeys(store *MemStore, sub string) int {
	n := 0
	for _, k := range store.Keys() {
		if strings.Contains(k, sub) {
			n++
		}
	}
	return n
}

func TestCommitFailpointAndWriteFailures(t *testing.T) {
	ctx := context.Background()
	store := NewMemStore()
	killed := errors.New("killed")
	l := New(Options{Store: store, Failpoint: func(name string) error {
		if name == FailpointBeforeIndex {
			return killed
		}
		return nil
	}})
	base := createRepo(t, l, repoA)
	if _, err := l.Commit(ctx, repoA, base, push("refs/heads/main", ZeroSHA, sha(1)), noCatchUp); !errors.Is(err, killed) {
		t.Fatalf("failpoint: %v", err)
	}
	if countKeys(store, "/wal/") != 1 || countKeys(store, IndexKey(1)) != 0 {
		t.Fatalf("keys = %v", store.Keys())
	}
	l = newTestLog(t, store)
	store.Fault = func(op, key string) error {
		if op == "Put" && strings.Contains(key, "/wal/") {
			return errors.New("disk full")
		}
		return nil
	}
	if _, err := l.Commit(ctx, repoA, base, push("refs/heads/main", ZeroSHA, sha(1)), noCatchUp); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("entry write failure: %v", err)
	}
	store.Fault = nil
	// A pack that cannot be opened fails before anything is written.
	e := push("refs/heads/main", ZeroSHA, sha(1))
	e.Pack.Open = func() (io.ReadCloser, error) { return nil, errors.New("no pack") }
	if _, err := l.Commit(ctx, repoA, base, e, noCatchUp); err == nil || !strings.Contains(err.Error(), "no pack") {
		t.Fatalf("unopenable pack: %v", err)
	}
	// Sequence exhaustion is refused.
	full := &Index{V: 1, Seq: maxSeq, Refs: map[string]string{}}
	if _, err := l.Commit(ctx, repoA, full, Entry{Kind: KindPush}, noCatchUp); err == nil {
		t.Fatal("sequence overflow accepted")
	}
	// Too many lost rounds ends in ErrContended.
	l = New(Options{Store: store, MaxCommitAttempts: 2, Sleep: noSleep})
	c, _ := l.Commit(ctx, repoA, base, push("refs/heads/main", ZeroSHA, sha(1)), noCatchUp)
	next := c.Index
	for i := 2; i <= 3; i++ {
		c, err := l.Commit(ctx, repoA, next, push(fmt.Sprintf("refs/heads/b%d", i), ZeroSHA, sha(i)), noCatchUp)
		if err != nil {
			t.Fatal(err)
		}
		next = c.Index
	}
	if _, err := l.Commit(ctx, repoA, base, push("refs/heads/z", ZeroSHA, sha(9)), noCatchUp); !errors.Is(err, ErrContended) {
		t.Fatalf("contended: %v", err)
	}
	// A cancelled context ends the replay.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	l = New(Options{Store: store, Sleep: noSleep})
	if _, err := l.Commit(cctx, repoA, base, push("refs/heads/z", ZeroSHA, sha(9)), noCatchUp); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled: %v", err)
	}
	if d := commitBackoff(1); d >= time.Millisecond {
		t.Fatalf("backoff(1) = %v", d)
	}
	if d := commitBackoff(20); d >= 16*time.Millisecond {
		t.Fatalf("backoff(20) = %v", d)
	}
}

func TestNewestFindsTheNewestIndex(t *testing.T) {
	ctx := context.Background()
	store := NewMemStore()
	l := newTestLog(t, store)
	if _, _, err := l.Newest(ctx, repoA, 0, false); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no repository: %v", err)
	}
	base := createRepo(t, l, repoA)
	ix, changed, err := l.Newest(ctx, repoA, 0, false)
	if err != nil || !changed || ix.Seq != 0 {
		t.Fatalf("fresh repository: %+v %v %v", ix, changed, err)
	}
	if ix, changed, err := l.Newest(ctx, repoA, 0, true); err != nil || changed || ix != nil {
		t.Fatalf("current holder: %+v %v %v", ix, changed, err)
	}
	next := base
	for i := 1; i <= 5; i++ {
		c, err := l.Commit(ctx, repoA, next, push(fmt.Sprintf("refs/heads/b%d", i), ZeroSHA, sha(i)), noCatchUp)
		if err != nil {
			t.Fatal(err)
		}
		next = c.Index
	}
	// A holder of 2 jumps to 5 via the hint with three HEADs: 3, 5, 6.
	store.Calls["Head"] = 0
	ix, changed, err = l.Newest(ctx, repoA, 2, true)
	if err != nil || !changed || ix.Seq != 5 || len(ix.Entries) != 5 {
		t.Fatalf("holder of 2: %+v %v %v", ix, changed, err)
	}
	if store.Calls["Head"] != 3 {
		t.Fatalf("%d HEADs, want 3", store.Calls["Head"])
	}
	// A lagging hint is walked forward from; a missing hint falls back
	// to a listing; a hint above what exists falls back too.
	_, _ = store.Put(ctx, l.key(repoA, LatestKey), BytesBody([]byte(`{"seq":3}`)))
	if ix, _, err := l.Newest(ctx, repoA, 0, false); err != nil || ix.Seq != 5 {
		t.Fatalf("lagging hint: %+v, %v", ix, err)
	}
	if ix, _, err := l.Newest(ctx, repoA, 1, true); err != nil || ix.Seq != 5 {
		t.Fatalf("lagging hint from a holder: %+v, %v", ix, err)
	}
	_ = store.Delete(ctx, l.key(repoA, LatestKey))
	if ix, _, err := l.Newest(ctx, repoA, 0, false); err != nil || ix.Seq != 5 {
		t.Fatalf("no hint: %+v, %v", ix, err)
	}
	_, _ = store.Put(ctx, l.key(repoA, LatestKey), BytesBody([]byte(`{"seq":99}`)))
	if ix, _, err := l.Newest(ctx, repoA, 0, false); err != nil || ix.Seq != 5 {
		t.Fatalf("hint ahead: %+v, %v", ix, err)
	}
	_, _ = store.Put(ctx, l.key(repoA, LatestKey), BytesBody([]byte(`nope`)))
	if _, err := l.Hint(ctx, repoA); err == nil {
		t.Fatal("malformed hint accepted")
	}
	if ix, _, err := l.Newest(ctx, repoA, 0, false); err != nil || ix.Seq != 5 {
		t.Fatalf("malformed hint: %+v, %v", ix, err)
	}
	// Store failures surface.
	store.Fault = func(op, key string) error {
		if op == "Head" {
			return errors.New("head down")
		}
		return nil
	}
	if _, _, err := l.Newest(ctx, repoA, 2, true); err == nil {
		t.Fatal("head failure hidden")
	}
	if _, _, err := l.Newest(ctx, repoA, 0, false); err == nil {
		t.Fatal("head failure hidden on a cold start")
	}
	if _, err := l.HasIndex(ctx, repoA, 1); err == nil {
		t.Fatal("HasIndex hid the failure")
	}
	store.Fault = func(op, key string) error {
		if op == "List" {
			return errors.New("list down")
		}
		return nil
	}
	_ = store.Delete(ctx, l.key(repoA, LatestKey))
	if _, _, err := l.Newest(ctx, repoA, 0, false); err == nil {
		t.Fatal("list failure hidden")
	}
	if err := l.Ping(ctx); err == nil {
		t.Fatal("ping hid the failure")
	}
	store.Fault = func(op, key string) error {
		if op == "Get" && strings.Contains(key, "index/0") {
			return errors.New("get down")
		}
		return nil
	}
	if _, _, err := l.Newest(ctx, repoA, 0, false); err == nil {
		t.Fatal("get failure hidden")
	}
	store.Fault = nil
	// An index object whose seq disagrees with its key is refused.
	bad, _ := EncodeIndex(&Index{V: 1, Seq: 0, Refs: map[string]string{}})
	_, _ = store.Put(ctx, l.key(repoA, IndexKey(7)), BytesBody(bad))
	if _, err := l.ReadIndex(ctx, repoA, 7); err == nil || !strings.Contains(err.Error(), "carries seq") {
		t.Fatalf("mismatched index: %v", err)
	}
	if err := l.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	// A listing that pages through more than one page finds the highest.
	big := NewMemStore()
	l = newTestLog(t, big)
	for i := range 1500 {
		data, _ := EncodeIndex(&Index{V: 1, Seq: uint64(i), Entry: EntryKey(uint64(i), "0000000000000001"), Refs: map[string]string{}, Entries: []IndexEntry{{Seq: uint64(i), Key: EntryKey(uint64(i), "0000000000000001"), Kind: KindPush}}})
		if i == 0 {
			data, _ = EncodeIndex(&Index{V: 1, Refs: map[string]string{}})
		}
		_, _ = big.Put(ctx, l.key(repoA, IndexKey(uint64(i))), BytesBody(data))
	}
	if ix, _, err := l.Newest(ctx, repoA, 0, false); err != nil || ix.Seq != 1499 {
		t.Fatalf("paged listing: %+v, %v", ix, err)
	}
}

// Sixteen writers each commit twenty pushes to their own branch against
// one repository through one store. Every sequence has exactly one index
// object, every writer's every push lands, and the newest index carries
// all 320 references.
func TestSixteenWritersTwentyRoundsOneWinnerPerSequence(t *testing.T) {
	ctx := context.Background()
	store := NewMemStore()
	reg := pkgmetrics.NewRegistry()
	l := New(Options{Store: store, Metrics: metrics.Register(reg), Logger: slog.New(slog.DiscardHandler)})
	base := createRepo(t, l, repoA)
	const writers, rounds = 16, 20
	var wg sync.WaitGroup
	var mu sync.Mutex
	winners := map[uint64]string{}
	for w := range writers {
		wg.Go(func() {
			held := base
			catchUp := func(_ context.Context, ix *Index) error { held = ix; return nil }
			for r := range rounds {
				ref := fmt.Sprintf("refs/heads/w%d", w)
				old := ZeroSHA
				if r > 0 {
					old = sha(w*100 + r - 1)
				}
				c, err := l.Commit(ctx, repoA, held, push(ref, old, sha(w*100+r)), catchUp)
				if err != nil {
					t.Errorf("writer %d round %d: %v", w, r, err)
					return
				}
				held = c.Index
				mu.Lock()
				if prev, dup := winners[c.Index.Seq]; dup {
					t.Errorf("sequence %d won by %s and %s", c.Index.Seq, prev, c.Key)
				}
				winners[c.Index.Seq] = c.Key
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if len(winners) != writers*rounds {
		t.Fatalf("%d sequences committed, want %d", len(winners), writers*rounds)
	}
	newest, _, err := l.Newest(ctx, repoA, 0, false)
	if err != nil || newest.Seq != writers*rounds {
		t.Fatalf("newest = %+v, %v", newest, err)
	}
	for w := range writers {
		if got := newest.Refs[fmt.Sprintf("refs/heads/w%d", w)]; got != sha(w*100+rounds-1) {
			t.Errorf("writer %d ref = %s", w, got)
		}
	}
	for seq := uint64(1); seq <= writers*rounds; seq++ {
		if n := countKeys(store, IndexKey(seq)); n != 1 {
			t.Errorf("index %d appears %d times", seq, n)
		}
		if newest.Entries[seq-1].Key != winners[seq] {
			t.Errorf("index lists %s at %d, winner was %s", newest.Entries[seq-1].Key, seq, winners[seq])
		}
	}
	if reg.Counter("origo_wal_commit_retries_total", "").Value(nil) == 0 {
		t.Fatal("no writer ever lost a round; the race did not race")
	}
	// Losing writers left entries behind at sequences that were taken;
	// each is an orphan the sweeper removes, never named by an index.
	orphans := countKeys(store, "/wal/") - writers*rounds
	if orphans <= 0 {
		t.Fatalf("%d orphans, expected some from lost rounds", orphans)
	}
}

// TestHeadCheckIsLabeledAndCommitsAreAnnounced is spec 005's two
// additions to the log: the currency check carries result 404, 200, or
// error, so a test tells a check that found the copy current from one
// that found a newer index, and every index object the log creates is
// reported through OnCommit with its sequence.
func TestHeadCheckIsLabeledAndCommitsAreAnnounced(t *testing.T) {
	ctx := context.Background()
	store := NewMemStore()
	reg := pkgmetrics.NewRegistry()
	var announced []string
	l := New(Options{Store: store, Metrics: metrics.Register(reg), OnCommit: func(repo string, seq uint64) {
		announced = append(announced, fmt.Sprintf("%s@%d", repo[:8], seq))
	}})
	base := createRepo(t, l, repoA)
	if len(announced) != 0 {
		t.Fatalf("CreateRepo announced %v", announced)
	}
	if ok, err := l.HasIndex(ctx, repoA, 1); err != nil || ok {
		t.Fatalf("HEAD index/1: %v %v", ok, err)
	}
	if ok, err := l.HasIndex(ctx, repoA, 0); err != nil || !ok {
		t.Fatalf("HEAD index/0: %v %v", ok, err)
	}
	store.SetFault(func(op, _ string) error {
		if op == "Head" {
			return errors.New("bucket down")
		}
		return nil
	})
	if _, err := l.HasIndex(ctx, repoA, 0); err == nil {
		t.Fatal("HEAD under a fault answered")
	}
	store.SetFault(nil)
	var text bytes.Buffer
	reg.WritePrometheus(&text)
	for _, want := range []string{
		`origo_wal_head_check_seconds_count{result="404"} 1`,
		`origo_wal_head_check_seconds_count{result="200"} 1`,
		`origo_wal_head_check_seconds_count{result="error"} 1`,
	} {
		if !strings.Contains(text.String(), want) {
			t.Errorf("metrics lack %q:\n%s", want, text.String())
		}
	}
	c, err := l.Commit(ctx, repoA, base, push("refs/heads/main", ZeroSHA, sha(1)), noCatchUp)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Commit(ctx, repoA, c.Index, push("refs/heads/main", sha(1), sha(2)), noCatchUp); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(announced, ","); got != repoA[:8]+"@1,"+repoA[:8]+"@2" {
		t.Fatalf("announced %s", got)
	}
}

// TestAPushThatLostItsRoundToADeleteIsRefused covers a push whose round
// a delete won, one push later than the index it started from: replaying
// it over the delete would clear deleted_at, so it refuses with
// ErrDeleted and the delete stays the newest index. An undelete starts
// from the deleted index and still lands.
func TestAPushThatLostItsRoundToADeleteIsRefused(t *testing.T) {
	ctx := context.Background()
	l := newTestLog(t, NewMemStore())
	base := createRepo(t, l, repoA)
	other, err := l.Commit(ctx, repoA, base, push("refs/heads/other", ZeroSHA, sha(1)), noCatchUp)
	if err != nil {
		t.Fatal(err)
	}
	del, err := l.Commit(ctx, repoA, other.Index, Entry{Kind: KindDelete, Deleted: true}, noCatchUp)
	if err != nil {
		t.Fatal(err)
	}
	var caughtUp []uint64
	_, err = l.Commit(ctx, repoA, base, push("refs/heads/main", ZeroSHA, sha(2)), func(_ context.Context, ix *Index) error {
		caughtUp = append(caughtUp, ix.Seq)
		return nil
	})
	if !errors.Is(err, ErrDeleted) || len(caughtUp) != 1 || caughtUp[0] != other.Index.Seq {
		t.Fatalf("push over a delete: %v, caught up to %v", err, caughtUp)
	}
	newest, _, err := l.Newest(ctx, repoA, 0, false)
	if err != nil || newest.Seq != del.Index.Seq || newest.DeletedAt == nil {
		t.Fatalf("newest %+v, %v: the delete must stay the newest index", newest, err)
	}
	un, err := l.Commit(ctx, repoA, del.Index, Entry{Kind: KindPush}, noCatchUp)
	if err != nil || un.Index.DeletedAt != nil {
		t.Fatalf("undelete: %+v, %v", un, err)
	}
}
