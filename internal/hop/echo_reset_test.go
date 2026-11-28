package hop

import (
	"net"
	"testing"
	"time"
)

// #120: after a reset no echo reply is counted without its send.

var resetEchoIP = net.ParseIP("192.0.2.7")

const resetEchoTTL = 4

// echoReply is what the TUI and report mode do with an echo reply: drop it
// when its send is not counted, otherwise add it to the hop.
func echoReply(tbl *Table, sentAt time.Time) bool {
	if tbl.EchoReplyUncounted(resetEchoIP, resetEchoTTL, sentAt) {
		return false
	}
	return tbl.GetOrCreate(resetEchoTTL).AddSample(resetEchoIP, time.Millisecond, 0, KindEcho)
}

func ttlReply(tbl *Table) {
	tbl.GetOrCreate(resetEchoTTL).AddSample(resetEchoIP, time.Millisecond, 0, KindICMPTTL)
}

// resetEchoNode returns the node's live echo counts, or zero if it has none.
func resetEchoNode(t *testing.T, tbl *Table) ProbeStats {
	t.Helper()
	h := tbl.Get(resetEchoTTL)
	if h == nil {
		return ProbeStats{}
	}
	for _, n := range h.GetNodes() {
		if n.GetIP().Equal(resetEchoIP) {
			return n.EchoStats()
		}
	}
	return ProbeStats{}
}

// tableWithEchoedNode is a table after one closed round in which the node
// answered its TTL probe and its echo.
func tableWithEchoedNode(t *testing.T) *Table {
	t.Helper()
	tbl := NewTable(30)
	tbl.MarkRoundSent(resetEchoTTL, 1)
	ttlReply(tbl)
	at := time.Now()
	if !tbl.NoteEchoSent(resetEchoIP, resetEchoTTL, at) {
		t.Fatal("echo to a node in the table was not counted")
	}
	if !echoReply(tbl, at) {
		t.Fatal("reply to a counted echo was dropped")
	}
	tbl.Get(resetEchoTTL).MarkRoundEnd()
	return tbl
}

// The issue's case. The reset comes while a round is open. Its echoes go out
// after the reset, to the targets the tracer was given before it; the reset
// cleared their node, so their sends are not counted. One reply is slower
// than the round delay: it arrives after the next round's TTL reply has made
// the node again, and it must not be counted.
func TestTableReset_LateReplyToAnEchoTheResetLeftUncountedIsDropped(t *testing.T) {
	for _, endDrain := range []struct {
		name string
		end  func(tbl *Table)
	}{
		{"drain ended by the round end", func(tbl *Table) { tbl.Get(resetEchoTTL).MarkRoundEnd() }},
		{"drain ended by the next round's send", func(tbl *Table) {}},
	} {
		t.Run(endDrain.name, func(t *testing.T) {
			tbl := tableWithEchoedNode(t)
			tbl.MarkRoundSent(resetEchoTTL, 1) // round 2 is open
			tbl.ResetAll()

			echoAt := time.Now()
			if tbl.NoteEchoSent(resetEchoIP, resetEchoTTL, echoAt) {
				t.Fatal("echo to a node the reset cleared was counted")
			}
			endDrain.end(tbl)
			tbl.MarkRoundSent(resetEchoTTL, 1) // round 3
			ttlReply(tbl)                      // makes the node again

			if echoReply(tbl, echoAt) {
				t.Error("late reply to the uncounted echo was counted")
			}
			got := resetEchoNode(t, tbl)
			if got.Sent != 0 || got.Received != 0 {
				t.Errorf("echo counts = %d/%d sent/received, want 0/0", got.Sent, got.Received)
			}

			// The node's own echoes from here on count as before.
			at := time.Now()
			if !tbl.NoteEchoSent(resetEchoIP, resetEchoTTL, at) {
				t.Fatal("echo sent after the node was made again was not counted")
			}
			if !echoReply(tbl, at) {
				t.Error("its reply was dropped")
			}
			if echoReply(tbl, echoAt) {
				t.Error("the uncounted echo's reply was counted on a second arrival")
			}
			got = resetEchoNode(t, tbl)
			if got.Sent != 1 || got.Received != 1 {
				t.Errorf("echo counts = %d/%d sent/received, want 1/1", got.Sent, got.Received)
			}
		})
	}
}

// An echo sent before the reset: its send was counted in what the reset
// cleared, or reaches the table after the reset and is not counted. Its reply
// is not counted either, however late.
func TestTableReset_EchoSentBeforeTheResetIsNotCounted(t *testing.T) {
	t.Run("send counted before the reset, reply after", func(t *testing.T) {
		tbl := tableWithEchoedNode(t)
		tbl.MarkRoundSent(resetEchoTTL, 1)
		ttlReply(tbl)
		echoAt := time.Now()
		if !tbl.NoteEchoSent(resetEchoIP, resetEchoTTL, echoAt) {
			t.Fatal("echo before the reset was not counted")
		}
		tbl.Get(resetEchoTTL).MarkRoundEnd()
		tbl.ResetAll()
		tbl.MarkRoundSent(resetEchoTTL, 1)
		ttlReply(tbl)
		if echoReply(tbl, echoAt) {
			t.Error("reply to an echo sent before the reset was counted")
		}
		if got := resetEchoNode(t, tbl); got.Sent != 0 || got.Received != 0 {
			t.Errorf("echo counts = %d/%d sent/received, want 0/0", got.Sent, got.Received)
		}
	})
	t.Run("send reaches the table after the reset", func(t *testing.T) {
		tbl := tableWithEchoedNode(t)
		echoAt := time.Now()
		time.Sleep(time.Millisecond)
		tbl.ResetAll()
		tbl.MarkRoundSent(resetEchoTTL, 1)
		ttlReply(tbl)
		if tbl.NoteEchoSent(resetEchoIP, resetEchoTTL, echoAt) {
			t.Error("echo sent before the reset was counted after it")
		}
		if echoReply(tbl, echoAt) {
			t.Error("its reply was counted")
		}
		if got := resetEchoNode(t, tbl); got.Sent != 0 || got.Received != 0 {
			t.Errorf("echo counts = %d/%d sent/received, want 0/0", got.Sent, got.Received)
		}
	})
}

// The send is counted only once the packet has left, so a fast reply can
// reach the table before its send does. It is counted, and so is the send.
func TestTableReset_FastReplyBeforeItsSendIsCounted(t *testing.T) {
	for _, reset := range []bool{false, true} {
		tbl := tableWithEchoedNode(t)
		if reset {
			tbl.ResetAll()
		}
		tbl.MarkRoundSent(resetEchoTTL, 1)
		ttlReply(tbl)
		at := time.Now()
		if !echoReply(tbl, at) {
			t.Errorf("reset=%v: reply that came before its send was dropped", reset)
		}
		if !tbl.NoteEchoSent(resetEchoIP, resetEchoTTL, at) {
			t.Errorf("reset=%v: send that came after its reply was not counted", reset)
		}
		want := 1
		if !reset {
			want = 2
		}
		if got := resetEchoNode(t, tbl); got.Sent != want || got.Received != want {
			t.Errorf("reset=%v: echo counts = %d/%d sent/received, want %d/%d", reset, got.Sent, got.Received, want, want)
		}
	}
}

// Without a send time neither rule applies: the echo is counted, or not, by
// whether its node is there, as before.
func TestTableReset_UnknownSendTime(t *testing.T) {
	tbl := tableWithEchoedNode(t)
	tbl.ResetAll()
	if tbl.NoteEchoSent(resetEchoIP, resetEchoTTL, time.Time{}) {
		t.Error("echo to a cleared node was counted")
	}
	tbl.MarkRoundSent(resetEchoTTL, 1)
	ttlReply(tbl)
	if tbl.EchoReplyUncounted(resetEchoIP, resetEchoTTL, time.Time{}) {
		t.Error("reply with no send time was judged uncounted")
	}
	if !tbl.NoteEchoSent(resetEchoIP, resetEchoTTL, time.Time{}) {
		t.Error("echo to a node in the table was not counted")
	}
}

// Without a reset, an echo whose node is not in the table leaves its reply
// uncounted too, and nothing else changes.
func TestTable_EchoToAnUnknownNode(t *testing.T) {
	tbl := NewTable(30)
	at := time.Now()
	if tbl.NoteEchoSent(resetEchoIP, resetEchoTTL, at) {
		t.Fatal("echo to a node not in the table was counted")
	}
	if tbl.Get(resetEchoTTL) != nil {
		t.Error("noting the echo made a hop")
	}
	other := net.ParseIP("192.0.2.8")
	if tbl.EchoReplyUncounted(other, resetEchoTTL, at) || tbl.EchoReplyUncounted(resetEchoIP, resetEchoTTL+1, at) {
		t.Error("a reply from another node or TTL was matched to the echo")
	}
	if !tbl.EchoReplyUncounted(resetEchoIP, resetEchoTTL, at) {
		t.Error("the echo's reply was not judged uncounted")
	}
}

// The record of uncounted echoes is bounded; the oldest goes first.
func TestTable_UncountedEchoesAreBounded(t *testing.T) {
	tbl := NewTable(30)
	base := time.Now()
	for i := 0; i <= maxUncountedEchoes; i++ {
		tbl.NoteEchoSent(resetEchoIP, resetEchoTTL, base.Add(time.Duration(i)))
	}
	if n := len(tbl.uncountedEchoes); n != maxUncountedEchoes {
		t.Errorf("record holds %d echoes, want %d", n, maxUncountedEchoes)
	}
	if tbl.EchoReplyUncounted(resetEchoIP, resetEchoTTL, base) {
		t.Error("the oldest echo is still remembered")
	}
	if !tbl.EchoReplyUncounted(resetEchoIP, resetEchoTTL, base.Add(maxUncountedEchoes)) {
		t.Error("the newest echo was forgotten")
	}
}
