# ADR-0002: Go single-binary stack for server and desktop agent

- Status: Accepted
- Date: 2026-12-24
- Decides: D2 in `docs/ARCHITECTURE.md`
- Issue: #1

## Context

CoreView targets Linux servers/desktops and Windows desktops now, with
Android as a later phase; macOS and iOS are out of scope. Devices sit
behind NAT and home routers, installs must be zero-config for a
non-expert self-hoster, and the agent must stay lightweight. The
research synthesis in `docs/RESEARCH.md` (stack and footprint front,
cross-checked against three external reports) evaluated Go, Rust,
Python, and Node against distribution, cross-compilation to
`linux/arm64` and `windows/amd64`, footprint, and operability. Exact
benchmark and footprint figures in those reports are treated there as
dated hypotheses, not evidence; direction converged with high
confidence on Go.

## Decision

1. **Go for both the server and the desktop agent**, built as static
   binaries with `CGO_ENABLED=0` (`cmd/coreview`, `cmd/coreview-agent`).
   The toolchain line is pinned in `go.mod` (Go 1.27.4 at acceptance).
2. **Standard library first**: `net/http` for the server with no web
   framework, and no broker, container, or runtime prerequisite for
   either binary.
3. **Named libraries only where the standard library has no answer**:
   `modernc.org/sqlite` for embedded storage (see ADR-0004),
   `github.com/shirou/gopsutil/v4` for host metrics on Linux/Windows,
   and `github.com/google/uuid` for identifiers. These are the only
   direct dependencies at acceptance; anything else needs its own
   justification.
4. **Agent shape**: outbound-only HTTP client, no inbound listener, no
   server-issued commands, least privilege for basic metrics (see
   ADR-0001 and ADR-0003). Service installation (systemd / Windows
   Service) is deferred to #9; no service-manager library is adopted
   until that part evaluates it.
5. **Dashboard direction (not yet implemented)**: server-rendered pages
   with htmx, a frontend embedded in the server binary, and SSE for
   live views, with polling as fallback and no SPA framework unless
   interactive charts come to dominate. The GUI itself is roadmap P10
   (#4); D6 (real-time strategy) stays open until that implementation
   settles the details.

## Consequences

- One binary per component; trivial cross-compilation to
  `linux/amd64`, `linux/arm64`, and `windows/amd64`, including to a
  small VPS or single-board computer, with nothing else to install.
- Rust remains a credible later rewrite for the agent alone once the
  protocol stabilizes, if a sub-5 MB footprint ever becomes a hard
  requirement and the team is Rust-fluent. Python and Node were
  rejected for the agent/server core: no native static binary,
  large or extracted-at-runtime footprints, and weaker
  cross-compilation stories.
- Footprint numbers from the research (idle RSS, binary size, CPU at
  a given cadence) are design goals and exit thresholds to measure in
  prototype spikes, not guarantees of this ADR. The collector cost is
  dominated by collection frequency and what is enumerated, not by
  the language; process lists stay out of the base collector.
- Docker Compose may be offered later as a server-only convenience,
  never as a requirement and never for the agent.

## References

- `docs/RESEARCH.md` — stack and footprint synthesis and external
  cross-checks.
- `docs/ARCHITECTURE.md` — D2; `go.mod` — pinned toolchain and
  direct dependencies.
