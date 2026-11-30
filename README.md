<h1 align="center"><img src="docs/assets/hero.svg" alt="Kravis: a local-first CRM for agents. Grep it, diff it, keep it in git. Plain JSON files on your disk. No server, no account." width="100%"></h1>

<p align="center">
  <a href="https://github.com/diegomarino/kravis/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/diegomarino/kravis"></a>
  <a href="https://github.com/diegomarino/kravis/actions/workflows/ci.yml"><img alt="CI" src="https://img.shields.io/github/actions/workflow/status/diegomarino/kravis/ci.yml?branch=main&label=ci"></a>
  <img alt="Go" src="https://img.shields.io/github/go-mod/go-version/diegomarino/kravis">
</p>

Kravis is a local-first CRM for agents. Agents and the people they work for use it to record and follow relationships and work: people, organizations, users, interactions (emails, meetings, calls), the tasks that follow from them, and deals, projects and notes.

<img src="docs/assets/agent.svg" alt="Pam asks her agent to log a call and the follow-up; the agent runs kravis as its own user, and the task records it as created_by" width="100%">

## Install

The binary, with Go:

```sh
go install github.com/diegomarino/kravis/cmd/kravis@latest
```

Or download one for macOS or Linux from [Releases](https://github.com/diegomarino/kravis/releases). Check it with `kravis --version`.

The skill, so your agent knows the commands, the flags and what to do on an error:

<!-- x-release-please-start-version -->
```sh
npx skills add https://github.com/diegomarino/kravis/tree/v0.5.0/skills/kravis
```
<!-- x-release-please-end -->

Then ask it in plain words: "log my call with Laura and remind me to send her the proposal on Friday".

## Five-minute quickstart

Start in an empty folder. Pam sets up her workspace, registers one of her agents and logs an intro call with Laura Mendez, of Bluefield Foods.

```sh
kravis init --timezone America/New_York --organization "Dunder Mifflin" --user pam --user-name "Pam Beesly" --user-email pam.beesly@dundermifflin.example
kravis user create "pam-agent-task-worker" --agent --holder org_dunder-mifflin --handler us_pam
kravis organization create --name "Bluefield Foods" --domain bluefield.example
kravis person create --name "Laura Mendez" --email laura.mendez@bluefield.example
kravis interaction create --channel call --occurred-at 2026-11-10T14:00:00Z --subject "Intro call" --participant pe_laura-mendez
kravis task create --title "Send Laura the proposal" --assignee us_pam --agent us_pam-agent-task-worker --interaction it_2026-11-10-intro-call --due 2026-11-20
kravis task list
```

`task list` shows the follow-up, by due date. The task ID is generated, so yours differs:

```json
{"data":[{"id":"tk_01m8j3zeaafvesx1gq5702qmn8","title":"Send Laura the proposal","live":true,"holder":"org_dunder-mifflin","status":"todo","category":"open","assignee":"us_pam","agent":"us_pam-agent-task-worker","due":"2026-11-20"}],"filters":{"holder":"org_dunder-mifflin","live":true},"total":1,"next_cursor":null}
```

## What's in a workspace

The usual records, typed by Pam: a client company, a person there, a deal and a meeting about it.

<img src="docs/assets/records.svg" alt="Pam creates the usual records: Bluefield Foods, Laura Mendez who works there, a deal with Bluefield and a meeting about it" width="100%">

[![The records folder: people and organizations, users, interactions and notes, deals, projects and tasks](docs/assets/entities.svg)](docs/assets/entities.svg)

- **Local.** One file per record, in a folder you own. There is no database and no service to run. To share a workspace between machines, keep it in an S3-compatible bucket such as Tigris: `KRAVIS_WORKSPACE=s3://<bucket>/<prefix>`. With writers in several regions, the bucket must be Single-region or Multi-region (see [Storage](docs/storage.md#a-workspace-in-a-bucket)).
- **Agents first.** Off a terminal, every command prints one JSON object, and an error carries a hint for what to try next. A skill teaches your agent the commands. Each agent is a user with its own identity and works under a human, its handler, who answers for it.
- **No one-to-one limits.** A deal has any number of parties, people or organizations, each in any number of party roles. A person can belong to any number of organizations. An interaction can concern several deals and projects at once. A note can be about several people, organizations, deals and projects.

[Read the manual](https://diegomarino.github.io/kravis/) · [CLI reference](https://diegomarino.github.io/kravis/reference/) · [Quickstart](docs/quickstart.md) · [CLI contract](docs/cli.md)

## License

MIT, see [LICENSE](LICENSE).
