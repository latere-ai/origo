// SPDX-FileCopyrightText: 2026 Latere AI
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"latere.ai/x/origo/internal/config"
)

// TestRepairReadsTheLiveSet: the node's repair sweep takes over the
// journals of a node gossip has not heard for ORIGO_REPAIR_UNHEARD, and
// leaves those of one it heard alone, one that is past the live window of
// 60 seconds included.
func TestRepairReadsTheLiveSet(t *testing.T) {
	const heard, quiet, gone = "origod-1", "origod-2", "origod-3"
	var mu sync.Mutex
	read := map[string]bool{}
	goneRead := make(chan struct{})
	bucket := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("list-type") == "2" {
			var contents strings.Builder
			if strings.HasSuffix(r.URL.Query().Get("prefix"), "events/nodes/") {
				for _, node := range []string{heard, quiet, gone} {
					fmt.Fprintf(&contents, "<Contents><Key>%s%s/%s.log</Key><Size>1</Size></Contents>",
						r.URL.Query().Get("prefix"), node, time.Now().UTC().Format(time.DateOnly))
				}
			}
			_, _ = fmt.Fprintf(w, "<ListBucketResult>%s</ListBucketResult>", contents.String())
			return
		}
		if _, rest, ok := strings.Cut(r.URL.Path, "/events/nodes/"); ok && r.Method == http.MethodGet {
			node, _, _ := strings.Cut(rest, "/")
			mu.Lock()
			if node == gone && !read[gone] {
				close(goneRead)
			}
			read[node] = true
			mu.Unlock()
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer bucket.Close()
	env := testEnv(t)
	env["ORIGO_S3_ENDPOINT"] = bucket.URL
	env["ORIGO_S3_PATH_STYLE"] = "1"
	env["ORIGO_NODE_NAME"] = "origod-0"
	env["ORIGO_EVENTS_URL"] = "http://127.0.0.1:1"
	env["ORIGO_EVENTS_SECRET"] = "k"
	env["ORIGO_REPAIR_INTERVAL"] = "20ms"
	env["ORIGO_REPAIR_UNHEARD"] = "5m"
	cfg, err := config.Load(getenv(env))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.Resolve(); err != nil {
		t.Fatal(err)
	}
	n, err := newNode(cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	n.set.Heard(heard, time.Now())
	n.set.Heard(quiet, time.Now().Add(-2*time.Minute))
	n.set.Heard(gone, time.Now().Add(-6*time.Minute))
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { defer close(stopped); _ = n.events.Run(ctx) }()
	select {
	case <-goneRead:
	case <-time.After(10 * time.Second):
		t.Error("the journals of a node that is gone were not read")
	}
	cancel()
	<-stopped
	mu.Lock()
	defer mu.Unlock()
	if read[heard] || read[quiet] {
		t.Errorf("the journals of a node still heard were read: %v", read)
	}
}
