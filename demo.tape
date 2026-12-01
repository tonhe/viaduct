# demo.tape: VHS recording of via for the README (img/demo.gif, img/demo.webm)
#
# It is recorded inside the network lab (scripts/lab), so it shows only lab
# addresses from the documentation ranges and no real network. The lab needs
# root and network namespaces, so it runs in a privileged container from the
# VHS image, with the lab's tools added. From the repository root:
#
#   CGO_ENABLED=0 go build -ldflags "-X main.version=$(git describe --tags | sed 's/^v//')" -o via ./cmd/via
#   docker run --rm --privileged --hostname vialab -v "$PWD":/src -w /src \
#     --entrypoint bash ghcr.io/charmbracelet/vhs:latest -c '
#       apt-get update -qq &&
#       apt-get install -y -qq --no-install-recommends iproute2 nftables iputils-ping >/dev/null &&
#       install -m 755 via /usr/local/bin/via &&
#       vhs demo.tape'
#
# The hidden part at the top builds the lab and its scenarios:
#   - ECMP: the route to 198.51.100.1 splits over r3 (192.0.2.10) and
#     r3b (192.0.2.14), so hop 3 has two nodes;
#   - r3b limits its ICMP errors to one per second, so its hop is marked
#     rate-limited (~N%†) once it has 20 echo samples, N%? before that;
#   - every 10th reply from r2 (192.0.2.6) is dropped: 10% measured loss.
# The lab has no DNS, so lookups are turned off, in a config file of its own
# (XDG_CONFIG_HOME), which leaves yours alone.

Output img/demo.gif
Output img/demo.webm

# Terminal appearance
Set FontFamily "JetBrains Mono"
Set FontSize 14
Set LetterSpacing 0
Set LineHeight 1.2
Set Width 1400
Set Height 520
Set Framerate 25
Set Padding 15
Set WindowBar "Colorful"
Set Theme "Solarized Dark Higher Contrast"
Set TypingSpeed 60ms
Set CursorBlink false

Require via
Require ip

# Build the lab and a shell inside its client namespace, off camera.
Hide
Type "scripts/lab/up.sh >/dev/null && scripts/lab/scenarios/ecmp.sh >/dev/null && scripts/lab/scenarios/ratelimit.sh r3b >/dev/null && scripts/lab/scenarios/drop-replies.sh r2 10 >/dev/null"
Enter
Sleep 8s
Type "export XDG_CONFIG_HOME=$(mktemp -d) && mkdir $XDG_CONFIG_HOME/via && printf 'dns_lookups = false\nasn_lookups = false\n' > $XDG_CONFIG_HOME/via/config.toml"
Enter
Sleep 500ms
Type "ip netns exec vialab-client env PS1='$ ' bash --norc --noprofile"
Enter
Sleep 1s
Type "clear"
Enter
Sleep 500ms
Show

Sleep 500ms
Type "via 198.51.100.1 203.0.113.1"
Sleep 500ms
Enter

# Two targets: the summary on top, the focused target's hop table below.
# Hop 3 of 198.51.100.1 is the ECMP split. Loss starts as N%? and settles
# once each hop has 20 echo samples.
Sleep 12s

# Focus the second target, then back to the first.
Down
Sleep 4s
Up
Sleep 3s

# The five display modes: Health, Latency, Variability, Probe Detail, and
# back to Default.
Type "d"
Sleep 4s
Type "d"
Sleep 4s
Type "d"
Sleep 4s
Type "d"
Sleep 5s
Type "d"
Sleep 3s

# Column view: one pane per target. Tab moves focus between the panes.
Type "c"
Sleep 4s
Tab
Sleep 3s
Type "c"
Sleep 2s

# Quit: the final summary for both targets.
Type "q"
Sleep 4s

# Leave the lab clean, off camera.
Hide
Type "exit"
Enter
Type "scripts/lab/down.sh"
Enter
Sleep 2s
