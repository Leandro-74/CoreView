<h1 align="center">CoreView</h1>

<p align="center">
  A lightweight, self-hosted dashboard to monitor servers, notebooks, and phones.
</p>

<p align="center">
  <a href="./README.md">English</a> | <a href="README.pt-BR.md">Português</a>
</p>

> ⚠️ Planning phase. CoreView has no implementation yet. The design is being researched before any code is written. See `docs/ARCHITECTURE.md` and `docs/RESEARCH.md`.

## About

CoreView is the idea of a small, modular, self-hosted monitoring dashboard. A lightweight agent on each device reports its state to a central server. The user opens the dashboard to see the current state of every device in near real time. Alerts and periodic reports can be sent by email or Telegram.

The goal is a tool that anyone can self-host on a home server, a local machine, or a small VPS, without being tied to one specific setup.

## Features

Planned features, still under research:

- Show the current state of each device in a web dashboard.
- Receive periodic reports from a lightweight agent on each device.
- Classify device states, such as online, unreachable, or agent stopped.
- Send alerts and reports by email.
- Send alerts and reports by Telegram.
- Run the server and agents on different operating systems.

## Requirements

To be defined after the research phase. Planned targets are Linux, Windows, macOS, and Android devices, plus a server machine or VPS to host the dashboard.

## Installation

Not available yet. There is no code to install in the current phase.

## Usage

Not available yet. The first usable version will be defined after the architecture decisions in `docs/`.

### First run

Not applicable yet.

### Options

Not applicable yet. Configuration variables are drafted in `.env.example` and will change with the stack decision.

## Project structure

```
CoreView/
├── docs/               # architecture, status, and research notes
├── AGENTS.md           # project-specific instructions for contributors/agents
├── CHANGELOG.md        # release notes
└── README.md           # this file
```

## How it works

The working hypothesis is simple. Each device runs a small agent. The agent connects outward to the CoreView server, so it works behind home routers and firewalls. The agent sends heartbeats and basic health information. The server stores the last known state of each device and shows it in the dashboard. When something needs attention, the server sends a notification by email, Telegram, or another channel.

This design is a hypothesis under study, not a final decision. See `docs/ARCHITECTURE.md` for the open questions.

## Contributing

Found a bug or have an idea? Open an issue after the GitHub remote is created. Until then, see `docs/STATUS.md` for the current blockers and next steps.

## License

To be defined before the first release.
