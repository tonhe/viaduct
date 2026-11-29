package probe

import (
	"net"
	"testing"
)

// An echo takes its send ID before it is written, and its reply carries the
// ID its echo-sent callback was given (#120): the hop table matches the two
// by it, so a reply can be told to answer a send the table did not count,
// whichever of the two it sees first.
func TestEchoTier_ReplyCarriesTheSendIDOfItsCallback(t *testing.T) {
	tr := newListenTracer()
	tr.cfg.EchoID = 0xE00E
	tr.cfg.ProbeDelay = 0
	hops := []net.IP{net.ParseIP("192.0.2.10"), net.ParseIP("192.0.2.11")}
	tr.SubmitEchoTargets([]EchoTarget{{IP: hops[0], TTL: 2}, {IP: hops[1], TTL: 3}})

	next := uint64(40)
	tr.SetEchoSendIDs(func() uint64 { next++; return next })
	sendID := map[string]uint64{}
	tr.SetOnEchoSent(func(ip net.IP, _ int, id uint64) { sendID[ip.String()] = id })

	snd := &fakeSender{}
	seq := 0
	tr.sendEchoes(snd, &seq)
	pairs := echoPacketPairs(snd)
	if len(pairs) != 2 {
		t.Fatalf("sent %d echoes, want 2", len(pairs))
	}

	for i, p := range pairs {
		ip := hops[i]
		if want := uint64(41 + i); sendID[ip.String()] != want {
			t.Fatalf("echo to %s: callback send ID %d, want %d", ip, sendID[ip.String()], want)
		}
		r := listenOne(t, tr, marshalEchoReply(p[0], p[1]), ip.String())
		if r == nil || r.ProbeType != ProbeICMPEcho || !r.IP.Equal(ip) {
			t.Fatalf("echo to %s: result = %+v, want its echo reply", ip, r)
		}
		if r.EchoSendID != sendID[ip.String()] {
			t.Errorf("echo to %s: reply EchoSendID = %d, want the callback's %d", ip, r.EchoSendID, sendID[ip.String()])
		}
	}
}

// Without an ID source the IDs are 0, and echoes go out as before.
func TestEchoTier_NoSendIDSource(t *testing.T) {
	tr := newListenTracer()
	tr.cfg.EchoID = 0xE00E
	tr.cfg.ProbeDelay = 0
	ip := net.ParseIP("192.0.2.10")
	tr.SubmitEchoTargets([]EchoTarget{{IP: ip, TTL: 2}})
	got := uint64(99)
	tr.SetOnEchoSent(func(_ net.IP, _ int, id uint64) { got = id })
	snd := &fakeSender{}
	seq := 0
	tr.sendEchoes(snd, &seq)
	pairs := echoPacketPairs(snd)
	if len(pairs) != 1 || got != 0 {
		t.Fatalf("sent %d echoes with callback ID %d, want 1 with 0", len(pairs), got)
	}
	r := listenOne(t, tr, marshalEchoReply(pairs[0][0], pairs[0][1]), ip.String())
	if r == nil || r.EchoSendID != 0 {
		t.Fatalf("result = %+v, want an echo reply with EchoSendID 0", r)
	}
}
