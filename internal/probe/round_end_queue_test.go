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
// queued when the signal fires, so a consumer that placed the destination
// from the results it has read would count that reply in its next round.
// The consumer reads the tracer's TTL instead (DestinationTTL). Here it reads
// nothing until the signal: at the first round end DestinationTTL is TTL 6,
// from replies that are all still in the channel.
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
		ends = append(ends, atEnd{len(results), tr.DestinationTTL()})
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

// DestinationTTL is read from the round-end callback's goroutine in report
// mode and from the TUI's sender, while the tracer's own goroutines note
// replies and close rounds. Run with -race.
func TestDestinationTTL_SafeFromAnotherGoroutine(t *testing.T) {
	cfg := DefaultConfig()
	cfg.IPVersion = 4
	cfg.Protocol = NewICMPProtocol(cfg)
	cfg.MaxHops = 10
	cfg.FirstTTL = 1
	cfg.NumPaths = 1
	cfg.ProbeDelay = 0
	cfg.RoundDelay = 5 * time.Millisecond
	cfg.Timeout = 50 * time.Millisecond
	cfg.MaxRounds = 5
	target := net.ParseIP("192.0.2.1")
	cfg.TargetIP = target

	conn := newFakeConn()
	snd := &answeringSender{sent: make(map[int][]int), conn: conn, target: target,
		answer: func(_, ttl int) bool { return ttl >= 6 }}
	tr := NewTracer(target, cfg)
	tr.newSender = func(context.Context, ProbeProtocol, chan<- Result) (probeSender, func(), error) {
		return snd, nil, nil
	}
	results := make(chan Result, 256)
	var atEnd []int
	tr.SetOnRoundEnd(func() {
		atEnd = append(atEnd, tr.DestinationTTL())
		snd.endRound()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	stop := make(chan struct{})
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		for {
			select {
			case <-stop:
				return
			case <-results:
			default:
				_ = tr.DestinationTTL()
			}
		}
	}()
	go tr.listen(ctx, conn, results)
	if err := tr.run(ctx, nil, results); err != nil {
		t.Fatalf("run: %v", err)
	}
	close(stop)
	<-readerDone
	if len(atEnd) == 0 {
		t.Fatal("OnRoundEnd was never called")
	}
	for i, ttl := range atEnd {
		if ttl != 6 {
			t.Errorf("round %d end: DestinationTTL = %d, want 6", i+1, ttl)
		}
	}
}
