package hop

import (
	"net"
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
// the node again.
//
// Echoes are told apart by a send ID the table hands out (NextEchoSendID):
// the tracer takes one for each echo before writing it and gives it with the
// send and with the reply. IDs increase strictly, and ResetAll notes the last
// one handed out, so "sent before the reset" does not depend on the clock,
// which on some systems gives equal readings for events in a row. The order
// in which an echo's send and reply reach the table plays no part, so a reply
// that comes before its send is noted is still counted.
//
// ID 0 is unknown, and neither rule applies to it.

// maxUncountedEchoes bounds the record of echoes whose send was not counted.
// One is added only for an echo sent to a node that is not in the table,
// which happens after a reset, at most an echo budget's worth each time.
// The oldest is forgotten first.
const maxUncountedEchoes = 1024

// echoSend identifies one echo send: where it went and its ID.
type echoSend struct {
	ttl int
	ip  string
	id  uint64
}

func newEchoSend(ttl int, ip net.IP, id uint64) echoSend {
	return echoSend{ttl: ttl, ip: ip.String(), id: id}
}

// NextEchoSendID hands out the ID for the next echo send. IDs start at 1 and
// increase strictly. Safe to call from any goroutine (the tracer calls it,
// through probe.Tracer.SetEchoSendIDs).
func (t *Table) NextEchoSendID() uint64 {
	return t.echoSendIDs.Add(1)
}

// NoteEchoSent counts the echo with send ID id, sent to the node ip at ttl,
// and reports whether it was counted. It is not counted when it was sent
// before the last reset (ResetAll) or when the table has no such node. In the
// second case the send is remembered, so its reply is not counted either
// (EchoReplyUncounted).
func (t *Table) NoteEchoSent(ip net.IP, ttl int, id uint64) bool {
	if t.sentBeforeReset(id) {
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
	if id != 0 {
		t.rememberUncountedEcho(newEchoSend(ttl, ip, id))
	}
	return false
}

// EchoReplyUncounted reports whether an echo reply from ip at ttl, to the
// echo with send ID id, answers a send that is not counted: one sent before
// the last reset, or one NoteEchoSent could not count. Such a reply is not
// counted either.
func (t *Table) EchoReplyUncounted(ip net.IP, ttl int, id uint64) bool {
	if t.sentBeforeReset(id) {
		return true
	}
	if id == 0 {
		return false
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	_, ok := t.uncountedEchoes[newEchoSend(ttl, ip, id)]
	return ok
}

func (t *Table) sentBeforeReset(id uint64) bool {
	if id == 0 {
		return false
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	return id <= t.resetEchoSendID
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
			if first || k.id < oldest.id {
				oldest, first = k, false
			}
		}
		delete(t.uncountedEchoes, oldest)
	}
	t.uncountedEchoes[key] = struct{}{}
}
