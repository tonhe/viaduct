package main

import (
	"net"
	"testing"
	"time"

	"github.com/tonhe/viaduct/internal/hop"
	"github.com/tonhe/viaduct/internal/probe"
)

// Report mode takes the TUI's rule (#120): the tracer takes its echo send
// IDs from the table, and an echo reply is counted with its send, not when
// the table could not count the send.
func TestRecordResult_EchoReplyIsCountedOnlyWithItsSend(t *testing.T) {
	ip := net.ParseIP("192.0.2.5")
	table := hop.NewTable(30)
	stub := &stubTracer{}
	wireEchoTier(stub, table)
	if stub.nextSendID == nil || stub.onEchoSent == nil {
		t.Fatal("wireEchoTier did not give the tracer its send IDs and echo-sent callback")
	}
	echo := func(id uint64) probe.Result {
		return probe.Result{TTL: 2, IP: ip, RTT: time.Millisecond, ProbeType: probe.ProbeICMPEcho, EchoSendID: id}
	}

	// Sent before the node is in the table: the send is not counted, so its
	// reply is dropped.
	early := stub.nextSendID()
	stub.onEchoSent(ip, 2, early)
	recordResult(table, probe.Result{TTL: 2, IP: ip, RTT: time.Millisecond, ProbeType: probe.ProbeICMPTTL})
	recordResult(table, echo(early))

	// An echo to the node: counted, and so is its reply.
	id := stub.nextSendID()
	if id <= early {
		t.Fatalf("send ID %d after %d", id, early)
	}
	stub.onEchoSent(ip, 2, id)
	recordResult(table, echo(id))

	n := table.Get(2).PrimaryNode()
	if e := n.EchoStats(); e.Sent != 1 || e.Received != 1 {
		t.Errorf("echo sent/received = %d/%d, want 1/1", e.Sent, e.Received)
	}
}
