package history

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

// Many tabs can finish runs together. The retained newest 50 must not depend
// on which goroutine wins the write lock or on a process-local cache.
func TestFileStoreConcurrentRetention(t *testing.T) {
	dir := t.TempDir()
	s := NewFileStore(dir)
	if _, err := s.Save(Record{}); !errors.Is(err, ErrInvalidRecord) {
		t.Fatalf("invalid record: %v", err)
	}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	errs := make(chan error, 6)
	for worker := 0; worker < 6; worker++ {
		go func() {
			for i := worker; i < 60; i += 6 {
				rec := Record{Preset: Preset{Version: 1, Name: "  run  ", Scenario: "hls"}, StartedAt: start.Add(time.Duration(i) * time.Second), Detail: fmt.Sprint(i)}
				if _, err := s.Save(rec); err != nil {
					errs <- err
					return
				}
			}
			errs <- nil
		}()
	}
	for range 6 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	got, err := NewFileStore(dir).List(false)
	if err != nil || len(got) != 50 {
		t.Fatalf("list: %d records, %v", len(got), err)
	}
	for i, rec := range got {
		if want := fmt.Sprint(59 - i); rec.Detail != want || rec.Preset.Name != "run" {
			t.Fatalf("record %d: %#v, expected %s", i, rec, want)
		}
	}
}
