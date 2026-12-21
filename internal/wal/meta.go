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

// ValidOwner reports whether an owner is a label and not one of the two
// path segments the public surface uses itself (spec 003): r begins the id
// form of a repository URL and v1 the JSON API. A slug may be either.
func ValidOwner(s string) bool { return ValidLabel(s) && s != "r" && s != "v1" }

func (l *Log) metaKey(id string) string { return l.key(id, "meta") }

func (l *Log) nameKey(owner, slug string) string { return l.prefix + "names/" + owner + "/" + slug }

// settleTimeout bounds the writes that name a repository. Its metadata,
// its name, and its index agree only when all of them landed, so they
// outlive the request that asked for them.
const settleTimeout = time.Minute

// settle is ctx without the caller's cancellation, for those writes.
func settle(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), settleTimeout)
}

// CreateRepo records a new repository: its metadata, the name that
// resolves to it, and index/0 with HEAD on the default branch. Every
// object is created by create-if-absent, so a second create of the same
// id answers ErrExists and a taken name answers ErrNameTaken. A create
// that failed between its writes is finished by the same create.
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
	ctx, cancel := settle(ctx)
	defer cancel()
	if _, err := l.store.Create(ctx, l.metaKey(m.ID), BytesBody(data)); errors.Is(err, ErrExists) {
		if half, herr := l.halfMade(ctx, m); herr != nil {
			return nil, herr
		} else if !half {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if err := l.claimName(ctx, m.ID, m.Owner, m.Slug); err != nil {
		// Only a taken name frees the id. After any other failure the
		// metadata stays for the create that finishes this one, which may
		// be running already.
		if errors.Is(err, ErrNameTaken) {
			if derr := l.store.Delete(ctx, l.metaKey(m.ID)); derr != nil {
				l.logger.WarnContext(ctx, "metadata of a refused create not removed", "repo", m.ID, "error", derr)
			}
		}
		return nil, err
	}
	ix := &Index{V: Version, Refs: map[string]string{"HEAD": "ref: refs/heads/" + defaultBranch}}
	body, err := EncodeIndex(ix)
	if err != nil {
		return nil, err
	}
	if _, err := l.store.Create(ctx, l.key(m.ID, IndexKey(0)), BytesBody(body)); errors.Is(err, ErrExists) {
		// The same create finished first; its index is the repository's.
		if ix, err = l.ReadIndex(ctx, m.ID, 0); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	l.writeHint(ctx, m.ID, 0)
	return ix, nil
}

// halfMade reports whether the metadata held under m's id is what a create
// of the same repository by the same subject left before it wrote an
// index. The tombstone of a purge has no index either and is none.
func (l *Log) halfMade(ctx context.Context, m Meta) (bool, error) {
	held, err := l.ReadMeta(ctx, m.ID)
	if err != nil {
		return false, err
	}
	if held.Owner != m.Owner || held.Slug != m.Slug || held.Creator != m.Creator || held.PurgedAt != nil {
		return false, nil
	}
	_, found, err := l.highestIndex(ctx, m.ID)
	return !found && err == nil, err
}

// claimName points owner/slug at id by create-if-absent, or answers
// ErrNameTaken. A name that already points at id is id's own, left by a
// create or a rename that failed after it.
func (l *Log) claimName(ctx context.Context, id, owner, slug string) error {
	_, err := l.store.Create(ctx, l.nameKey(owner, slug), BytesBody([]byte(id)))
	if !errors.Is(err, ErrExists) {
		return err
	}
	holder, err := l.Resolve(ctx, owner, slug)
	if err != nil {
		return err
	}
	if holder != id {
		return ErrNameTaken
	}
	return nil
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
// succeed; the old name answers 404 once the alias is gone. A rename that
// failed between its writes is finished by the same rename.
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
	ctx, cancel := settle(ctx)
	defer cancel()
	if err := l.claimName(ctx, id, owner, slug); err != nil {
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
