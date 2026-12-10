package appserver

import (
	"os"
	"os/exec"
	"testing"
)

// Opt-in because Chrome with native H.264/AAC support is not present on all CI hosts.
func TestHLSPlaybackChromium(t *testing.T) {
	if os.Getenv("STREAMANALYZER_HLS_UI") != "1" {
		t.Skip("set STREAMANALYZER_HLS_UI=1 with Chrome installed")
	}
	app := testDiagnosticServer(t, t.TempDir())
	cmd := exec.CommandContext(t.Context(), "node", "testdata/hls_playback_ui.cjs", app.URL())
	if b, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("%v: %s", e, b)
	} else {
		t.Log(string(b))
	}
}
