package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

const persistenceTransactionVersion = 1

// persistenceTransactionManifest is the durable intent for a logical
// ledger-plus-events commit. The manifest is written before either target is
// changed, so a later command can finish or abandon the operation safely.
type persistenceTransactionManifest struct {
	Version             int    `json:"version"`
	ID                  string `json:"id"`
	LedgerPath          string `json:"ledgerPath"`
	EventsPath          string `json:"eventsPath"`
	LedgerBeforePresent bool   `json:"ledgerBeforePresent"`
	LedgerBeforeSHA256  string `json:"ledgerBeforeSha256"`
	LedgerData          []byte `json:"ledgerData"`
	EventsOffset        int64  `json:"eventsOffset"`
	EventsPrefixSHA256  string `json:"eventsPrefixSha256"`
	EventsData          []byte `json:"eventsData"`
}

// persistenceTransactionFailpoint is test-only fault injection. It is nil in
// production and lets tests model a process exiting between commit phases.
var persistenceTransactionFailpoint func(string) error

func absolutePersistencePath(path string) (string, error) {
	path = expandPath(path)
	if path == "" {
		return "", errors.New("persistence path cannot be empty")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}

func persistenceTransactionPath(ledgerPath string) string {
	return ledgerPath + ".txn.json"
}

func persistenceHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func persistenceTransactionID() string {
	return fmt.Sprintf("%d-%d", time.Now().UnixNano(), os.Getpid())
}

func marshalPersistenceEvents(events []map[string]any) ([]byte, error) {
	var data bytes.Buffer
	for _, event := range events {
		encoded, err := json.Marshal(event)
		if err != nil {
			return nil, err
		}
		data.Write(encoded)
		data.WriteByte('\n')
	}
	return data.Bytes(), nil
}

func withLedgerEventsPersistenceLock(ledgerPath string, eventsPath string, fn func() error) error {
	ledgerTarget, err := absolutePersistencePath(ledgerPath)
	if err != nil {
		return err
	}
	eventsTarget, err := absolutePersistencePath(eventsPath)
	if err != nil {
		return err
	}
	// Always acquire the ledger lock first. Event-only writers acquire only the
	// events lock, so this ordering avoids a lock cycle for normal callers.
	return withPersistenceLock(ledgerTarget, func() error {
		if ledgerTarget == eventsTarget {
			return fn()
		}
		return withPersistenceLock(eventsTarget, fn)
	})
}

func readPersistenceTransactionManifest(ledgerPath string) (*persistenceTransactionManifest, error) {
	data, err := os.ReadFile(persistenceTransactionPath(ledgerPath))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var manifest persistenceTransactionManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("invalid persistence transaction manifest: %w", err)
	}
	if manifest.Version != persistenceTransactionVersion || manifest.ID == "" {
		return nil, fmt.Errorf("unsupported persistence transaction manifest: %s", persistenceTransactionPath(ledgerPath))
	}
	if manifest.LedgerPath != ledgerPath {
		return nil, fmt.Errorf("persistence transaction ledger path mismatch: %s", manifest.LedgerPath)
	}
	if manifest.EventsPath == "" || manifest.EventsOffset < 0 || len(manifest.LedgerData) == 0 {
		return nil, fmt.Errorf("incomplete persistence transaction manifest: %s", persistenceTransactionPath(ledgerPath))
	}
	return &manifest, nil
}

func writePersistenceTransactionManifest(manifest persistenceTransactionManifest) error {
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeJSONDataAtomic(persistenceTransactionPath(manifest.LedgerPath), data)
}

func removePersistenceTransactionManifest(ledgerPath string) error {
	err := os.Remove(persistenceTransactionPath(ledgerPath))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func persistenceTransactionFailure(stage string) error {
	if persistenceTransactionFailpoint == nil {
		return nil
	}
	return persistenceTransactionFailpoint(stage)
}

func hashFilePrefix(path string, size int64) (string, int64, error) {
	if size < 0 {
		return "", 0, errors.New("file prefix size cannot be negative")
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && size == 0 {
			return persistenceHash(nil), 0, nil
		}
		return "", 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", 0, err
	}
	if info.Size() < size {
		return "", info.Size(), fmt.Errorf("events file shrank below transaction offset: got %d, want at least %d", info.Size(), size)
	}
	hash := sha256.New()
	if _, err := io.CopyN(hash, f, size); err != nil {
		return "", info.Size(), err
	}
	return hex.EncodeToString(hash.Sum(nil)), info.Size(), nil
}

func ledgerStateMatches(path string, present bool, beforeSHA256 string, after []byte) (bool, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && !present {
			return false, true, nil
		}
		return false, false, err
	}
	if bytes.Equal(data, after) {
		return true, false, nil
	}
	if present && persistenceHash(data) == beforeSHA256 {
		return false, true, nil
	}
	return false, false, fmt.Errorf("ledger differs from both sides of transaction")
}

func eventDataCommitted(manifest *persistenceTransactionManifest) (bool, error) {
	prefixHash, size, err := hashFilePrefix(manifest.EventsPath, manifest.EventsOffset)
	if err != nil {
		return false, err
	}
	if prefixHash != manifest.EventsPrefixSHA256 {
		return false, fmt.Errorf("events prefix changed during transaction recovery: %s", manifest.EventsPath)
	}
	if size == manifest.EventsOffset {
		return false, nil
	}
	f, err := os.Open(manifest.EventsPath)
	if err != nil {
		return false, err
	}
	defer f.Close()
	if _, err := f.Seek(manifest.EventsOffset, io.SeekStart); err != nil {
		return false, err
	}
	suffix := make([]byte, size-manifest.EventsOffset)
	if _, err := io.ReadFull(f, suffix); err != nil {
		return false, err
	}
	if bytes.Equal(suffix, manifest.EventsData) {
		return true, nil
	}
	if len(suffix) < len(manifest.EventsData) && bytes.Equal(manifest.EventsData[:len(suffix)], suffix) {
		return false, nil
	}
	return false, fmt.Errorf("events file contains unexpected data after transaction offset: %s", manifest.EventsPath)
}

func verifyEventsUnchanged(manifest *persistenceTransactionManifest) error {
	prefixHash, size, err := hashFilePrefix(manifest.EventsPath, manifest.EventsOffset)
	if err != nil {
		return err
	}
	if size != manifest.EventsOffset || prefixHash != manifest.EventsPrefixSHA256 {
		return fmt.Errorf("events changed while abandoning transaction: %s", manifest.EventsPath)
	}
	return nil
}

func appendPersistenceTransactionEvents(manifest *persistenceTransactionManifest) error {
	if err := os.MkdirAll(filepath.Dir(manifest.EventsPath), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(manifest.EventsPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() < manifest.EventsOffset {
		return fmt.Errorf("events file is shorter than transaction offset: got %d, want %d", info.Size(), manifest.EventsOffset)
	}
	prefixHash, _, err := hashFilePrefix(manifest.EventsPath, manifest.EventsOffset)
	if err != nil {
		return err
	}
	if prefixHash != manifest.EventsPrefixSHA256 {
		return fmt.Errorf("events prefix changed before transaction append: %s", manifest.EventsPath)
	}
	if info.Size() > manifest.EventsOffset {
		suffix := make([]byte, info.Size()-manifest.EventsOffset)
		if _, err := f.ReadAt(suffix, manifest.EventsOffset); err != nil {
			return err
		}
		if bytes.Equal(suffix, manifest.EventsData) {
			return nil
		}
		if len(suffix) > len(manifest.EventsData) || !bytes.Equal(manifest.EventsData[:len(suffix)], suffix) {
			return fmt.Errorf("events file contains unexpected data after transaction offset: %s", manifest.EventsPath)
		}
		if err := f.Truncate(manifest.EventsOffset); err != nil {
			return err
		}
	}
	if _, err := f.Seek(manifest.EventsOffset, io.SeekStart); err != nil {
		return err
	}
	written, err := f.Write(manifest.EventsData)
	if err != nil {
		return err
	}
	if written != len(manifest.EventsData) {
		return io.ErrShortWrite
	}
	if err := f.Sync(); err != nil {
		return err
	}
	return f.Close()
}

func recoverPersistenceTransaction(manifest *persistenceTransactionManifest) error {
	committed, pending, err := ledgerStateMatches(manifest.LedgerPath, manifest.LedgerBeforePresent, manifest.LedgerBeforeSHA256, manifest.LedgerData)
	if err != nil {
		return fmt.Errorf("cannot recover persistence transaction %s: %w", manifest.ID, err)
	}
	if pending {
		if err := verifyEventsUnchanged(manifest); err != nil {
			return fmt.Errorf("cannot abandon persistence transaction %s: %w", manifest.ID, err)
		}
		return removePersistenceTransactionManifest(manifest.LedgerPath)
	}
	if !committed {
		return fmt.Errorf("cannot classify persistence transaction %s", manifest.ID)
	}
	eventCommitted, err := eventDataCommitted(manifest)
	if err != nil {
		return fmt.Errorf("cannot inspect persistence transaction %s events: %w", manifest.ID, err)
	}
	if !eventCommitted {
		if err := appendPersistenceTransactionEvents(manifest); err != nil {
			return fmt.Errorf("cannot complete persistence transaction %s events: %w", manifest.ID, err)
		}
	}
	return removePersistenceTransactionManifest(manifest.LedgerPath)
}

// recoverPendingPersistenceTransactionLocked is called while the ledger lock
// is held. A transaction always acquires the ledger lock before the events
// lock, so acquiring the second lock here cannot deadlock with a writer.
func recoverPendingPersistenceTransactionLocked(ledgerPath string) error {
	manifest, err := readPersistenceTransactionManifest(ledgerPath)
	if err != nil || manifest == nil {
		return err
	}
	return withPersistenceLock(manifest.EventsPath, func() error {
		return recoverPendingPersistenceTransactionNoLock(ledgerPath)
	})
}

func recoverPendingPersistenceTransactionNoLock(ledgerPath string) error {
	manifest, err := readPersistenceTransactionManifest(ledgerPath)
	if err != nil || manifest == nil {
		return err
	}
	return recoverPersistenceTransaction(manifest)
}

// commitLedgerAndEvents gives the ledger snapshot and its audit events one
// recoverable commit boundary. A missing ledger is accepted only for init;
// existing ledgers must have been loaded so stale writers are rejected.
func commitLedgerAndEvents(ledgerPath string, eventsPath string, ledger *Ledger, events []map[string]any) error {
	if ledger == nil {
		return errors.New("cannot commit a nil ledger")
	}
	ledgerTarget, err := absolutePersistencePath(ledgerPath)
	if err != nil {
		return err
	}
	eventsTarget, err := absolutePersistencePath(eventsPath)
	if err != nil {
		return err
	}
	eventData, err := marshalPersistenceEvents(events)
	if err != nil {
		return err
	}
	return withLedgerEventsPersistenceLock(ledgerTarget, eventsTarget, func() error {
		if err := recoverPendingPersistenceTransactionNoLock(ledgerTarget); err != nil {
			return err
		}
		before, err := os.ReadFile(ledgerTarget)
		beforePresent := true
		if errors.Is(err, os.ErrNotExist) {
			before = nil
			beforePresent = false
		} else if err != nil {
			return err
		}
		if len(ledger.persistenceSnapshot) == 0 {
			if beforePresent {
				return errors.New("ledger must be loaded before saving")
			}
		} else if !bytes.Equal(ledger.persistenceSnapshot, before) {
			return fmt.Errorf("ledger changed since it was loaded; reload and retry: %s", ledgerTarget)
		}
		ledger.UpdatedAt = nowISO()
		ledgerData, err := ledgerJSONForSave(*ledger, before)
		if err != nil {
			return err
		}
		eventsOffset := int64(0)
		if info, statErr := os.Stat(eventsTarget); statErr == nil {
			eventsOffset = info.Size()
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return statErr
		}
		eventsPrefixSHA256, _, err := hashFilePrefix(eventsTarget, eventsOffset)
		if err != nil {
			return err
		}
		manifest := persistenceTransactionManifest{
			Version:             persistenceTransactionVersion,
			ID:                  persistenceTransactionID(),
			LedgerPath:          ledgerTarget,
			EventsPath:          eventsTarget,
			LedgerBeforePresent: beforePresent,
			LedgerBeforeSHA256:  persistenceHash(before),
			LedgerData:          ledgerData,
			EventsOffset:        eventsOffset,
			EventsPrefixSHA256:  eventsPrefixSHA256,
			EventsData:          eventData,
		}
		if err := writePersistenceTransactionManifest(manifest); err != nil {
			return err
		}
		if err := persistenceTransactionFailure("after-manifest"); err != nil {
			return err
		}
		if err := writeJSONDataAtomic(ledgerTarget, ledgerData); err != nil {
			return err
		}
		if err := persistenceTransactionFailure("after-ledger"); err != nil {
			return err
		}
		if err := appendPersistenceTransactionEvents(&manifest); err != nil {
			return err
		}
		if err := persistenceTransactionFailure("after-events"); err != nil {
			return err
		}
		if err := removePersistenceTransactionManifest(ledgerTarget); err != nil {
			return fmt.Errorf("transaction committed but cleanup failed: %w", err)
		}
		ledger.persistenceSnapshot = append([]byte(nil), ledgerData...)
		return nil
	})
}
