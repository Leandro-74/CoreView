# Status

## Current state

Research/planning phase. The repository skeleton and draft documentation
exist; there is **no product code** and no stack decision. The current
system for this session is Arch Linux.

## Verification

| System | Commit | Checks run | Result |
| --- | --- | --- | --- |
| Arch Linux | — (initial skeleton) | Structure checks only (below); no test suite exists | Unverified — no code to verify |
| Windows | — | None | Unverified |

Checks run on Arch Linux for the skeleton: `git check-ignore` confirms
`.env` is ignored, `.env.example` contains only fictitious placeholders,
README pair links to each other, and no product code exists yet.

Test-device probe (2026-12-24, from the Arch Linux development machine):
both test targets (Linux ARM64 VPS and Windows notebook, over
Tailscale) appear online in Tailscale. SSH to the Linux ARM64 VPS works
with the maintainer-local SSH key from this machine (the key lives
outside `~/.ssh/` on this machine; exact host/user/key path stay in
local configuration only — see `AGENTS.md`). That VPS runs Ubuntu
24.04 LTS on aarch64 (4 cores, 23 GiB RAM). SSH to the Windows notebook
still timed out during the banner exchange; its SSH service/firewall
setup is pending before it can be used for integration tests.

## Work in progress

- Research phase: all five internal research fronts have returned and
  are synthesized in `docs/RESEARCH.md` (existing tools, agent↔server
  communication and failure states, security/enrollment, stack and
  footprint, alerts/reports/notifications). Candidate directions are
  recorded there but not yet accepted as ADRs.
- External research reports (Gemini, Qwen, Sonnet) received from the
  user; cross-check against the internal synthesis in `docs/RESEARCH.md`
  is in progress, before any ADR is written.

## Next steps

- Create the GitHub remote (owner, visibility, and license to be decided
  by the user), then open the first issues for the research synthesis and
  the stack/transport ADRs. Issue numbers do not exist yet.
- Synthesize all research into `docs/RESEARCH.md` and resolve open
  decisions D1–D7 in `docs/ARCHITECTURE.md` via ADRs.

## Blockers

- No GitHub remote: issues, pushes, and CI are not possible yet.
- License not chosen.
- Windows notebook SSH service/firewall check pending (the SSH banner
  timed out despite the device being online in Tailscale).
- Windows support is a stated target with no verification record.
