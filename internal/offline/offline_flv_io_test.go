package offline

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"streamanalyzer/internal/models"
)

func TestCanceledFLVDoesNotPublishReport(t *testing.T) {
	dir := t.TempDir()
	m := NewManager(dir)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	m.running["canceled"] = &runningEntry{ctx: ctx}
	s := &models.OfflineSummary{}
	err := m.runFLV(&models.OfflineTask{ID: "canceled", InputPath: flvFixture()}, dir, s)
	if !errors.Is(err, context.Canceled) || len(s.Flows) != 0 {
		t.Fatalf("canceled read published %+v, err=%v", s, err)
	}
}

func TestFLVSignedCompositionOffsets(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "signed.flv")
	s := &models.OfflineSummary{}
	if err := writeLegacyFLV(input, buildAVCC(baselineSPS(320, 240), []byte{0x68, 0xce, 0x06, 0xe2}), 80, -20); err != nil {
		t.Fatal(err)
	}
	if err := NewManager(dir).runFLV(&models.OfflineTask{InputPath: input}, dir, s); err != nil {
		t.Fatal(err)
	}
	want := [][3]int64{{0, 80, 80}, {40, 20, -20}}
	n := 0
	for _, f := range s.Flows[0].FrameDetails {
		if f.MediaType == "video" {
			got := [3]int64{f.DTS, f.PTS, f.CTS}
			if n >= len(want) || got != want[n] {
				t.Fatalf("video %d DTS/PTS/CTS %v", n, got)
			}
			n++
		}
	}
	if n != len(want) {
		t.Fatalf("got %d video frames", n)
	}
}

type failingTrack struct {
	writeErr, closeErr error
	closed             int
}

func (w *failingTrack) Write([]byte) (int, error) { return 0, w.writeErr }
func (w *failingTrack) Close() error              { w.closed++; return w.closeErr }

func TestFLVFinishesBothTracksOnWriteError(t *testing.T) {
	a := &failingTrack{writeErr: io.ErrShortWrite}
	v := &failingTrack{closeErr: os.ErrClosed}
	e := flvExtractor{audioOut: &flvOutput{bufio.NewWriter(a), a}, videoOut: &flvOutput{bufio.NewWriter(v), v}}
	if _, err := e.audioOut.Write([]byte{1}); err != nil {
		t.Fatal(err)
	}
	err := e.close()
	if !errors.Is(err, io.ErrShortWrite) || !errors.Is(err, os.ErrClosed) {
		t.Fatalf("lost flush/close error: %v", err)
	}
	if err := e.close(); err != nil || a.closed != 1 || v.closed != 1 {
		t.Fatalf("closed audio %d/video %d: %v", a.closed, v.closed, err)
	}
}
