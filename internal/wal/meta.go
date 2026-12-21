// SPDX-FileCopyrightText: 2026 Latere AI
// SPDX-License-Identifier: MIT

package wal

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"regexp"
	"time"
)

// Meta is what Origo stores about a repository beside its log: the id
// the consumer chose and the labels it uses in clone URLs. Origo never
// interprets owner or slug (spec 003).
type Meta struct {
	ID    string `json:"id"`
	Owner string `json:"owner"`
	Slug  string `json:"slug"`
	// Creator is the rendered subject that created the repository (Origo
	// spec 028), recorded once at creation. The built-in owner policy
	// reads it to decide who owns the repository; an external authorizer
	// keeps its own record and does not need it. Entries written before
	// contract 2 carry none, and a policy reads an absent creator as
	// nobody's, not as the empty subject's.
	Creator   string    `json:"creator,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	// The administration state of spec 019. FrozenAt is set while the
	// repository refuses writes; PurgedAt is the tombstone the sweeper
	// leaves when the hold passed, which is what makes gone possible
	// and keeps the id unique forever.
	FrozenAt *time.Time `json:"frozen_at,omitempty"`
	PurgedAt *time.Time `json:"purged_at,omitempty"`

	// The import lease and its outcome (spec 019). ImportingSince and
	// ImportNode are the lease one node holds while it imports;
	// ImportedAt, ImportRefs, and ImportBytes are what a finished
	// import wrote, and ImportError what a failed one did.
	ImportingSince *time.Time `json:"importing_since,omitempty"`
	ImportNode     string     `json:"import_node,omitempty"`
	ImportError    string     `json:"import_error,omitempty"`
	ImportedAt     *time.Time `json:"imported_at,omitempty"`
	ImportRefs     int        `json:"import_refs,omitzero"`
	ImportBytes    int64      `json:"import_bytes,omitzero"`

	// The verification of spec 014: when verify last compared this
	// repository with a source, and whether the two sides were
	// identical. Both are absent until one ran, which is the state
	// origod migrate resumes from.
	VerifiedAt    *time.Time `json:"verified_at,omitempty"`
	VerifiedEqual *bool      `json:"verified_equal,omitzero"`
}

// ErrNameTaken reports an owner/slug pair another repository holds.
var ErrNameTaken = errors.New("wal: owner/slug is taken")

var (
	idRe    = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	labelRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
)

// ValidID reports whether id is a lower-case UUID.
func ValidID(id string) bool { return idRe.MatchString(id) }

// ValidLabel reports whether an owner or slug is a URL-safe label.
func ValidLabel(s string) bool { return labelRe.MatchString(s) && s != "." && s != ".." }

func (l *Log) metaKey(id string) string { return l.key(id, "meta") }

func (l *Log) nameKey(owner, slug string) string { return l.prefix + "names/" + owner + "/" + slug }

// CreateRepo records a new repository: its metadata, the name that
// resolves to it, and index/0 with HEAD on the default branch. Every
// object is created by create-if-absent, so a second create of the same
// id answers ErrExists and a taken name answers ErrNameTaken.
func (l *Log) CreateRepo(ctx context.Context, m Meta, defaultBranch string) (*Index, error) {
	if !ValidID(m.ID) || !ValidLabel(m.Owner) || !ValidLabel(m.Slug) || !ValidRefName("refs/heads/"+defaultBranch) {
		return nil, errors.New("wal: invalid repository id, owner, slug, or default branch")
	}
	now := l.now().UTC()
	m.CreatedAt, m.UpdatedAt = now, now
	data, err := json.Marshal(m, json.Deterministic(true))
	if err != nil {
		return nil, err
	}
	if _, err := l.store.Create(ctx, l.metaKey(m.ID), BytesBody(data)); err != nil {
		return nil, err
	}
	if _, err := l.store.Create(ctx, l.nameKey(m.Owner, m.Slug), BytesBody([]byte(m.ID))); err != nil {
		_ = l.store.Delete(ctx, l.metaKey(m.ID))
		if errors.Is(err, ErrExists) {
			return nil, ErrNameTaken
		}
		return nil, err
	}
	ix := &Index{V: Version, Refs: map[string]string{"HEAD": "ref: refs/heads/" + defaultBranch}}
	body, err := EncodeIndex(ix)
	if err != nil {
		return nil, err
	}
	if _, err := l.store.Create(ctx, l.key(m.ID, IndexKey(0)), BytesBody(body)); err != nil && !errors.Is(err, ErrExists) {
		return nil, err
	}
	l.writeHint(ctx, m.ID, 0)
	return ix, nil
}

// ReadMeta fetches a repository's metadata, or ErrNotFound.
func (l *Log) ReadMeta(ctx context.Context, id string) (*Meta, error) {
	if !ValidID(id) {
		return nil, ErrNotFound
	}
	rc, _, err := l.store.Get(ctx, l.metaKey(id), "")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	var m Meta
	if err := json.UnmarshalRead(io.LimitReader(rc, 64<<10), &m); err != nil {
		return nil, fmt.Errorf("wal: meta: %w", err)
	}
	return &m, nil
}

// WriteMeta rewrites a repository's metadata, unconditionally: the
// object is the one place the administration state of spec 019 lives, and
// of two writers that overlap the later one replaces every field the
// earlier one set. A caller therefore reads the metadata just before it
// writes, and an import lease is decided by the log's own commit rather
// than by this write. UpdatedAt is stamped here.
func (l *Log) WriteMeta(ctx context.Context, m *Meta) error {
	if !ValidID(m.ID) {
		return errors.New("wal: invalid repository id")
	}
	m.UpdatedAt = l.now().UTC()
	data, err := json.Marshal(m, json.Deterministic(true))
	if err != nil {
		return err
	}
	_, err = l.store.Put(ctx, l.metaKey(m.ID), BytesBody(data))
	return err
}

// Rename moves a repository to a new owner/slug. The new name is claimed
// first by create-if-absent, so two renames onto one name cannot both
// succeed; the old name answers 404 once the alias is gone.
func (l *Log) Rename(ctx context.Context, id, owner, slug string) (*Meta, error) {
	if !ValidLabel(owner) || !ValidLabel(slug) {
		return nil, errors.New("wal: invalid owner or slug")
	}
	m, err := l.ReadMeta(ctx, id)
	if err != nil {
		return nil, err
	}
	if m.Owner == owner && m.Slug == slug {
		return m, nil
	}
	if _, err := l.store.Create(ctx, l.nameKey(owner, slug), BytesBody([]byte(id))); err != nil {
		if errors.Is(err, ErrExists) {
			return nil, ErrNameTaken
		}
		return nil, err
	}
	old := *m
	m.Owner, m.Slug, m.UpdatedAt = owner, slug, l.now().UTC()
	data, err := json.Marshal(m, json.Deterministic(true))
	if err != nil {
		return nil, err
	}
	if _, err := l.store.Put(ctx, l.metaKey(id), BytesBody(data)); err != nil {
		return nil, err
	}
	if err := l.store.Delete(ctx, l.nameKey(old.Owner, old.Slug)); err != nil {
		l.logger.WarnContext(ctx, "old name not removed", "repo", id, "owner", old.Owner, "slug", old.Slug, "error", err)
	}
	return m, nil
}

// Resolve maps an owner/slug to the repository id, or ErrNotFound.
func (l *Log) Resolve(ctx context.Context, owner, slug string) (string, error) {
	if !ValidLabel(owner) || !ValidLabel(slug) {
		return "", ErrNotFound
	}
	rc, _, err := l.store.Get(ctx, l.nameKey(owner, slug), "")
	if err != nil {
		return "", err
	}
	defer func() { _ = rc.Close() }()
	id, err := io.ReadAll(io.LimitReader(rc, 64))
	if err != nil {
		return "", err
	}
	if !ValidID(string(id)) {
		return "", fmt.Errorf("wal: name %s/%s holds %q", owner, slug, id)
	}
	return string(id), nil
}
