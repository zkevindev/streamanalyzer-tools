package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDesktopUpdateRequiresSelectedVersionAndConfirmation(t *testing.T) {
	const next = "v2.1.0"
	var attempts atomic.Int32
	restarted := make(chan struct{}, 1)
	u := newDesktopUpdates(t.Context(), "v2.0.0", true, func(context.Context) (*desktopRelease, error) {
		return &desktopRelease{
			view: updateReleaseView{Version: next, Notes: "<script>plain release notes</script>"},
			install: func(_ context.Context, progress func(int64, int64)) error {
				progress(7, 7)
				if attempts.Add(1) == 1 {
					return errors.New("signature verification failed")
				}
				return nil
			},
		}, nil
	}, func() { restarted <- struct{}{} })
	t.Cleanup(u.close)
	shell := Shell{App: &App{updates: u, updateToken: "test-update-token"}}
	request := func(method, path, token, body string, want int) updateView {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set(updateHeader, token)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		shell.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s got %d: %s", method, path, w.Code, w.Body)
		}
		var out updateView
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	post := func(action, body string, want int) updateView {
		t.Helper()
		return request("POST", "/desktop-update/"+action, shell.App.updateToken, body, want)
	}
	wait := func(phase string) updateView {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			out := request("GET", "/desktop-update", shell.App.updateToken, "", 200)
			if out.Phase == phase {
				return out
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("did not reach %s: %+v", phase, u.snapshot())
		return updateView{}
	}
	const confirm = `{"version":"v2.1.0","confirmed":true}`
	request("GET", "/desktop-update", "", "", 403)
	request("POST", "/desktop-update/check", "", "", 403)
	request("GET", "/desktop-update/install", shell.App.updateToken, "", 405)
	post("install", confirm, 409)
	post("check", "", 202)
	if release := wait("available").Release; release == nil || release.Version != next || release.Notes != "<script>plain release notes</script>" {
		t.Fatalf("unexpected release: %+v", release)
	}
	post("install", `{"version":"v2.0.0","confirmed":true}`, 409)
	post("install", `{"version":"v2.1.0"}`, 400)
	request("POST", "/desktop-update/install", "wrong", confirm, 403)
	if attempts.Load() != 0 {
		t.Fatal("install invoked without confirmation")
	}
	post("install", confirm, 202)
	if got := wait("available"); got.Error != "signature verification failed" {
		t.Fatalf("failed installation not reported: %+v", got)
	}
	select {
	case <-restarted:
		t.Fatal("relaunched after verification failed")
	default:
	}
	post("install", confirm, 202)
	if got := wait("restarting"); got.Received != 7 || got.Total != 7 {
		t.Fatalf("progress not reported: %+v", got)
	}
	select {
	case <-restarted:
	case <-time.After(time.Second):
		t.Fatal("verified installation did not relaunch")
	}
}

func TestDesktopUpdateDisabled(t *testing.T) {
	u := newDesktopUpdates(t.Context(), "dev", false, nil, nil)
	t.Cleanup(u.close)
	if u.snapshot().Phase != "disabled" || u.begin("check", "") == nil {
		t.Fatal("unsigned build should not check for signed updates")
	}
}

func TestDesktopUpdateKeepsExplicitDataDirectoryFromLegacyRelease(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(t.TempDir(), "launch.json")
	record := updateRelaunch{Directory: dir, From: "v2.0.0", To: "v2.1.0", Expires: time.Now().Add(time.Minute)}
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(marker, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := resumeUpdateDirectory(marker, "v9.0.0"); got != "" {
		t.Fatal("unrelated version consumed restart options")
	}
	if got := resumeUpdateDirectory(marker, record.To); got != dir || resumeUpdateDirectory(marker, record.To) != "" {
		t.Fatalf("restart options not consumed exactly once: %q", got)
	}
}
