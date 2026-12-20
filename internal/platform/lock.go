package platform

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/what1f/kitter/internal/domain"
)

const (
	repoLockFileName = ".kitter.lock"
	lockStaleMaxAge  = 5 * time.Minute
)

type lockMetadata struct {
	PID        int    `json:"pid"`
	Token      string `json:"token"`
	AcquiredAt int64  `json:"acquired_at"`
}

// RepoLock represents a held cross-process advisory lock under <dir>/.kitter.lock.
type RepoLock struct {
	path  string
	token string
	once  sync.Once
}

// AcquireRepoLock acquires a cross-process advisory lock at <dir>/.kitter.lock
// using atomic lockfile creation with stale PID detection and retry until timeout.
func AcquireRepoLock(dir string, timeout time.Duration) (*RepoLock, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, fmt.Errorf("lock directory is empty: %w", domain.ErrInvalidArgument)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create lock directory %s: %w", dir, err)
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	lockPath := filepath.Join(dir, repoLockFileName)
	token := randomLockToken()
	deadline := time.Now().Add(timeout)
	backoff := 20 * time.Millisecond

	for {
		acquired, err := tryCreateLockFile(lockPath, token)
		if err != nil {
			return nil, err
		}
		if acquired {
			return &RepoLock{path: lockPath, token: token}, nil
		}

		// Lock exists: check whether its owner process is dead or stale.
		if isLockStale(lockPath) {
			_ = os.Remove(lockPath)
			continue
		}

		if time.Now().After(deadline) {
			return nil, fmt.Errorf("timed out waiting for repository lock %s after %s", lockPath, timeout)
		}
		sleepDur := backoff
		if rem := time.Until(deadline); rem < sleepDur {
			sleepDur = rem
		}
		if sleepDur > 0 {
			time.Sleep(sleepDur)
		}
		if backoff < 100*time.Millisecond {
			backoff += 20 * time.Millisecond
		}
	}
}

// Release releases the held advisory lock if it is still owned by this handle.
func (l *RepoLock) Release() error {
	if l == nil {
		return nil
	}
	var releaseErr error
	l.once.Do(func() {
		meta, err := readLockMeta(l.path)
		if err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				releaseErr = err
			}
			return
		}
		if meta.Token != l.token {
			return
		}
		if err := os.Remove(l.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			releaseErr = err
		}
	})
	return releaseErr
}

func tryCreateLockFile(lockPath, token string) (bool, error) {
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return false, nil
		}
		return false, fmt.Errorf("create lock file %s: %w", lockPath, err)
	}
	meta := lockMetadata{
		PID:        os.Getpid(),
		Token:      token,
		AcquiredAt: time.Now().Unix(),
	}
	data, err := json.Marshal(meta)
	if err != nil {
		_ = f.Close()
		_ = os.Remove(lockPath)
		return false, err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(lockPath)
		return false, err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(lockPath)
		return false, err
	}
	return true, nil
}

func readLockMeta(lockPath string) (lockMetadata, error) {
	raw, err := os.ReadFile(lockPath)
	if err != nil {
		return lockMetadata{}, err
	}
	var meta lockMetadata
	if err := json.Unmarshal(raw, &meta); err != nil {
		return lockMetadata{}, err
	}
	return meta, nil
}

func isLockStale(lockPath string) bool {
	info, err := os.Stat(lockPath)
	if err != nil {
		return false
	}
	meta, err := readLockMeta(lockPath)
	if err != nil {
		// Unreadable/half-written lockfile: only consider stale after a brief grace window.
		return time.Since(info.ModTime()) > 2*time.Second
	}
	if meta.PID <= 0 {
		return time.Since(info.ModTime()) > 2*time.Second
	}
	if meta.PID == os.Getpid() {
		return false
	}
	if !isPIDAlive(meta.PID) {
		return true
	}
	return time.Since(info.ModTime()) > lockStaleMaxAge
}

func isPIDAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	if runtime.GOOS == "windows" {
		cmd := exec.Command("tasklist", "/FI", fmt.Sprintf("PID eq %d", pid), "/NH")
		configureCommand(cmd)
		out, err := cmd.Output()
		if err != nil {
			return true
		}
		return strings.Contains(string(out), strconv.Itoa(pid))
	}
	// On Linux, /proc/<pid> is an immediate check with no subprocess overhead.
	if runtime.GOOS == "linux" {
		if _, err := os.Stat(filepath.Join("/proc", strconv.Itoa(pid))); err != nil {
			return !errors.Is(err, os.ErrNotExist)
		}
		return true
	}
	// On macOS / BSD, `kill -0 <pid>` exits 0 if the process exists (or EPERM if owned by another user).
	cmd := exec.Command("kill", "-0", strconv.Itoa(pid))
	out, err := cmd.CombinedOutput()
	if err == nil {
		return true
	}
	lower := strings.ToLower(string(out))
	if strings.Contains(lower, "operation not permitted") {
		return true
	}
	return false
}

func randomLockToken() string {
	var buf [12]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano())
	}
	return hex.EncodeToString(buf[:])
}
