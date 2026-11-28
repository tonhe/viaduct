package probe

import (
	"context"
	"net"
	"testing"
	"time"
)

// Item 2 of viaduct#334: the tracer closes its destination round
// (endDestinationRound) and then signals the round's end (OnRoundEnd), but
// nothing makes it wait until the results it sent on the channel have been
// read. A reply the tracer's tracker has counted for the round can still be
// queued when the signal fires, and a consumer that closes its own round on
// the signal counts that reply in its next round. Here the consumer reads
// nothing until the signal: at the first round end the tracer has placed the
// target at TTL 6 from replies that are all still in the channel.
func TestRun_RoundEndCanFireWithTheRoundsRepliesQueued(t *testing.T) {
	cfg := DefaultConfig()
	cfg.IPVersion = 4
	cfg.Protocol = NewICMPProtocol(cfg)
	cfg.MaxHops = 10
	cfg.FirstTTL = 1
	cfg.NumPaths = 1
	cfg.ProbeDelay = 0
	cfg.RoundDelay = 50 * time.Millisecond
	cfg.Timeout = 100 * time.Millisecond
	cfg.MaxRounds = 2
	target := net.ParseIP("192.0.2.1")
	cfg.TargetIP = target

	conn := newFakeConn()
	snd := &answeringSender{sent: make(map[int][]int), conn: conn, target: target,
		answer: func(_, ttl int) bool { return ttl >= 6 }}
	tr := NewTracer(target, cfg)
	tr.newSender = func(context.Context, ProbeProtocol, chan<- Result) (probeSender, func(), error) {
		return snd, nil, nil
	}
	results := make(chan Result, 64)
	type atEnd struct{ queued, tracerTTL int }
	var ends []atEnd
	tr.SetOnRoundEnd(func() {
		ends = append(ends, atEnd{len(results), tr.dest.TTL()})
		for len(results) > 0 {
			<-results
		}
		snd.endRound()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	go tr.listen(ctx, conn, results)
	if err := tr.run(ctx, nil, results); err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(ends) == 0 {
		t.Fatal("OnRoundEnd was never called")
	}
	// Round one probes TTL 1 to 10; the target answers TTL 6 to 10.
	if got := ends[0]; got.tracerTTL != 6 || got.queued != 5 {
		t.Errorf("at the first round end: tracer's destination TTL %d with %d results queued; want 6 with 5", got.tracerTTL, got.queued)
	}
}
