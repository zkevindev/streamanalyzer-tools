// Package history owns simulator run identity, retention and on-disk compatibility.
package history

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const maxRuns = 50

// MaxRecordBytes is the wire limit for a single submitted record.
const MaxRecordBytes = 128 << 10

var scenarioName = regexp.MustCompile(`^[a-z0-9_-]{1,64}$`)
var diagnosticRunID = regexp.MustCompile(`^[0-9a-f]{32}$`)

type Preset struct {
	Version  int    `json:"version"`
	Name     string `json:"name"`
	Scenario string `json:"scenario"`
}

type Record struct {
	ID           string          `json:"id"`
	Preset       Preset          `json:"preset"`
	StartedAt    time.Time       `json:"started_at"`
	Passed       bool            `json:"passed"`
	Detail       string          `json:"detail"`
	ElapsedMS    int64           `json:"elapsed_ms"`
	DiagnosticID string          `json:"diagnostic_id,omitempty"`
	Evidence     json.RawMessage `json:"evidence,omitempty"`
}

type FileStore struct {
	mu   sync.Mutex
	path string
}

// ErrInvalidRecord means the submitted values cannot identify a valid simulator run.
var ErrInvalidRecord = errors.New("invalid simulator run")

func NewFileStore(dataDir string) *FileStore {
	return &FileStore{path: filepath.Join(dataDir, "simulator-runs.json")}
}

func (store *FileStore) List(summary bool) ([]Record, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	records, err := store.read()
	if err == nil && summary {
		for i := range records {
			records[i].Evidence = nil
		}
	}
	return records, err
}

func (record *Record) prepare() bool {
	record.Preset.Name = strings.TrimSpace(record.Preset.Name)
	if record.Preset.Version != 1 || record.Preset.Name == "" || utf8.RuneCountInString(record.Preset.Name) > 80 ||
		!scenarioName.MatchString(record.Preset.Scenario) || record.StartedAt.IsZero() ||
		record.ElapsedMS < 0 || len(record.Detail) > 8192 || (record.DiagnosticID != "" && !diagnosticRunID.MatchString(record.DiagnosticID)) {
		return false
	}
	record.StartedAt = record.StartedAt.UTC()
	key := record.StartedAt.Format(time.RFC3339Nano) + "\x00" + record.Preset.Scenario + "\x00" + record.Preset.Name
	digest := sha256.Sum256([]byte(key))
	record.ID = hex.EncodeToString(digest[:12])
	return true
}

// read is always called with mu held.
func (store *FileStore) read() ([]Record, error) {
	records := []Record{}
	file, err := os.Open(store.path)
	if errors.Is(err, os.ErrNotExist) {
		return records, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	decoder := json.NewDecoder(io.LimitReader(file, maxRuns*(MaxRecordBytes+4096)))
	if err := decoder.Decode(&records); err != nil {
		return nil, err
	}
	return records, nil
}

// Save applies the retention policy. Retries of a retained run return the
// original record rather than replacing its evidence or echoing unsaved data.
func (store *FileStore) Save(record Record) (Record, error) {
	if !record.prepare() {
		return Record{}, ErrInvalidRecord
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	records, err := store.read()
	if err != nil {
		return Record{}, err
	}
	for _, previous := range records {
		if previous.ID == record.ID {
			return previous, nil
		}
	}
	records = append(records, record)
	sort.SliceStable(records, func(i, j int) bool { return records[i].StartedAt.After(records[j].StartedAt) })
	if len(records) > maxRuns {
		records = records[:maxRuns]
	}
	file, err := os.CreateTemp(filepath.Dir(store.path), ".simulator-runs-*")
	if err != nil {
		return Record{}, err
	}
	defer os.Remove(file.Name())
	encoder := json.NewEncoder(file)
	encoder.SetEscapeHTML(false)
	if err := errors.Join(encoder.Encode(records), file.Close()); err != nil {
		return Record{}, err
	}
	if err := os.Rename(file.Name(), store.path); err != nil {
		return Record{}, err
	}
	return record, nil
}
