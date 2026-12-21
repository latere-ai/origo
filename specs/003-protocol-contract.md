---
title: "Protocol contract: what a consumer relies on"
status: complete
track: infra
depends_on:
  - specs/001-architecture.md
affects: [internal/contract/, internal/httpgit/, internal/api/, internal/auth/, internal/events/, docs/]
effort: medium
created: 2026-09-06
updated: 2026-10-02
author: changkun
---

# Protocol contract

> Note, 2026-09-13. Contract 1 here is the client protocol, unchanged.
> The contract between a node and the operator's authorizer, which
> this spec references as the consumer's job, gains a second version in
> [[028-authorizer-contract-2]]; `Origo-Contract` does not move.

## Overview

This is the document a platform integrating Origo reads. It names every
endpoint, header, capability, and error a consumer may rely on, and
nothing else is promised. A consumer that codes against this contract can
run its tests against the contract stub (spec 013) and against a live
Origo and get the same answers, which the conformance suite (spec 021)
proves. Specs 007, 008, 009, 010, 014, 019, and 020 add surfaces to the
contract; each owns its own table, and this document points at them so
the contract is one document with its appendices.

## Current state

Phase 1 serves the part of this contract one node can serve without
identity: smart HTTP in both URL forms from `internal/httpgit`, the
repository lifecycle from `internal/api`, the error envelope and the
`Origo-Contract` header from `internal/contract` over
`latere.ai/x/pkg/httpjson`. Identity has been spec 007's since
2026-09-08: tokens from the configured issuers and repository-bound
tokens, decided by the consumer's authorizer. The Outcome below lists
what is served and what is promised.

Two defects against the contract found by review were fixed by spec
007 on 2026-09-08: `GET /readyz` and `GET /version` on the public
listener were mounted outside `contract.Middleware` and carried no
`Origo-Contract` header, and `unauthenticated` was sent with no
`details.reason`. The reasons are the list in the table below,
produced by spec 007's verifier; the first draft's `scope` was never
produced by any path and is dropped, because a token with the wrong
scope is 403 `forbidden` (spec 007).

## Design

### Identity

Every request carries `Authorization: Bearer <token>` or git's basic auth
with any username and the token as the password. From spec 007 on, the
token is a JWT from one of the configured OIDC issuers with audience
`origo`, or a repository-bound token Origo minted; a token names one
caller, and one carrying an `act` claim is refused (spec 007). Origo
never decides who may do what: it asks the consumer's authorizer with
the subject, the repository, and
the action (`read`, `write`, `admin`), and caches the answer for the
`ttl` the authorizer returns, 60 seconds by default (spec 007). In phase
1 the token was the one value of `ORIGO_DEV_TOKEN` and every request
carried the subject `dev`; spec 007 removed it.

A request without a valid token answers 401 `unauthenticated` with
`WWW-Authenticate: Basic realm="origo"`, on every path including
`info/refs`, so git prompts for credentials. For every request that
names a repository the authorizer is asked before the repository's
metadata is read (spec 007, "Authorization before lookup"): a deny is
403 `forbidden` whether or not the repository exists, and 404
`repo_not_found` is answered only to a caller the authorizer allowed.

### Repository lifecycle

A repository is identified by a lower-case UUID the consumer chooses,
matching `^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`,
unique forever: an id is never reused, even after deletion and purge.
`owner` and `slug` are labels Origo stores for URLs and never interprets,
matching `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`, not `.` or `..`; the owners
`r` and `v1` are reserved because both are path segments of the public
surface. Bodies are JSON, at most 64 KiB, unknown fields refused.

| Method | Path | Request | Response |
|---|---|---|---|
| POST | `/v1/repos` | `{"id", "owner", "slug", "default_branch"}`; `default_branch` defaults to `main` and must be a valid branch name | 201 with the representation; 409 `repo_exists` on a duplicate id or a taken `owner/slug`; 400 `invalid_request`. A create that failed between its writes is finished by the same request from the same subject |
| GET | `/v1/repos/{id}` | | 200 `{"id", "owner", "slug", "default_branch", "size_bytes", "head", "updated_at"}`; 404 `repo_not_found` for an unknown, malformed, or deleted id; 410 `gone` for a purged id (spec 019). Other specs add fields to the representation and own them: `pushed_at` (spec 009), `frozen_at` (spec 019), `verified_at` and `verified_equal` (spec 014); each is null until its operation ran |
| PATCH | `/v1/repos/{id}` | any subset of `{"owner", "slug", "default_branch"}` | 200 with the representation; a rename takes effect at once and the old URL answers 404; `default_branch` moves `HEAD` through the log; 409 `repo_exists` when the name is taken |
| DELETE | `/v1/repos/{id}` | | 202 `{"id", "deleted_at", "purge_after"}`; every other endpoint answers 404 from then on and 410 `gone` once the objects are purged after the 7 day hold (spec 019); repeated on a deleted repository, 202 with the original times |
| POST | `/v1/repos/{id}/undelete` | | 200 with the representation within the hold; 410 `gone` after the purge (spec 019) |

`size_bytes` is the figure spec 004 defines on the index object: the
bytes of the packs the log lists plus the pack bytes of the entries
since the last compaction, so a compaction lowers it and it is what
the log holds for the repository; `head` is the object id of the default branch, empty when the branch does
not exist; `updated_at` is the time of the last create or rename of the
metadata, not the last push (spec 009 adds `pushed_at`, read from the
index object's `pushed_at` of spec 004).

Clone URLs are `<ORIGO_PUBLIC_URL>/<owner>/<slug>.git`; the id form
`<ORIGO_PUBLIC_URL>/r/<id>.git` always works and is what a consumer
should store. In the tables below `{repo}` stands for either
`r/{id}.git` or `{owner}/{slug}.git`.

### Smart HTTP

| Method | Path | Behavior |
|---|---|---|
| GET | `/{repo}/info/refs` | `?service=git-upload-pack` or `git-receive-pack`; any other value 400 `invalid_request`; protocol v2 advertised when the client sends `Git-Protocol: version=2`, v0 otherwise |
| POST | `/{repo}/git-upload-pack` | a fetch or clone; `Content-Encoding: gzip` accepted |
| POST | `/{repo}/git-receive-pack` | a push; `Content-Encoding: gzip` accepted; the body is spooled to disk before git runs |

Capabilities a consumer may rely on:

| Capability | Meaning |
|---|---|
| `allow-tip-sha1-in-want`, `allow-reachable-sha1-in-want` | fetch of any reachable commit by hash, which is how a build fetches a deploy's commit |
| `filter` | partial clone (`blob:none`, `tree:0`) |
| `shallow`, `deepen-since`, `deepen-not` | shallow clones and deepening |
| `atomic` | a push with several reference updates lands entirely or not at all; every push through Origo is atomic whether or not the client asks, because a push is one log entry |
| `push-options` | options are recorded in the entry; `origo.event=off` suppresses the push event for that push (spec 008) |
| `report-status-v2` | per-reference results |

A push is acknowledged only when durable (spec 001, invariant 1). A push
that races another on the same reference gets git's rejection with
`non_fast_forward` in the sideband and can be retried after a fetch. A
push to `HEAD` is refused, and so is an update git cannot store in every
copy: the deletion of the default branch, a branch set to an object that
is not a commit, and a name beside one that shares it as a directory
(`refs/heads/topic` and `refs/heads/topic/x`). The sideband then reads
`origo: <reference> <reason>` and nothing of the push is recorded. There is no lock a consumer can take; a
consumer that needs a single writer serializes on its own side.

### Read operations

All under `/v1/repos/{id}` with action `read` and defined in spec 009:
`refs`, `commits`, `commits/{sha}`, `compare/{base}...{head}`,
`tree/{sha}`, `blob/{sha}`, and `archive/{sha}.tar.gz`.

### Push events

When `ORIGO_EVENTS_URL` is set, every acknowledged push sends one signed
`POST` (spec 008 owns delivery, signing, retries, and the `kind` values):

```json
{"id": "<event uuid>", "kind": "push", "repo": "<uuid>", "seq": 1044, "owner": "…", "slug": "…",
 "pusher": {"sub": "…"},
 "updates": [{"ref": "refs/heads/main", "before": "<sha>", "after": "<sha>", "forced": false}],
 "at": "2026-09-06T10:00:00Z"}
```

Delivery is at least once, so a consumer keys on `id`, which spec 008
derives from `repo` and `seq` so a redelivery carries the same id. Spec
008 defines two optional fields: `kind_detail` on a push that changes
no branch or tag, and `operation` on a push made by a server-side
operation (spec 020).

### Acting for a person, and tokens

A consumer that commits or pushes for a person presents the token that
person's issuer minted for Origo on their behalf, so the entry and the
event carry the person as the subject; a token that carries an `act`
claim is refused (spec 007). A consumer that lets a build fetch mints a
repository-bound token through `POST /v1/repos/{id}/tokens` (spec 007).

### Errors

The envelope is `latere.ai/x/pkg/httpjson`:
`{"error": {"code": "<code>", "message": "<one user sentence>", "details": {…}}}`.
`code` is stable, `message` is the one sentence fixed here for the code
and never built from the underlying error, `details` is an object of the
developer fields named below, present only when there is one. Git
protocol errors use the sideband as `<code>: <message>`. Codes other
specs add: `authorizer_unavailable` (007), `blob_too_large` (009),
`operation_timeout` (009), `lfs_object_mismatch`, `lfs_object_not_stored`,
`lfs_locks_unsupported` (010), `repository_unavailable` (015), `gone`,
`repo_frozen`, `repo_importing`, `repo_not_empty`, `import_not_found`
(019), `merge_conflict`, `invalid_change` (020), `directory_unsupported`
(026).

| Code | Status | Message | Details |
|---|---|---|---|
| `invalid_request` | 400 | The request is malformed. | `reason`: the validation failure in the developer register; `field` when one field is at fault |
| `unauthenticated` | 401 | A bearer token is required. | `reason`: `missing`, `malformed`, `size`, `signature`, `issuer`, `issuer_unavailable`, `audience`, `expired`, `nbf`, `iat`, `subject`, `delegation`, `unknown_key`; spec 007 says which check produces each |
| `forbidden` | 403 | You do not have permission to do this. | `action`, `subject`, `reason` from the authorizer |
| `repo_not_found` | 404 | Repository not found. | `id`, or `owner` and `slug` |
| `ref_not_found` | 404 | The reference or object does not exist in this repository. | `ref` |
| `repo_exists` | 409 | A repository with this id or name already exists. | `field`: `id` or `name`; `id`, `owner`, `slug` |
| `non_fast_forward` | sideband; 409 on the JSON API | The reference moved since you fetched. Fetch, then push again. | `ref`, `expected`, `actual` |
| `over_quota` | 413 | The request exceeds this repository's storage limit. | `limit`: `repository`, `push`, or `refs`; `bytes`; `max` |
| `rate_limited` | 429 with `Retry-After` | Too many requests. Wait and try again. | `limit`, `retry_after` |
| `storage_unavailable` | 503 | The repository is temporarily unavailable. Nothing was lost. Try again in a few minutes. | `op`, `key`, `error` |

Every response, success or error, carries `Origo-Contract`.

| Header | Meaning |
|---|---|
| `Origo-Contract` | the contract version, `1`; on every response of the public listener |
| `Retry-After` | on a refusal that names a time to wait, in whole seconds and at least 1: a 429 `rate_limited` from the limits of spec 012, and a 503 `storage_unavailable` a storage breaker of spec 015 refused, whose value is the remaining open interval of the breaker that refused. It is on every such refusal, on the git routes and on the JSON API alike |

Headers other specs add, listed here so a consumer reads them from the
contract; each is defined by the spec named:

| Spec | Header | Meaning |
|---|---|---|
| this spec | `Origo-Contract` | the contract version, above |
| 005 | `Origo-Prefer` | on every response that names a repository: the nodes that hold it warm, highest score first; a hint for routing, never a redirect; absent on a 401 or 403 for a name that did not resolve, so a refused caller learns nothing about where a repository lives |
| 015 | `Origo-Stale` | on a response served from the local copy without a currency check while the bucket is unreachable: the whole seconds since the last check that answered; absent on every consistent response, so a consumer that must not read stale refuses the response by this header |
| 012 | `RateLimit-Limit` | the requests the effective subject of this response may send this node in a minute, on every response of the rate-limited surface; the `RateLimit-Limit` field of the IETF draft [RateLimit header fields for HTTP](https://datatracker.ietf.org/doc/draft-ietf-httpapi-ratelimit-headers/); absent when the operator turned the limit off |
| 012 | `RateLimit-Remaining` | the requests that subject has left on this node, rounded down, beside every `RateLimit-Limit`; the `RateLimit-Remaining` field of the same draft; absent wherever that one is |

The read API's `Origo-Commit` and `Origo-Truncated` are spec 009's; the
event delivery headers are spec 008's.

### Compatibility

Additive changes (a new endpoint, field, capability, header, or code)
keep the number. A removal or a semantic change bumps it, and the
previous number stays served for twelve months, selected by a request
header `Origo-Contract: <n>` from the next major version on (spec 017).

## Acceptance criteria

The first three criteria are deferred: each names the spec that owns
the test, and this spec reaches `complete` when that spec's test passes.
The dispatch rule of `specs/README.md` (every dependency at `testing`
or later) is what lets the specs that build on this one start before
then.

- The conformance suite (spec 021) exercises every row of every table
  above against a live node and against the stub, and both pass
  (`test/conformance`, `TestContract`; owned by spec 021).
- A consumer's integration tests written against the stub pass unchanged
  against a live node (spec 013 builds the stub, spec 021 owns the
  test: `test/conformance`, `TestSameAnswersOnStubAndStack`).
- Every code in the table above and in the tables of specs 007, 009,
  010, 015, 019, 020, and 026 has exactly one `message`, asserted by a test over
  `internal/contract` that lists the codes and their sentences and by the
  conformance suite comparing responses to it (`internal/contract`,
  `TestEveryCodeHasOneSentence`; owned by spec 021, whose code table
  section defines it).
- A repository created with an id, renamed, deleted, and undeleted goes
  through every status of the lifecycle table, the old URL answers 404
  after the rename, and a duplicate id or a taken name answers 409
  (`internal/api`, `TestRepositoryLifecycle`).
- Clone, fetch, push, partial clone with `blob:none`, shallow clone with
  deepening, fetch by reachable hash, an atomic multi-reference push, and
  push options work over both URL forms with the real git
  (`internal/httpgit`, `TestCloneFetchPushOverSmartHTTP`).
- A push over a moved reference is refused with `non_fast_forward` in the
  sideband and a concurrent push to another branch lands
  (`internal/httpgit`, `TestStalePushIsRefusedAndConcurrentBranchesLand`,
  `TestReferenceMovedBetweenAdvertisementAndPush`).

## Outcome

Phase 1 shipped, on 2026-09-06, the part of the contract one node can
serve without identity. Served: both URL forms of smart HTTP with every
capability in the table, verified with the real git client; a push
acknowledged only after its entry and index object are durable; the
lifecycle table; the envelope with the codes named here; the
`Origo-Contract: 1` header on every response.

Phase 2 (spec 007, 2026-09-08) added OIDC identity, the authorizer,
`POST /v1/repos/{id}/tokens`, and `GET
/.well-known/jwks.json`, and fixed the two defects the Current state
records: every response of the public listener carries
`Origo-Contract`, `/readyz` and `/version` included, and
`unauthenticated` carries `details.reason` (`cmd/origod`,
`TestEveryRouteRequiresAToken`). The read operations of spec 009 and
the push events of spec 008 are served; not yet: the conformance suite of
spec 021, which is what the first two acceptance criteria require.

Divergences recorded against the first draft, all kept:

- `owner` and `slug` are restricted to the grammar above and `r` and
  `v1` are reserved.
- `updated_at` is the metadata's update time, not the last push: the
  phase 1 index objects carry no timestamp. Spec 004 gives the index
  object `pushed_at` and spec 009 serves it.
- The name is stored beside the log as `origo/names/<owner>/<slug>`,
  created by create-if-absent, so a taken name is refused by the store.
- `invalid_request` was added for a malformed body, id, label, branch
  name, or service parameter.
- `POST /v1/repos/{id}/undelete` after the purge answered 404
  `repo_not_found` in phase 1, because the purge removed `meta`. Spec
  019 built the tombstone the purge leaves, and the route answers 410
  `gone` now, as the lifecycle table says.

Divergences fixed by spec 007 on 2026-09-08, ahead of spec 021's
code-table test: the JSON envelopes of `internal/api`,
`internal/httpgit`, and `internal/auth` are rendered from the code
table in `internal/contract` (`contract.Sentence`), so `message` is
the table's sentence for every code and the validation reason, the
`repo_exists` field, and the storage error are `details`; the
unknown-route handler in `cmd/origod` answers 400 `invalid_request`
with `details.reason: "no such route"`.

Divergence fixed by spec 021 on 2026-09-09: the sideband for a refused
commit was `storage_unavailable: the push was not recorded, retry`,
and for a moved reference `non_fast_forward: <ref> moved to <sha>
since you fetched; fetch first`; both are the table's sentences
exactly, `<code>: <sentence>` through `contract.Line`, and the
reference and the hashes are on the handler's `push refused` info
line, never the sideband (`internal/httpgit`,
`TestRejectLinesAreTheTableSentences`). The conformance suite of spec
021 now exercises every row of every table above against the stub
(`test/stubs/origo`, `TestStubConforms`) and the stack (`test/conformance`,
`TestContract`, `TestSameAnswersOnStubAndStack`, in spec 013's `e2e`
job), and the code table holds every status beside every sentence
(`internal/contract`, `TestEveryCodeHasOneSentence`).

Stack proof for the first three criteria: the `e2e` job of the
dispatched run 34358421294 of `verify.yml` on main, at commit
`e9e516e`, ran `TestContract` and `TestSameAnswersOnStubAndStack`
against the kind stack and passed in 65 s, with every other job of the
run green. Every row of every table above is answered there, because
`TestContract` fails on a failed case, on anything skipped while a
`Fault` is wired, and on a non-empty `Report.Unverified`; the step ran
without `-v`, so the evidence is the package's `ok` and those
assertions rather than a named case. Spec 021's Outcome records the
same run.

Spec 021's live run has now run, which is what this spec waited on.
The `conformance against the live installation` job of the v0.1.3
release run 34546335576, on 2026-09-11 against the hosted installation,
reports `contract_test.go:133: live run against ***: 51 passed` and
`--- PASS: TestContract (173.69s)`. Every 003 case a live target can
carry is in those 51. One of this spec's cases is not
among them: `TestContract/003/storage_unavailable` sits in
`GroupStorage`, which needs a `Fault` on the target, and a live target
has none by definition, so every live run skips it and reports it by
name. That case closes on the stack and has: the `cluster e2e tier`
job of the tag run 34461461220 of `verify.yml` on `v0.1.0` names
`--- PASS: TestContract (67.32s)`, and `TestContract` fails the stack
run on anything skipped while a `Fault` is wired, so the whole run is
proof that the case ran and passed. What the live run adds for this
spec is every other 003 case against a real installation.

The first release ran on 2026-09-10 and did not produce the live run.
The `live` job of the tag run 34461460766 of `v0.1.0` executed and its
`TestContract` skipped, because the repository carries neither
`ORIGO_LIVE_URL` nor `ORIGO_LIVE_TOKEN`. With the URL empty the test
takes its stack branch instead of its live branch, finds nothing at
`ORIGO_TEST_URL`, and skips there: the job's log reads
`contract_test.go:136: nothing answers at ORIGO_TEST_URL
(http://localhost:30080)` then `--- SKIP: TestContract (0.00s)`. The
job never dialed an installation. A skipped test passes, so the job is
green, and this spec does not read that green as the run.

The `install from the release artifacts` job of the same run did run
`TestContract` in live mode, and it passed: `contract_test.go:133: live
run against http://localhost:30180: 51 passed`, with exactly the six
groups skipped. Its target is a kind cluster the job had just built
from the published artifacts, not an installation, so that run closes
spec 018's job row and no criterion here.

Spec 017's Outcome records that limit and records its lifting: the two
secrets were set and the hosted installation answers. The v0.1.3
release run 34546335576 of 2026-09-11 dialed it. Its `live` job, id
103120952813, ran `TestContract` in live mode and passed, skipping
exactly the six groups and naming each: `003/storage_unavailable`,
`007/forbidden`, `007/authorizer_unavailable`, `007/delegation`,
`015/repository_unavailable`, `019/repo_not_empty`, `019/import`, and
`012/over_quota`. `003/storage_unavailable` is this spec's one case a
live target cannot carry, and it closed on the stack as the paragraph
above records. With that the deferred criteria are answered and the
spec is `complete`.

A review on 2026-09-11 found two named tests short of their criteria
and closed the gap: `TestRepositoryLifecycle` checked that the new name
resolved after a rename but never that the old URL answered 404, and
`TestCloneFetchPushOverSmartHTTP` made a shallow clone and never
deepened it, so the fourth and fifth criteria rested on the conformance
suite alone; both tests assert them now. The same review found four
codes in `internal/contract` that the list of codes other specs add did
not name, the three of spec 010 and the one of spec 026, and added
them, so the contract is again the one document that names every code.
