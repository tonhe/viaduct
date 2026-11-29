package tui

import (
	"net"
	"time"

	"github.com/tonhe/viaduct/internal/probe"
)

// HopUpdateMsg is sent when a probe response is received.
type HopUpdateMsg struct {
	TargetIdx int
	Result    probe.Result
}

// HostnameMsg is sent when async DNS resolves a hostname.
type HostnameMsg struct {
	IP       net.IP
	Hostname string
}

// TickMsg triggers a TUI re-render.
type TickMsg time.Time

// RoundEndMsg signals the end of a probe round for stability tracking.
// DestTTL is the destination's TTL the tracer held when the round ended
// (probe.Tracer.DestinationTTL), 0 while it has not placed the target. The
// hop table takes it (hop.Table.EndRound).
type RoundEndMsg struct {
	TargetIdx int
	DestTTL   int
}

// ProbeErrorMsg is sent when the probe engine of the target at TargetIdx
// fails. It ends that target's trace, not the session, unless it was the
// last target still tracing.
type ProbeErrorMsg struct {
	TargetIdx int
	Err       error
}

// ProtocolSwitchMsg is sent when auto mode switches to a different protocol.
type ProtocolSwitchMsg struct {
	TargetIdx   int
	NewProtocol string
}

// ASNMsg is sent when an ASN lookup completes.
type ASNMsg struct {
	IP     net.IP
	Number int
	Org    string
}

// ExportDoneMsg is sent when an export file has been written.
type ExportDoneMsg struct {
	Path string
	Err  error
	// Redirected is set when, under sudo, the export went to the invoking
	// user's home because the working directory is not theirs (viaduct#187).
	Redirected bool
}

// EchoSentMsg reports one echo probe dispatched toward a known {IP, TTL}
// pair, for per-node echo sent accounting.
type EchoSentMsg struct {
	TargetIdx int
	IP        net.IP
	TTL       int
	// SendID is the echo's send ID; the reply's Result.EchoSendID is the
	// same, so the table can tell the two belong together.
	SendID uint64
}
