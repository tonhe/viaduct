//go:build !darwin

package probe

import (
	"net"
	"runtime"
)

// tcpSourceGOOS is the system openTCPSource decides for. A test sets it to
// check the other BSDs' refusal on Linux.
var tcpSourceGOOS = runtime.GOOS

// openTCPSource returns where the TCP listener reads replies from on this
// platform: the raw TCP socket the probes are sent on. Nothing else is
// opened, so there is nothing to close.
//
// On Linux the kernel delivers a copy of every incoming TCP segment to that
// socket. With IPV6_CHECKSUM set on it (checksum6.go) the kernel also checks
// the checksum of what it delivers and discards a segment that fails.
//
// On FreeBSD, OpenBSD and NetBSD the kernel, like macOS's, is expected to
// deliver none of them, so the destination would show as lost: the trace
// stops with a tcpUnsupportedError instead (viaduct#211).
func (t *Tracer) openTCPSource(rawConn net.PacketConn) (tcpSegmentSource, func(), error) {
	if name, unsupported := rawTCPUnsupported[tcpSourceGOOS]; unsupported {
		return nil, nil, &tcpUnsupportedError{system: name}
	}
	t.debugf("tcp receive: reading replies from the raw TCP send socket")
	return rawConn, nil, nil
}

// rawTCPUnsupported are the systems, by GOOS, where TCP mode cannot see the
// destination's replies, with the name the error gives each.
var rawTCPUnsupported = map[string]string{
	"freebsd": "FreeBSD",
	"openbsd": "OpenBSD",
	"netbsd":  "NetBSD",
}

// tcpUnsupportedError says TCP mode is not supported on this system and
// which modes are.
type tcpUnsupportedError struct{ system string }

func (e *tcpUnsupportedError) Error() string {
	return "TCP mode is not supported on " + e.system +
		": its kernel does not hand the destination's replies to the raw TCP socket, so the destination would show as lost. Use -P udp or -P icmp instead"
}
