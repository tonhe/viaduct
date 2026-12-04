package tui

import (
	"context"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tonhe/viaduct/internal/resolve"
)

// hostnameHopIPs are the addresses seeded by hopsHostname. TTL 2 has two
// nodes, so the ECMP node rows are rendered too.
var hostnameHopIPs = []string{"192.0.2.1", "198.51.100.5", "198.51.100.6", "203.0.113.10"}

func hopsHostname() testOpt {
	return withHops(
		hopSample(1, "192.0.2.1", 5*time.Millisecond),
		hopSample(2, "198.51.100.5", 10*time.Millisecond),
		hopSample(2, "198.51.100.6", 11*time.Millisecond),
		hopSample(3, "203.0.113.10", 20*time.Millisecond),
	)
}

// withDNS sets whether reverse DNS lookups are on.
func withDNS(on bool) testOpt {
	return func(m *Model) { m.dnsEnabled = on }
}

// withFinishedLookups replaces the resolver with one whose lookups for ips
// have all finished, with the name names[ip] or no name when ip is not in it.
func withFinishedLookups(t *testing.T, names map[string]string, ips ...string) testOpt {
	t.Helper()
	r := resolve.NewWithLookup(1, func(_ context.Context, ip net.IP) (string, error) {
		return names[ip.String()], nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	results := make(chan resolve.Result, len(ips))
	go r.Run(ctx, results)
	for _, s := range ips {
		r.Submit(net.ParseIP(s))
	}
	deadline := time.Now().Add(5 * time.Second)
	for _, s := range ips {
		for {
			if _, done := r.Lookup(net.ParseIP(s)); done {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("lookup for %s did not finish", s)
			}
			time.Sleep(time.Millisecond)
		}
	}
	return func(m *Model) {
		m.resolver = r
		m.dnsSub = r
	}
}

func TestHostnameCell(t *testing.T) {
	named := "192.0.2.1"
	unnamed := "198.51.100.5"
	pending := "203.0.113.10"
	finished := []string{named, unnamed}
	names := map[string]string{named: "hop.example.com"}

	cases := []struct {
		name  string
		dns   bool
		known string
		ip    string
		want  string
	}{
		{"dns off, no name", false, "", unnamed, ""},
		{"dns off, pending", false, "", pending, ""},
		{"dns off, name on node", false, "node.example.com", unnamed, "node.example.com"},
		{"dns on, pending", true, "", pending, "..."},
		{"dns on, finished with no name", true, "", unnamed, ""},
		{"dns on, finished with a name", true, "", named, "hop.example.com"},
		{"dns on, name on node", true, "node.example.com", pending, "node.example.com"},
	}
	m := newTestModel(withFinishedLookups(t, names, finished...))
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m.dnsEnabled = tc.dns
			if got := m.hostnameCell(tc.known, net.ParseIP(tc.ip)); got != tc.want {
				t.Errorf("hostnameCell(%q, %s) = %q, want %q", tc.known, tc.ip, got, tc.want)
			}
		})
	}
}

// TestGolden_HopTable_Hostname renders the Hostname column with DNS off, with
// lookups pending and with lookups that finished with no name. Only the
// pending case shows "...".
func TestGolden_HopTable_Hostname(t *testing.T) {
	setTestTheme(t)

	cases := []struct {
		name        string
		opts        []testOpt
		wantPending bool
	}{
		{"dns_off", []testOpt{withDNS(false)}, false},
		{"dns_pending", []testOpt{withDNS(true)}, true},
		{"dns_no_name", []testOpt{withDNS(true), withFinishedLookups(t, nil, hostnameHopIPs...)}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			opts := append([]testOpt{withSize(120, 24), withView(ViewDefault), hopsHostname()}, tc.opts...)
			m := newTestModel(opts...)
			got := m.View()

			rows := 0
			inTable := false
			for _, line := range strings.Split(stripANSI(got), "\n") {
				if strings.HasPrefix(line, "#") {
					inTable = true // the title bar above also names the target
					continue
				}
				if !inTable {
					continue
				}
				for _, ip := range hostnameHopIPs {
					if !strings.Contains(line, ip) {
						continue
					}
					rows++
					if pending := strings.Contains(line, "..."); pending != tc.wantPending {
						t.Errorf("row for %s shows \"...\" = %v, want %v:\n%s", ip, pending, tc.wantPending, line)
					}
				}
			}
			if rows != len(hostnameHopIPs) {
				t.Errorf("found %d hop rows, want %d:\n%s", rows, len(hostnameHopIPs), stripANSI(got))
			}

			path := filepath.Join("testdata", "view", "hoptable_hostname_"+tc.name+".golden")
			goldenCompare(t, path, got)
		})
	}
}
