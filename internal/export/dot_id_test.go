package export

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestDotID(t *testing.T) {
	cases := []struct{ in, want string }{
		{"192.0.2.1", "192_0_2_1"},
		{"2001:db8::1", "2001_db8__1"},
		{"my-host.example.com", "my_host_example_com"},
		{"[2001:db8::1]", "_2001_db8__1_"},
		{"fe80::1%eth0", "fe80__1_eth0"},
		{"héllo", "h__llo"},
		{"Already_OK9", "Already_OK9"},
		{"", ""},
	}
	for _, c := range cases {
		if got := dotID(c.in); got != c.want {
			t.Errorf("dotID(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

var (
	dotUnquotedID = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	dotQuotedID   = regexp.MustCompile(`^"(?:[^"\\]|\\.)*"$`)
	dotNodeDecl   = regexp.MustCompile(`^\s*(\S+) \[label=`)
	dotIDEdgeLine = regexp.MustCompile(`^\s*(\S+) -> (\S+);$`)
)

// assertDOTIDsValid fails the test when a node declaration or edge in out uses
// an ID that is neither a valid unquoted DOT ID nor a quoted string.
func assertDOTIDsValid(t *testing.T, out string) {
	t.Helper()
	var checked int
	for _, line := range strings.Split(out, "\n") {
		var ids []string
		if m := dotIDEdgeLine.FindStringSubmatch(line); m != nil {
			ids = m[1:]
		} else if m := dotNodeDecl.FindStringSubmatch(line); m != nil {
			ids = m[1:]
		}
		for _, id := range ids {
			checked++
			if !dotUnquotedID.MatchString(id) && !dotQuotedID.MatchString(id) {
				t.Errorf("invalid DOT ID %q in line %q", id, line)
			}
		}
	}
	if checked == 0 {
		t.Fatalf("no node IDs found in DOT output:\n%s", out)
	}
}

// Regression for #398: a hyphenated target name with a silent hop produced
// the unquoted gap ID "gap_my-host_example_com_2", which Graphviz rejects.
func TestWriteDOTMulti_HyphenTargetGapIDValid(t *testing.T) {
	m := MultiReport{
		Version:   "0.3.0-test",
		Timestamp: time.Unix(0, 0).UTC(),
		Targets: []Report{
			{
				Version: "0.3.0-test", Target: "my-host.example.com", TargetIP: "192.0.2.10", Protocol: "udp",
				Hops: []Hop{
					{TTL: 1, Sent: 10, Nodes: []Node{{IP: "192.0.2.1"}}},
					{TTL: 2, Sent: 10, Nodes: nil}, // silent hop
					{TTL: 3, Sent: 10, Nodes: []Node{{IP: "192.0.2.10"}}},
				},
			},
			{
				Version: "0.3.0-test", Target: "[2001:db8::1]", TargetIP: "2001:db8::1", Protocol: "icmp",
				Hops: []Hop{
					{TTL: 1, Sent: 10, Nodes: []Node{{IP: "fe80::1%eth0"}}},
					{TTL: 2, Sent: 10, Nodes: nil},
					{TTL: 3, Sent: 10, Nodes: []Node{{IP: "2001:db8::1"}}},
				},
			},
		},
	}
	var buf bytes.Buffer
	if err := WriteDOTMulti(&buf, m); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	assertDOTIDsValid(t, out)
	if !strings.Contains(out, "ip_192_0_2_1 -> gap_my_host_example_com_2;") {
		t.Errorf("missing edge into hyphenated target's gap node:\n%s", out)
	}
}

func TestWriteDOT_NodeIDsValid(t *testing.T) {
	r := Report{
		Version: "0.3.0-test", Target: "my-host.example.com", TargetIP: "2001:db8::10", Protocol: "icmp",
		Hops: []Hop{
			{TTL: 1, Sent: 10, Nodes: []Node{{IP: "fe80::1%eth0"}}},
			{TTL: 2, Sent: 10, Nodes: nil},
			{TTL: 3, Sent: 10, Nodes: []Node{{IP: "2001:db8::10"}}},
		},
	}
	var buf bytes.Buffer
	if err := WriteDOT(&buf, r); err != nil {
		t.Fatal(err)
	}
	assertDOTIDsValid(t, buf.String())
}
