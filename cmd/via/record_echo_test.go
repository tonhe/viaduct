package main

import (
	"net"
	"testing"
	"time"

	"github.com/tonhe/viaduct/internal/hop"
	"github.com/tonhe/viaduct/internal/probe"
)

// Report mode takes the TUI's rule (#120): an echo reply is counted with its
// send, and not when the table could not count the send.
func TestRecordResult_EchoReplyIsCountedOnlyWithItsSend(t *testing.T) {
	ip := net.ParseIP("192.0.2.5")
	table := hop.NewTable(30)
	echo := func(at time.Time) probe.Result {
		return probe.Result{TTL: 2, IP: ip, RTT: time.Millisecond, ProbeType: probe.ProbeICMPEcho, SentAt: at}
	}

	// Noted before the node is in the table: the send is not counted, so
	// its reply is dropped.
	early := time.Now()
	if table.NoteEchoSent(ip, 2, early) {
		t.Fatal("echo to a node not in the table was counted")
	}
	recordResult(table, probe.Result{TTL: 2, IP: ip, RTT: time.Millisecond, ProbeType: probe.ProbeICMPTTL})
	recordResult(table, echo(early))

	// An echo to the node: counted, and so is its reply.
	at := time.Now()
	if !table.NoteEchoSent(ip, 2, at) {
		t.Fatal("echo to the node was not counted")
	}
	recordResult(table, echo(at))

	n := table.Get(2).PrimaryNode()
	if e := n.EchoStats(); e.Sent != 1 || e.Received != 1 {
		t.Errorf("echo sent/received = %d/%d, want 1/1", e.Sent, e.Received)
	}
}
