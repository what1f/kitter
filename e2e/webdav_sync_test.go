package e2e

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/what1f/kitter/internal/domain"
)

type mockWebDAVServer struct {
	mu       sync.Mutex
	dirs     map[string]bool
	files    map[string][]byte
	authMode string // "basic" | "digest"
	user     string
	pass     string
	realm    string
	nonce    string
}

func newMockWebDAVServer(authMode, user, pass string) *mockWebDAVServer {
	return &mockWebDAVServer{
		dirs:     map[string]bool{"/": true, "/dav": true},
		files:    map[string][]byte{},
		authMode: authMode,
		user:     user,
		pass:     pass,
		realm:    "KitterWebDAV",
		nonce:    "9f8e7d6c5b4a3210",
	}
}

func webDAVETag(data []byte) string {
	return fmt.Sprintf(`"%x"`, sha256.Sum256(data))
}

func (s *mockWebDAVServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !s.authorize(w, r) {
		return
	}
	clean := path.Clean("/" + r.URL.Path)

	s.mu.Lock()
	defer s.mu.Unlock()

	switch r.Method {
	case "OPTIONS":
		w.Header().Set("DAV", "1, 2")
		w.Header().Set("Allow", "OPTIONS, PROPFIND, MKCOL, GET, HEAD, PUT, DELETE")
		w.WriteHeader(http.StatusOK)

	case "PROPFIND":
		if s.dirs[clean] {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?><d:multistatus xmlns:d="DAV:"><d:response><d:href>` + r.URL.EscapedPath() + `</d:href></d:response></d:multistatus>`))
			return
		}
		if _, ok := s.files[clean]; ok {
			w.WriteHeader(http.StatusMultiStatus)
			return
		}
		w.WriteHeader(http.StatusNotFound)

	case "MKCOL":
		if s.dirs[clean] {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		parent := path.Dir(clean)
		if !s.dirs[parent] {
			w.WriteHeader(http.StatusConflict)
			return
		}
		s.dirs[clean] = true
		w.WriteHeader(http.StatusCreated)

	case "PUT":
		parent := path.Dir(clean)
		if !s.dirs[parent] {
			w.WriteHeader(http.StatusConflict)
			return
		}
		if r.ContentLength < 0 {
			http.Error(w, "Content-Length required", http.StatusLengthRequired)
			return
		}
		data, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		previous, existed := s.files[clean]
		if match := r.Header.Get("If-Match"); match != "" && (!existed || match != webDAVETag(previous)) {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		if r.Header.Get("If-None-Match") == "*" && existed {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		s.files[clean] = data
		if existed {
			w.WriteHeader(http.StatusNoContent)
		} else {
			w.WriteHeader(http.StatusCreated)
		}

	case "GET", "HEAD":
		data, ok := s.files[clean]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("ETag", webDAVETag(data))
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(data)))
		w.WriteHeader(http.StatusOK)
		if r.Method == "GET" {
			_, _ = w.Write(data)
		}

	case "DELETE":
		delete(s.files, clean)
		delete(s.dirs, clean)
		w.WriteHeader(http.StatusNoContent)

	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (s *mockWebDAVServer) authorize(w http.ResponseWriter, r *http.Request) bool {
	auth := r.Header.Get("Authorization")
	switch s.authMode {
	case "basic":
		want := "Basic " + base64.StdEncoding.EncodeToString([]byte(s.user+":"+s.pass))
		if auth != want {
			w.Header().Set("WWW-Authenticate", `Basic realm="`+s.realm+`"`)
			w.WriteHeader(http.StatusUnauthorized)
			return false
		}
		return true

	case "digest":
		if strings.HasPrefix(auth, "Digest ") && s.verifyDigest(auth, r.Method, r.URL.RequestURI()) {
			return true
		}
		w.Header().Set("WWW-Authenticate",
			fmt.Sprintf(`Digest realm="%s", qop="auth", nonce="%s", algorithm=SHA-256, opaque="kitteropaque"`, s.realm, s.nonce))
		w.WriteHeader(http.StatusUnauthorized)
		return false
	default:
		return true
	}
}

func (s *mockWebDAVServer) verifyDigest(header, method, reqURI string) bool {
	params := parseTestDigestParams(strings.TrimPrefix(header, "Digest "))
	if params["username"] != s.user || params["realm"] != s.realm || params["nonce"] != s.nonce || params["uri"] != reqURI {
		return false
	}
	sha := func(v string) string {
		sum := sha256.Sum256([]byte(v))
		return hex.EncodeToString(sum[:])
	}
	ha1 := sha(s.user + ":" + s.realm + ":" + s.pass)
	ha2 := sha(method + ":" + reqURI)
	want := sha(ha1 + ":" + s.nonce + ":" + params["nc"] + ":" + params["cnonce"] + ":auth:" + ha2)
	return strings.EqualFold(params["response"], want)
}

func parseTestDigestParams(raw string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.Split(raw, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		out[strings.ToLower(strings.TrimSpace(k))] = strings.Trim(strings.TrimSpace(v), `"`)
	}
	return out
}

func TestE2E_WebDAVSync_MultiDeviceAndVersions(t *testing.T) {
	dav := newMockWebDAVServer("basic", "alice@例.com", "p@ss:中文#123")
	srv := httptest.NewServer(dav)
	defer srv.Close()

	devA := newIsolatedCLI(t)
	devB := newIsolatedCLI(t)

	// 1. Built-in webdav-sync plugin is dynamically discovered with localized schema.
	var pluginsResp struct {
		Plugins []domain.SyncPluginDescriptor `json:"plugins"`
	}
	devA.runJSON(&pluginsResp, "sync", "plugins", "--json")
	plugins := pluginsResp.Plugins
	var found *domain.SyncPluginDescriptor
	for i := range plugins {
		if plugins[i].ID == "webdav-sync" {
			found = &plugins[i]
			break
		}
	}
	if found == nil || !found.Builtin || !found.SupportsVersions {
		t.Fatalf("expected built-in versioned webdav-sync plugin, got %+v", plugins)
	}
	if found.DescriptionI18n["zh-CN"] == "" {
		t.Fatalf("expected zh-CN localized description on webdav-sync, got %+v", found.DescriptionI18n)
	}

	// 2. Device A creates a skill containing raw non-UTF-8 binary data and a tag.
	skillSrc := filepath.Join(t.TempDir(), "dav-skill")
	if err := os.MkdirAll(filepath.Join(skillSrc, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	v1SkillMD := "---\nname: dav-skill\ndescription: WebDAV synced skill v1\n---\n\n# Version 1\n"
	if err := os.WriteFile(filepath.Join(skillSrc, "SKILL.md"), []byte(v1SkillMD), 0o644); err != nil {
		t.Fatal(err)
	}
	binPayload := []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0xff, 0xfe, 0x80, 0x7f, 0x01, 0x42}
	if err := os.WriteFile(filepath.Join(skillSrc, "assets", "icon.png"), binPayload, 0o644); err != nil {
		t.Fatal(err)
	}

	devA.run("add", skillSrc)
	devA.run("tag", "create", "webdav")
	devA.run("tag", "assign", "webdav", "dav-skill")
	devA.run("sync", "device", "MacBook-A")

	// Connect using Windows-style backslashes + Unicode + spaces in remote_path to verify normalization.
	remoteURL := srv.URL + "/dav"
	devA.run("sync", "connect", "webdav-sync",
		"--set", "server_url="+remoteURL,
		"--set", `remote_path=我的同步\Kitter 备份`,
		"--set", "username=alice@例.com",
		"--set", "password=p@ss:中文#123",
	)

	// Verify password is never persisted in sync.json.
	syncJSONBytes, err := os.ReadFile(filepath.Join(devA.dataDir, "sync.json"))
	if err != nil {
		t.Fatalf("read sync.json: %v", err)
	}
	if strings.Contains(string(syncJSONBytes), "p@ss:中文#123") {
		t.Fatalf("sync.json leaked WebDAV password in plaintext:\n%s", string(syncJSONBytes))
	}

	devA.run("sync", "now")

	// 3. Device B connects to the same WebDAV server and pulls everything including intact binary asset.
	devB.run("sync", "device", "Windows-B")
	devB.run("sync", "connect", "webdav-sync",
		"--set", "server_url="+remoteURL+"/",
		"--set", "remote_path=/我的同步/Kitter 备份/",
		"--set", "username=alice@例.com",
		"--set", "password=p@ss:中文#123",
	)
	devB.run("sync", "now")

	pulledBin, err := os.ReadFile(filepath.Join(devB.dataDir, "skills", "dav-skill", "assets", "icon.png"))
	if err != nil {
		t.Fatalf("expected binary asset synced to device B: %v", err)
	}
	if !bytes.Equal(pulledBin, binPayload) {
		t.Fatalf("binary asset corrupted across WebDAV sync: got %x want %x", pulledBin, binPayload)
	}
	var devBTags []struct {
		Name        string `json:"name"`
		Assignments int    `json:"assignments"`
	}
	devB.runJSON(&devBTags, "tag", "list", "--json")
	tagSynced := false
	for _, tg := range devBTags {
		if tg.Name == "webdav" && tg.Assignments == 1 {
			tagSynced = true
			break
		}
	}
	if !tagSynced {
		t.Fatalf("expected tag 'webdav' synced to device B, got %+v", devBTags)
	}

	// 4. Device B updates skill and creates a new version, then restores v1 from WebDAV snapshot history.
	v2SkillMD := "---\nname: dav-skill\ndescription: WebDAV synced skill v2\n---\n\n# Version 2\n"
	if err := os.WriteFile(filepath.Join(devB.dataDir, "skills", "dav-skill", "SKILL.md"), []byte(v2SkillMD), 0o644); err != nil {
		t.Fatal(err)
	}
	devB.run("sync", "snapshot", "v2-checkpoint")

	var versions []domain.SyncSnapshot
	devB.runJSON(&versions, "sync", "versions", "--json")
	if len(versions) < 2 {
		t.Fatalf("expected at least 2 WebDAV snapshots, got %+v", versions)
	}
	oldestID := versions[len(versions)-1].ID

	devB.run("sync", "restore", oldestID)
	restoredMD, err := os.ReadFile(filepath.Join(devB.dataDir, "skills", "dav-skill", "SKILL.md"))
	if err != nil {
		t.Fatalf("read restored SKILL.md: %v", err)
	}
	if !strings.Contains(string(restoredMD), "# Version 1") {
		t.Fatalf("expected restored SKILL.md to match Version 1, got:\n%s", string(restoredMD))
	}

	// 5. Disconnect removes stored secret cleanly.
	devA.run("sync", "disconnect")
	if rawSecrets, err := os.ReadFile(devA.secretsFile); err == nil && strings.Contains(string(rawSecrets), "p@ss:中文#123") {
		t.Fatalf("expected WebDAV secret deleted after disconnect, still present in %s", devA.secretsFile)
	}
}

func TestE2E_WebDAVSync_DigestAuthAndSelfSignedTLS(t *testing.T) {
	dav := newMockWebDAVServer("digest", "nas-admin", "digest-secret-99")
	srv := httptest.NewTLSServer(dav)
	defer srv.Close()

	dev := newIsolatedCLI(t)

	// Without insecure_tls, self-signed certificate must be rejected.
	if _, _, err := dev.exec("sync", "connect", "webdav-sync",
		"--set", "server_url="+srv.URL+"/dav",
		"--set", "username=nas-admin",
		"--set", "password=digest-secret-99",
	); err == nil {
		t.Fatalf("expected self-signed TLS server to fail without insecure_tls=true")
	}

	// With insecure_tls=true and credentials embedded in URL, connect strips creds and authenticates via Digest.
	embeddedURL := strings.Replace(srv.URL, "https://", "https://nas-admin:digest-secret-99@", 1) + "/dav"
	dev.run("sync", "connect", "webdav-sync",
		"--set", "server_url="+embeddedURL,
		"--set", "remote_path=kitter-nas",
		"--set", "insecure_tls=true",
	)

	syncJSONBytes, err := os.ReadFile(filepath.Join(dev.dataDir, "sync.json"))
	if err != nil {
		t.Fatalf("read sync.json: %v", err)
	}
	if strings.Contains(string(syncJSONBytes), "digest-secret-99") {
		t.Fatalf("sync.json must strip embedded URL password:\n%s", string(syncJSONBytes))
	}

	skillSrc := filepath.Join(t.TempDir(), "nas-skill")
	if err := os.MkdirAll(skillSrc, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillSrc, "SKILL.md"), []byte("---\nname: nas-skill\ndescription: Digest auth skill\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dev.run("add", skillSrc)
	dev.run("sync", "now")

	var versions []domain.SyncSnapshot
	dev.runJSON(&versions, "sync", "versions", "--json")
	if len(versions) != 1 {
		t.Fatalf("expected 1 snapshot after Digest TLS sync, got %+v", versions)
	}
}

func TestE2E_WebDAVSync_ConcurrentSnapshots(t *testing.T) {
	for _, tc := range []struct {
		name      string
		withIndex bool
	}{
		{name: "create index"},
		{name: "update index", withIndex: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dav := newMockWebDAVServer("", "", "")
			devA, devB, reader := newIsolatedCLI(t), newIsolatedCLI(t), newIsolatedCLI(t)
			const indexPath = "/dav/concurrent/index.json"
			if tc.withIndex {
				dav.files[indexPath] = []byte(`{"schema":1,"latest":"","snapshots":[]}`)
			}

			paused, release := make(chan struct{}), make(chan struct{})
			var first atomic.Bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				// Pause A before the mock acquires its lock and checks the precondition.
				if r.Method == http.MethodPut && r.URL.Path == indexPath && first.CompareAndSwap(false, true) {
					close(paused)
					select {
					case <-release:
					case <-r.Context().Done():
						return
					}
				}
				dav.ServeHTTP(w, r)
			}))
			defer srv.Close()
			unblock := sync.OnceFunc(func() { close(release) })
			defer unblock()

			for _, dev := range []*isolatedCLI{devA, devB, reader} {
				dev.run("sync", "connect", "webdav-sync", "--set", "server_url="+srv.URL+"/dav",
					"--set", "remote_path=concurrent")
			}
			for _, input := range []struct {
				dev  *isolatedCLI
				mark string
			}{{devA, "checkpoint-a"}, {devB, "checkpoint-b"}} {
				skill := filepath.Join(t.TempDir(), "race-skill")
				if err := os.MkdirAll(skill, 0o755); err != nil {
					t.Fatal(err)
				}
				body := "---\nname: race-skill\ndescription: Concurrent snapshot fixture\n---\n\n# " + input.mark + "\n"
				if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
				input.dev.run("add", skill)
			}

			aDone := make(chan error, 1)
			go func() {
				stdout, stderr, err := devA.exec("sync", "snapshot", "checkpoint-a")
				if err != nil {
					err = fmt.Errorf("snapshot A: %w\n%s\n%s", err, stdout, stderr)
				}
				aDone <- err
			}()
			select {
			case <-paused:
			case err := <-aDone:
				t.Fatalf("snapshot A exited before its index write: %v", err)
			case <-time.After(20 * time.Second):
				t.Fatal("timed out waiting for snapshot A's index write")
			}
			devB.run("sync", "snapshot", "checkpoint-b")
			unblock()
			select {
			case err := <-aDone:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(20 * time.Second):
				t.Fatal("timed out waiting for snapshot A to finish")
			}

			var versions []domain.SyncSnapshot
			reader.runJSON(&versions, "sync", "versions", "--json")
			if len(versions) != 2 {
				t.Fatalf("expected both snapshots, got %+v", versions)
			}
			for _, mark := range []string{"checkpoint-a", "checkpoint-b"} {
				var id string
				for _, version := range versions {
					if version.Message == mark {
						id = version.ID
					}
				}
				if id == "" {
					t.Fatalf("snapshot %s missing from history: %+v", mark, versions)
				}
				reader.run("sync", "restore", id)
				body, err := os.ReadFile(filepath.Join(reader.dataDir, "skills", "race-skill", "SKILL.md"))
				if err != nil || !strings.Contains(string(body), "# "+mark+"\n") {
					t.Fatalf("restoring %s: got %q, error %v", mark, body, err)
				}
			}
		})
	}
}

func TestE2E_WebDAVSync_RejectsWeakIndexETag(t *testing.T) {
	dav := newMockWebDAVServer("", "", "")
	const indexPath = "/dav/weak-tag/index.json"
	const seed = `{"schema":1,"latest":"","snapshots":[]}`
	dav.files[indexPath] = []byte(seed)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == indexPath {
			w.Header().Set("ETag", "W/"+webDAVETag([]byte(seed)))
			_, _ = io.WriteString(w, seed)
			return
		}
		dav.ServeHTTP(w, r)
	}))
	defer srv.Close()

	dev := newIsolatedCLI(t)
	dev.run("sync", "connect", "webdav-sync", "--set", "server_url="+srv.URL+"/dav",
		"--set", "remote_path=weak-tag")
	stdout, stderr, err := dev.exec("sync", "snapshot", "must not overwrite")
	if err == nil || !strings.Contains(stdout+stderr, "strong ETag") {
		t.Fatalf("expected a strong ETag error, got %v: %s%s", err, stdout, stderr)
	}
	dav.mu.Lock()
	defer dav.mu.Unlock()
	if len(dav.files) != 1 || string(dav.files[indexPath]) != seed {
		t.Fatalf("unsupported validator must leave the index untouched and upload no ZIP; got %d files", len(dav.files))
	}
}

func TestE2E_WebDAVSync_RejectsIgnoredWriteConditions(t *testing.T) {
	for _, header := range []string{"If-None-Match", "If-Match"} {
		t.Run(header, func(t *testing.T) {
			dav := newMockWebDAVServer("", "", "")
			const indexPath = "/dav/ignored-condition/index.json"
			const seed = `{"schema":1,"latest":"existing","snapshots":[{"id":"existing","message":"keep this"}]}`
			dav.files[indexPath] = []byte(seed)
			var snapshotPuts atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPut {
					if !strings.HasPrefix(path.Base(r.URL.Path), "kitter-write-check-") {
						snapshotPuts.Add(1)
					}
					// The server sends a strong ETag on GET but ignores this write condition.
					r.Header.Del(header)
				}
				dav.ServeHTTP(w, r)
			}))
			defer srv.Close()

			dev := newIsolatedCLI(t)
			dev.run("sync", "connect", "webdav-sync", "--set", "server_url="+srv.URL+"/dav",
				"--set", "remote_path=ignored-condition")
			stdout, stderr, err := dev.exec("sync", "snapshot", "must not overwrite")
			output := stdout + stderr
			if err == nil || !strings.Contains(output, "cannot safely save snapshots") || !strings.Contains(output, header) {
				t.Fatalf("expected an error naming the ignored %s, got %v: %s", header, err, output)
			}

			var versions []domain.SyncSnapshot
			dev.runJSON(&versions, "sync", "versions", "--json")
			if len(versions) != 1 || versions[0].ID != "existing" {
				t.Fatalf("expected existing history to stay readable, got %+v", versions)
			}
			dav.mu.Lock()
			defer dav.mu.Unlock()
			if snapshotPuts.Load() != 0 || len(dav.files) != 1 || string(dav.files[indexPath]) != seed {
				t.Fatalf("expected no index/ZIP writes and cleanup of the probe, got %d writes and %d files", snapshotPuts.Load(), len(dav.files))
			}
		})
	}
}
