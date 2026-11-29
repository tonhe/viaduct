//go:build !darwin

package probe

import (
	"net"
	"strings"
	"testing"
)

// Off macOS the TCP listener reads the raw socket the probes are sent on, and
// nothing else is opened.
func TestOpenTCPSource_IsTheRawSendSocket(t *testing.T) {
	var logged []string
	cfg := DefaultConfig()
	cfg.Debugf = func(format string, args ...any) {
		logged = append(logged, format)
		for _, a := range args {
			if s, ok := a.(string); ok {
				logged = append(logged, s)
			}
		}
	}
	tr := NewTracer(net.ParseIP("192.0.2.1"), cfg)
	raw := &senderConn{}
	src, cleanup, err := tr.tcpSource(raw)
	if err != nil {
		t.Fatalf("tcpSource: %v", err)
	}
	if src != tcpSegmentSource(raw) {
		t.Errorf("source = %T %p, want the raw socket %p", src, src, raw)
	}
	cleanup() // nothing to close; must not panic
	if !strings.Contains(strings.Join(logged, " "), "raw TCP send socket") {
		t.Errorf("debug log does not say where replies are read from: %q", logged)
	}
}

// On FreeBSD, OpenBSD and NetBSD TCP mode stops with an error that says it is
// not supported there and names the modes that are; on the other systems
// this file builds for, the raw send socket is read as before (viaduct#211).
func TestOpenTCPSource_OtherBSDsRefuseTCPMode(t *testing.T) {
	for _, tc := range []struct {
		goos, name string
	}{
		{"freebsd", "FreeBSD"},
		{"openbsd", "OpenBSD"},
		{"netbsd", "NetBSD"},
	} {
		t.Run(tc.goos, func(t *testing.T) {
			old := tcpSourceGOOS
			tcpSourceGOOS = tc.goos
			t.Cleanup(func() { tcpSourceGOOS = old })

			tr := NewTracer(net.ParseIP("192.0.2.1"), DefaultConfig())
			src, cleanup, err := tr.tcpSource(&senderConn{})
			if err == nil {
				t.Fatal("tcpSource opened a source")
			}
			if src != nil {
				t.Errorf("source = %v, want none", src)
			}
			cleanup() // tcpSource always returns one that can be called
			for _, want := range []string{"TCP mode is not supported on " + tc.name, "-P udp", "-P icmp"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not contain %q", err, want)
				}
			}
		})
	}
	for _, goos := range []string{"linux", "windows"} {
		t.Run(goos, func(t *testing.T) {
			old := tcpSourceGOOS
			tcpSourceGOOS = goos
			t.Cleanup(func() { tcpSourceGOOS = old })

			tr := NewTracer(net.ParseIP("192.0.2.1"), DefaultConfig())
			raw := &senderConn{}
			src, _, err := tr.tcpSource(raw)
			if err != nil || src != tcpSegmentSource(raw) {
				t.Errorf("tcpSource = %v, %v; want the raw send socket", src, err)
			}
		})
	}
}
