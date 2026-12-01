#!/usr/bin/env bash
# .github/live-check/match.sh: reads repository paths, one per line, on stdin
# and prints the ones on the probe socket path (CLAUDE.md, "Socket path: a
# live check"). Used by .github/workflows/live-check-gate.yml. Tested by
# match_test.sh.
#
# The socket path:
#   internal/probe/probe.go, echo.go, send.go, source_bind.go, checksum6.go
#     and their platform files: <name>_<goos>.go, <name>_<goarch>.go and
#     <name>_<goos>_<goarch>.go, with unix and bsd counted as a goos;
#   internal/probe/proto_*.go;
#   internal/probe/tcp_recv*.
# Test files (_test.go) are never on it.
#
# Exit status 0 whether or not anything matched, and not 0 when grep fails.
# Bash 3.2 safe.
set -euo pipefail

names='(probe|echo|send|source_bind|checksum6)'
goos='(aix|android|darwin|dragonfly|freebsd|hurd|illumos|ios|js|linux|netbsd|openbsd|plan9|solaris|wasip1|windows|zos|unix|bsd)'
goarch='(386|amd64|arm|arm64|loong64|mips|mips64|mips64le|mipsle|ppc64|ppc64le|riscv64|s390x|wasm)'
platform="(_${goos}(_${goarch})?|_${goarch})?"

socket="^internal/probe/(${names}${platform}\\.go|proto_[^/]*\\.go|tcp_recv[^/]*)\$"

# filter runs grep and accepts its status 1 (no line selected). A status of
# 2 or more (a bad pattern, a read error) ends the script with that status,
# so the gate fails rather than seeing no match.
filter() {
  local rc=0
  grep "$@" || rc=$?
  if [ "$rc" -gt 1 ]; then exit "$rc"; fi
}

filter -v '_test\.go$' | filter -E "$socket"
