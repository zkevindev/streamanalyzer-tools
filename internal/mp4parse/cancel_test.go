package mp4parse

import (
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"
	"testing"

	"github.com/abema/go-mp4"
)

func TestCanceledRunDoesNotOpenInput(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := RunWithContext(ctx, Config{InputPath: filepath.Join(t.TempDir(), "not-present.mp4")})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled MP4 job: %v", err)
	}
}

type stoppingWriter struct {
	bytes.Buffer
	stop context.CancelFunc
}

func (w *stoppingWriter) Write(p []byte) (int, error) {
	w.stop()
	return w.Buffer.Write(p)
}

func TestMP4ExportStopsBetweenSamples(t *testing.T) {
	for _, name := range []string{"avc", "aac"} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			track := &mp4.Track{
				Samples: mp4.Samples{&mp4.Sample{Size: 5}, &mp4.Sample{Size: 5}},
				Chunks:  mp4.Chunks{&mp4.Chunk{SamplesPerChunk: 2}},
			}
			packet := []byte{0, 0, 0, 1, 0x65}
			r := contextReadSeeker{ctx: ctx, source: bytes.NewReader(append(bytes.Clone(packet), packet...))}
			w := &stoppingWriter{stop: cancel}
			var err error
			if name == "avc" {
				err = writeLengthPrefixedNALAnnexB(ctx, r, track, 4, w, nil, nil)
			} else {
				err = writeAACTrackADTS(ctx, r, track, []byte{0x12, 0x10}, w)
			}
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("expected cancellation during export, got %v", err)
			}
			if n := w.Len(); n == 0 || n > 12 {
				t.Fatalf("expected at most the first sample, wrote %d bytes", n)
			}
		})
	}
}

func TestReportWriterKeepsShortWrite(t *testing.T) {
	w := &reportWriter{destination: shortWriter{}}
	if _, err := w.Write([]byte("one")); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("short report write: %v", err)
	}
	if n, err := w.Write([]byte("two")); n != 0 || !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("report writer lost the original error: %d, %v", n, err)
	}
}

type shortWriter struct{}

func (shortWriter) Write([]byte) (int, error) { return 0, nil }
