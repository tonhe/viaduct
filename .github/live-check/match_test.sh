#!/usr/bin/env bash
# Tests for match.sh. Run: bash .github/live-check/match_test.sh
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)

fail=0
check() { # check WANT PATH: WANT is "match" or "no"
  local want=$1 path=$2 got
  got=$(printf '%s\n' "$path" | bash "$here/match.sh")
  if [ "$want" = match ] && [ "$got" != "$path" ]; then
    echo "FAIL: $path should be on the socket path"; fail=1
  elif [ "$want" = no ] && [ -n "$got" ]; then
    echo "FAIL: $path should not be on the socket path"; fail=1
  fi
}

# The named files.
check match internal/probe/probe.go
check match internal/probe/echo.go
check match internal/probe/send.go
check match internal/probe/source_bind.go
check match internal/probe/checksum6.go
# Their platform files.
check match internal/probe/send_linux.go
check match internal/probe/send_windows.go
check match internal/probe/source_bind_darwin.go
check match internal/probe/echo_unix.go
check match internal/probe/probe_bsd.go
check match internal/probe/checksum6_amd64.go
check match internal/probe/send_linux_arm64.go
# proto_*.go and tcp_recv*.
check match internal/probe/proto_udp.go
check match internal/probe/proto_tcp.go
check match internal/probe/proto_new.go
check match internal/probe/tcp_recv.go
check match internal/probe/tcp_recv_raw.go
check match internal/probe/tcp_recv_bpf_darwin.go

# Tests are never on the socket path.
check no internal/probe/send_test.go
check no internal/probe/send_linux_test.go
check no internal/probe/proto_udp_test.go
check no internal/probe/tcp_recv_raw_test.go
# Other files of the package, including ones that share a prefix.
check no internal/probe/echo_cadence.go
check no internal/probe/probe_helpers.go
check no internal/probe/sender.go
check no internal/probe/destination.go
check no internal/probe/tcp_frame.go
check no internal/probe/protocol.go
check no internal/probe/types_probetype.go
# Other directories.
check no internal/probe/sub/send.go
check no internal/tui/probe.go
check no cmd/via/send.go
check no xinternal/probe/send.go
check no internal/probe/proto_udp.go.orig/x
check no README.md
check no docs/ARCHITECTURE.md

# Several paths at once: only the socket-path ones come out, in order.
got=$(printf '%s\n' README.md internal/probe/send.go internal/probe/send_test.go internal/probe/proto_icmp.go | bash "$here/match.sh")
want=$(printf '%s\n' internal/probe/send.go internal/probe/proto_icmp.go)
if [ "$got" != "$want" ]; then echo "FAIL: mixed list gave: $got"; fail=1; fi

# Empty input: no output, exit 0.
got=$(printf '' | bash "$here/match.sh")
if [ -n "$got" ]; then echo "FAIL: empty input gave: $got"; fail=1; fi

# Only test files: no output, exit 0 (the first grep selects nothing).
got=$(printf '%s\n' internal/probe/send_test.go | bash "$here/match.sh")
if [ -n "$got" ]; then echo "FAIL: a test file alone gave: $got"; fail=1; fi

# A read error fails the script rather than reading as "no match": a
# directory on stdin makes GNU grep, the runner's, exit 2. BusyBox grep reads
# it without an error, so there the case is skipped.
rc=0
grep x < "$here" > /dev/null 2>&1 || rc=$?
if [ "$rc" -gt 1 ]; then
  if bash "$here/match.sh" < "$here" > /dev/null 2>&1; then
    echo "FAIL: a read error was taken as no match"; fail=1
  fi
else
  echo "skip: this grep reads a directory without an error"
fi

if [ "$fail" -ne 0 ]; then exit 1; fi
echo "match.sh: all cases pass"
