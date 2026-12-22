# Changelog

Every tag has a section here, and the section is the body of the GitHub
release. A tag without one is refused at the pre-push and fails the release
workflow. Write under `Unreleased` as work lands; `lateregate release vX.Y.Z`
turns that into the tag's section, commits, tags and pushes.

A section says what changed for whoever uses the release, not what was
committed: the commit log already holds that.

## Unreleased

## v0.17.4 - 2026-12-22

### Fixed

- **The weekly orphan sweep leaves a repository it cannot read alone.**
  When any read of a repository fails, the sweep keeps every object that
  repository holds, counts it as `skipped` in its report and its log line,
  and looks again the next week. The log line now names the orphans it
  found, which it had printed as an empty value.

- **A push git cannot store is refused whole, before it is recorded.**
  That is the deletion of the default branch, a branch set to a tag or
  another object that is not a commit, and a name beside one that shares
  it as a directory, such as `topic/x` beside `topic`. Git had refused
  these on its own; now the refusal names the reference and the reason,
  and no part of the push lands.

- **A node recovers from a storage outage whoever asks first.** After an
  outage one request at a time tests the bucket. A client that went away
  during that request left the node refusing storage until it restarted;
  the next request now tests the bucket instead.

- **A push event that could not be stored is stored again and delivered.**
  The node that took the push keeps the event and writes it on the retry
  schedule, whatever later pushes of the repository did.

- **`ORIGO_REPAIR_UNHEARD` decides when a node takes over another's
  events.** Every node had read the event journals of every other node on
  each repair, live or not.

- **A branch renamed into a directory of its old name reaches every
  node.** After `topic` was deleted and `topic/x` pushed, a node that held
  `topic` answered `storage_unavailable` for the repository.

- **An import that runs out of time says so and frees the repository.**
  It had read `running` for good and kept every push and every new import
  out. A repository held by such an import is freed the next time its
  import state is read.

- **A freeze or a rename during a verification stays.** `verify` compares
  for up to 30 seconds and had then written back the repository's settings
  as it found them at the start.

- **A slow push over HTTPS holds up nobody else.** The node takes the
  whole push in before it locks the repository, so clones, fetches and
  other pushes go on while one client is still sending.

- **An LFS object of more than 5 GiB is refused before its upload.** The
  bucket takes no larger one, so the upload had failed at its end. The
  answer is a 413 for that object, and the quota of a batch is measured
  over the objects that can be uploaded.

- **A failed read while a node catches up always ends the request.** It
  could leave the request, and every later one for that repository on that
  node, waiting for good.

- **A create or a rename that failed half way can be sent again.** Both
  finish now when the caller goes away, and after a storage failure the
  same request completes the first one. It had answered 409, or left the
  name taken by a repository that did not exist.

- **A purge that stopped half way is finished by the next sweep.** A
  storage failure during it could leave some of the objects in the bucket
  for good and the repository without its 410 `gone`.

- **An LFS object that was verified stays.** A later `verify` with another
  size is still a 422, and now changes nothing in the repository.

- **A clone or a push over SSH finishes when its node is replaced.** A
  node that is told to stop waits up to 60 seconds for the sessions it
  serves, as it does for requests over HTTPS.

- **A repository named `r` or `v1` is reached over SSH by its name.** Both
  are reserved for an owner only, as they were over HTTPS.

- **A slow or unreachable issuer holds up no request whose keys the node
  has.** Once an hour the node reads an issuer's keys again. One request
  waits for that now, and the others are checked with the keys at hand.

## v0.17.3 - 2026-12-12

### Changed

- Built with Go 1.27.5 and `golang.org/x/net` v0.64.0, which fix GO-2026-7037,
  GO-2026-7038, GO-2026-7039, GO-2026-7049, GO-2026-7051, and GO-2026-7052.
  The build image is now pinned to a Go 1.27.5 image. Its pin had stayed on Go
  1.27.1 since September, so the earlier toolchain updates never reached the
  released binary.
- The server now bounds public-key attempts per connection (three keys
  looked up, then the connection ends) and refuses DSA host keys with its
  own message at start-up. The SSH library it builds on stopped doing both
  the old way, so nothing changes for clients or for existing host keys.

## v0.17.2 - 2026-11-15

- **v0.17.0 is published with this release.** The release of v0.17.1 also
  stopped before publishing: its conformance run could not load the images
  into the test cluster on GitHub's new Ubuntu 26.04 runner, so the release
  jobs that use a test cluster now run on Ubuntu 24.04. Nothing else changed;
  the notes for v0.17.0 below apply.

## v0.17.1 - 2026-11-15

- **v0.17.0 is published with this release.** Its own release stopped before
  publishing, because the shared release pipeline wrongly refused the version
  its image reported. Nothing else changed; the notes for v0.17.0 below apply.

## v0.17.0 - 2026-11-15

### Changed

- Built with Go 1.27.4, which fixes GO-2026-6859.

### Added

- **An authorization endpoint behind an ingress can see each caller's
  IP.** Set `ORIGO_TRUSTED_PROXIES` to the ranges of the proxies in front
  of the node, and `request.ip` is the client's address from
  `X-Forwarded-For` rather than the ingress controller's. The header is
  read only from a peer in those ranges, so a client that reaches the
  node directly cannot name another address. Unset, nothing changes.

## v0.16.9 - 2026-11-05

### Fixed

- **A push turned away while Origo is degraded says to retry in at least
  one second.** The last half second of the window read as `Retry-After:
  0`.

- **`origoclient` reads an oversized `Retry-After` as a long wait,** where
  it wrapped to a negative one and retried at once.

## v0.16.8 - 2026-11-05

### Changed

- **A release deploys through the shared image-deploy stage.** The deploy job
  of the release workflow now calls latere-ai/ci's `image-deploy.yml`: it pins
  `origod` by digest in `deploy/prod`, applies the overlay, waits for the
  rollout, and runs the smoke again until the live service serves the tag.
  Nothing changes for an installation that deploys from its own tooling.
- **`tools/smoke/release.sh` skips the landing check unless `LANDING=1`.**
  The check was on unless `LANDING=0`. An installation whose `/` is Origo's
  own landing page now sets `LANDING=1` to check it.
- **The production overlay requests 160 MiB of memory per replica, not
  256 MiB.** A replica uses about 120 MiB at its peak; the 2 GiB limit is
  unchanged. The base is unchanged.

## v0.16.7 - 2026-11-04

### Changed

- **The production autoscaler waits five minutes before it adds a
  replica, not 30 seconds.** Each replica's ten-minute housekeeping runs
  above its CPU request for about a minute, which the shorter window read
  as load, so the installation held a third replica it did not need. Load
  that lasts five minutes still scales.

## v0.16.6 - 2026-11-04

### Changed

- **The production overlay requests 50m CPU per replica, not 250m.** Use
  is a few millicores and bursts run above the request, so the lower figure
  frees the reservation and the autoscaler scales out at a lower average.
  The init container requests 50m instead of 100m. The base is unchanged.
- **Releases are built, signed and published by the shared release stages
  in latere-ai/ci.** The image signatures and the signed `checksums.txt`
  now name those stages, run for this repository, and the checksum
  signature is `checksums.txt.sigstore.json` in place of
  `checksums.txt.cosign.bundle`. `docs/upgrades/README.md` gives the
  commands that check a release, and the ones for releases up to v0.16.5;
  the release workflow runs the checks against every release it
  publishes. `checksums.txt` now covers the bills of materials as well as
  the archives. A release carries one bill of materials per image; the
  module graph's, `sbom-source.spdx.json`, is no longer attached. A tag
  is released only when its commit is on `main` and its verify run
  passed. A fork sets its image namespace with the repository variable
  `RELEASE_IMAGE_NAMESPACE`, an owner path under `ghcr.io`, in place of
  `ORIGO_IMAGE_NAMESPACE`, and an owner whose name has capitals no longer
  has to set one. Images get the release tag only when the release is
  published, so the deploy applies `origod` by its digest.

### Fixed

- **The migration cut-over no longer puts a token in the redirect.**
  `docs/migration.md` told a prior host to put an Origo token in the
  308 target's user info. Current libcurl reports a redirect target to
  git without its user info, so git sent the token on the first request
  at most and a clone through the old URL failed on the next one. The
  redirect now names Origo's URL with no credential, and developers
  authenticate to Origo with their own credential; for developers who
  hold none, the prior host proxies the three paths and presents its
  token in an `Authorization` header.

## v0.16.5 - 2026-10-21

### Added

- With `OTEL_EXPORTER_OTLP_ENDPOINT` set, the server also exports the Go
  runtime's metrics: memory, goroutines, GOGC, GOMAXPROCS and scheduling
  latency, as `go.memory.*`, `go.goroutine.count`, `go.config.gogc`,
  `go.processor.limit` and `go.schedule.duration`, through
  `latere.ai/x/pkg` v0.106.0.

### Fixed

- **Built with Go 1.27.3,** which fixes GO-2026-6809, a flaw in the
  standard library's certificate verification that this code can reach.

## v0.16.4 - 2026-10-17

### Changed

- A repository-bound token never outlives the token that minted it.
  `POST /v1/repos/{id}/tokens` sets the token's expiry to the earlier of
  now plus `ttl` and the expiry of the token the caller presented, and
  answers that moment in `expires_at`. A token that lives fifteen minutes
  mints bound tokens that end within those fifteen minutes, whatever
  `ttl` asks for. A request already streaming when the bound token
  expires, such as the pack of a long push, runs to its end, and the
  next request needs a token that is still valid: read `expires_at` to
  know when to mint again.

### Fixed

- An SSH session's authorizer request carries the subject's issuer and
  sub apart, as an HTTPS request's does, where it carried the rendered
  subject alone. An authorizer that reads `issuer` and `sub`, as the
  hosted platform's does, now decides an SSH clone or push of a private
  repository as it decides the same person's token.

## v0.16.3 - 2026-10-17

### Changed

- Minting a repository-bound token also needs the access the token
  carries: `read` for a read token, and `read` and `write` for a write
  token, beside `admin` on the repository. A caller allowed `admin` and
  not `write` is answered 403 `forbidden` naming `repo.write`. A caller
  whose authorizer lets an administrator read and push sees no change.
- With no authorization endpoint configured, the built-in owner policy
  checks a key's grants before it looks the repository up. A request
  outside the key's grants is refused with the reason `grant` whether the
  repository exists or not, where a missing repository used to answer
  `not_owner`.

## v0.16.2 - 2026-10-16

### Fixed

- Deleting a repository while a push, a server-side operation, or a
  default branch change was in flight could bring the repository back.
  When the delete won the race to the log, the other write was applied
  on top of it and cleared the deletion, so the repository reappeared
  and was never purged. That write is now refused: git push reports
  `repo_not_found`, and the API answers 404.
- A commit made by the commits, merge, cherry-pick, or revert endpoint
  keeps the trailers its message ends with, such as `Signed-off-by:`.
  Origo's `Origo-Subject:` trailer now joins that trailer block instead
  of starting a paragraph of its own, which made git read the message's
  own trailers as body text. A picked commit that already names the
  same subject gets no second `Origo-Subject:` line.

## v0.16.1 - 2026-10-14

### Fixed

- A repository with about 5 000 references or more, such as one branch
  per agent run, no longer starts a compaction after every push and on
  every ten-minute sweep. The index size threshold now leaves out the
  reference map, which a compaction copies forward unchanged and so
  could never bring back under the threshold. Each of those runs
  repacked the repository and wrote another log entry for nothing.
- A compaction request for a repository deleted after the request was
  written is dropped on the next sweep. Before, the compaction node
  tried it every ten minutes for a day, failing each time with
  `repo: deleted` and counting a failed compaction.
- Deleting a repository no longer logs a warning, "catch-up after an
  announcement failed", on every other node that held a copy. Those
  nodes drop their copy as before; the warning reported that as a
  failure.

### Security

- Built with Go 1.27.2 and golang.org/x/net v0.60.0, which fix GO-2026-6611, GO-2026-6612, GO-2026-6613 and GO-2026-6617.

## v0.16.0 - 2026-10-07

### Added

- The conformance suite verifies: `014/verify`, in the source group,
  imports the source, expects `POST /v1/repos/{id}/verify` to answer
  equal and the repository to carry `verified_equal: true` and
  `verified_at`, then pushes one commit to the copy and expects the
  next verify to answer not equal, naming the branch.
- The stub git source holds every git request after a `POST /hold`
  until a `POST /release`, so a test can act while an import from it
  is running.

### Changed

- The conformance suite's source group needs `SourceControl` on
  `Target` beside `Source` and `SourceToken`: the control URL of the
  stub source that serves `Source`, with `SourceCA` when a system root
  does not sign its certificate. `019/import` holds the source there
  while it pushes and imports again, so the `repo_importing` refusal is
  asserted on every run instead of only when the import happened to
  outlast the push. A target that names a source and no control URL
  reports the group skipped.
- `GET /v1/repos` encrypts every `next_cursor` before the caller sees
  it, so a caller reads nothing of the cursor the authorization
  endpoint wrote and cannot make one up. The endpoint receives back
  only a cursor it wrote, exactly as it wrote it, on a request from the
  subject it was written for. Any `cursor` the installation did not
  write, an endpoint's raw cursor included, is 400 `invalid_request`
  with `details.reason: "cursor"`, and the caller starts again from the
  first page. While the nodes roll from the previous release to this
  one, a listing that carries a cursor from an old node to a new one
  gets that 400 once and starts again; a cursor a new node wrote opens
  on an old one, so no listing ends short.
- A change to the contract an authorization endpoint answers: a
  `next_cursor` longer than 512 bytes is no answer, and the caller sees
  503 `authorizer_unavailable`. An endpoint that pages by repository id
  is far inside the bound; one of your own that writes longer cursors
  must shorten them before the nodes move to this release.
- Replacing `ORIGO_TOKEN_KEY` now also ends every repository listing in
  progress, since its cursors are encrypted under a key derived from it.

### Fixed

- The install page was walked over SSH from the `v0.14.0` release
  alone, to a key registered, a clone and a push over SSH, and the push
  read back. Its SSH walkthrough now pushes as well as clones, and
  registers the example key under the subject the HTTPS token carries,
  `<issuer>|<sub>`, so a push over either transport is recorded under
  one subject; before, the key's bare `sub` was a second subject that
  the built-in owner policy would refuse. It prints the fingerprints of
  the host keys it read, so the comparison it asks for can be made.
- The install page inside `deploy-<version>.tar.gz` links the other
  pages and the reference stubs at that release's tag in the
  repository. Its relative links led nowhere in an unpacked archive.
- The host key step removes the private keys it generated, as the
  signing key step does, and both say the Secret is then the only copy
  and how to take one. The page says the throwaway cluster needs the
  host key Secret before its pods start, names the `origod-ssh-keys`
  Secret a real overlay creates, and points at verifying the archive
  before applying it.

## v0.15.0 - 2026-10-07

### Changed

- `GET /v1/repos` reads a `cursor` that begins `v1.` as a directory
  cursor a node encrypted: it decrypts it before the authorization
  endpoint sees it, and answers 400 `invalid_request` with
  `details.reason: "cursor"` when it was not written by this
  installation, for this caller, under this endpoint. Nothing encrypts
  a cursor yet: `next_cursor` is still the endpoint's own, and any other
  `cursor` reaches the endpoint as before. This release prepares the
  next minor release, which encrypts every `next_cursor`, so a listing
  that moves between nodes of the two releases while they roll is not
  cut short. An authorization endpoint of your own whose `next_cursor`
  begins with `v1.` must change it before the nodes move to this
  release. From the next minor release, a `next_cursor` longer than 512
  bytes is no answer, and the caller sees 503 `authorizer_unavailable`.

## v0.14.0 - 2026-10-07

### Changed

- A `PATCH /v1/repos/{id}` that changes the owner or the slug, and a
  transfer, ask the authorization endpoint `repo.rename` instead of
  `repo.admin`. A `PATCH` of the default branch alone still asks
  `repo.admin`, and one that changes both asks both and changes nothing
  unless both are allowed. An endpoint must decide `repo.rename` before
  the nodes move to this release, or every rename and transfer answers
  503; v0.13.0 published the action and `docs/authorizer.md` says how to
  decide it. A personal token granted `repo.admin` alone no longer
  covers a rename or a transfer.

## v0.13.0 - 2026-10-07

### Added

- An action in the authorizer vocabulary, `repo.rename`, published by
  `latere.ai/x/origo/authorizer` beside the six it had. This is a change
  to the contract an authorization endpoint answers. No operation asks
  it in this release: a rename and a transfer still ask `repo.admin`.
  The next minor release asks `repo.rename` instead for a `PATCH` that
  changes the owner or the slug and for a transfer, so an endpoint that
  keeps a registry of repositories can hold a repository's name to the
  registry's writer while the repository's administrators still change
  its default branch, mint its tokens and freeze it. An authorization
  endpoint of your own that answers an unknown action with an error, as
  one built on `latere.ai/x/pkg/authz/server` does, should decide
  `repo.rename` before the nodes move to that release; deciding it as
  it decides `repo.admin` keeps every answer it gives today, and
  `docs/authorizer.md` says how. With no endpoint configured, the owner
  policy decides `repo.rename` as it decides `repo.admin`, and nothing
  changes.

### Changed

- A rename and a transfer ask the authorizer for `repo.rename`, where
  they asked `repo.admin`, so an authorization endpoint can hold a
  repository's name to the writer of its own registry and still let the
  repository's administrators change its default branch, mint its
  tokens and freeze it. A `PATCH` that changes `owner` or `slug` asks
  `repo.rename`, one that changes `default_branch` asks `repo.admin`,
  and one that changes both needs both; one that sends the current
  `owner` and `slug` back beside a new `default_branch` is no rename. An
  endpoint of your own that answers an unknown action with an error must
  decide `repo.rename` before the nodes move to this release, or every
  rename and transfer answers 503 `authorizer_unavailable`; one that
  decides it as `repo.admin` keeps today's behavior. The owner policy
  allows an owner both, so a node with no endpoint changes nothing. A
  personal access token granted `origo:repo.admin` alone no longer
  covers a rename or a transfer; one that should carries
  `origo:repo.rename`.

- `docs/authorizer.md` states that Origo hands an authorizer's
  `next_cursor` to the caller exactly as sent, so an endpoint puts nothing
  in it the caller may not see. Paging by the id of the last repository on
  the page keeps that rule.

- `checksums.txt` now sums every archive a release publishes: the eight
  binary archives, `deploy-<version>.tar.gz`, and
  `fixture-<version>.tar.gz`. Before, it covered the binary archives
  alone, so `sha256sum -c --ignore-missing` passed a downloaded deploy
  archive without checking it. Earlier releases do not list the deploy
  archive, and the check in `docs/upgrades/README.md` now stops on a
  release whose sums leave it out.

- The production overlay delivers push events to platformd's
  `/internal/origo/events`, signed with `ORIGO_EVENTS_SECRET` from the
  `origod-events` Secret, which must exist before a release applies the
  overlay.

- A request on the public listener that no route serves is recorded
  under `route` `unmatched` on `origo_requests_total` and
  `origo_request_duration_seconds` and in the request log line, where it
  was `unknown`. Its root span and the OpenTelemetry request metrics
  (`http.server.request.duration` and the two body size histograms)
  carry no `http.route` for it, and the span is named by the method
  alone, where they carried `unknown` and the span was named, for
  example, `GET unknown`. `unmatched` is the value every service built
  on `latere.ai/x/pkg/otel` gives such a request. A dashboard or an
  alert that selects on `route="unknown"` needs `unmatched`; the shipped
  alerts select on no route. The node builds against `latere.ai/x/pkg`
  v0.87.0, and `docs/operations.md` lists the route names.

### Fixed

- A dependency carried two published vulnerabilities in the telemetry SDK; it is upgraded.

## v0.12.0 - 2026-09-26

### Changed

- Delete asks the authorizer for `repo.delete` and undelete for
  `repo.undelete`, where both asked `repo.admin`, so an authorization
  endpoint can refuse a deletion and still let a repository's
  administrators rename it, freeze it and mint its tokens. The two
  actions are in the vocabulary from the release before this one. An
  endpoint of your own that answers an unknown action with an error must
  decide both before the nodes move to this release, or every delete and
  undelete answers 503 `authorizer_unavailable`; one that decides them as
  `repo.admin` keeps today's behavior. The owner policy allows an owner
  both, so a node with no endpoint changes nothing. A personal access
  token granted `origo:repo.admin` alone no longer covers a delete or an
  undelete; one that should carries `origo:repo.delete` or
  `origo:repo.undelete`.
- With no authorization endpoint configured, the owner policy narrows a
  token minted from a service account's key by the grants it carries, as
  it already narrowed a personal access token: an operation the grants do
  not cover is refused 403 `forbidden` with reason `grant`. Until now
  such a token was decided on its holder's full access. An endpoint of
  your own receives `token_use` and the grants as before and decides for
  itself. The node builds against `latere.ai/x/pkg` v0.86.0.
- Every signal of a request on the public listener names the route that
  served it. The OpenTelemetry request metrics
  (`http.server.request.duration` and the two body size histograms) and
  the root span carried `http.route` `/` for every git, LFS, and API
  request; they now carry the route, and the root span is named by the
  method and the route. `origo_requests_total` and
  `origo_request_duration_seconds` take the same names: a git operation
  in the `/{owner}/{slug}` form, one `/{owner}/{slug}/{service...}`
  series until now, is
  `/{owner}/{slug}/info/refs?service=git-upload-pack`,
  `/{owner}/{slug}/git-upload-pack`,
  `/{owner}/{slug}/info/refs?service=git-receive-pack`, or
  `/{owner}/{slug}/git-receive-pack`; an `info/refs` request in the
  `/r/{id}` form carries its service the same way; and a request no
  route serves is `unknown`, where it was `/`. A dashboard or an alert
  that selects on the old `route` values needs the new ones, which
  `docs/operations.md` lists.
- The origod container in `deploy/base` and in the kind example sleeps
  5 seconds in a preStop hook before the kubelet sends SIGTERM, so a pod
  that is stopping keeps serving while the ingress controller removes
  its address, rather than answering from a closing listener. The hook
  is the kubelet's sleep action, which needs no shell in the image and
  Kubernetes 1.30 or newer, so the documented minimum rises from 1.29 to
  1.30. `terminationGracePeriodSeconds` stays 90,
  which covers the sleep, the 3 second drain delay, and the 60 second
  grace period for requests in flight.

### Fixed

- The conformance suite's cleanup reads each repository it deleted back
  until it answers 404, waiting out a deny still in the node's decision
  cache. A run whose cases denied a repository's reads no longer leaves
  that repository answering 403 for a few seconds after the run.

## v0.11.0 - 2026-09-26

### Added

- Two actions in the authorizer vocabulary, `repo.delete` and
  `repo.undelete`, published by `latere.ai/x/origo/authorizer` beside the
  four it had. No operation asks them in this release: delete and
  undelete still ask `repo.admin`. The next minor release asks them
  instead, so an endpoint can refuse a deletion without refusing the
  rest of a repository's administration. An authorization endpoint of
  your own that answers an unknown action with an error, as one built on
  `latere.ai/x/pkg/authz/server` does, should decide both before the
  nodes move to that release; `docs/authorizer.md` says how. With no
  endpoint configured, the owner policy already allows an owner every
  action on its repository, and nothing changes.

### Changed

- The local stack, the kind example and CI run MinIO
  `RELEASE.2026-09-25T12-30-31Z` from `ghcr.io/latere-ai/minio`, which adds
  the maintained fork's security fixes (OIDC and LDAP STS, replication
  metadata, S3 Select, unsigned-trailer and presigned payload checks,
  SSE-C and admin authorization). The S3 behavior Origo relies on,
  conditional create and conditional reads, is unchanged.

## v0.10.1 - 2026-09-24

### Changed

- The local stack, the kind example and CI run MinIO and `mc` from
  `ghcr.io/latere-ai/minio` and `ghcr.io/latere-ai/mc`, the images of the
  maintained forks of the MinIO server and client, pinned by tag and
  digest. MinIO's own community images no longer answer anonymous pulls,
  so an install that follows `deploy/examples/kind` with an earlier
  release's manifests stops at MinIO in `ImagePullBackOff`.
- The documentation is split by reader. `docs/api.md` is now written for
  a client author: authentication, naming a repository, every route with
  the permission it needs, the errors and headers a client branches on,
  the limits, and the push event payloads with how to verify one.
  `docs/authorizer.md` is the whole contract of the authorization and
  SSH key endpoints. The reference generated from the design specs moves
  to `docs/internals/contract.md`, beside new pages on the architecture,
  the test tiers, and the release process. A key endpoint now documents
  that its `subject` is used verbatim and should be the
  `<issuer>|<sub>` form an HTTPS request carries, which the owner policy
  requires for a repository created over HTTPS.

### Fixed

- The release smoke waits for the served version to reach the tag, up
  to `VERSION_WAIT` seconds (90 by default), instead of judging the
  first answer. `kubectl rollout status` returns before the ingress
  stops answering from the previous pod, and the v0.10.0 release
  failed its smoke on `served v0.9.0` a second after a rollout that
  had completed.

## v0.10.0 - 2026-09-22

### Changed

- The Go module is `latere.ai/x/origo`, the path the other Latere cores
  and `latere.ai/x/pkg` already use, served by the same import redirect
  to this repository. A program that imports `authorizer` or
  `internal/...` by the old `github.com/latere-ai/origo` path changes
  the import string and nothing else; the binaries, the images, the
  routes and the configuration are unchanged.
- The operation summaries of `api/openapi.yaml` are one short action
  each, so a page that lists them by summary reads as a table of
  contents rather than a column of sentences.

## v0.9.0 - 2026-09-20

### Added

- Origo publishes its HTTP surface as an OpenAPI 3.1 document. It is
  `api/openapi.yaml` in the repository, and every installation serves the
  same bytes at `GET /openapi.yaml`, with no token, beside `GET /version`
  and the key set. Every route is one operation with a stable
  `operationId`, the group it belongs to as a tag, the bearer scheme
  where a token is required, and one declared response per error code, so
  a client generator, a request collection or a linter reads the surface
  without parsing the reference page. The document is generated from the
  design specs in the same run as `docs/api.md`, so the two cannot
  disagree, and it names no server and no release: what a client pins is
  the contract version it carries.

## v0.8.0 - 2026-09-20

### Added

- Latere's own installation answers the repository API at
  `https://api.latere.ai/v1/repos` as well as at `code.latere.ai`. It is
  the same API, byte for byte, reached under the platform's origin;
  clone, LFS and SSH URLs still name `code.latere.ai`, whichever host a
  JSON request arrived on. Nothing changes for a self-hosted node, whose
  own address is `ORIGO_PUBLIC_URL` as before.

### Changed

- A node can accept more than one audience. `ORIGO_OIDC_AUDIENCE` reads a
  comma separated list, and a token is admitted when its `aud` names any
  entry, so one installation verifies at its own name and at every
  address it is published under. The first entry is the primary: it is
  what the repository-bound tokens the node mints carry, so those tokens
  are unchanged and are still accepted by the node that minted them. A
  single value means exactly what it meant before, unset is still
  `origo`, and an empty or repeated entry fails the start-up, so a
  trailing comma is found at the restart rather than at the first 401.

## v0.7.0 - 2026-09-17

### Added

- A personal access token can be narrower than the person who holds it.
  You choose what a key may do when you create it, the key's token
  carries that choice, and the node holds every request to it. A key
  that grants a read on one repository clones that repository and
  nothing else: a push to it is refused, another repository is refused,
  and so is the list of your repositories, which the key would have to
  grant on its own.

  A refusal says which kind it is. Over HTTPS it is the 403 you already
  get for an action you may not take, with `grant` as the reason, so the
  error tells you the credential is too narrow rather than leaving you
  to guess that your access was removed. Over SSH the node's log names
  it; the line git prints is unchanged.

  A node running without an authorizer holds the same line, so the
  built-in owner policy is not a way around a key's limits. A key that
  grants nothing reaches nothing, an absent list included. Every other
  credential is unaffected: a session token, an operator's bearer and a
  repository-bound token carry no such list and are read exactly as they
  were.

### Changed

- The node reads an issuer's signing keys once at start-up where it read
  them twice. Nothing you set changes and no refusal changes; an issuer
  that does not answer is still named in the log at start-up, still
  retried on the ladder it always was, and a token of it is still
  refused `issuer_unavailable`.

- A release is cut only from a green build. The release command reads CI
  before it runs the quality bar and refuses while the repository is red,
  so a version whose build failed, or whose tag published no notes, does
  not reach you as a release. Nothing about running the node changes.

## v0.6.0 - 2026-09-17

### Changed

- Token verification is now the shared library's. The node builds against
  `latere.ai/x/pkg` v0.74.0, whose verifier runs on the node's own clock,
  checks that an issuer's discovery document names the issuer it was
  fetched from, and tells an issuer it cannot reach apart from a token
  that is wrong. Those were the three rules that kept a second verifier in
  the node, and the node's copy is gone.

  Nothing you set changes and nothing you read changes. Every refusal
  reason is the word it was: `issuer_unavailable` still means the node
  cannot reach that issuer, and still covers a discovery document served
  under one address that names another. A token accepted by v0.5.1 is
  accepted here, and one refused is refused for the same reason.

  Two differences are worth knowing if you watch an issuer closely. A
  token is now refused from just past its `exp` plus the 60 seconds of
  skew rather than at that instant, so it is read for one moment longer.
  And when a token names a signing key the node has not seen, the node
  refetches that issuer's key set at most once every fifteen seconds
  rather than once a minute: a key you rotate in is picked up sooner, at
  the cost of a few more requests to your issuer. An issuer that is down
  is asked no more often than before, on the same one second doubling to
  a minute, and its tokens are still refused with `issuer_unavailable`
  until one fetch succeeds.

## v0.5.1 - 2026-09-17

### Changed

- Nothing about how a token is verified, again, and one reason fewer
  stands in the way. The node builds against `latere.ai/x/pkg` v0.73.0,
  where the shared verifier now picks the key a token's `kid` names and
  refuses a `kid` that names none, which is the rule v0.72.0 was missing
  and the one spec 007 has always read tokens under. Three rules of spec
  007 still have no home in the shared package: the clock it checks
  `exp`, `nbf` and `iat` against cannot be supplied, its discovery does
  not check that a document naming an issuer was served by that issuer,
  and an issuer it cannot reach is not told apart from other failures.
  Verification stays in the node until those arrive. No refusal reason
  changed, no setting changed, and a token accepted by v0.5.0 is accepted
  here.

### Fixed

- The conformance suite's `019/gc` case no longer fails an installation
  that runs more than one node. It asserted that a `gc` leaves exactly one
  pack, a count Origo never promised: compaction repacks geometrically, and
  the roll-up leaves a lone pack alone, so a node that materialized part of
  the history as a pack and served the rest of the pushes itself answers
  two. Three-replica installations failed the live run on that figure while
  the compaction itself was correct. The case now asserts what compaction
  promises, that the three entries fold into one compact entry with
  `size_bytes` set and at least one pack, which is stronger on the fold and
  silent on the count. Nothing on the node changed.

## v0.5.0 - 2026-09-17

### Added

- Origo publishes its action vocabulary, so whoever writes the endpoint
  `ORIGO_AUTHORIZER_URL` points at can import it instead of copying the
  strings out of the documentation. `github.com/latere-ai/origo/authorizer`
  carries the four actions of contract 2, the resource kind `Repository`,
  and the table itself as `latere.ai/x/pkg/authz`'s `Vocabulary`, with
  `Actions`, `Kind` and `Known` reading that same value and `PageActions`
  naming `repo.list`, whose answer is a directory page rather than a
  decision. Hand `Vocabulary()` to `authz/server` and an endpoint answers
  400 for an action Origo does not send; hand it to `authz/conformance`
  and the suite covers every row. The strings are declared there and
  nowhere else in what ships: `internal/contract` and `internal/auth`
  read them, and a test walks the source to keep a second copy from
  appearing.

### Changed

- Nothing on the authorizer wire. The envelope, the four action names,
  the resource kind, the answer shapes and the five rules of spec 028 are
  unchanged, and an endpoint written against v0.4.3 keeps serving. One
  thing changes inside the node: its client now carries the vocabulary,
  so an action Origo never declared is refused before the call instead of
  spending a round trip at the endpoint to be told no.

- The authorization endpoint section of `docs/api.md` describes contract
  2. It had been left at contract 1 since v0.4.1 shipped the new
  envelope: it showed an `actor` field, a `repo` object, the bare `read`,
  `write` and `admin`, and the three figures at the top level of the
  answer rather than under `limits`. The page an endpoint is written
  against now matches the node that calls it.

- Nothing about how a token is verified. The node builds against
  `latere.ai/x/pkg` v0.72.0, which brings the shared verifier the options
  spec 028 said Origo's own verifier was kept for, but not the one rule
  they are needed under: a token's `kid` must name a key of the issuer's
  set and an issuer's `exp` carries 60 seconds of skew, and the shared
  package offers one path with each, never both. Verification stays in
  the node, and every reason of spec 007's table reads as it did.

## v0.4.3 - 2026-09-16

### Fixed

- `origo repos` explains its refusal again. A repository-bound token is
  refused the directory on its scope, and since v0.4.0 the answer was a bare
  `forbidden`: contract 2 renamed the action to `repo.list` and the client
  still matched `list`, so the line naming `-repo` and a token from the
  issuer was dropped. The four action names now live in `internal/contract`,
  the one package the node and the client share, so the two cannot drift
  apart again.

## v0.4.2 - 2026-09-16

### Changed

- The deployments name the audience they verify. `ORIGO_OIDC_AUDIENCE` is
  `origo` on the node and on its check in `deploy/base/deployment.yaml`,
  and on the node of the kind example, rather than left to the binary's
  default. An installation whose issuer mints another name for Origo
  changes it in one place, and a change to the default can no longer move
  a deployment without a line of the diff saying so. The identity gate's
  `audience` waiver is retired with it.

### Fixed

- The stub image no longer carries GO-2026-6348, a heap-exhaustion
  vulnerability in `google.golang.org/grpc` reachable from the Origo stub:
  grpc moves from v1.82.1 to v1.83.1.

## v0.4.1 - 2026-09-15

### Changed

- v0.4.1 is the published build of the contract-2 release: v0.4.0's release
  run stood the conformance stack up and then failed in the conformance
  tests themselves, six create-then-clone cases reading `Connection reset by
  peer` from the node, and it published nothing, so v0.4.1 carries exactly
  v0.4.0's node changes. The release's conformance job now dumps the stack's
  own logs when a step fails, so an operation a client sees reset is read
  from the server's side rather than the client's.

## v0.4.0 - 2026-09-14

### Added

- A built-in owner policy, so a node is useful with no authorizer service
  behind it. Leave `ORIGO_AUTHORIZER_URL` unset and a subject reaches the
  repositories it created; `ORIGO_ADMIN_SUBJECTS` lists the subjects that
  reach every repository. A self-hosted node needs no endpoint to run, and
  points `ORIGO_AUTHORIZER_URL` at one only when policy outgrows ownership.

### Changed

- Authorizer contract 2 (spec 028), the envelope Origo shares with its
  sibling open cores Cella and Lux, so one authorizer serves all three.
  The subject is qualified by its issuer (`<issuer>|<sub>`), the token's
  claims are forwarded verbatim, the action is one of `repo.read`,
  `repo.write`, `repo.admin`, `repo.list`, and the resource names the
  repository; the answer is `{allow, reason, ttl, limits}`. Contract 2
  replaces contract 1 in this one release with no compatibility window,
  and the empty `actor` field is gone from the envelope. The client
  protocol contract of spec 003, the one a git client and an API caller
  code against, carried by `Origo-Contract`, is unchanged and stays
  contract 1.
- `ORIGO_OIDC_AUDIENCE` sets the audience a node accepts in a token,
  defaulting to `origo`, so an installation can name itself.
- `ORIGO_AUTHORIZER_URL` is now optional (it was required); when unset the
  owner policy decides. `ORIGO_AUTHORIZER_TOKEN` is read only when the URL
  is set.
- The production overlay points the git plane at platformd, the code
  control plane that now holds the owners, grants, and visibility (spec
  028, identity id-06): `ORIGO_AUTHORIZER_URL` and `ORIGO_SSH_KEYS_URL`
  name the in-cluster Service `platformd-internal`, not `auth-internal`.
  The authorizer URL moves out of the `origod-auth` Secret into a manifest
  patch (`deploy/prod/authorizer.yaml`) beside the SSH keys URL: a URL is
  not a secret, only the bearer is.

## v0.3.0 - 2026-09-13

### Changed

- The production overlay reaches auth's Origo endpoints on the in-cluster
  Service `auth-internal` (auth v0.25.0 serves `/internal/origo/*` there,
  behind no ingress), and the SSH key resolve endpoint takes its own
  bearer, `ORIGO_SSH_KEYS_TOKEN`, distinct from `ORIGO_AUTHORIZER_TOKEN`.
  The operator points `ORIGO_AUTHORIZER_URL` in the `origod-auth` Secret
  at `http://auth-internal.latere.svc.cluster.local/internal/origo/authorize`
  and sets the new key token on both sides; until then the node's calls
  to auth answer 404.

### Removed

- The `act` claim (the family's decision D5). The verifier refuses a
  token that carries one with 401 `unauthenticated`,
  `details.reason: "delegation"`, before the authorizer is asked; the
  minter copies no such claim into a repository-bound token; the entry
  header and the push event's `pusher` name the subject alone; the
  `Origo-Actor:` trailer is gone from server-side operations; and the
  span attribute `origo.actor` and the `actor` log field are gone. A
  service acting for a person presents the token the person's issuer
  minted for Origo. Contract 1's `actor` field stays in the authorizer
  envelope, always empty, until contract 2 drops it (spec 028). An entry
  written before this release still reads: the header parser accepts the
  `actor` key and records nothing from it.
- The conformance case `007/delegation` now asserts the refusal, and the
  stub's `Token` takes the subject alone.

## v0.2.2 - 2026-09-13

### Changed

- The stub issuer of spec 013 is the family's `authkit/issuertest` from
  `latere.ai/x/pkg`, wrapped with Origo's defaults (ES256, audience
  `origo`); `test/stubs/issuer` keeps its name and API for the tests and
  the origo-stubs binary. One stub issuer now serves every repository's
  tests and the conformance suite.

## v0.2.1 - 2026-09-13

- The stub issuer of spec 013 serves `POST /actor-tokens`: a bearer it
  minted buys a token for one audience with the same subject, good for at
  most five minutes, the way auth mints one. A consumer's end-to-end tier
  that acts at Origo with an actor token runs against the stubs unchanged.

- The fetch allow-list accepts exact single-label names, including `localhost`
  and bare service names. Address restrictions still apply; single-label
  wildcards remain invalid.
- Histograms with a fixed label vocabulary expose zero-valued series on the
  first metrics scrape, before a request records an observation.
- A canceled request cannot take a subprocess slot. An anonymous caller's
  request quota remains in force after its idle bucket expires.
- Storage, tracing, rate limits, and subprocess admission use the shared
  library primitives. Storage attempts use the configured timeout while the
  existing total-call deadline and 50 ms retry backoff remain in force; successful downloads keep
  their caller's cancellation without a headers-only timer cutting them short.

- A token that names no subject is refused with reason `subject`. Before,
  it was served as an anonymous caller.
- An issuer whose discovery document names another issuer is treated as
  unreachable, and `origod check` says so.

## v0.2.0 - 2026-09-11

- Your installation can serve a repository to somebody with no account, if
  you turn it on. Set `ORIGO_ANONYMOUS_READ` and your permission service
  decides, one repository at a time, who may be read without signing in.
  Clone, fetch, refs, commits, files and archives are offered. Writes,
  administration, large file downloads, bundles and the repository list are
  not. It is off unless you set it, and with it off every refusal is exactly
  what this release would have answered before.
- An anonymous caller gets its own request budget, shared across everyone
  without an account on that node, so it cannot take from anyone signed in.

## v0.1.3 - 2026-09-11

- A release now carries a second command, `origo`, beside the server. It
  reads and changes a repository on your installation without cloning it,
  from a shell or from an agent: list a tree, read a file, read history,
  compare two commits, and commit, merge, cherry-pick or revert. It prints
  lines, so finding a file in a large repository is one command and one
  `grep` instead of a checkout, and every read also takes `--json`. It runs
  on your own machine, needs four environment variables and no
  configuration file, and changes nothing about the installation. Read
  [the page](docs/cli.md); a release now carries eight archives rather than
  four.
- Beside it, `skills/origo/SKILL.md` is a short document that teaches an
  agent to use that command correctly the first time: how to get a
  credential scoped to one repository, what the defaults give it, and how
  to read a truncated answer. Copy it wherever your agent host keeps
  skills.
- Your installation can now list the repositories a person may see. Until
  now it could only answer about one repository at a time, so anything
  browsing it had to ask you for an identifier before it could show you
  anything. An installation whose permission service does not answer that
  question keeps working exactly as before and says plainly that it has no
  directory, rather than looking broken.
- A repository can be addressed by its owner and name, not only by its
  identifier, so a link written by hand keeps working.
- Every answer now tells a caller how much of its request budget is left,
  not only what the budget is. Tooling that pushes or reads in a loop can
  slow down before it is turned away, instead of discovering the limit by
  being refused, and it works the same behind a load balancer, where each
  of your replicas keeps a budget of its own.
- The advertised budget is now the one that applies to the caller reading
  it. Where your permission service raises the rate for a particular
  client, that client used to be shown the installation default and had no
  way to learn its real allowance; it is now shown its own. Nothing about
  who is allowed what has changed, only what the answer says.

## v0.1.2 - 2026-09-10

- Git over SSH, beside the HTTPS you already have. People clone with
  `git@your-host:owner/slug.git` and carry a key pair instead of a token,
  and what they push is the same durable write: one log entry in your
  bucket, acknowledged only when it is there. It is off until you turn it
  on, so this release changes nothing for an installation that does not
  want it. Turning it on is four environment variables, a host key you
  generate once with `ssh-keygen`, and a decision about how port 22
  reaches your cluster; `docs/install.md` has the step, and it ends in a
  clone over SSH.
- Origo stores no SSH public key. It asks an endpoint you run which
  subject an offered key belongs to, shaped like the authorization
  endpoint you already run and behind its own bearer, so adding, naming,
  listing, and removing keys stays your product's. A file of fingerprints
  served behind a bearer satisfies it; the five rules an endpoint must
  keep are in the install page beside the authorizer's five, and
  `test/stubs/sshkeys` is a working one to read.
- An SSH connection carries `git clone`, `git fetch`, and `git push` and
  nothing else. A shell, a second command, a forwarded port, an agent
  socket, sftp: each is refused before anything opens. The JSON API and
  Git LFS stay HTTPS, and so does a read that must never be behind.
- Replacing a host key is an overlap rather than a flag day: every key
  you configure is announced to clients, so a client that reconnects
  learns the new one by itself and no one sees the warning that a host
  key changed. `docs/operations.md` has the four steps and what to wait
  between them.

## v0.1.1 - 2026-09-10

- The install page now gets you from nothing to a pushed commit on your own
  cluster, not only on the throwaway one: it says how to obtain a token from
  your own OIDC issuer and what claims Origo reads, and it says that your
  authorization endpoint has to know a repository before Origo creates one,
  which is the 403 a first push used to end in with nothing to read. The
  endpoint's five rules are stated in full, and so is the fact that a
  single-tenant installation needs no service behind it: a static list of
  subjects that denies the reserved probe id is a complete implementation.
  Every block that falls back to the example stack now says so beside
  itself.
- The API page carries the authorization endpoint: the request and the
  answer, the action sent per operation, the reserved probe id, the caching
  and the one retry, and the optional figures with when to send each. It is
  what to code against when you write the endpoint.
- Opening an installation in a browser now shows a small page instead of a
  username and password box that nothing could satisfy. It says what Origo
  is, that the address is a git remote rather than a website, how to clone,
  that git wants a bearer token as the password, where the documentation
  is, and which version is running. `curl` gets the same page as plain
  text. There is no web interface beyond it and it needs no token.
- The README is a front door: what Origo is, the problem it solves, how the
  design works, a local quick start, and where the install and API pages
  are. It no longer claims a hosted installation, because there is none.
- `SECURITY.md` says what a release actually carries today: three SPDX
  bills of materials and cosign signatures over the images and the
  checksums, and no build provenance while the repository is private.
- A code of conduct, issue templates, and a pull request template.
- The documentation index is grouped by what the reader is doing: running
  Origo, building against it, or changing it.
- The source tree carries source and nothing else. A compiled binary had
  been committed by mistake, so a clone is now smaller and holds only what
  you can read.

## v0.1.0 - 2026-09-10

- The conformance suite (spec 021): `test/conformance` runs the whole
  contract against any base URL, a live Origo, the contract stub, or a
  consumer's own stub, one subtest per row of every table, and deletes
  what it created. `RateLimit-Limit` is what its rate-limit case reads.
  The code table in `internal/contract` carries every status beside
  every sentence, and a test walks the module so no handler sends a
  code under another status or with a sentence of its own. A push the
  log refuses reaches git as `remote: <code>: <sentence>` with the
  table's sentence and nothing else; the reference and the hashes go to
  the node's log. `ORIGO_TEST_DROP_CAPABILITY`, for the mutation job,
  turns one advertised capability off. The contract stub serves push
  events, the limits, and compaction, so a consumer's tests meet the
  whole contract in-process.

- `origod` starts from typed configuration and refuses to start with one
  message that names every missing variable.
- Three listeners: the public surface on `:8080`, `/livez`, `/readyz`,
  `/version`, and `/metrics` on `:8081`, and the gossip port `:7946/udp`.
  `/readyz` and `/version` are also served publicly for the release smoke.
- `make dev` runs MinIO and the node locally; `make test-integration` runs
  the tiers that need MinIO.
- Container images, Kubernetes manifests under `deploy/`, and the release
  pipeline on a `v*` tag.
- Authentication and delegation (spec 007): a request carries a JWT from
  one of `ORIGO_OIDC_ISSUERS` with audience `origo`, a service token may
  carry `act` to act on behalf of a subject, and every request that names
  a repository is authorized by the consumer's endpoint at
  `ORIGO_AUTHORIZER_URL` before the repository is looked up, with the
  answer cached for its `ttl`. `POST /v1/repos/{id}/tokens` mints a
  repository-bound `read` or `write` token signed with `ORIGO_TOKEN_KEY`,
  and `GET /.well-known/jwks.json` serves the key. `ORIGO_DEV_TOKEN` is
  gone: a node that sets it refuses to start, and `ORIGO_OIDC_ISSUERS`,
  `ORIGO_AUTHORIZER_URL`, `ORIGO_AUTHORIZER_TOKEN`, and `ORIGO_TOKEN_KEY`
  are required. The bootstrap Secret is `origod-auth`. `make dev` is out
  of service until spec 013 ships the stub binary; `make test-integration`
  runs the stub issuer and authorizer in-process.
- The authorizer call is retried once when the authorizer closed a
  kept-alive connection before reading the request (net/http's `server
  closed idle connection`), the same as a refused or reset connection;
  it was answered `authorizer_unavailable` before.
- The read API (spec 009), under `/v1/repos/{id}` with the `read`
  action: `refs`, `commits` with exact cursor paging, `commits/{sha}`
  with its stats and trailers, `compare/{base}...{head}` as a diff cut
  at 1 MiB on a file boundary, `tree/{sha}` in pages, `blob/{sha}` with
  `Range`, and `archive/{sha}.tar.gz` streamed as git produces it. A
  full reference name goes in `?ref=`, `?base=`, or `?head=` with the
  segment `-`. Every response carries `Origo-Commit` and an `ETag` of
  the index sequence, so `If-None-Match` answers 304 without git;
  `Origo-Truncated` marks a cut. A subprocess past 30 seconds is 504
  `operation_timeout`, a blob over 50 MiB asked for whole is 413
  `blob_too_large`. `GET /v1/repos/{id}` gains `pushed_at`.
- Every error response carries the fixed user sentence of its code with
  the developer reason in `details`, and every response of the public
  listener, `/readyz` and `/version` included, carries `Origo-Contract`.
- Git LFS (spec 010): `POST /{repo}/info/lfs/objects/batch` answers
  presigned URLs on the bucket, so object bytes never pass through a
  node. An upload URL pins `Content-Length` and
  `Content-Type: application/octet-stream`, and the upload is complete
  when `POST /{repo}/info/lfs/verify` has checked the stored size; a
  download is served only for a verified object. An upload batch past
  the authorizer's `quota_bytes`, the bytes under `lfs/` counted, is
  refused. `ORIGO_S3_PUBLIC_ENDPOINT` is the bucket endpoint LFS
  clients reach and defaults to `ORIGO_S3_ENDPOINT`. Locking is not
  supported and every path under `info/lfs/locks` says so. These
  endpoints answer in the LFS body shape, not the error envelope.
- Test stubs and the kind overlay (spec 013): `origo-stubs`, one binary
  running the stub issuer, authorizer, event sink, and a TLS git source
  with a 5 000-commit fixture, from flags, packaged as
  `ghcr.io/latere-ai/origo-stubs` by `Dockerfile.stubs`; `test/stubs/origo`,
  the whole contract in-process for a consumer's tests; the stub
  authorizer's outage set over HTTP (`PUT /fail`, `POST /hang`,
  `POST /resume`). `make dev` is back: MinIO, the stubs, a generated
  `ORIGO_TOKEN_KEY`, the node, and a clone line with a minted token.
- Push events (spec 008): with `ORIGO_EVENTS_URL` and
  `ORIGO_EVENTS_SECRET` set, every acknowledged push is one signed
  `POST` to the sink with `Origo-Signature` (HMAC-SHA256 over the
  body), `Origo-Event`, and `Origo-Delivery`, delivered at least once
  with an `id` that is the same however often it is delivered, so a
  consumer deduplicates on it. A push made on behalf of a user carries
  `pusher.sub` and `pusher.actor`; a forced update is marked `forced`;
  `git push -o origo.event=off` sends nothing for that push; a
  `default_branch` change is one event with the single `HEAD` update.
  A sink that fails is retried at 1 s, 10 s, 1 min, 10 min, then
  hourly for 24 hours, after which the event sits under
  `origo/events/dead/` and `origo_events_dead_total` counts it; an
  operator moves the object back under `origo/events/<repo>/` to
  retry it. A node that dies between the push and the delivery is
  covered by every other node's repair sweep (`ORIGO_REPAIR_INTERVAL`,
  `ORIGO_REPAIR_UNHEARD`). The URL without the secret refuses to
  start. `origo_push_duration_seconds{phase}` reports the four phases
  of a push.
- Placement and replication (spec 005): nodes keep a live set by
  heartbeat over the gossip port, every datagram signed with
  `ORIGO_GOSSIP_SECRET`, required whenever `ORIGO_GOSSIP_PEERS` is set;
  a push is announced to every peer so a warm copy elsewhere catches up
  before the next request. Every response that names a repository
  carries `Origo-Prefer`, the nodes that hold it warm by rendezvous
  hashing, highest first, as many as the authorizer's `replicas`. The
  cache is bounded by `ORIGO_CACHE_BYTES`: least recently used copies
  are evicted under pressure, copies used in the last 10 minutes are
  kept, and copies idle for 24 hours go. Materialization fetches
  entries with 4 workers and indexes consecutive packs in one
  `index-pack` run, so 1 000 entries land in about a second instead of
  a minute. `deploy/base` gains the HorizontalPodAutoscaler on CPU
  between 2 and 32 replicas and pod anti-affinity; the bootstrap
  Secret template carries `ORIGO_GOSSIP_SECRET`. A warm copy whose
  bucket was reset is rebuilt from the log instead of answering
  `storage_unavailable`, and a catch-up costs one currency check, not
  two. The currency check's histogram carries `result` (`404`, `200`,
  `error`).
  `deploy/examples/kind` runs MinIO, three nodes, and the stubs in a kind
  cluster with Cilium and metrics-server on fixed host ports, through
  `up.sh` and `down.sh` (`make dev-up`, `make dev-down`); `verify.yml`
  runs the integration, cluster, up-script, mutation, and weekly fuzz
  jobs from one image build. The node's storage and outbound transports
  bound each dial to 10 seconds, so a bucket that drops packets answers
  `storage_unavailable` instead of hanging.
- The write-ahead log (spec 004): entries, immutable index objects
  committed by create-if-absent, the `HEAD` currency check, repository
  metadata, and the sweeper, over an S3 client signed by the standard
  library. Repositories materialize from the log into `ORIGO_DATA_DIR`
  and are rebuilt when corrupt.
- Smart HTTP (spec 003): clone, fetch, and push in both URL forms, with
  partial and shallow clones, protocol v2, atomic pushes, push options,
  and per-reference results. A push is acknowledged only after its entry
  and index object are durable.
- The repository lifecycle under `/v1/repos`: create, read, rename,
  default branch, delete with a 7 day hold, undelete.
- `make test-integration` runs the store suite against MinIO and the
  end-to-end suite: push, wipe the disk, clone; two nodes pushing
  different branches at once; a node killed mid-push.
- Compaction (spec 006): a repository that receives many pushes no
  longer serves fetches from thousands of small packs. One node, the
  first the placement header names, repacks it into a few geometrically
  sized packs, uploads them, and records the result as one log entry, so
  every other node downloads packs instead of repacking. It runs in the
  background after a push that crosses 64 entries, 256 MiB of pack
  bytes in them, or a 512 KiB index object, and never delays a push. A
  push that lands while a repack runs wins and the compaction is
  retried; nothing is ever lost to one. A node that is not the
  repository's compaction node records the need instead, and the node
  that owns it acts within ten minutes. Once the packs hold the
  history, the folded entries and the packs they replaced are deleted
  after `ORIGO_SWEEP_MIN_AGE`, so a repository's storage stays
  proportional to its content rather than to how often it is pushed to.

- Three defects of the write-ahead log (spec 004) are fixed. A pack
  produced by compaction or an import is written on disk as
  `pack-<hash>.pack`, the name git reads; it was written under the log
  key's base name, on disk and invisible to git. A local copy fetches
  every listed pack it is missing whatever it already holds, so a copy
  that lost a pack file is restored on its next open instead of served
  from an incomplete object store. `size_bytes` of a repository is what
  the log holds: a compaction sets it to the bytes of its packs and a
  push adds its own, so the figure falls after a compaction and the
  quota and `stats` count bytes that exist.
- A push no longer hangs on macOS about once in a thousand: the
  hand-off between the node and its pre-receive hook used a FIFO open
  rendezvous that loses its wakeup there. The node now holds both ends
  of the hook's FIFOs, and a node that goes away mid-push ends its hook
  and `git receive-pack` instead of leaving them waiting.
- A node that starts before one of its issuers answers serves that
  issuer's tokens from the first request after the issuer is up: the
  first fetch is retried after a second, doubling to the minute, instead
  of `issuer_unavailable` for a minute after a failed start-up fetch.
- Telemetry (spec 011). `GET /metrics` carries every metric the deck
  defines from the first scrape, at 0 until something records it, so a
  dashboard panel is never empty because a series has not appeared yet;
  no label carries a repository, an owner, a subject, a reference, or a
  path. Setting `OTEL_EXPORTER_OTLP_ENDPOINT` exports traces, metrics,
  and log records over OTLP/HTTP: one trace per request on the public
  listener, a span per phase of a push and per object storage call, and
  the repository, subject, and actor as span attributes. Every request
  also writes one JSON line with its route, method, status, duration,
  repository, subject, actor, bytes each way, and trace id, and never a
  credential. That trace id is the `request_id` an LFS failure quotes,
  in place of the fresh UUID it sent before. The ten alerts are
  `deploy/base/prometheusrule.yaml`, applied beside the base where the
  Prometheus operator is installed.
- Degraded storage (spec 015). Every call to the bucket runs under
  `ORIGO_STORAGE_TIMEOUT` (10 seconds) and one of two breakers, reads
  and writes, that open after five failed calls in a row and stay open
  for 30 seconds before one probe. While the read breaker is open a
  repository the node holds is served from its local copy with an
  `Origo-Stale` header, the whole seconds since its last check that
  answered, for up to `ORIGO_STALE_MAX` (5 minutes); a repository the
  node does not hold, or one past that bound, answers 503
  `storage_unavailable` at once with a `Retry-After`. A push is refused
  before the client uploads a pack, as `remote error:
  storage_unavailable: ...` from `git push`, and a pack already
  uploaded waits up to a minute for the write breaker before it is
  refused in the sideband. A pack or entry the log names that is
  missing or corrupt makes that repository alone answer 503
  `repository_unavailable` naming the key, for the operator to restore.
  `origo_storage_ops_total`, `origo_storage_seconds`,
  `origo_storage_breaker_state`, `origo_stale_responses_total`, and
  `origo_log_integrity_errors_total` record it, and the alerts
  `OrigoBreakerOpen`, `OrigoStaleServing`, and `OrigoLogIntegrity`
  fire. A replica stays ready while its breaker is open. The kind
  overlay runs the slow proxy of `origo-stubs` in front of MinIO, with
  its control endpoint on host port 30085.
- Security and threat model (spec 016). A server-side fetch of another
  host, the import and verify to come, reaches only a host named in
  `ORIGO_EGRESS_ALLOW`, exact or `*.` wildcard, and never a loopback,
  link-local, private, or cluster address (`ORIGO_CLUSTER_CIDRS`): the
  node resolves the host once and dials by IP, through a forward proxy
  on a loopback port that git is pointed at, which terminates the
  source's TLS against the system roots plus `ORIGO_EGRESS_CA_BUNDLE`,
  follows redirects itself so every hop is checked, and refuses
  `CONNECT`. An operator pins a source to one address as
  `host=address`: the host is reached at that address and at no other,
  inside the cluster ranges or outside them, which is how a source that
  runs inside the cluster is named. Every repository now runs with `transfer.fsckObjects` and `core.protectHFS` beside
  `receive.fsckObjects` and `core.protectNTFS`, so a pack carrying a
  broken object or a tree entry that names the git directory is refused
  on every transfer. A reference name that is not UTF-8, or whose
  component ends in a dot, is refused. The gossip port admits UDP from
  the `origod` pods alone (`deploy/base/networkpolicy.yaml`), and
  `SECURITY.md` at the root says how to report a vulnerability.
- Repository administration (spec 019). `/v1/repos/{id}` carries the
  operations a repository needs over years: `transfer` moves it to
  another owner without changing its id, `freeze` and `unfreeze` stop
  and resume pushes, `import` mirrors an existing `https` repository in
  with its whole history as one log entry, `export.bundle` streams the
  whole repository as one `git bundle`, `stats` reports `size_bytes`,
  `lfs_bytes`, `packs`, `entries_since_compaction`, `refs`,
  `pushed_at`, and `compacted_at`, and `gc` compacts now. A rename or a
  transfer changes the clone URL at once and the old URL answers 404,
  never a redirect. A push to a frozen repository is refused at
  `info/refs` before the client uploads anything, and git prints
  `remote error: repo_frozen`, while clones go on. An import needs the
  source host on `ORIGO_EGRESS_ALLOW`, runs with `transfer.fsckObjects`
  and a 30 minute budget, and holds the repository until it finishes;
  a node that dies mid-import frees it after 45 minutes, and one that
  restarts under the same name frees it at start-up. A repository whose
  7 day delete hold has passed now answers 410 `gone` on every
  endpoint: its id stays taken forever and its owner and slug are free
  again. Once a week, on Sunday at 03:00 UTC, one node lists the whole
  bucket prefix and reports `origo_orphan_objects` and
  `origo_storage_bytes`, deleting an object nothing names after seven
  days and an unverified LFS object seven days after its upload. Each
  operation sends an event of its own kind: `renamed`, `transferred`,
  `frozen`, `unfrozen`, `deleted`, `undeleted`, `imported`, and
  `compacted`.
- Limits and abuse controls (spec 012). A node accepts
  `ORIGO_REQUESTS_PER_MINUTE` requests a minute per authenticated
  subject, 600 by default and `0` to turn the limit off, names the
  figure on every response as `RateLimit-Limit`, and answers 429
  `rate_limited` with `Retry-After` past that; it runs at most `ORIGO_MAX_GIT_PROCS` git
  subprocesses at once, 64 by default, a request waiting five seconds
  for a slot before the same 429 and a compaction skipping to its next
  sweep. A repository is held to the authorizer's `quota_bytes`, 50 GiB
  when it names none, measured as what the log holds plus the objects
  under `lfs/`: a push past it is refused in git's own output with
  `over_quota` and nothing is written, and an LFS upload batch past it
  is 413. A single push is at most 2 GiB and its body is no longer
  spooled past that. A repository-bound token's push is now held to the
  quota of the subject that minted it rather than to the default.
- Release and versioning (spec 017). A `v*` tag now builds every release
  artifact in this repository instead of calling the shared pipeline:
  `origod` for `linux` and `darwin` on `amd64` and `arm64` with
  `checksums.txt`, `ghcr.io/latere-ai/origod` and
  `ghcr.io/latere-ai/origo-stubs` as multi-architecture images, a
  `deploy-<version>.tar.gz` of `deploy/base` and `deploy/examples` with
  both images pinned, and a `fixture-<version>.tar.gz` the next release
  reads back to prove it serves what this one wrote. The images and the
  checksums are signed with the release workflow's own identity and no
  key held by Latere, and each image carries an SPDX bill of materials
  and build provenance; the pipeline verifies all of it from a clean
  runner before the run ends. The conformance suite runs against the
  published image in a kind stack between the build and the deploy, and
  against the live installation after it. `docs/upgrades/` states what a
  version number promises, how to upgrade and roll back, and how to
  verify a release.
- The runtime image is `debian:trixie-slim` pinned by digest, whose git
  is 2.47, in place of bookworm-slim and its 2.39.
- A node that meets a log object written by a newer release refuses that
  one repository with 503 `repository_unavailable` naming the object and
  a log line that names the upgrade document, instead of a parse error;
  every other repository goes on serving.
- `GET /version` has one source: the pipeline and `make build` both set
  `internal/version`, and `main.version` is gone.
- The release smoke no longer fails on every run: after `GET /readyz`
  answered 200 it grepped standard input, which is closed in a pipeline.
- `TestPushPhasesAreObserved` (spec 008) takes the push's request
  duration on a channel the server sends on after the handler returns,
  the edge it had none of: git exits on the report status the handler
  writes before its last phase is observed.
- Server-side git operations (spec 020), for tooling that changes many
  repositories without cloning any of them. Four `POST` routes under
  `/v1/repos/{id}`, each authorized as a `write`, take the branch and
  the commit the caller expects to find there and answer the commit
  they made: `commits` writes and deletes files, creating the branch
  from another when asked; `merge` fast-forwards or writes a
  two-parent commit; `cherry-pick` and `revert` apply up to 100
  commits, all in one entry so a partial application never lands. Each
  is one entry, one commit, and one `push` event carrying
  `operation`. A stale `expected_head` is 409 `non_fast_forward`, a
  merge git cannot make is 409 `merge_conflict` with the paths, and a
  change the request got wrong is 400 `invalid_change` with its index
  and reason. `dry_run` computes the result and writes nothing at all.
  A repository accepts 60 operations a minute; past that it is 429
  `rate_limited` with `Retry-After`.
- The authorizer's answer may now carry `requests_per_minute` (spec
  007), the rate that subject alone is bucketed at on the node: a tool
  that drives a fleet of repositories takes a figure of its own without
  raising `ORIGO_REQUESTS_PER_MINUTE` for every caller.
- Migration from another git host (spec 014).
  `POST /v1/repos/{id}/verify` compares a source with Origo's copy and
  answers whether every reference matches, which references differ with
  the hash on each side, and how many objects Origo's copy holds; the
  verdict is `verified_at` and `verified_equal` on `GET /v1/repos/{id}`
  and a `verified` webhook event. `origod` now dispatches subcommands:
  `serve` is the default, and `origod migrate -manifest <file> -report
  <file>` drives a whole manifest of repositories from registration to
  mirrored against `ORIGO_MIGRATE_URL` with the bearer
  `ORIGO_MIGRATE_TOKEN_ENV` names, `ORIGO_MIGRATE_PARALLEL` at once,
  writing one JSON line per repository and resuming from Origo's own
  state on a second run. `docs/migration.md` is the runbook, including
  the cut-over that keeps a prior host's clone URLs working.

- Installing Origo (spec 018). `docs/install.md` takes an operator with
  a cluster and a bucket to a first clone and push: what to prepare,
  the bucket and its credentials, the OIDC issuer and the authorization
  endpoint they run, the overlay, the signing key no manifest can
  carry, the apply, the check, and a table of what each failure means.
  Its commands are run against a bare cluster on every push, so a step
  that drifts from the manifests fails the build.
- `origod check` reaches everything a node depends on and prints one
  line per requirement, exiting non-zero on any failure: the bucket,
  the conditional create the log is linearized by, every issuer's
  discovery document and key set, the authorization endpoint's answer
  to the reserved probe id, a signed `ping` to the event sink, the
  cache directory against `ORIGO_CACHE_BYTES`, and git against the 2.40
  floor. It runs as an init container, so a misconfigured pod never
  reports ready.
- `ORIGO_TOKEN_KEY` has one home: the Secret `origod-token-key`, which
  the install document generates and every workload reads by name.
  `deploy/bootstrap/secrets.example.yaml` no longer offers a field for
  it, because a key pasted into a template is not the operator's own.
- `deploy/base` is provider-neutral: no ingress class, no
  certificate-manager annotation, no hostname, and no controller's own
  settings, each of which an overlay supplies. `deploy/examples`
  carries `digitalocean` and `aws` beside `kind`, and `deploy/prod`
  holds the values that used to sit in the base.
- Two generated reference pages: `docs/configuration.md`, every
  variable with its default, its constraints, and the subsystem that
  reads it, from `internal/config`; and `docs/api.md`, the endpoint,
  header, and code tables a consumer codes against. `make docs` writes
  both and a drift in either fails the same push.
