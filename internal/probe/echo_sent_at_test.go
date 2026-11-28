package probe

import (
	"net"
	"testing"
	"time"
)

// An echo's reply carries the send time its echo-sent callback was given
// (#120): the hop table matches the two by it, so a reply can be told to
// answer a send the table did not count, whichever of the two it sees first.
func TestEchoTier_ReplyCarriesTheSendTimeOfItsCallback(t *testing.T) {
	tr := newListenTracer()
	tr.cfg.EchoID = 0xE00E
	tr.cfg.ProbeDelay = 0
	hops := []net.IP{net.ParseIP("192.0.2.10"), net.ParseIP("192.0.2.11")}
	tr.SubmitEchoTargets([]EchoTarget{{IP: hops[0], TTL: 2}, {IP: hops[1], TTL: 3}})

	sentAt := map[string]time.Time{}
	tr.SetOnEchoSent(func(ip net.IP, _ int, at time.Time) { sentAt[ip.String()] = at })

	before := time.Now()
	snd := &fakeSender{}
	seq := 0
	tr.sendEchoes(snd, &seq)
	pairs := echoPacketPairs(snd)
	if len(pairs) != 2 {
		t.Fatalf("sent %d echoes, want 2", len(pairs))
	}

	for i, p := range pairs {
		ip := hops[i]
		at, ok := sentAt[ip.String()]
		if !ok || at.Before(before) {
			t.Fatalf("echo to %s: callback send time %v (called %v), want one taken for this send", ip, at, ok)
		}
		r := listenOne(t, tr, marshalEchoReply(p[0], p[1]), ip.String())
		if r == nil || r.ProbeType != ProbeICMPEcho || !r.IP.Equal(ip) {
			t.Fatalf("echo to %s: result = %+v, want its echo reply", ip, r)
		}
		if !r.SentAt.Equal(at) {
			t.Errorf("echo to %s: reply SentAt = %v, want the callback's %v", ip, r.SentAt, at)
		}
	}
}
