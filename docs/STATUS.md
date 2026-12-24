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

## Work in progress

- Research phase: all five internal research fronts have returned and
  are synthesized in `docs/RESEARCH.md` (existing tools, agent↔server
  communication and failure states, security/enrollment, stack and
  footprint, alerts/reports/notifications). Candidate directions are
  recorded there but not yet accepted as ADRs.
- External research reports (Gemini, Qwen, Sonnet) requested by the user;
  synthesis pending their return.

## Next steps

- Create the GitHub remote (owner, visibility, and license to be decided
  by the user), then open the first issues for the research synthesis and
  the stack/transport ADRs. Issue numbers do not exist yet.
- Synthesize all research into `docs/RESEARCH.md` and resolve open
  decisions D1–D7 in `docs/ARCHITECTURE.md` via ADRs.

## Blockers

- No GitHub remote: issues, pushes, and CI are not possible yet.
- License not chosen.
- External research reports not received yet.
- Windows support is a stated target with no verification record.
