// SPDX-FileCopyrightText: 2026 Latere AI
// SPDX-License-Identifier: MIT

package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"latere.ai/x/origo/internal/sshd"
	"latere.ai/x/origo/test/stubs/sshkeys"
)

// TestSSHListenerIsOptional is spec 024's start-up criterion on the
// node: without ORIGO_SSH_ADDR the node opens no SSH listener and runs
// exactly as it runs today, and with it and the other three variables
// the listener binds and speaks SSH. What it does with a connection is
// internal/sshd's own criteria; the SSH library stays confined to that
// package, so this test reads the protocol's version line and nothing
// more (spec 001, invariant 7).
func TestSSHListenerIsOptional(t *testing.T) {
	t.Run("unset opens no listener", func(t *testing.T) {
		n, stop := startNode(t, testEnv(t))
		defer func() { _ = stop() }()
		if n.ssh != nil {
			t.Error("the node built an SSH listener with ORIGO_SSH_ADDR unset")
		}
		if got := n.sshAddress(); got != "" {
			t.Errorf("the node bound %q", got)
		}
	})

	t.Run("set binds and speaks SSH", func(t *testing.T) {
		keys := sshkeys.NewHandler()
		srv := httptest.NewServer(keys.Handler())
		defer srv.Close()
		env := testEnv(t)
		env["ORIGO_SSH_ADDR"] = "127.0.0.1:0"
		env["ORIGO_SSH_HOST_KEYS"] = hostKeyFile(t)
		env["ORIGO_SSH_KEYS_URL"] = srv.URL
		env["ORIGO_SSH_KEYS_TOKEN"] = sshkeys.DefaultToken

		n, stop := startNode(t, env)
		defer func() { _ = stop() }()
		if n.ssh == nil {
			t.Fatal("the node built no SSH listener")
		}
		addr := n.sshAddress()
		if addr == "" {
			t.Fatal("the node bound no SSH address")
		}
		conn, err := net.DialTimeout("tcp", addr, 20*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close() }()
		if err := conn.SetDeadline(time.Now().Add(20 * time.Second)); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, len(sshd.ServerVersion))
		if _, err := readFull(conn, buf); err != nil {
			t.Fatal(err)
		}
		if got := string(buf); got != sshd.ServerVersion {
			t.Errorf("the listener answered %q, want %q", got, sshd.ServerVersion)
		}
		// The start-up line names every host key's fingerprint, which is
		// what an operator publishes before a rotation.
		if got := n.ssh.Fingerprints(); !strings.HasPrefix(got, "SHA256:") {
			t.Errorf("the fingerprints line is %q", got)
		}
	})

	t.Run("a taken address fails start-up", func(t *testing.T) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = ln.Close() }()
		keys := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		defer keys.Close()
		env := testEnv(t)
		env["ORIGO_SSH_ADDR"] = ln.Addr().String()
		env["ORIGO_SSH_HOST_KEYS"] = hostKeyFile(t)
		env["ORIGO_SSH_KEYS_URL"] = keys.URL
		env["ORIGO_SSH_KEYS_TOKEN"] = "t"
		var out, errOut strings.Builder
		if code := run(t.Context(), nil, getenv(env), &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "ssh listener") {
			t.Fatalf("exit %d, stderr %q", code, errOut.String())
		}
	})
}

// TestTheDrainWaitsForAnSSHSession: a node that is told to stop leaves
// only when the git operation a client runs over SSH is done, and that
// operation ends as it would on a node that stays.
func TestTheDrainWaitsForAnSSHSession(t *testing.T) {
	for _, tool := range []string{"ssh", "ssh-keygen"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	dir := t.TempDir()
	key := filepath.Join(dir, "id")
	if out, err := exec.CommandContext(t.Context(), "ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	line, err := exec.CommandContext(t.Context(), "ssh-keygen", "-l", "-E", "sha256", "-f", key+".pub").Output()
	if err != nil {
		t.Fatal(err)
	}
	keys := sshkeys.New(t)
	keys.Register(sshkeys.Key{Fingerprint: strings.Fields(string(line))[1], Subject: "dev", KeyID: "k_1"})

	const repo = "0f5c1d2e-3a4b-4c5d-8e6f-7a8b9c0d1e2f"
	env, id := sharedBucketEnv(t)
	env["ORIGO_SSH_ADDR"] = "127.0.0.1:0"
	env["ORIGO_SSH_HOST_KEYS"] = hostKeyFile(t)
	env["ORIGO_SSH_KEYS_URL"] = keys.URL()
	env["ORIGO_SSH_KEYS_TOKEN"] = keys.Token()
	n, stop := startNode(t, env)
	public, _, _ := n.addrs()
	if status, out := directoryCall(t, http.MethodPost, "http://"+public+"/v1/repos", id.token(), `{"id":"`+repo+`","owner":"acme","slug":"app"}`); status != http.StatusCreated {
		t.Fatalf("create: %d %v", status, out)
	}

	host, port, err := net.SplitHostPort(n.sshAddress())
	if err != nil {
		t.Fatal(err)
	}
	client := exec.CommandContext(t.Context(), "ssh", "-F", "/dev/null", "-i", key, "-p", port, //nolint:gosec // the test's own node and key
		"-o", "IdentitiesOnly=yes", "-o", "IdentityAgent=none", "-o", "BatchMode=yes", "-o", "LogLevel=ERROR",
		"-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null", "-o", "GlobalKnownHostsFile=/dev/null",
		"git@"+host, "git-upload-pack '/r/"+repo+".git'")
	var stderr strings.Builder
	client.Stderr = &stderr
	in, err := client.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := client.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Start(); err != nil {
		t.Fatal(err)
	}
	// The advertisement is out, so git runs on the node and waits.
	if _, err := io.ReadFull(out, make([]byte, 4)); err != nil {
		t.Fatalf("no advertisement: %v\n%s", err, stderr.String())
	}

	stopped := make(chan error, 1)
	go func() { stopped <- stop() }()
	select {
	case err := <-stopped:
		t.Errorf("the node left while a session ran: %v", err)
	case <-time.After(500 * time.Millisecond):
	}
	if _, err := io.WriteString(in, "0000"); err != nil {
		t.Error(err)
	}
	if err := in.Close(); err != nil {
		t.Error(err)
	}
	if _, err := io.Copy(io.Discard, out); err != nil {
		t.Error(err)
	}
	if err := client.Wait(); err != nil {
		t.Errorf("the session in flight: %v\n%s", err, stderr.String())
	}
	if !t.Failed() {
		if err := <-stopped; err != nil {
			t.Errorf("the node's stop: %v", err)
		}
	}
}

// readFull fills p from conn.
func readFull(conn net.Conn, p []byte) (int, error) {
	read := 0
	for read < len(p) {
		n, err := conn.Read(p[read:])
		read += n
		if err != nil {
			return read, err
		}
	}
	return read, nil
}

// hostKeyFile writes an ed25519 host key as a PKCS#8 PEM block, one of
// the forms internal/sshd reads, and returns its path.
func hostKeyFile(t *testing.T) string {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "host_ed25519")
	body := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
