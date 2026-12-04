package main

import (
	"context"
	"net"
	"strings"
	"testing"

	"github.com/tonhe/viaduct/internal/probe"
)

// switchingTracer plays a -P auto trace that falls back to ICMP: rounds of
// UDP probes nobody answers, a round open at the switch, the switch, then
// rounds in ICMP mode, as probe.Tracer does (viaduct#400).
type switchingTracer struct {
	scriptedTracer
	cfg        probe.Config
	udp, icmp  [][]scriptedProbe
	openAtTTLs int
}

func (s *switchingTracer) Run(ctx context.Context, out chan<- probe.Result) error {
	s.rounds = s.udp
	if err := s.scriptedTracer.Run(ctx, out); err != nil {
		return err
	}
	// The round open at the switch: its probes are sent, and it is never
	// closed.
	for ttl := 1; ttl <= s.openAtTTLs; ttl++ {
		s.onRound.(probe.RoundTypeMarker).MarkRoundSentByType(ttl, 1, 3)
	}
	s.cfg.OnProtocolSwitch("icmp")
	s.rounds = s.icmp
	return s.scriptedTracer.Run(ctx, out)
}

// Report mode resets every hop's counts at the auto fallback: the UDP probes
// of the rounds before the switch are not counted as loss, and the debug log
// records the switch (viaduct#400).
func TestCollectReport_AutoFallbackResetsCounts(t *testing.T) {
	const hops = 3
	udpRound := func() []scriptedProbe {
		var r []scriptedProbe
		for ttl := 1; ttl <= hops; ttl++ {
			r = append(r, scriptedProbe{ttl: ttl, pt: probe.ProbeICMPTTL})
			for flow := 0; flow < 3; flow++ {
				r = append(r, scriptedProbe{ttl: ttl, pt: probe.ProbeUDPTTL, flow: flow})
			}
		}
		return r
	}
	icmpRound := func() []scriptedProbe {
		var r []scriptedProbe
		for ttl := 1; ttl < hops; ttl++ {
			r = append(r, scriptedProbe{ttl: ttl, pt: probe.ProbeICMPTTL, from: scriptRouter(ttl)})
		}
		return append(r, scriptedProbe{ttl: hops, pt: probe.ProbeICMPTTL, from: scriptTarget})
	}
	st := &switchingTracer{
		udp:        [][]scriptedProbe{udpRound(), udpRound()},
		icmp:       [][]scriptedProbe{icmpRound(), icmpRound(), icmpRound()},
		openAtTTLs: hops,
	}
	orig := newTracer
	newTracer = func(_ net.IP, cfg probe.Config) tracerIface {
		st.cfg = cfg
		return st
	}
	t.Cleanup(func() { newTracer = orig })

	sink := &lineSink{}
	cfg := scriptCfg("udp", 6, sink)
	table, _, _, _, err := collectReport(net.ParseIP(scriptTarget), cfg, reportOpts{noASN: true})
	if err != nil {
		t.Fatal(err)
	}
	for ttl := 1; ttl <= hops; ttl++ {
		h := table.Get(ttl)
		if h == nil {
			t.Fatalf("hop %d missing", ttl)
		}
		sent, recv := h.ProbeCounts()
		if sent != 3 || recv != 3 {
			t.Errorf("hop %d: %d of %d probes answered, want 3 of 3: the UDP rounds before the switch are counted", ttl, recv, sent)
		}
		if got := h.Rounds(); got != 3 {
			t.Errorf("hop %d: %d rounds, want the 3 after the switch", ttl, got)
		}
	}

	sink.mu.Lock()
	defer sink.mu.Unlock()
	var switched, round4 bool
	for _, l := range sink.lines {
		if strings.Contains(l, "round 3: no reply to any probe, switched to ICMP") {
			switched = true
		}
		if strings.Contains(l, "round 4: took") {
			round4 = true
			if strings.Contains(l, "udp-ttl") {
				t.Errorf("a round line after the switch still names UDP probes: %s", l)
			}
		}
	}
	if !switched {
		t.Errorf("the debug log has no line for the switch:\n%s", strings.Join(sink.lines, "\n"))
	}
	if !round4 {
		t.Errorf("the first round after the switch is not round 4 in the debug log:\n%s", strings.Join(sink.lines, "\n"))
	}
}
