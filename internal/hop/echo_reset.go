package hop

import (
	"net"
	"time"
)

// An echo reply is counted only with its send (#120). A reset clears the
// nodes and their counts while echoes are still going out and replies are
// still on their way, so two kinds of echo lose their send:
//
//   - an echo sent before the reset: its send was counted, if at all, in
//     what the reset cleared;
//   - an echo sent after the reset to a node the reset cleared (the tracer
//     still holds the echo targets of the round that was open): there is no
//     node to count its send on.
//
// The reply to either is dropped, whenever it comes: within the round, when
// Hop.Reset's drain already drops it, or later, after a TTL reply has made
// the node again. Echoes are told apart by their send time, which the tracer
// gives both with the send and with the reply. The order in which the two
// reach the table plays no part, so a reply that comes before its send is
// noted is still counted.
//
// A zero send time is unknown, and neither rule applies to it.

// maxUncountedEchoes bounds the record of echoes whose send was not counted.
// One is added only for an echo sent to a node that is not in the table,
// which happens after a reset, at most an echo budget's worth each time.
// The oldest is forgotten first.
const maxUncountedEchoes = 1024

// echoSend identifies one echo send: where it went and when.
type echoSend struct {
	ttl    int
	ip     string
	sentAt int64 // UnixNano
}

func newEchoSend(ttl int, ip net.IP, sentAt time.Time) echoSend {
	return echoSend{ttl: ttl, ip: ip.String(), sentAt: sentAt.UnixNano()}
}

// NoteEchoSent counts one echo sent at sentAt to the node ip at ttl, and
// reports whether it was counted. It is not counted when it was sent before
// the last reset (ResetAll) or when the table has no such node. In the
// second case the send is remembered, so its reply is not counted either
// (EchoReplyUncounted).
func (t *Table) NoteEchoSent(ip net.IP, ttl int, sentAt time.Time) bool {
	if t.sentBeforeReset(sentAt) {
		return false
	}
	if h := t.Get(ttl); h != nil {
		for _, node := range h.GetNodes() {
			if nip := node.GetIP(); nip != nil && nip.Equal(ip) {
				node.MarkEchoSent()
				return true
			}
		}
	}
	if !sentAt.IsZero() {
		t.rememberUncountedEcho(newEchoSend(ttl, ip, sentAt))
	}
	return false
}

// EchoReplyUncounted reports whether an echo reply from ip at ttl, to an
// echo sent at sentAt, answers a send that is not counted: one sent before
// the last reset, or one NoteEchoSent could not count. Such a reply is not
// counted either.
func (t *Table) EchoReplyUncounted(ip net.IP, ttl int, sentAt time.Time) bool {
	if t.sentBeforeReset(sentAt) {
		return true
	}
	if sentAt.IsZero() {
		return false
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	_, ok := t.uncountedEchoes[newEchoSend(ttl, ip, sentAt)]
	return ok
}

func (t *Table) sentBeforeReset(sentAt time.Time) bool {
	if sentAt.IsZero() {
		return false
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	return !t.resetAt.IsZero() && sentAt.Before(t.resetAt)
}

func (t *Table) rememberUncountedEcho(key echoSend) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.uncountedEchoes == nil {
		t.uncountedEchoes = make(map[echoSend]struct{})
	}
	if len(t.uncountedEchoes) >= maxUncountedEchoes {
		oldest, first := echoSend{}, true
		for k := range t.uncountedEchoes {
			if first || k.sentAt < oldest.sentAt {
				oldest, first = k, false
			}
		}
		delete(t.uncountedEchoes, oldest)
	}
	t.uncountedEchoes[key] = struct{}{}
}
