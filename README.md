<div align="center">
  <h1>via</h1>
  <p><em>A modern terminal-native traceroute replacement with real-time ECMP multipath discovery</em></p>

  [![Go](https://img.shields.io/github/go-mod/go-version/tonhe/viaduct)](https://go.dev)
  [![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)
  [![GitHub release](https://img.shields.io/github/v/release/tonhe/viaduct)](https://github.com/tonhe/viaduct/releases)
  [![macOS](https://img.shields.io/badge/macOS-supported-brightgreen?logo=apple)](https://github.com/tonhe/viaduct)
  [![Linux](https://img.shields.io/badge/Linux-supported-brightgreen?logo=linux&logoColor=white)](https://github.com/tonhe/viaduct)
  [![Windows](https://img.shields.io/badge/Windows-supported-brightgreen?logo=windows&logoColor=white)](https://github.com/tonhe/viaduct)

</div>

> This README describes the development version on `main`. For the latest release, see the [README at v0.3.1](https://github.com/tonhe/viaduct/blob/v0.3.1/README.md).

> **Windows.** The Windows builds and installers are published, and the test suite runs on Windows in CI, but v0.3.0 has had no live run on Windows. TCP mode (`-P tcp`) and the direct-echo probes behind rate-limit detection are untested there against a real network. Reports from Windows users are welcome ([#182](https://github.com/tonhe/viaduct/issues/182)).

Traditional `traceroute` shows one path. Real networks aren't single paths — they're forests of parallel ECMP links, rate-limiting routers, and load balancers that return different answers every probe. `via` sees all of it.

`via` replaces `traceroute`, `mtr`, and `paris-traceroute` with a live-updating TUI that shows packet loss, latency stats, reverse DNS, ASN enrichment, and all parallel paths through load-balanced networks. Trace up to 16 targets simultaneously — each gets its own session with independent port blocks and family selection.

<img src="img/demo.gif" alt="via tracing two targets in the network lab: focus moving between them, an ECMP split at hop 3, loss settling from N%? to measured and rate-limited (~N%†), the five display modes, column view and the final summary" width="900">

[Install](#install) · [Quick Start](#quick-start) · [Features](#features) · [Display Modes](#display-modes) · [Themes](#themes) · [Flags](#flags)

---

## How via Compares

| Feature | traceroute | mtr | paris-traceroute | **via** |
|---------|:---:|:---:|:---:|:---:|
| ECMP multipath discovery | — | — | Yes | **Yes** |
| Live-updating TUI | — | Yes | — | **Yes** |
| ASN enrichment | — | — | — | **Yes** |
| Rate-limit detection | — | — | — | **Yes** |
| TCP/UDP/ICMP probes | Partial | ICMP | UDP/ICMP | **All + Auto** |
| Multi-target simultaneous | — | — | — | **Up to 16** |
| Display modes & sparklines | — | — | — | **5 modes** |
| Destination alerting | — | — | — | **Yes** |
| Color themes | — | — | — | **61** |
| Settings persistence | — | — | — | **Yes** |

---

## Install

### Homebrew

```bash
brew install tonhe/tap/viaduct
```

### From source

```bash
git clone https://github.com/tonhe/viaduct.git
cd viaduct
make install    # builds and copies to ~/bin/
```

> [!NOTE]
> **Linux users** can avoid sudo by granting raw socket capability once:
> ```bash
> sudo setcap cap_net_raw+ep $(which via)
> ```

`via` needs raw sockets. Started without that permission and not as root, it runs itself again under `sudo` with the same arguments, and exits with that run's exit status. If `sudo` is not installed, it reports the socket error instead. A flag error (`--no-paths` with another `--paths` value, an unknown `--output` format or protocol) is reported before that, without `sudo`.

---

## Quick Start

```bash
# Trace with ECMP multipath discovery (default: UDP, 6 flows)
via google.com

# TCP SYN probes — passes firewalls that block UDP/ICMP
via -P tcp google.com

# Auto mode — starts UDP, falls back to ICMP if no responses
via -P auto google.com

# Non-interactive report for scripts
via -r google.com
```

> [!TIP]
> Press <kbd>Esc</kbd> during any trace to open the settings menu — change themes, probe settings, or alert thresholds without restarting.

---

## Features

- **ECMP multipath** — Paris-traceroute-style probing reveals all parallel paths through load-balanced networks with tree-view divergence (`├──`/`└──` connectors)
- **Automatic rate-limit detection** — detects routers that rate-limit ICMP TTL Exceeded by interleaving direct ICMP echo probes; replaces phantom loss with real data (`†` marker)
- **5 display modes** — cycle with <kbd>d</kbd>: Default, Health, Latency, Variability, Probe Detail — each with sparklines, trend detection, hop-to-hop deltas, and per-probe-type stats
- **Destination alerting** — monitors loss% and latency thresholds; identifies the responsible hop and ASN when alerts fire
- **ASN enrichment** — each hop shows its AS number with boundary transitions highlighted; full org name at wide widths
- **3 probe protocols + auto** — UDP (ECMP), TCP SYN (firewall bypass), ICMP (classic), and Auto (UDP with ICMP fallback)
- **61 color themes** — Solarized Dark default; switch with `--theme` or the settings menu
- **Config persistence** — settings saved to `~/.config/via/config.toml` (see [Config file location](#config-file-location) for other platforms); CLI flags override at runtime
- **TUI export** — press <kbd>e</kbd> to write the current trace to a JSON, CSV, or DOT file (`export_format` config key)

---

## Protocol Modes

| Protocol | Flag | ECMP | Dest Detection | Best For |
|----------|------|------|----------------|----------|
| UDP | `-P udp` (default) | Yes (src-port variation) | ICMP Port Unreachable | General use, ECMP discovery |
| TCP SYN | `-P tcp` | Yes (src-port variation) | SYN-ACK or RST | Targets behind firewalls |
| ICMP | `-P icmp` | No (single-path) | Echo Reply | Simple traces, compatibility |
| Auto | `-P auto` | Yes → No on fallback | Per active protocol | Unknown networks |

**Auto mode** starts with UDP for ECMP discovery. If no responses are received after 3 rounds (~3 seconds), it automatically falls back to ICMP. The TUI header updates to reflect the active protocol. At the switch every hop's counts restart, as with <kbd>r</kbd>: the unanswered UDP probes are not counted as loss, and neither is the round under way. From there the trace runs as `-P icmp` does, at the same interval, with direct echoes from its second ICMP round. `--count` counts every round from the start, the UDP rounds included.

**What the flow count can miss.** A router that balances by port sends each flow to a next hop by what is in effect an even, independent draw, so a small number of flows can all land on the same one. With the default of 6 flows, a hop with two equal-cost next hops shows only one of them in about 1 run in 64, with every probe answered and nothing in the output to say a path went unseen. More flows lower the odds: about 1 in 256 with `--paths 8`, 1 in 4096 with `--paths 12`. With more than two next hops the chance of missing one is higher.

**TCP mode by platform.** The destination's SYN-ACK or RST is what marks it as reached, and where `via` reads it differs:

| Platform | TCP replies are read from | Status |
|----------|---------------------------|--------|
| Linux | the raw TCP socket the probes are sent on | Supported |
| macOS | a packet capture (BPF) on the outgoing interface, because the macOS kernel does not hand TCP segments to raw sockets | Supported |
| Windows | the raw TCP socket, with no Windows-specific handling | Not known: never run against a real network ([#182](https://github.com/tonhe/viaduct/issues/182)). If the destination shows as lost, use `-P udp` or `-P icmp` |
| FreeBSD, OpenBSD, NetBSD | nowhere: their kernels are not expected to hand TCP replies to the raw socket | Not supported: `-P tcp` stops at the start with an error that says so and suggests `-P udp` or `-P icmp` (since v0.3.1) |

On macOS the capture needs a free `/dev/bpf*` device (one per target) and an interface type `via` knows: Ethernet, Wi-Fi, loopback and `utun`/`ipsec` tunnels. If it cannot be set up, `via` stops with an error that says why and suggests another mode, for example:

```
TCP mode on macOS reads the destination's replies from a packet capture (BPF), which could not be set up: unsupported link type 127 on interface en0. Use -P udp or -P icmp instead
```

The other reasons are `no interface has the source address <address>` and `no free BPF device`. A reply counts only when it comes from the target's address.

### Source address

All probes of a trace leave from one source address. `via` finds it once for each target when it starts (the address the system would use to reach the target) and binds every socket that sends probes to it, in every protocol mode and in both IPv4 and IPv6. Without that, a host with several addresses, such as an IPv6 host with temporary addresses, may send some probes of a trace from another of its addresses, and routers that balance load then send those probes down another path.

If no source address is found or a socket cannot be bound, the trace runs with that socket unbound and the [debug log](#debug-log) says so. The address is not looked up again during a run: if it is removed from the host while `via` runs (a temporary address that expires), sends fail and are counted as not sent until `via` is restarted. On Windows the sockets are not bound.

---

## IPv6 Support

`via` runs over IPv4 or IPv6, selecting the family automatically based on the target's DNS records and the host's transport capability. Force a specific family with `-4` or `-6`:

```bash
via google.com          # auto-selects (prefers IPv6 if available)
via -4 google.com       # IPv4
via -6 google.com       # IPv6
```

If `-6` is requested and the target has no AAAA record (or the host has no IPv6 transport), `via` exits with a clear error rather than silently falling back.

- **Capability:** a host counts as IPv6-capable only if it has a global or unique-local IPv6 address. A link-local address alone is not enough, so on a host with only link-local IPv6, `-6` is refused for every target, `::1` included.
- **Route pre-flight:** before probing an IPv6 target, `via` checks that the host has a route to it. If family was auto-selected and there is no IPv6 route, it falls back to IPv4 and shows `no IPv6 route to <address>; using IPv4` in the status bar (on stderr in report mode). With `-6` (or `ip_family = "6"` in the config) it exits with an error instead. A host whose only IPv6 address is unique-local (`fd00::/8`) counts as IPv6-capable, so it picks IPv6 for every dual-stack target and usually falls back to IPv4 here, with the notice shown once per target.
- **IPv4-mapped addresses:** `::ffff:192.0.2.1` is traced as `192.0.2.1` over IPv4. Combining one with `-6` is an error.
- **Multicast:** multicast targets (`224.0.0.0/4`, `ff00::/8`) are rejected at startup.
- **Unspecified and broadcast:** `0.0.0.0`, `::` and `255.255.255.255` are rejected at startup. A name that also resolves to a unicast address uses that address.
- **Link-local:** IPv6 link-local targets (`fe80::/10`), with or without a zone (`fe80::1%eth0`), are not supported and are rejected at startup.
- **Zones:** any address with a zone (`2001:db8::1%eth0`) is rejected at startup. Give the address without `%zone`.
- **Narrow terminals:** a 39-character address is shown in full where it fits. Where it does not, it is shortened in the middle (`2001:db8…55:6661`) so hops that share a prefix stay distinguishable.

---

## Rate-Limit Detection

Many routers rate-limit ICMP TTL Exceeded responses, causing tools like `mtr` and `traceroute` to show phantom packet loss at intermediate hops. This is the single most common source of misdiagnosis in traceroute output — operators see 60% loss at hop 3 and assume a problem, when the router is simply deprioritizing TTL Exceeded replies.

`via` automagically detects this. The tracer interleaves per-round probes with budgeted direct ICMP Echo Requests sent to each discovered hop. When TTL-probe loss is high but the direct echo responses remain healthy, `via` marks the hop rate-limited and reports echo-derived stats instead of the misleading TTL Exceeded data.

The `†` dagger in the loss column (`~N%†`) indicates a hop whose stats come from direct echo probes rather than TTL Exceeded replies. No configuration needed — it just works.

**How loss is counted.** Loss% is per probe: TTL-limited probes that got no reply, over probes sent, across completed rounds. A round still waiting for replies is not counted, so a live view never shows probes in flight as lost. Direct echoes are counted the same way: the echo loss, the rate-limit verdict and the export's echo counts are those of completed rounds, so an echo whose reply is on its way is not counted as lost. A probe that could not be sent (the socket refused the write, or did not take it within 100 ms) is not counted as sent and not counted as lost; a round in which nothing could be sent to a hop is not a round for that hop and does not count toward alerting. A hop that nothing was ever sent to has no row. If no probe at all can be sent in the first rounds, the TUI shows `No probe could be sent in the first N rounds. Run with --debug-log FILE to see why.` where the hop rows would be, until a probe leaves (since v0.3.1). `Rnd` is the number of rounds; past 99999 the hop table shows it in thousands or millions, rounded down (`123k`, `12M`). Probe Detail's `received/sent` counts are shortened the same way when they do not fit their column (`12k/123k`).

**When a hop is marked rate-limited.** Only when the difference between its TTL-probe loss and its echo loss is statistically significant (p < 0.01) with at least 20 echo samples, so an ordinary lossy link, where both figures are noisy samples of the same loss, is not mistaken for rate limiting. The verdict is made for the hop: every TTL-limited probe sent to it, of every type, against every echo sent to its nodes. The destination's row is judged on the target alone: only the echoes sent to the target, and only the TTL-probe types the target has answered at that TTL. A router can answer at the destination's TTL too (in UDP mode the ICMP TTL probe takes a path one hop longer than the UDP flows), and its answers would otherwise dilute the target's loss. The row's figure, plain or `~N%†`, is then the target's. The destination is still tested for rate limiting, because a host throttles the Port Unreachable errors it sends in answer to UDP probes just as a router throttles Time Exceeded.

**Before the verdict is possible.** Until a hop has 20 echo samples (about 20 rounds), loss at that hop may be rate limiting or may be real. It is shown as `N%?`, dimmed, and does not count toward alerting. Once the samples are in, it becomes either a plain figure or `~N%†`. A hop that answers from an IPv6 link-local address (`fe80::…`) is not echoed, so loss there stays `N%?`.

**A node that ignores ping.** Some routers answer TTL-limited probes and never answer an echo. At a hop with several nodes (ECMP), such a node's unanswered echoes measure its own filter, not the path, so they are left out of the hop's echo totals:

- A node that has answered none of its first 20 echoes is left out, but only when another node of the same hop answers echo. A hop where no node answers echo, a single-node destination that ignores ping included, has nothing left out: its loss is measured and it can alert.
- A left-out node that starts answering joins the totals from its first answer; the echoes it ignored before stay out.
- Once a hop has had a verdict it never returns to `N%?`. If leaving a node out drops the hop's echo totals below 20 samples, the hop keeps its last verdict until the new totals reach 20. A held plain figure is the current TTL-probe loss; a held `~N%†` figure is the echo loss from when the totals fell.

With several targets in the TUI the verdict takes longer. A trace sends up to 64 echoes a round; the TUI divides that between its targets (64 / targets, never fewer than 4), and a target spreads its share over the nodes of its path. When the share is smaller than the number of nodes, each node gets budget / nodes echoes a round, so 20 samples take about 20 × nodes / budget rounds: about 75 rounds for 16 targets on a 15-node path. Report mode traces targets one after another, so each target gets the full 64.

TUI, report mode and alerting all use the same figure, and the JSON carries it. In the JSON:

- Each hop has `loss_pct` (raw TTL-probe loss), `headline_loss_pct` (the figure shown) and `loss_kind` (`measured`, `rate_limited` or `provisional`).
- Every count is in probes. A hop has `probes_sent`, `probes_received`, `sent` (the same as `probes_sent`) and `rounds`. `rounds` is the completed rounds those counts cover: an export taken from the TUI while a round is still waiting for replies leaves that round out of `rounds`, as it does out of `probes_sent`, so it can be one less than the `Rnd` column at that moment. A hop that never answered has no nodes and still reports what was sent to it.
- A node has `sent` (probes sent to its hop) and `received` (its own replies), a `probes` breakdown by probe type with `sent` and `received` for each, and the `rate_limited` verdict.
- A node has `echo_ignored`: `true` when it is left out of its hop's echo totals because it ignores ping. Its `probes.echo` counts stay the raw ones, over completed rounds like the hop's `echo_sent` and `echo_received`. It is `false` on the destination's row, whose totals are the target's echoes, all of them.
- A hop has `echo_sent` and `echo_received`: the echo totals its verdict and headline were made from. They are not the sum of the nodes' `probes.echo` counts: they leave out the `echo_ignored` nodes and, for a node that was left out and then started answering, the echoes it ignored before it first answered (a node that was never left out keeps all its echoes in the totals). A `rate_limited` headline is `(echo_sent - echo_received) / echo_sent * 100`. While a hop keeps an earlier verdict, they are the totals that verdict was made from. On the destination's row they are the echoes sent to the target and its answers.
- A hop has `verdict_held`: `true` while it keeps an earlier verdict because its echo totals fell below 20 samples. It also has `verdict_probes_sent` and `verdict_probes_received`: the TTL-probe counts its verdict was made from. For a hop that is not holding a verdict they equal `probes_sent` and `probes_received`; for one that is, they are the counts from when the verdict was taken, and `probes_sent` and `probes_received` have moved on. On the destination's row they are the probes of the types the target has answered there, and a `measured` headline is their loss, `(verdict_probes_sent - verdict_probes_received) / verdict_probes_sent * 100`, where `loss_pct` stays the raw loss of every probe sent to that TTL. The verdict is the test above on `verdict_probes_sent`, `verdict_probes_received`, `echo_sent` and `echo_received`, held or not.
- The top-level `probes` is the total sent to the hops in the report, and equals the sum of the hops' `probes_sent`. It is not everything on the wire: it leaves out the probes sent beyond the destination in round one (and while the tracer looks further out for a destination that is not answering) and all direct echoes.

CSV carries the same figures as columns (`loss_pct` raw, plus `headline_loss_pct`, `loss_kind`, `rate_limited`, the per-probe-type counts, `echo_ignored`, the hop's echo totals as `hop_echo_sent` and `hop_echo_received`, and `verdict_held`, `verdict_probes_sent` and `verdict_probes_received`), and a DOT node label shows the hop's headline figure as the views render it (`~N%†`, `N%?` or a plain `N%`).

Echoes go to the nodes of the path only, one per node per round, up to and including the destination.

**Which hop is the destination.** The target can answer at more than one TTL. The first round probes every TTL and the target answers each probe that reaches it; load-balanced paths can differ in length, so one flow reaches the target a hop earlier than the others; and now and then a single probe takes a shorter path. The destination row is the lowest TTL at which the target answers and no router answers any flow that reaches the target. In UDP and TCP mode the flows that count are the UDP or TCP ones: the ICMP TTL probe sent beside them may be routed along a longer path, and a router that answers it counts only when the target answers none of the UDP or TCP probes. Only replies count as evidence; a probe that went unanswered does not, because a lost reply and a hop that answers nothing look the same. A lower TTL where the target answered once, or answers only some of the flows, is an ordinary hop that lists the target among its nodes, and it is judged like any other hop. The destination row's loss and rate-limit verdict are those of its own TTL: the probes sent with that TTL against the replies to them.

- The first round in which the target answers settles the row at once, on the lowest TTL it answered at beyond the routers. A reply lost further out does not change that. A stray reply in that round (one probe that reached the target by a shorter path) is left out when routers answer between it and the target's distance. When nothing answers there, the row starts on the stray's TTL and is corrected by the slow upward move below: one round for each TTL in between, then 24 rounds.
- After that the row moves only on evidence, and on how strong it is:
  - Down, when the target answers at a lower TTL with no router there, in 3 rounds in a row.
  - Up, when a router answers at the destination's TTL or beyond it, in 3 rounds: the path is longer.
  - Up, when the target is merely silent at its TTL and answers further out: only after 24 rounds that all found it at the same further TTL and none nearer. Silence at the destination's TTL with answers beyond it is exactly what loss at the destination looks like, so a destination that loses probes, at any rate, keeps its row. A path that really gets longer through hops that answer nothing is followed 24 rounds after the target is found again.
- When the target stops answering, the row stays where it is and shows the loss. The tracer meanwhile probes one TTL further each round, up to `--max-hops`, in case the path has become longer, and goes back to the destination's TTL as soon as the target answers there again. The rows this creates beyond the destination are not shown and get no echoes.
- When the row moves, every hop keeps its own counts and its own verdict: nothing is carried from the old row to the new one. A row that was hidden beyond the destination has had no echoes, so its loss, if it has any, reads `N%?` until it has 20 echo samples of its own. The loss alert follows the destination to its new row and keeps its state (see [Destination Alerting](#destination-alerting)).
- Not detected: flows whose path is longer through hops that answer nothing, while other flows still reach the target at the shorter distance. The row then stays at the shorter distance and those flows' unanswered probes count as loss there.
- If the first round loses the probe at the target's distance, the row starts further out, on a TTL the target also answers at, and comes down when the target has answered nearer in 3 rounds in a row. At very high loss that can take a hundred rounds or more; the loss figure is the target's either way.
- <kbd>r</kbd> clears the measurements and keeps the destination's TTL.

The TUI, report mode, the exports, the debug log and alerting all use this one destination TTL, the one the tracer settles at the end of each round.

---

## Display Modes

Press <kbd>d</kbd> to cycle through five view presets:

| Mode | Columns | Best For |
|------|---------|----------|
| **Default** | Loss%, Rnd, Avg, Best, Wrst, StDev, Last | General overview (mtr-equivalent) |
| **Health** | Loss%, Avg, Delta, Sparkline, Trend | Quick health assessment |
| **Latency** | Avg, Best, Wrst, GMean, Delta, Sparkline | Detailed latency analysis |
| **Variability** | StDev, Jitter, Jitter Mean, Sparkline, Trend | Stability analysis |
| **Probe Detail** | Loss%, % of replies, ICMP-TTL, UDP/TCP-TTL (not in ICMP mode), Echo (received/sent), Rnd | Per-probe-type diagnostics, rate-limit verification |

**Additional metrics:**

- **Delta** — hop-to-hop latency difference; the largest delta is highlighted in amber to pinpoint where delay is introduced
- **GMean** — geometric mean, a better central tendency for skewed latency distributions
- **Jitter / Javg** — current jitter (`|rtt - prevRTT|`) and running mean jitter
- **Sparkline** — heat-strip mini chart (green→gold→red gradient) showing per-round average latency, one cell per round for the 14 most recent rounds (28 are kept per node); a round with no reply renders as a dim `·`
- **Trend** — sliding-window linear regression over 10 rounds; shows `▲ degrading`, `▼ improving`, or `— stable`

---

## Destination Alerting

`via` monitors the destination hop for sustained degradation and alerts when thresholds are exceeded. By default, alerts fire when loss exceeds 5% for 3 consecutive rounds.

When an alert fires, `via` walks backward through the hops to identify which hop and ASN is likely causing the problem, and displays the alert in a red bar above the status line, for example `! Sustained loss to destination: 5.3% now, peak 12.4% (hop 3 affected)`. The first figure is the destination's loss now, the one its row shows. The peak is the highest it has been since the alert was last down (since v0.3.1).

For a loss alert, the hop named as affected is the nearest one before the destination whose loss is within 2 points of the destination's, or the destination itself. Only a hop whose loss is measured (a plain figure in the table) can be named. A rate-limited hop (`~N%†`) or a provisional one (`N%?`) never is. If no hop qualifies, the alert names none. The hop is chosen again every round while the alert is up, so it follows the table.

The alert is about the destination, whichever TTL its row is at. If the row moves to another TTL (see [Which hop is the destination](#rate-limit-detection)), the count of consecutive bad rounds and a raised alert carry over, and the hop named as affected is chosen at the new row, as it is every round. A raised alert clears, as always, on the first round in which the destination, at its new row, is within the thresholds.

Configure with `--alert-loss`, `--alert-latency`, and `--alert-rounds`. Disable with `--no-alert`. Press <kbd>r</kbd> to reset alert state.

---

## Themes

`via` ships with 61 built-in color themes. Set a theme with `--theme <slug>` or choose one in the settings menu (<kbd>Esc</kbd>).

<details>
<summary>Show all 61 themes</summary>

| Family | Themes |
|--------|--------|
| **Solarized** | solarized-dark (default), solarized-light, solarized-dark-hc, solarized-osaka-night, solarized-darcula |
| **Catppuccin** | catppuccin-mocha, catppuccin-macchiato, catppuccin-frappe, catppuccin-latte |
| **Gruvbox** | gruvbox-dark, gruvbox-light, gruvbox-dark-hard, gruvbox-material |
| **Tokyo Night** | tokyo-night, tokyo-night-storm, tokyo-night-moon, tokyo-night-day |
| **One/Atom** | one-dark, one-light, one-half-dark, one-half-light |
| **Rosé Pine** | rose-pine, rose-pine-moon, rose-pine-dawn |
| **Kanagawa** | kanagawa-wave, kanagawa-dragon, kanagawa-lotus |
| **Everforest** | everforest-dark, everforest-light |
| **Fox** | nightfox, carbonfox, nordfox, dawnfox |
| **Monokai** | monokai-classic, monokai-pro, monokai-vivid |
| **GitHub** | github-dark, github-dark-dimmed, github-light |
| **Standalone** | dracula, nord, flexoki-dark, flexoki-light, cyberdream, ayu-mirage, ayu-dark, ayu-light, challenger-deep, night-owl, night-owlish-light, doom-one, moonfly, sonokai, oxocarbon, poimandres, vesper, palenight, horizon, zenburn, modus-operandi, tomorrow |

</details>

---

## Multi-Target Mode

Trace up to 16 destinations simultaneously in one session:

```bash
# Two targets side-by-side
via google.com one.one.one.one

# Targets from a file (one per line, # comments and blank lines ignored)
via --targets /etc/trace-targets.txt

# Combine positional and file targets — all deduped, max 16 total
via google.com --targets targets.txt
```

The TUI switches to a **summary+detail layout**: a header row per target shows target name, hop count, loss%, avg RTT, worst-hop RTT, and alert state. Below the summary, the focused target's full hop table is rendered exactly like single-target mode.

**Navigation (multi-target only):**

| Key | Action |
|-----|--------|
| <kbd>↑</kbd> / <kbd>↓</kbd> | Move focus to the previous / next target (stops at the first and last) |
| <kbd>Tab</kbd> | Move focus to the next target, wrapping from the last to the first |
| <kbd>j</kbd> / <kbd>k</kbd> | Scroll the focused target's hop table down / up (they do not move focus). Column view does not scroll, so there <kbd>j</kbd>, <kbd>k</kbd>, <kbd>g</kbd> and <kbd>G</kbd> do nothing and the hop table keeps its scroll position |
| <kbd>Space</kbd> | Mark/unmark target — also selects which panes show in column view |
| <kbd>c</kbd> | Toggle column view — bordered panes side by side (`# IP Host Avg Loss`), one per target, dividing the terminal width equally; every pane has the same light border, and the focused pane is shown by an accent-colored border and a bold label |

Global keys (`p` pause, `r` reset, `d` display mode) apply to all targets simultaneously.

Per-target IP family is auto-selected independently. If a target fails to resolve or probe, it is shown as errored in its summary row while all other targets continue tracing. If every target errors at startup, `via` exits 1 with each error on stderr. A target whose trace fails while the TUI is running shows its error on its row, and the others keep tracing. When every target has failed, the TUI ends, the summary has each target's error, and `via` exits non-zero (since v0.3.1). The same applies when a single-target trace fails: the TUI ends, the error is printed on stderr once the terminal is restored, and `via` exits non-zero.

In report mode (`-r`, or `-o`) with several targets, a target that fails does not stop the others: the rest are traced and reported, each failure is written to stderr, and `via` exits non-zero. In JSON a failed target stays in `targets` with an `error` field and no hops; in CSV it is one row with the message in the `error` column.

Exports in multi-target mode group all targets: JSON uses a `targets` array, CSV adds a leading `target` column, and DOT produces a single digraph with shared-IP node merging. Report mode (`-r`) prints each target's table in sequence.

Quitting the TUI prints a final summary table for every target, not only the focused one. The tables are in the order of the summary panel, with a blank line between them. A target that failed at startup gets one line in place of its table: `via — <target> — error: <message>`. In the table a hostname and an ASN label are cut to 20 characters' width, and a round count past 99999 is shown in thousands or millions, rounded down (`123k`), as in the hop table.

---

## Usage

```bash
# Basic trace with ECMP multipath (default: UDP, 6 flows)
via google.com

# Use TCP SYN probes (port 443 default, passes firewalls)
via -P tcp google.com

# Use ICMP probes (single-path, like classic traceroute)
via -P icmp google.com

# Auto mode: starts UDP, falls back to ICMP if no responses
via -P auto google.com

# TCP with custom port
via -P tcp -p 80 example.com

# Trace with custom hop limit
via --max-hops 15 8.8.8.8

# Set per-probe timeout and interval
via --timeout 2s -i 500ms cloudflare.com

# Probe 12 ECMP flows
via --paths 12 google.com

# Disable ECMP, single-path mode
via --no-paths cloudflare.com

# Report mode (non-interactive, for scripts)
via -r google.com

# Report mode with 5 rounds, no DNS
via -r -c 5 -n 8.8.8.8

# Disable ASN lookups
via --no-asn google.com

# Set alert thresholds (alert on >10% loss sustained for 5 rounds)
via --alert-loss 10 --alert-rounds 5 google.com

# Alert on sustained latency above 200ms
via --alert-latency 200ms google.com

# Disable alerting entirely
via --no-alert google.com

# Trace two targets simultaneously in the TUI
via google.com one.one.one.one

# Trace targets from a file (one per line, # comments ok)
via --targets /etc/trace-targets.txt

# Combine positional and file targets (deduped, max 16 total)
via google.com --targets targets.txt

# Multi-target report mode (text)
via -r -c 3 google.com one.one.one.one

# Multi-target report, JSON export
via -r -c 3 -o json google.com one.one.one.one

# Export to a file: -o implies report mode and writes to stdout
via -c 5 -o json example.com > trace.json
via -c 5 -o csv example.com > trace.csv

# Render the path as a graph (needs Graphviz)
via -c 5 -o dot example.com | dot -Tsvg > path.svg
```

---

## Flags

| Flag | Short | Default | Description |
|------|-------|---------|-------------|
| `--protocol` | `-P` | udp | Probe protocol: `udp`, `icmp`, `tcp`, `auto` |
| `--port` | `-p` | (protocol) | Destination port (33434 for UDP, 443 for TCP) |
| `--max-hops` | | 30 | Maximum number of hops to probe |
| `--timeout` | | 1s | Per-probe response timeout |
| `--interval` | `-i` | 1s | Probe round interval |
| `--count` | `-c` | 0 | Number of probe rounds (0 = infinite; report mode runs 10 when this is not set) |
| `--first-ttl` | `-f` | 1 | Starting TTL |
| `--psize` | `-s` | 64 | Payload size in bytes |
| `--paths` | | 6 | Number of ECMP flows to probe, 1 to 32. A value outside that range is clamped with a warning |
| `--no-paths` | | | Disable ECMP, single-path mode. The same as `--paths 1`; an error with any other `--paths` value |
| `--ipv4` | `-4` | | Force IPv4; an error if the target has no A record or the host has no IPv4. Cannot be combined with `-6` |
| `--ipv6` | `-6` | | Force IPv6; an error if the target has no AAAA record or the host has no IPv6 (see [IPv6 Support](#ipv6-support)). Cannot be combined with `-4` |
| `--targets` | | | File of targets to trace, one per line (combined with positional args, max 16 total). A target given twice is traced once; names are compared without regard to case |
| `--report` | `-r` | | Report mode: non-interactive, run `--count` rounds (10 if not set), print table and exit. The last round waits up to `--timeout` for replies still outstanding, so a run can take up to one timeout longer than count × interval |
| `--output` | `-o` | | Export format: `json`, `csv`, or `dot`, written to stdout (implies `--report`; see [Exporting from the command line](#exporting-from-the-command-line)) |
| `--no-dns` | `-n` | | Skip reverse DNS lookups |
| `--no-asn` | | | Skip ASN lookups |
| `--alert-loss` | | 5.0 | Loss% threshold for destination alert (0 = disabled) |
| `--alert-latency` | | 0 | Latency threshold for destination alert (0 = disabled) |
| `--alert-rounds` | | 3 | Consecutive bad rounds before alert fires |
| `--no-alert` | | | Disable alerting |
| `--theme` | | (config) | Color theme slug (e.g. 'dracula', 'nord') |
| `--debug-log` | | | Append diagnostics to this file: send failures, one line per completed round, a per-hop loss snapshot every 10 rounds and at exit, and alerts raised and cleared. See [Debug log](#debug-log) |
| `--version` | `-v` | | Print `via version <version> (build <build>)` and exit. A release build prints the release number (`0.3.0`). `make build` prints `git describe` without the leading `v` (`0.2.1-21-gc6df19c`: 21 commits after v0.2.1, with `-dirty` for a modified tree). A build that sets no version (`go build`, `go install`) prints the module version the Go toolchain recorded; if there is none, `dev+<revision>` (the first 12 characters of the commit, with `.dirty` for a modified tree); if there is no revision either, `dev` |
| `--help` | `-h` | | Print usage and the flag list, then exit |

### Debug log

`--debug-log <file>` appends timestamped lines to a file, in the TUI and in report mode. Each line is tagged with the target's address, so one file holds every target of a run. Without the flag nothing is written.

```
2026-11-25T04:38:43.101Z [192.0.2.9] icmp socket (ip4:icmp): bound to source address 198.51.100.77
2026-11-25T04:38:43.102Z [192.0.2.9] udp send socket (ip4:udp): bound to source address 198.51.100.77
2026-11-25T04:38:43.102Z [192.0.2.9] echo socket (ip4:icmp): bound to source address 198.51.100.77
2026-11-25T04:38:44.123Z [192.0.2.9] send failed: icmp-ttl to 192.0.2.9 (ttl 3): no buffer space available; logged once for this address
2026-11-25T04:38:45.201Z [192.0.2.9] round 12: probes not sent: icmp-ttl 0 timed out, 3 failed, 0 skipped
2026-11-25T04:38:46.214Z [192.0.2.9] round 12: took 1.214s; sent icmp-ttl=8 udp-ttl=24 icmp-echo=8; replies icmp-ttl=8 udp-ttl=21 icmp-echo=8; no reply from 1 of 8 hops probed
2026-11-25T04:38:54.302Z [192.0.2.9] snapshot round=20 ttl=3 nodes=198.51.100.1,198.51.100.2 loss=~0%† kind=rate_limited icmp-ttl=20/0 udp-ttl=60/41 echo=38/0 echo-counted=38/0 rate-limited=yes verdict-held=no verdict-probes=80/41
2026-11-25T04:38:54.302Z [192.0.2.9] snapshot round=20 ttl=9 nodes=192.0.2.9 loss=0.0% kind=measured icmp-ttl=1/0 udp-ttl=3/0 echo=0/0 echo-counted=0/0 rate-limited=undetermined verdict-held=no verdict-probes=4/0 beyond=yes
2026-11-25T04:38:57.310Z [192.0.2.9] round 23: alert raised: Sustained loss to destination: 33.3% now, peak 33.3% (hop 8 affected)
2026-11-25T04:39:05.330Z [192.0.2.9] round 31: alert cleared: Sustained loss to destination: 41.2% now, peak 45.0% (hop 8 affected)
```

- **Source address**, at the start of each target's trace: one line for each socket that sends probes (`icmp socket`, `udp send socket` or `tcp send socket`, `echo socket`) with the source address it is bound to. A socket that could not be bound has one line that says why (`no source address was found at startup`, `binding to source address <address> failed: <error>`, an IPv6 link-local source address, or Windows) and ends `the socket is not bound and the kernel chooses the source address of each probe`. See [Source address](#source-address).
- **Send failures**: each address a send failed for (once per address, with the error) and, for each round, the probes that could not be sent.
- **Round line**, one per completed round: the time since the previous round closed, the probes sent in the round by type, the replies counted in the round by type, and how many of the hops probed answered none of their TTL-limited probes. A round in which every probed hop is silent reads `no reply from 8 of 8 hops probed`. A round that probed one hop reads `of 1 hop probed`. The hops counted are those up to the destination; TTLs probed beyond it (in round one, and while the tracer looks further out for a destination that did not answer) are counted apart at the end of the line, `; 2 TTLs probed beyond the destination` (`1 TTL probed` for one) (since v0.3.1), and the sent and reply totals include their probes. A reply is counted in the round in which it arrives, as it is for loss.
- **Snapshot**, one line per hop in the hop table, every 10 rounds (`snapshot`) and once at exit (`final`): the hop's addresses, its loss exactly as the views show it (`12.3%`, `85.7%?`, `~0%†`) with its kind, and the counts behind it as `sent/lost` over completed rounds: TTL-limited probes by type, direct echoes (`echo`), the echoes that count toward the verdict (`echo-counted`, which leaves out a node that ignores ping), the rate-limit verdict, whether the hop is holding an earlier verdict (`verdict-held=yes` while its echo totals are back below 20 samples, as `verdict_held` in the exports) and the TTL-limited probes that verdict was made from (`verdict-probes`, all types together; the current counts unless the verdict is held) (since v0.3.1). A hop beyond the destination's TTL has the same fields and ends with `beyond=yes`. The views and exports leave those hops out. They are in the table because the first round probes every TTL before the destination's distance is known, because the tracer probes further out while the destination is not answering, and because a path that gets shorter leaves its old rows behind; echoes are not sent to them. The round line's totals include their probes. A `snapshot` set holds the figures its round closed with and is written when that round closes, right after its round line. A run that is killed, or whose round loop stalls, still has the hop lines of its last snapshot round. The log of a run ends with the `final` set. Its counts, like a snapshot's, are those of completed rounds, so a reply that arrives after the last round closed is not in them. When no hop's line has changed since the last `snapshot` set, as when a run ends on a multiple of 10 rounds, the `final` set is one line pointing to it, so the same figures aren't listed twice (since v0.3.1): `final round=20 hops=9 same-as-snapshot-round=20`.
- **Pause and resume** (TUI, <kbd>p</kbd>) (since v0.3.1): `paused after round 41` when the trace is paused and `resumed after 12.5s` when it goes on. While the trace is paused the log gets no round lines and no snapshots, and the round number stands still, so it stays in step with the `Rnd` column. The round that was under way when the trace was paused is recorded as usual. The first round after resuming counts its time from the resume, not from before the pause. A round in which nothing could be sent while the trace is running (every send failed or was skipped) is still recorded, with one exception: an empty round that closes right after the trace resumes, before any probe has left, is taken for the paused tracer's last one and is not recorded.
- **Destination moves** (since v0.3.1): a line when the destination row moves to another TTL, `round 14: destination moved from ttl=9 to ttl=8`.
- **Auto fallback** (since v0.3.2): a line when `-P auto` switches to ICMP, `round 3: no reply to any probe, switched to ICMP: this round is not counted, and every hop's counts restart`. The round lines after it count from the reset, and keep the round numbers `--count` counts.
- **Alerts**: a line when an alert is raised and a line when it clears, with the alert's text (on the cleared line, the text from the last round the alert was up). Report mode shows no alerts; its log records the ones the TUI would have raised with the same `--alert-*` settings.
- **TCP replies** (`-P tcp` only), lines starting `tcp receive:`: where the destination's replies are read from (on macOS the BPF device, the interface, its link type and the filter in words), and after each round's sends and at exit the running totals: `round 12: tcp receive totals: 208 segments read, 72 from the target, 72 SYN-ACK/RST, 72 matched`. On Linux "segments read" counts every TCP segment the host received. On macOS a last line gives the capture's own counts when the device is closed.

---

## Keyboard Shortcuts

| Key | Action |
|-----|--------|
| <kbd>j</kbd> / <kbd>k</kbd> | Scroll down / up one line |
| <kbd>↓</kbd> / <kbd>↑</kbd> | Scroll down / up one line (single target; with several targets they move focus, see below) |
| <kbd>g</kbd> / <kbd>G</kbd> | Jump to top/bottom |
| <kbd>p</kbd> | Pause/resume probing (every probe type, the direct echoes included) |
| <kbd>r</kbd> | Reset all hop stats |
| <kbd>d</kbd> | Cycle display modes (Default → Health → Latency → Variability → Probe Detail) |
| <kbd>e</kbd> | Export the current trace to a file (see [Exporting from the TUI](#exporting-from-the-tui)) |
| <kbd>q</kbd> | Quit (prints final summary) |
| <kbd>Esc</kbd> | Open settings menu |

**Multi-target mode only:**

| Key | Action |
|-----|--------|
| <kbd>↑</kbd> / <kbd>↓</kbd> | Move focus to the previous / next target (<kbd>j</kbd> / <kbd>k</kbd> still scroll) |
| <kbd>Tab</kbd> | Move focus to the next target, wrapping to the first |
| <kbd>Space</kbd> | Mark/unmark target for column comparison |
| <kbd>c</kbd> | Toggle column view (bordered panes, one per target) |

### Config file location

| Platform | Path |
|----------|------|
| Linux/macOS (default) | `~/.config/via/config.toml` |
| Linux/macOS with `XDG_CONFIG_HOME` set | `$XDG_CONFIG_HOME/via/config.toml` |
| Windows | `%APPDATA%\via\config.toml` (falls back to `%USERPROFILE%\AppData\Roaming\via\config.toml` if `APPDATA` is empty) |

**Under `sudo`** (since v0.3.1), on Linux and macOS, the files `via` writes belong to the user who ran `sudo`, not to root.
- `~` in the table above is that user's home, looked up from `SUDO_USER` or `SUDO_UID`, not `$HOME`. On Linux, `sudo` sets `HOME` to root's.
- The config file, an export from the TUI, and any directory `via` creates for them are owned by `SUDO_UID:SUDO_GID`. So is a `--debug-log` file that `via` creates in a directory of that user's; a debug log that already exists keeps its owner, and one created in another directory, `/tmp` for example, stays owned by root, with one warning on stderr.
- A config file that root owns, left by an earlier `sudo via`, is given back to that user the next time settings are saved. Other files that already exist keep their owner.
- `via` writes only in the user's own directories, or in a root-owned directory inside one of theirs, such as a `~/.config/via` left by an earlier `sudo via`. Root would otherwise create a file in other directories that the user couldn't. An export started from any other directory, `/tmp` or `/etc` for example, goes to the user's home instead (see [Exporting from the TUI](#exporting-from-the-tui)).
- A config file or export that is a symlink is not written through, and a config file that is a symlink, or has a second name, isn't read: the save fails, or `via` reports the config error at startup. Without `sudo` both work as before.
- If the user can't be looked up, or a file can't be given to them, `via` writes the file anyway, owned by root, and prints one warning on stderr.
- `XDG_CONFIG_HOME`, if `sudo` kept it, still chooses the directory.
- `via` itself still runs as root.

A key from an older release that `via` no longer uses does not stop the file from loading. The key is ignored, and `via` prints one warning line for it on stderr at startup:

```
warning: config: PingSupplement was removed in v0.3.0 and is ignored
```

Saving settings from the menu writes only current keys, so the removed key is gone from the file after the next save. `ping_supplement` (also accepted as `PingSupplement`) is the only such key today.

### Starting view (`display_mode`)

`display_mode` in the config file, or **Display Mode** under Display & Enrichment in the settings menu (<kbd>Esc</kbd>), chooses the view `via` opens in (since v0.3.1):

| `display_mode` | View |
|----------------|------|
| `default` | Default |
| `health` | Health |
| `latency` | Latency |
| `variability` | Variability |
| `probes` | Probe Detail |

Changing Display Mode in the menu and saving switches the running view to the one chosen. Saving other settings with Display Mode left as it was keeps the view you are in. <kbd>d</kbd> still cycles the views and does not change the setting.

### Exporting from the TUI

Press <kbd>e</kbd> during a trace to write a snapshot of the current hop table to a file.

- **Format** — `json` by default. Set `export_format` in the config file (see [Config file location](#config-file-location)) to `json`, `csv`, or `dot` to change it. Case does not matter, and `graphviz` means `dot`, as with `--output`. Any other value is reported on stderr at startup and the export writes JSON instead (since v0.3.1).

  ```toml
  export_format = "csv"
  ```

  `via` reads the config file at startup, so set `export_format` before starting `via` or restart it after changing the file. Pressing <kbd>e</kbd> during a trace keeps using the format loaded at startup.

  The settings menu does not show `export_format`. Saving settings from the menu keeps its value, and writes `export_format = "json"` when the key was not set.
- **Location** — the file is written to the current working directory (the directory you ran `via` from).
- **File name** — `via-<target>-<timestamp>.<format>`, where `<target>` is the target as given on the command line and `<timestamp>` is local time as `YYYYMMDD-HHMM` (e.g. `via-google.com-20261124-1530.json`). Exporting again within the same minute overwrites the earlier file. With more than one target the file is `via-multi-<timestamp>.<format>` and holds every target that did not fail at startup.
- **Result** — the status line shows `Exported to <path>` or `Export failed: <error>` for a few seconds.
- **Under `sudo`** (since v0.3.1) — the file belongs to the user who ran `sudo`. If the current directory isn't theirs, for example `/tmp` or `/etc`, the export goes to their home directory and the status line says `Exported to <home>/via-<target>-<timestamp>.<format> (the current directory is not yours)`. If their home can't be found, or isn't theirs either, the export fails and says why.

### Exporting from the command line

`--output` / `-o` exports a trace without the TUI. It takes `json`, `csv` or `dot` (case-insensitive; `graphviz` is accepted for `dot`); any other value is an error.

- **Report mode** — `-o` implies `--report`, so `-r` is optional. `via` runs `--count` rounds (10 if `-c` is not given), writes the export and exits. The last round stays open until its probes are answered or time out, so when a hop is silent the run can take up to one `--timeout` longer than count × interval. If the export cannot be written (a full disk, a closed pipe), `via` reports the write error and exits non-zero.
- **Where it goes** — standard output. There is no file argument; redirect or pipe it. Warnings and errors go to stderr, so they stay out of the export.

```bash
via -c 5 -o json example.com > trace.json
via -c 5 -o csv example.com > trace.csv
via -c 5 -o dot example.com | dot -Tsvg > path.svg
```

- **JSON** — the full report: version, timestamp (UTC, also for each target of a multi-target export), target, protocol, and every hop with its nodes, loss figures, probe counts and RTT stats (see [Rate-Limit Detection](#rate-limit-detection) for the loss fields).
- **CSV** — a header row, then one row per node: `ttl`, `ip`, `hostname`, `asn`, `as_org`, `loss_pct`, `sent`, `received`, `avg_ms`, `best_ms`, `worst_ms`, `last_ms`, `stdev_ms`, `jitter_ms`, `flow_ids` (joined with `;`), `stability_pct`, `trend`, `headline_loss_pct`, `loss_kind`, `rate_limited`, `icmp_ttl_sent`, `icmp_ttl_received`, `primary_sent`, `primary_received`, `echo_sent`, `echo_received`, `echo_ignored`, `hop_echo_sent`, `hop_echo_received`, `verdict_held`, `verdict_probes_sent`, `verdict_probes_received`, `error`. `loss_pct` is the raw TTL-probe loss; `headline_loss_pct`, `loss_kind`, `hop_echo_sent`, `hop_echo_received`, `verdict_held`, `verdict_probes_sent` and `verdict_probes_received` are the hop's, repeated on each of its nodes. `echo_sent` and `echo_received` are the node's raw echo counts, and `echo_ignored` is `true` for a node left out of the hop's echo totals. `verdict_held` is `true` while the hop keeps an earlier verdict, and `verdict_probes_sent` and `verdict_probes_received` are the TTL-probe counts the verdict was made from (see [Rate-Limit Detection](#rate-limit-detection)). A hop that never answered is one row with `*` as its `ip`, the node columns empty, and the hop's `loss_pct`, `sent`, `received`, `headline_loss_pct`, `loss_kind`, `hop_echo_sent`, `hop_echo_received`, `verdict_held`, `verdict_probes_sent` and `verdict_probes_received`. `error` is empty for a target that was traced. With several targets, a target that could not be traced is one row with its `target`, the hop and node columns empty, and the message in `error`.
- **DOT** — a Graphviz digraph of the path: one box per node labelled with IP, hostname, average RTT and loss, nodes grouped into a dashed cluster per AS, and silent hops drawn as dashed ellipses.

With more than one target, the targets are traced one after another and written as a single export: JSON is one object with a `targets` array, CSV has a leading `target` column, and DOT is one graph in which a router seen by several targets is a single node.

---

<details>
<summary>Architecture</summary>

`via` is built on a fully concurrent architecture that keeps every subsystem independent:

- **Protocol-agnostic probe engine** runs in its own goroutine behind a `ProbeProtocol` interface, firing packets without waiting for DNS or the UI
- **DNS resolver** uses a worker pool (4 goroutines) with dedup and caching — lookups never block probes
- **ASN enricher** uses the same worker pool pattern to look up AS numbers via Team Cymru DNS — zero config, no API keys
- **TUI renders independently** on a 100ms tick, reading from thread-safe shared state
- **No serialized I/O** — unlike mtr (single-threaded C with synchronous DNS), every operation runs concurrently

The result: probes keep firing at full speed while hostnames resolve in the background and the UI stays smooth.

</details>

## Testing

`via` runs a cross-platform test matrix on every push to `main` and `feat/*`
branches (see `.github/workflows/test.yml`).

**Locally:**

```
make test          # go test ./...  (fast, no race detector)
make test-race     # go test -race ./...
make test-tui      # TUI package only
make coverage-gate # enforce per-package coverage floors
```

**Regenerating golden files** after intentional TUI output changes:

```
make golden-update
```

Then review the diff to `internal/tui/testdata/**/*.golden` and commit
alongside the code change.

### Root-only tests

A few tests in `internal/probe` open real raw sockets (and `/dev/bpf*` on
macOS) and send to the loopback addresses, `127.0.0.1` and `::1`. Without
root they skip, so `make test` and `make test-all` never run them. To run
them, on Linux or macOS:

```
make test-root-build     # as your normal user
sudo make test-root
```

`make test-root` sets `VIA_REQUIRE_RAW_SOCKETS=1`, which turns those tests'
skips into failures: a host that cannot open a raw socket, or has no IPv6
loopback, fails the run instead of passing with the test skipped. CI runs
them on every pull request: on macOS in the `macos-latest` test job, on
Linux in the `lab` job.

### Soak tests (opt-in)

Long-running live-network sweep to catch environmental, timing, and leak
bugs. NEVER runs on CI. Requires `make install` first plus sudo or
CAP_NET_RAW on `~/bin/via`.

```
make soak-test
```

Runs 10+ trace scenarios (v4/v6/mixed, UDP/TCP/ICMP/auto) against public
hosts, tracks goroutine count and heap growth, and reports any suspicious
patterns. ~30 minute runtime.

**CI matrix:** Ubuntu, macOS, and Windows against Go 1.25.6. Build, race,
coverage, and per-package coverage floors all run on each OS.

## Changelog and contributing

Release notes are on the [GitHub releases page](https://github.com/tonhe/viaduct/releases), which is the project's changelog. To contribute, start with [CONTRIBUTING.md](CONTRIBUTING.md). Design notes are in [docs/](docs/): [architecture](docs/ARCHITECTURE.md) and the [TUI design guide](docs/UI-DESIGN.md).

## License

MIT
