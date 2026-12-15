package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/what1f/kitter/internal/domain"
)

const (
	secretsEnvOverride = "KITTER_SECRETS_FILE"
	secretsFileName    = "secrets.json"
	keychainPrefix     = "dev.kitter.plugin."
	keychainTimeout    = 5 * time.Second
)

var secretsMu sync.Mutex

// SaveSecret stores a secret scoped to pluginID and key.
// Priority: KITTER_SECRETS_FILE override -> macOS Keychain (with 0600 JSON fallback) -> <dataDir>/secrets.json.
func SaveSecret(pluginID, key, val string) error {
	if err := validateSecretKey(pluginID, key); err != nil {
		return err
	}
	if file := os.Getenv(secretsEnvOverride); file != "" {
		return saveSecretFile(file, pluginID, key, val)
	}
	if runtime.GOOS == "darwin" {
		if err := saveSecretKeychain(pluginID, key, val); err == nil {
			// Best-effort cleanup of any stale fallback entry for the same key.
			_ = deleteSecretFile(defaultSecretsFile(), pluginID, key)
			return nil
		}
	}
	return saveSecretFile(defaultSecretsFile(), pluginID, key, val)
}

// LoadSecret retrieves a secret scoped to pluginID and key.
// Returns domain.ErrNotFound when the key does not exist.
func LoadSecret(pluginID, key string) (string, error) {
	if err := validateSecretKey(pluginID, key); err != nil {
		return "", err
	}
	if file := os.Getenv(secretsEnvOverride); file != "" {
		return loadSecretFile(file, pluginID, key)
	}
	if runtime.GOOS == "darwin" {
		if val, err := loadSecretKeychain(pluginID, key); err == nil {
			return val, nil
		}
	}
	return loadSecretFile(defaultSecretsFile(), pluginID, key)
}

// DeleteSecret removes a secret scoped to pluginID and key.
// Succeeds idempotently if the secret does not exist.
func DeleteSecret(pluginID, key string) error {
	if err := validateSecretKey(pluginID, key); err != nil {
		return err
	}
	if file := os.Getenv(secretsEnvOverride); file != "" {
		return deleteSecretFile(file, pluginID, key)
	}
	var firstErr error
	if runtime.GOOS == "darwin" {
		if err := deleteSecretKeychain(pluginID, key); err != nil && !errors.Is(err, domain.ErrNotFound) {
			firstErr = err
		}
	}
	if err := deleteSecretFile(defaultSecretsFile(), pluginID, key); err != nil && !errors.Is(err, domain.ErrNotFound) {
		if firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func validateSecretKey(pluginID, key string) error {
	if strings.TrimSpace(pluginID) == "" || strings.TrimSpace(key) == "" {
		return fmt.Errorf("pluginID and secret key are required: %w", domain.ErrInvalidArgument)
	}
	return nil
}

func defaultSecretsFile() string {
	return filepath.Join(ResolveDataDir(), secretsFileName)
}

func keychainService(pluginID string) string {
	return keychainPrefix + pluginID
}

func saveSecretKeychain(pluginID, key, val string) error {
	ctx, cancel := context.WithTimeout(context.Background(), keychainTimeout)
	defer cancel()
	_, err := RunCommand(ctx, "", keychainTimeout,
		"security", "add-generic-password",
		"-U",
		"-s", keychainService(pluginID),
		"-a", key,
		"-w", val,
	)
	return err
}

func loadSecretKeychain(pluginID, key string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), keychainTimeout)
	defer cancel()
	res, err := RunCommand(ctx, "", keychainTimeout,
		"security", "find-generic-password",
		"-s", keychainService(pluginID),
		"-a", key,
		"-w",
	)
	if err != nil {
		var cmdErr *CommandError
		if errors.As(err, &cmdErr) && cmdErr.ExitCode == 44 {
			return "", domain.ErrNotFound
		}
		return "", err
	}
	return strings.TrimRight(string(res.Stdout), "\r\n"), nil
}

func deleteSecretKeychain(pluginID, key string) error {
	ctx, cancel := context.WithTimeout(context.Background(), keychainTimeout)
	defer cancel()
	_, err := RunCommand(ctx, "", keychainTimeout,
		"security", "delete-generic-password",
		"-s", keychainService(pluginID),
		"-a", key,
	)
	if err != nil {
		var cmdErr *CommandError
		if errors.As(err, &cmdErr) && cmdErr.ExitCode == 44 {
			return domain.ErrNotFound
		}
		return err
	}
	return nil
}

func readSecretsMapLocked(path string) (map[string]map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return make(map[string]map[string]string), nil
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return make(map[string]map[string]string), nil
	}
	var out map[string]map[string]string
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("decode secrets file %s: %w", path, err)
	}
	if out == nil {
		out = make(map[string]map[string]string)
	}
	return out, nil
}

func writeSecretsMapLocked(path string, m map[string]map[string]string) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("encode secrets: %w", err)
	}
	data = append(data, '\n')
	return AtomicWriteFile(path, data, 0o600)
}

func saveSecretFile(path, pluginID, key, val string) error {
	secretsMu.Lock()
	defer secretsMu.Unlock()

	store, err := readSecretsMapLocked(path)
	if err != nil {
		return err
	}
	if store[pluginID] == nil {
		store[pluginID] = make(map[string]string)
	}
	store[pluginID][key] = val
	return writeSecretsMapLocked(path, store)
}

func loadSecretFile(path, pluginID, key string) (string, error) {
	secretsMu.Lock()
	defer secretsMu.Unlock()

	store, err := readSecretsMapLocked(path)
	if err != nil {
		return "", err
	}
	bucket, ok := store[pluginID]
	if !ok {
		return "", domain.ErrNotFound
	}
	val, ok := bucket[key]
	if !ok {
		return "", domain.ErrNotFound
	}
	return val, nil
}

func deleteSecretFile(path, pluginID, key string) error {
	secretsMu.Lock()
	defer secretsMu.Unlock()

	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	store, err := readSecretsMapLocked(path)
	if err != nil {
		return err
	}
	bucket, ok := store[pluginID]
	if !ok {
		return nil
	}
	if _, exists := bucket[key]; !exists {
		return nil
	}
	delete(bucket, key)
	if len(bucket) == 0 {
		delete(store, pluginID)
	}
	return writeSecretsMapLocked(path, store)
}
