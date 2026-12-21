// SPDX-FileCopyrightText: 2026 Latere AI
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"latere.ai/x/pkg/health"
	pkgmetrics "latere.ai/x/pkg/metrics"
	"latere.ai/x/pkg/otel"
	"latere.ai/x/pkg/retry"
	"latere.ai/x/pkg/wait"

	openapi "latere.ai/x/origo/api"
	"latere.ai/x/origo/internal/api"
	"latere.ai/x/origo/internal/auth"
	"latere.ai/x/origo/internal/compact"
	"latere.ai/x/origo/internal/config"
	"latere.ai/x/origo/internal/contract"
	"latere.ai/x/origo/internal/events"
	"latere.ai/x/origo/internal/httpgit"
	"latere.ai/x/origo/internal/lfs"
	"latere.ai/x/origo/internal/limits"
	"latere.ai/x/origo/internal/metrics"
	"latere.ai/x/origo/internal/placement"
	"latere.ai/x/origo/internal/repo"
	"latere.ai/x/origo/internal/sshd"
	"latere.ai/x/origo/internal/tracing"
	versionpkg "latere.ai/x/origo/internal/version"
	"latere.ai/x/origo/internal/wal"
)

// Shutdown budgets. The drain delay lets a load balancer see the replica
// unready before the listener closes; the grace period is what in-flight
// requests get after that. A git push can be long, so the grace period is
// generous and the Deployment's termination grace period exceeds the sum.
const (
	defaultDrainDelay = 3 * time.Second
	gracePeriod       = 60 * time.Second
	readyCheckTimeout = 2 * time.Second

	// readHeaderTimeout bounds the wait for request headers. There is no
	// read or write timeout on the public listener: a pack transfer is as
	// long as the client's link makes it, and the per-request git timeout
	// in httpgit bounds the work.
	readHeaderTimeout = 10 * time.Second
	idleTimeout       = 120 * time.Second
)

// dialTimeout bounds one connection attempt of the two outbound
// transports. Without it a bucket or an issuer that drops packets holds
// a request for the operating system's connect timeout, minutes, times
// the client's retries; spec 015's ORIGO_STORAGE_TIMEOUT bounds the
// whole operation once it lands. A variable so a test shortens it.
var dialTimeout = 10 * time.Second

// readyCheck is one named readiness dependency.
type readyCheck struct {
	name string
	fn   func(context.Context) error
}

// node is the process: three listeners, a fourth when SSH is turned on,
// the readiness checks, and the background loops, started together and
// stopped in order.
type node struct {
	cfg    *config.Config
	logger *slog.Logger
	reg    *pkgmetrics.Registry
	// metrics is every series of spec 011, registered once at start-up
	// and handed to the packages that record them.
	metrics *metrics.Set
	log     *wal.Log
	cache   *repo.Cache

	// Placement (spec 005): the live set, the gossip over the socket run
	// opens, and the evictor.
	set     *placement.Set
	gossip  *placement.Gossip
	evictor *placement.Evictor

	// Compaction (spec 006): the trigger after a push and the sweep.
	compact *compact.Manager

	// Limits (spec 012): the per-subject rate limit in front of the
	// application surface, the semaphore every git subprocess of the
	// node takes a slot of, and the repository quota rule.
	limits *limits.Limits

	// exit ends the process at an injected failpoint. os.Exit outside
	// tests: the end-to-end suite kills a node between the entry write
	// and the index commit this way.
	exit func(int)

	verifier *auth.Verifier
	signer   *auth.Signer
	events   *events.Dispatcher
	// egress is the pinned dialer of spec 016 the import and verify of
	// specs 019 and 014 fetch through, built from the three egress
	// variables and never with the loopback seam in a deployment.
	egress *api.Egress
	api    *api.Handler

	// ssh is the third listener of spec 024, built only when
	// ORIGO_SSH_ADDR is set. Nil is SSH off and the node runs exactly as
	// it runs without it.
	ssh *sshd.Server

	// public is the application surface behind the verifier and app the
	// mux inside it, kept so the route names of the telemetry can ask it
	// which pattern serves a request.
	public     http.Handler
	app        *http.ServeMux
	checks     []readyCheck
	background []func(context.Context) error

	// flushTelemetry flushes the exporters at the end of the drain, so
	// the spans and log records of the last requests leave the process.
	// nil in a test that does not bootstrap telemetry.
	flushTelemetry func(context.Context) error
	// inFlightRequests is origo_requests_in_flight: the public
	// listener's middleware counts up and down, the gauge reads it at
	// scrape time.
	inFlightRequests atomic.Int64

	drainDelay time.Duration
	draining   atomic.Bool
	// storageSeen is set by the first readiness listing the bucket
	// answered: an open breaker keeps a replica ready only after that
	// (spec 015), so a replica that never reached the bucket, one
	// started against a wrong endpoint, is never in rotation.
	storageSeen atomic.Bool
	// ping is the readiness listing in flight, shared by every probe
	// that arrives while it runs.
	pingMu sync.Mutex
	ping   *pingCall

	mu           sync.Mutex
	publicAddr   string
	internalAddr string
	gossipAddr   string
	sshAddr      string
	started      chan struct{}
}

// newNode assembles the node from the configuration. Every dependency the
// listeners serve is built here, so the start-up order reads in one place.
// newHandler builds the repository handler. It is a variable so the
// in-process test of spec 014's migrate subcommand can wrap it with the
// AllowLoopback seam of spec 016, which that test serves its source
// under and which no file that is not a test may write. Every
// deployment calls api.New itself.
var newHandler = api.New

func newNode(cfg *config.Config, logger *slog.Logger) (*node, error) {
	n := &node{
		cfg:        cfg,
		logger:     logger,
		reg:        pkgmetrics.NewRegistry(),
		exit:       os.Exit,
		drainDelay: defaultDrainDelay,
		started:    make(chan struct{}),
	}
	n.metrics = metrics.Register(n.reg)
	s3, err := wal.NewS3(wal.S3Options{
		RetryPolicy: retry.Policy{Timeout: cfg.StorageTimeout},
		Endpoint:    cfg.S3Endpoint, Region: cfg.S3Region, Bucket: cfg.S3Bucket,
		Key: cfg.S3Key, Secret: cfg.S3Secret, PathStyle: cfg.S3PathStyle,
		Client: &http.Client{Transport: otel.Transport(storageTransport())},
	})
	if err != nil {
		return nil, err
	}
	// Every call to the bucket runs under ORIGO_STORAGE_TIMEOUT and the
	// two breakers of spec 015, which count one success or failure per
	// call and refuse at once while open.
	store := wal.NewBreakerStore(wal.BreakerOptions{Store: s3, Timeout: cfg.StorageTimeout, Metrics: n.metrics})
	n.log = wal.New(wal.Options{
		Store: store, Prefix: config.Prefix, Metrics: n.metrics, Logger: logger,
		Failpoint: n.failpoint,
		// Every index object this node creates is announced to the
		// peers (spec 005); the gossip is built below, after the cache
		// it needs, and no commit runs before run has bound it.
		OnCommit: func(repo string, seq uint64) { n.gossip.Announce(repo, seq) },
	})
	n.cache, err = repo.New(repo.Options{Dir: cfg.DataDir, Log: n.log, Logger: logger, Metrics: n.metrics, StaleMax: cfg.StaleMax, DropCapability: cfg.DropCapability})
	if err != nil {
		return nil, err
	}
	n.checks = append(n.checks,
		readyCheck{name: "storage", fn: n.storageReady},
		readyCheck{name: "disk", fn: n.diskWritable},
	)
	n.background = append(n.background, n.sweep)

	// Placement (spec 005): the node's own name is always in the live
	// set; the peers, when any, feed it over gossip under the secret;
	// the evictor keeps the cache under ORIGO_CACHE_BYTES.
	n.set = placement.NewSet(cfg.NodeName, nil)
	n.gossip, err = placement.NewGossip(placement.GossipOptions{
		Set: n.set, Secret: []byte(cfg.GossipSecret), Peers: cfg.GossipPeers,
		Holder: placement.CacheHolder{Cache: n.cache}, Logger: logger, Metrics: n.metrics,
	})
	if err != nil {
		return nil, err
	}
	n.evictor, err = placement.NewEvictor(placement.EvictorOptions{Cache: n.cache, Ceiling: cfg.CacheBytes, Logger: logger, Metrics: n.metrics})
	if err != nil {
		return nil, err
	}
	n.background = append(n.background, n.gossip.Run, n.evictor.Run)

	// Limits (spec 012) are built before the packages that enforce
	// them: one semaphore for the handlers and compaction, one bucket
	// table for the listener, one cached lfs/ sum for the quota.
	// A rate of 0 turns the per-subject bucket off; limits.Options reads
	// a negative figure as off and a zero one as the spec's default.
	perMinute := cfg.RequestsPerMinute
	if perMinute == 0 {
		perMinute = -1
	}
	// The same reading for the one bucket every anonymous caller shares
	// (spec 027).
	anonPerMinute := cfg.AnonymousRequestsPerMinute
	if anonPerMinute == 0 {
		anonPerMinute = -1
	}
	n.limits = limits.New(limits.Options{
		MaxGitProcs: cfg.MaxGitProcs, PerMinute: perMinute, Log: n.log, Metrics: n.metrics, Logger: logger,
		AnonymousPerMinute: anonPerMinute,
	})

	// Compaction (spec 006): the primary of a repository is the first
	// name its placement answers, so the manager reads the same live set
	// the header does; every other node writes a request object and this
	// node's sweep picks up the ones it is the primary of.
	n.compact, err = compact.New(compact.Options{
		Cache: n.cache, Placement: n.set, Node: cfg.NodeName, Logger: logger, Metrics: n.metrics,
		Slots: n.limits.Slots(),
	})
	if err != nil {
		return nil, err
	}
	n.background = append(n.background, n.compact.Run)

	// Identity (spec 007): the verifier over the configured issuers and
	// the node's own key, the authorizer client, and the signer of
	// repository-bound tokens. The verifier's loop fetches the issuers'
	// keys at start and keeps them fresh.
	authClient := &http.Client{Transport: outboundTransport()}
	n.verifier, err = auth.NewVerifier(auth.VerifierOptions{
		Issuers: cfg.OIDCIssuers, Audiences: cfg.OIDCAudiences, LocalIssuer: cfg.PublicURL.String(), LocalKey: &cfg.TokenKey.PublicKey,
		Client: authClient, Logger: logger, AnonymousRead: cfg.AnonymousRead,
	})
	if err != nil {
		return nil, err
	}
	// The authorizer is the operator's endpoint when ORIGO_AUTHORIZER_URL
	// is set, and the built-in owner policy over the node's own metadata
	// otherwise (Origo spec 028), so a self-hosted node needs no service.
	var authorizer auth.Authorizer
	if cfg.AuthorizerURL != "" {
		authorizer, err = auth.NewClient(auth.ClientOptions{URL: cfg.AuthorizerURL, Token: cfg.AuthorizerToken, HTTP: authClient, Metrics: n.metrics})
		if err != nil {
			return nil, err
		}
		logger.Info("authorizer configured", "mode", "endpoint", "url", cfg.AuthorizerURL)
	} else {
		authorizer = auth.NewOwnerPolicy(cfg.AdminSubjects, walObjects{log: n.log})
		logger.Info("authorizer configured", "mode", "owner policy", "admin_subjects", len(cfg.AdminSubjects))
	}
	guard := auth.NewGuard(authorizer, logger)
	// The directory cursor key (Origo spec 031), derived from
	// ORIGO_TOKEN_KEY, which every node of the installation holds, so a
	// cursor sealed on one node opens on any other. It is bound to the
	// authorizer this node asks, empty for the owner policy, so a cursor
	// one authorizer wrote never reaches another.
	cursors, err := auth.NewCursors(cfg.TokenKey, cfg.AuthorizerURL)
	if err != nil {
		return nil, err
	}
	guard.SetCursors(cursors)
	// The signer mints with the primary alone (Origo spec 029): a
	// repository-bound token is this node's own, so it carries the one
	// name the node is known by and not every address it answers at.
	n.signer = auth.NewSigner(cfg.TokenKey, cfg.PublicURL.String(), cfg.OIDCAudience, nil)
	n.background = append(n.background, n.verifier.Run)
	if err := n.newEvents(); err != nil {
		return nil, err
	}

	// The application surface: smart HTTP and the repository API behind
	// the verifier, every request authorized before its repository is
	// looked up.
	app := http.NewServeMux()
	git := httpgit.New(httpgit.Options{Cache: n.cache, Logger: logger, Metrics: n.metrics, Guard: guard, Events: n.events, Placement: n.set, Compaction: n.compact, Limits: n.limits})
	git.Register(app)
	n.egress = api.NewEgress(api.EgressOptions{Allow: cfg.EgressAllow, Pinned: cfg.EgressPinned, ClusterCIDRs: cfg.ClusterCIDRs, Roots: cfg.EgressCA})
	// The administration operations of spec 019 need the node's own
	// name for an import lease, the live set the weekly sweep reads, and
	// the compaction manager the gc endpoint drives.
	n.api = newHandler(api.Options{
		Cache: n.cache, Logger: logger, Guard: guard, Signer: n.signer, Events: n.events,
		Placement: n.set, Limits: n.limits, Egress: n.egress,
		Compaction: n.compact, Node: cfg.NodeName, Members: n.set,
	})
	n.api.Register(app)
	n.api.Sweeper().Bind(n.metrics)
	n.background = append(n.background, n.api.Sweeper().Run, n.clearImportLeases)
	// LFS (spec 010): the batch answers presigned URLs signed against
	// the endpoint LFS clients reach, so object bytes never pass through
	// the node.
	presigner, err := lfs.NewPresigner(lfs.PresignerOptions{
		Endpoint: cfg.S3PublicEndpoint, Region: cfg.S3Region, Bucket: cfg.S3Bucket,
		Key: cfg.S3Key, Secret: cfg.S3Secret, PathStyle: cfg.S3PathStyle,
	})
	if err != nil {
		return nil, err
	}
	lfs.New(lfs.Options{Log: n.log, Guard: guard, Presigner: presigner, Logger: logger, Limits: n.limits}).Register(app)
	app.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		contract.Write(w, http.StatusBadRequest, contract.CodeInvalid, map[string]any{"reason": "no such route"})
	})
	// The rate limit of spec 012 sits behind the verifier, so it counts
	// against the effective subject the token named, and in front of
	// every route of the application surface. The verifier reads the
	// caller's address through the trusted proxies (Origo spec 028).
	n.public = n.verifier.MiddlewareBehind(cfg.TrustedProxies, n.limits.Middleware(capture(app)))
	n.app = app
	// SSH (spec 024), when the operator turned it on: a third listener
	// over the same guard, the same cache, and the same git handler, so
	// a push over SSH is the same log entry. The key resolver's calls go
	// out over the transport the authorizer's do.
	if cfg.SSHAddr != "" {
		keys, err := sshd.NewResolver(sshd.ResolverOptions{URL: cfg.SSHKeysURL, Token: cfg.SSHKeysToken, HTTP: authClient, Metrics: n.metrics})
		if err != nil {
			return nil, err
		}
		n.ssh, err = sshd.New(sshd.Options{
			HostKeys: cfg.SSHHostKeys, Keys: keys, Guard: guard, Cache: n.cache,
			Git: git, Limits: n.limits, Metrics: n.metrics, Logger: logger,
		})
		if err != nil {
			return nil, err
		}
	}
	return n, nil
}

// outboundTransport is the transport the calls to the issuers and the
// authorizer go through: pooled connections with a header deadline, and
// no proxy from the environment on a path that carries a bearer.
func outboundTransport() *http.Transport {
	return &http.Transport{
		DialContext:           (&net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConns:          16,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
	}
}

// storageTransport is the transport every request to object storage
// goes through: pooled connections with a header deadline, and no
// proxy from the environment on a path that carries credentials.
func storageTransport() *http.Transport {
	return &http.Transport{
		DialContext:           (&net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConns:          64,
		MaxIdleConnsPerHost:   64,
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
	}
}

// failpoint ends the process when the configured failpoint is reached.
// ORIGO_FAILPOINT is empty in every deployment.
func (n *node) failpoint(name string) error {
	if n.cfg.Failpoint != "" && name == n.cfg.Failpoint {
		n.logger.Error("failpoint reached, exiting", "failpoint", name)
		n.exit(3)
		return fmt.Errorf("failpoint %s", name)
	}
	return nil
}

// clearImportLeases frees the repositories this node was importing when
// it stopped (spec 019), so a restart under the same name does not hold
// them for the whole lease. It runs once at start and then waits, which
// is what makes it a background loop rather than a step of New: an
// unreachable bucket at start-up must not keep the node from serving.
func (n *node) clearImportLeases(ctx context.Context) error {
	if err := n.api.ClearImportLeases(ctx); err != nil && ctx.Err() == nil {
		n.logger.WarnContext(ctx, "import leases not cleared", "error", err)
	}
	<-ctx.Done()
	// Every import this node started is finished before it stops, so a
	// lease it holds is either done or cleared at the next start.
	n.api.Wait()
	return ctx.Err()
}

// sweep runs the sweeper on every repository at the configured interval
// until ctx ends.
func (n *node) sweep(ctx context.Context) error {
	if n.cfg.SweepInterval <= 0 {
		<-ctx.Done()
		return ctx.Err()
	}
	wait.Every(ctx, n.cfg.SweepInterval, func(ctx context.Context) {
		if err := n.log.SweepAll(ctx, n.cfg.SweepMinAge); err != nil && ctx.Err() == nil {
			n.logger.WarnContext(ctx, "sweep", "error", err)
		}
	})
	return ctx.Err()
}

// pingCall is one readiness listing: done closes when it ends and err
// is its verdict.
type pingCall struct {
	done chan struct{}
	err  error
}

// storageReady is the storage check of readiness: one listing under
// the prefix through the breaker store. A read breaker that is open
// (spec 015) is not a reason to leave the rotation once the bucket has
// answered this replica: the node serves warm repositories stale and
// refuses writes with a message that says to retry, and a replica out
// of the endpoint list would show a client neither; the listing that
// the breaker refuses is the one that opened it, so the failure is
// already counted and the alert already fires. A replica whose bucket
// never answered has nothing warm and stays unready until a probe
// succeeds. A listing that fails while the breaker is closed, the
// bucket slow or gone before five calls have failed, makes the replica
// unready as before.
//
// The listing runs detached from the probe's own budget, under the
// storage deadline alone, and every probe that arrives while it runs
// shares it: the breaker counts what the bucket did to the listing,
// never what the probe's 2 second budget did, so the listings of an
// unready replica are what opens its breaker when no request reaches
// it. A probe whose budget ends first reports the wait as its error.
func (n *node) storageReady(ctx context.Context) error {
	n.pingMu.Lock()
	p := n.ping
	if p == nil {
		p = &pingCall{done: make(chan struct{})}
		n.ping = p
		go func() {
			p.err = n.log.Ping(context.WithoutCancel(ctx))
			n.pingMu.Lock()
			n.ping = nil
			n.pingMu.Unlock()
			close(p.done)
		}()
	}
	n.pingMu.Unlock()
	select {
	case <-p.done:
	case <-ctx.Done():
		return n.storageVerdict(fmt.Errorf("listing still running: %w", ctx.Err()))
	}
	if p.err == nil {
		n.storageSeen.Store(true)
	}
	return n.storageVerdict(p.err)
}

// storageVerdict applies the rule above to one listing, reading the
// read breaker's state now rather than the shape of the listing's
// error. A tripped breaker is the one fact readiness needs: whether the
// listing was refused by it, failed as its probe, or was still running
// when the probe's budget ended, the bucket is gone and the replica is
// serving its warm repositories stale. Keying on wal.ErrStorageOpen
// alone answered the first of the three and took the replica out of
// rotation for the other two, which is once every open window for as
// long as the outage lasts.
func (n *node) storageVerdict(err error) error {
	tripped := false
	if bs := n.log.Breakers(); bs != nil {
		tripped = bs.Tripped(wal.ClassRead)
	}
	return storageVerdict(err, tripped, n.storageSeen.Load())
}

// storageVerdict is the rule itself, over the three facts it reads: the
// listing's error, whether the read breaker is tripped, and whether the
// bucket has answered this replica since it started. nil is ready.
func storageVerdict(err error, tripped, seen bool) error {
	if err == nil || (tripped && seen) {
		return nil
	}
	return err
}

// diskWritable proves the data directory accepts a write. A read-only
// mount or a full disk takes the replica out of the endpoint list rather
// than failing every push.
func (n *node) diskWritable(context.Context) error {
	f, err := os.CreateTemp(n.cfg.DataDir, ".readyz-*")
	if err != nil {
		return err
	}
	name := f.Name()
	_ = f.Close()
	return os.Remove(name)
}

// internalHandler serves the probe and telemetry paths, the four every
// Latere service carries (pkg/health). They are on their own listener so
// nothing in front of the public surface can shadow them.
func (n *node) internalHandler() http.Handler {
	return health.Handler(health.Options{
		Ready: n.ready, Timeout: readyCheckTimeout, Metrics: n.metricsHandler(),
		Version: versionpkg.Version, Commit: versionpkg.Commit, BuildTime: versionpkg.Date,
	})
}

// metricsHandler serves the registry in the Prometheus text format.
func (n *node) metricsHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		n.reg.WritePrometheus(w)
	})
}

// publicHandler serves the application surface with six
// unauthenticated paths in front of it: /readyz and /version, public as
// well as internal so the release smoke reaches them through the
// ingress, the key set of spec 007, the landing page of spec 022 at
// the root with the favicon route beside it, and the OpenAPI document of
// spec 030, which says how a caller authenticates and so cannot ask a
// caller to authenticate for it. /livez and /metrics stay
// internal. Every response of the listener carries the contract
// version (spec 003).
//
// Nothing here can shadow a git or an API route. Those patterns are
// registered on the application mux, which this one reaches through its
// single "/" entry, so a pattern added here is not a candidate against
// them; and /{$} matches the one path / while the shortest git or API
// pattern needs two segments, so the two could not collide even in one
// mux.
//
// Three wrappers sit in front (spec 011), outermost first: the in-flight
// gauge, which counts a request the moment it arrives; otel.Handler,
// which opens the request's span, answers X-Trace-Id, and feeds the two
// request metrics; and the request log line, inside the span so it
// carries the trace id. The span, the metrics of both registries, and
// the log line name the request by one router. otel.Handler takes the
// route from the router's template ahead of any mux pattern, so the
// catch-all "/" the public mux matches for the application never names
// a request.
func (n *node) publicHandler() http.Handler {
	probes := n.internalHandler()
	mux := http.NewServeMux()
	mux.Handle("GET /readyz", probes)
	mux.Handle("GET /version", probes)
	mux.Handle("GET /.well-known/jwks.json", n.signer.JWKS())
	mux.Handle("GET /openapi.yaml", openapi.Handler())
	mux.HandleFunc("GET /{$}", landing)
	mux.HandleFunc("GET /favicon.ico", favicon)
	mux.Handle("/", n.public)
	route := router{public: mux, app: n.app}.route
	traced := otel.Handler(n.requestLog(route, contract.Middleware(mux)), "origod",
		otel.WithRouteTemplate(route), otel.WithMetricsHook(n.recordRequest))
	return n.inFlight(traced)
}

// inFlight counts the requests started and not finished on the public
// listener and binds the gauge to that count, read at every scrape:
// otel.Handler's metrics hook fires only after a request ends, so it
// cannot answer how many are running.
//
// It is also where the request's details are installed, outermost, so
// every layer below shares one struct: the repository and the identity
// are known only after the verifier and the application mux have run,
// and each of those hands the next layer a request of its own.
func (n *node) inFlight(next http.Handler) http.Handler {
	n.metrics.RequestsInFlight.Bind(func() float64 { return float64(n.inFlightRequests.Load()) })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.inFlightRequests.Add(1)
		defer n.inFlightRequests.Add(-1)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), detailsKey{}, &details{})))
	})
}

// recordRequest is otel.Handler's metrics hook: the route is the
// router's name for the request, the one otel.Handler takes from the
// route template, as routeLabel records it, and the status class its
// bucket, the only two labels of the request series (spec 011).
func (n *node) recordRequest(_ context.Context, route, _, statusClass string, d time.Duration) {
	labels := map[string]string{"route": routeLabel(route), "status_class": statusClass}
	n.metrics.Requests.Inc(labels)
	n.metrics.RequestDuration.Observe(labels, d.Seconds())
}

// requestLog writes the one line per request of spec 011. The fields are
// the route, the method, the status, the duration, the repository the
// request named, the identity behind it, the bytes each way, and the
// trace id the response header carries; never a credential, never object
// bytes. The route is the router's name, the one the span and the
// metrics carry, as routeLabel records it. What the request named and
// who it was are known only after the mux and the verifier have run,
// which is what the details a capture middleware fills in are for.
func (n *node) requestLog(route func(*http.Request) string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		in := &countingReader{from: r.Body}
		if r.Body != nil {
			r.Body = in
		}
		out := &countingWriter{ResponseWriter: w, status: http.StatusOK}
		ctx := r.Context()
		d := detailsFrom(ctx)
		next.ServeHTTP(out, r)
		n.logger.InfoContext(ctx, "request",
			"route", routeLabel(route(r)), "method", r.Method, "status", out.status,
			"duration_ms", time.Since(start).Milliseconds(),
			"repo", d.repo, "subject", d.subject,
			"bytes_in", in.n, "bytes_out", out.n, "trace_id", tracing.ID(ctx))
	})
}

// details are the fields of the log line that only the layers below the
// verifier know. inFlight installs one and capture, which runs behind
// the verifier, fills it.
type details struct {
	repo    string
	subject string
}

type detailsKey struct{}

// detailsFrom answers the request's details, or an empty set for a
// request that never passed the public listener's outermost wrapper.
func detailsFrom(ctx context.Context) *details {
	if d, ok := ctx.Value(detailsKey{}).(*details); ok {
		return d
	}
	return &details{}
}

// capture records the identity the verifier resolved and the repository
// the mux matched, and puts the same three on the request's span, where
// a repository id belongs and a metric label never does (spec 011).
func capture(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		tracing.Set(ctx, tracing.Subject(auth.Subject(ctx)))
		next.ServeHTTP(w, r)
		d := detailsFrom(ctx)
		d.subject, d.repo = auth.Subject(ctx), repoOf(r)
		tracing.Set(ctx, tracing.Repo(d.repo))
	})
}

// repoOf is what the request named its repository: the id of the id
// form, or owner/slug of the label form (spec 003).
func repoOf(r *http.Request) string {
	if id := r.PathValue("id"); id != "" {
		return id
	}
	if owner, slug := r.PathValue("owner"), r.PathValue("slug"); owner != "" {
		return owner + "/" + strings.TrimSuffix(slug, ".git")
	}
	return ""
}

// countingReader counts the request bytes the handlers read.
type countingReader struct {
	from io.ReadCloser
	n    int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	if c.from == nil {
		return 0, io.EOF
	}
	n, err := c.from.Read(p)
	c.n += int64(n)
	return n, err
}

func (c *countingReader) Close() error {
	if c.from == nil {
		return nil
	}
	return c.from.Close()
}

// countingWriter counts the response bytes and remembers the status. It
// forwards Flush because the archive and the sideband stream through it,
// and Unwrap so an http.ResponseController reaches the real writer.
type countingWriter struct {
	http.ResponseWriter
	status int
	n      int64
	wrote  bool
}

func (c *countingWriter) WriteHeader(code int) {
	if code >= 100 && code <= 199 && code != http.StatusSwitchingProtocols {
		c.ResponseWriter.WriteHeader(code)
		return
	}
	if c.wrote {
		return
	}
	c.wrote, c.status = true, code
	c.ResponseWriter.WriteHeader(code)
}

func (c *countingWriter) Write(p []byte) (int, error) {
	if !c.wrote {
		c.WriteHeader(http.StatusOK)
	}
	n, err := c.ResponseWriter.Write(p)
	c.n += int64(n)
	return n, err
}

func (c *countingWriter) Flush() {
	if f, ok := c.ResponseWriter.(http.Flusher); ok {
		if !c.wrote {
			c.WriteHeader(http.StatusOK)
		}
		f.Flush()
	}
}

func (c *countingWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }

// ready runs every check. During the drain window the answer is not
// ready without running them: the replica is leaving.
func (n *node) ready(ctx context.Context) error {
	if n.draining.Load() {
		return errDraining
	}
	checks := make([]health.Check, 0, len(n.checks))
	for _, c := range n.checks {
		checks = append(checks, health.Check{Name: c.name, Run: c.fn})
	}
	return health.Checks(checks...)(ctx)
}

var errDraining = errors.New("draining")

// run binds the listeners, serves until ctx ends or a listener fails, then
// drains: unready first, the drain delay, the SSH listener and the HTTP
// servers within one grace period, the gossip socket, and the background
// loops last.
func (n *node) run(ctx context.Context) error {
	var lc net.ListenConfig
	publicLn, err := lc.Listen(ctx, "tcp", n.cfg.PublicAddr)
	if err != nil {
		return fmt.Errorf("public listener: %w", err)
	}
	internalLn, err := lc.Listen(ctx, "tcp", n.cfg.InternalAddr)
	if err != nil {
		_ = publicLn.Close()
		return fmt.Errorf("internal listener: %w", err)
	}
	gossip, err := lc.ListenPacket(ctx, "udp", n.cfg.GossipAddr)
	if err != nil {
		_ = publicLn.Close()
		_ = internalLn.Close()
		return fmt.Errorf("gossip listener: %w", err)
	}
	// The SSH listener of spec 024, bound only when the operator turned
	// it on. A node without ORIGO_SSH_ADDR opens no socket here.
	var sshLn net.Listener
	if n.ssh != nil {
		sshLn, err = lc.Listen(ctx, "tcp", n.cfg.SSHAddr)
		if err != nil {
			_ = publicLn.Close()
			_ = internalLn.Close()
			_ = gossip.Close()
			return fmt.Errorf("ssh listener: %w", err)
		}
	}
	n.mu.Lock()
	n.publicAddr, n.internalAddr, n.gossipAddr = publicLn.Addr().String(), internalLn.Addr().String(), gossip.LocalAddr().String()
	if sshLn != nil {
		n.sshAddr = sshLn.Addr().String()
	}
	n.mu.Unlock()
	// The gossip loop is a background loop below; the socket is bound
	// and the peers resolved here, before anything is served, so the
	// first commit's announcement has somewhere to go.
	n.gossip.Bind(ctx, gossip)

	publicSrv := &http.Server{Handler: n.publicHandler(), ReadHeaderTimeout: readHeaderTimeout, IdleTimeout: idleTimeout, ErrorLog: slog.NewLogLogger(n.logger.Handler(), slog.LevelWarn)}
	internalSrv := &http.Server{Handler: n.internalHandler(), ReadHeaderTimeout: readHeaderTimeout, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: idleTimeout, ErrorLog: slog.NewLogLogger(n.logger.Handler(), slog.LevelWarn)}

	failed := make(chan error, 3)
	go func() { failed <- serveHTTP(publicSrv, publicLn, "public") }()
	go func() { failed <- serveHTTP(internalSrv, internalLn, "internal") }()
	// The SSH listener stops with sshCtx, which ends after the drain delay
	// and not with the run context. Its accept loop returns when the
	// sessions in flight are done.
	sshCtx, stopSSH := context.WithCancel(context.WithoutCancel(ctx))
	defer stopSSH()
	sshDone := make(chan struct{})
	if sshLn == nil {
		close(sshDone)
	} else {
		go func() {
			defer close(sshDone)
			failed <- n.ssh.Serve(sshCtx, sshLn)
		}()
	}

	bgCtx, cancelBackground := context.WithCancel(context.WithoutCancel(ctx))
	var bg sync.WaitGroup
	for _, loop := range n.background {
		bg.Go(func() {
			if err := loop(bgCtx); err != nil && !errors.Is(err, context.Canceled) {
				n.logger.ErrorContext(bgCtx, "background loop stopped", "error", err)
			}
		})
	}

	serving := []any{"public", n.publicAddr, "internal", n.internalAddr, "gossip", n.gossipAddr, "peers", n.gossip.Peers(), "node", n.cfg.NodeName, "data_dir", n.cfg.DataDir, "cache_bytes", n.cfg.CacheBytes, "version", versionpkg.String()}
	if n.ssh != nil {
		serving = append(serving, "ssh", n.sshAddr, "ssh_host_keys", n.ssh.Fingerprints())
	}
	n.logger.InfoContext(ctx, "serving", serving...)
	close(n.started)

	var runErr error
	select {
	case <-ctx.Done():
	case runErr = <-failed:
	}

	// Shutdown outlives the cancelled run context on purpose.
	shutdownCtx := context.WithoutCancel(ctx)
	n.draining.Store(true)
	n.logger.InfoContext(shutdownCtx, "draining", "delay", n.drainDelay)
	if runErr == nil {
		_ = wait.Sleep(shutdownCtx, n.drainDelay)
	}
	graceCtx, cancelGrace := context.WithTimeout(shutdownCtx, gracePeriod)
	defer cancelGrace()
	errs := []error{runErr}
	stopSSH()
	errs = append(errs, publicSrv.Shutdown(graceCtx), internalSrv.Shutdown(graceCtx))
	// A clone or a push over SSH is waited for as one over HTTPS is.
	select {
	case <-sshDone:
	case <-graceCtx.Done():
		errs = append(errs, fmt.Errorf("ssh sessions still open: %w", graceCtx.Err()))
	}
	errs = append(errs, gossip.Close())
	cancelBackground()
	bg.Wait()
	if n.flushTelemetry != nil {
		errs = append(errs, n.flushTelemetry(shutdownCtx))
	}
	n.logger.InfoContext(shutdownCtx, "stopped")
	return errors.Join(errs...)
}

func serveHTTP(srv *http.Server, ln net.Listener, name string) error {
	err := srv.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return fmt.Errorf("%s listener: %w", name, err)
}

// addrs reports the bound listener addresses once run has opened them.
func (n *node) addrs() (public, internal, gossip string) {
	<-n.started
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.publicAddr, n.internalAddr, n.gossipAddr
}

// sshAddress is the SSH listener's bound address, empty when the node
// opened none.
func (n *node) sshAddress() string {
	<-n.started
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.sshAddr
}
