package main

import (
	"github.com/tonhe/viaduct/internal/dest"
	"github.com/tonhe/viaduct/internal/probe"
)

// stubDest gives a stand-in tracer the destination tracking probe.Tracer
// does: it notes the TTL-limited replies the stub sends and closes a round
// before the stub calls OnRoundEnd, so DestinationTTL returns what the real
// tracer would at that point (viaduct#334).
type stubDest struct {
	dest dest.Tracker
}

// note records r as the tracer's listener does for a matched reply.
func (s *stubDest) note(r probe.Result) {
	if r.ProbeType == probe.ProbeICMPEcho {
		return
	}
	f := dest.Flow{Kind: int(r.ProbeType), ID: r.FlowID, Aux: r.ProbeType == probe.ProbeICMPTTL}
	if r.IsTarget {
		s.dest.Target(f, r.TTL)
	} else {
		s.dest.Router(f, r.TTL)
	}
}

// endRound closes the round, as the tracer does before OnRoundEnd.
func (s *stubDest) endRound() { s.dest.EndRound(0, 0) }

func (s *stubDest) DestinationTTL() int { return s.dest.TTL() }
