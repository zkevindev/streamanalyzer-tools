package offline

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"streamanalyzer/internal/models"
)

// Stage a worker before it begins parsing so cancellation and persistence can be
// checked deterministically, independent of parser speed or scheduler timing.
func TestManagerCloseWaitsForWorker(t *testing.T) {
	dir := t.TempDir()
	m := NewManager(dir)
	req := &models.OfflineTaskRequest{Mode: models.OfflineModePCAP, ServerPort: 1935}
	task, _, err := m.CreateTask(req, "in.pcap")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.tasks[task.ID].Status = models.OfflineStatusRunning
	m.running[task.ID] = &runningEntry{ctx: ctx, cancel: cancel, done: make(chan struct{})}
	limit, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	finished := make(chan error, 1)
	go func() { finished <- m.Close(limit) }()
	select {
	case <-ctx.Done():
	case <-limit.Done():
		t.Fatal("worker not canceled")
	}
	select {
	case err := <-finished:
		t.Fatalf("shutdown returned before worker: %v", err)
	default:
	}
	if _, _, err := m.CreateTask(req, "next.pcap"); !errors.Is(err, errManagerClosed) {
		t.Fatalf("create after close: %v", err)
	}
	if _, err := m.ReparseTask(task.ID); !errors.Is(err, errManagerClosed) {
		t.Fatalf("reparse after close: %v", err)
	}
	m.run(ctx, task.ID)
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "offline", task.ID, "task.json"))
	if err != nil {
		t.Fatal(err)
	}
	var persisted models.OfflineTask
	if err := json.Unmarshal(b, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.Status != models.OfflineStatusCanceled || persisted.FinishedAt.IsZero() {
		t.Fatalf("not finalized: %+v", persisted)
	}
}
