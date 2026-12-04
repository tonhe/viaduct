package tui

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

// failingCloser is an export file whose close fails, as a delayed write error
// on a full disk or a network filesystem does.
type failingCloser struct {
	bytes.Buffer
	closeErr error
	closed   bool
}

func (f *failingCloser) Close() error {
	f.closed = true
	return f.closeErr
}

// An export whose file cannot be closed cleanly reports the close error, not
// "Exported to" (viaduct#346).
func TestWriteAndClose(t *testing.T) {
	errWrite := errors.New("write failed")
	errClose := errors.New("no space left on device")
	cases := []struct {
		name     string
		writeErr error
		closeErr error
		want     error
	}{
		{"clean", nil, nil, nil},
		{"close fails", nil, errClose, errClose},
		{"write fails", errWrite, nil, errWrite},
		{"both fail: the write's error wins", errWrite, errClose, errWrite},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &failingCloser{closeErr: tc.closeErr}
			err := writeAndClose(f, func(w io.Writer) error {
				_, _ = io.WriteString(w, "{}")
				return tc.writeErr
			})
			if !f.closed {
				t.Error("file not closed")
			}
			if tc.want == nil {
				if err != nil {
					t.Fatalf("err = %v, want nil", err)
				}
				return
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}

			m, _ := newTestModel().onExportDone(ExportDoneMsg{Path: "via-x.json", Err: err})
			if strings.Contains(m.exportStatusMsg, "Exported to") {
				t.Errorf("status = %q, want no %q", m.exportStatusMsg, "Exported to")
			}
			if !strings.HasPrefix(m.exportStatusMsg, "Export failed: ") || !strings.Contains(m.exportStatusMsg, tc.want.Error()) {
				t.Errorf("status = %q, want %q with the error", m.exportStatusMsg, "Export failed: ")
			}
		})
	}
}
