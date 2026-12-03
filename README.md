# Limitly

> **know your limits**

**One terminal panel for the usage limits of your AI coding CLIs** — Claude Code, Codex, Antigravity, Grok and GitHub Copilot — with live percentages and reset timers, detected automatically from your machine.

[![npm](https://img.shields.io/npm/v/@mkdev82/limitly?label=npm&color=444)](https://www.npmjs.com/package/@mkdev82/limitly) [![release](https://img.shields.io/github/v/release/MarkDev82/limitly?color=444)](https://github.com/MarkDev82/limitly/releases/latest) [![licence: MIT](https://img.shields.io/badge/licence-MIT-444)](LICENSE)

[Website](https://limitly.markelicedo.site) · [Español](README.es.md)

![limitly usage view](docs/usage.png)

If you keep several agents open at once, each with its own 5-hour window, weekly cap and reset time, `limitly` puts all of them on one screen. It looks and behaves like the AI CLIs you already use: a full-window panel that fits your terminal, keyboard **and** mouse control, and a settings page to choose what you see.

- **Automatic.** Finds `claude`, `codex`, `agy`, `grok` and `copilot` on your machine. Nothing to configure.
- **Fast.** A single binary, under 4 MB to download; the panel opens instantly from cache and refreshes in the background.
- **Private.** It never reads your credentials and has no telemetry. The only network requests limitly makes itself go to GitHub: a check for a new release at most every 12 hours (a HEAD request, which shows GitHub your IP address and the limitly version) and, when updates are automatic or you ask for one, downloading that release. Turn both off in Settings → Updates or with `LIMITLY_NO_UPDATE_CHECK=1` (details [below](#updating)).
- **Responsive.** Cards flow into columns on wide windows and stack on narrow ones; it keeps working down to 36×8.
- **Configurable.** Show or hide each tool, each limit, plan badges, reset timers; choose *used* or *left*, relative or absolute reset times, and the refresh interval.
- **Calm.** The interface is monochrome — your terminal's own text colour, greys, bold and highlighted text. The only colour is each provider's: its frame and name. A limit that is close to running out gets heavier (bold from 60 %, highlighted from 85 %) instead of turning red.

## Install

**Windows 10/11** — one line in PowerShell (no admin rights, works in Windows PowerShell 5.1 and PowerShell 7):

```powershell
irm https://raw.githubusercontent.com/MarkDev82/limitly/main/install.ps1 | iex
```

Then open a new terminal and run:

```powershell
limitly
```

The installer downloads the release zip, verifies its SHA-256, installs to `%LOCALAPPDATA%\Programs\limitly` and adds that folder to your user PATH. Run it again any time to update. If you have the tool under its old name, **cleanusage**, this same command replaces it: the old program and its PATH entry are removed and your settings carry over. To remove it: `$env:LIMITLY_UNINSTALL=1; irm https://raw.githubusercontent.com/MarkDev82/limitly/main/install.ps1 | iex`.

Other ways:

- **npm** (also pnpm and yarn): `npm install -g @mkdev82/limitly`, or try it with `npx @mkdev82/limitly`
- **Scoop**: `scoop bucket add limitly https://github.com/MarkDev82/scoop-limitly; scoop install limitly`
- **winget**: `winget install MarkDev82.limitly`
- **Go**: `go install github.com/MarkDev82/limitly/cmd/limitly@latest`
- **Manual**: download the archive for your platform from [Releases](https://github.com/MarkDev82/limitly/releases), check it against `checksums.txt` and put the binary on your PATH.

> macOS and Linux: the code is cross-platform and release archives are built for both, but only Windows is tested and has an installer so far.

## Using it

| | |
|---|---|
| `tab` / `shift+tab`, `←` `→` | previous / next tab: **Usage · Tokens · History · Settings** (in Settings `←` `→` change the value) |
| `1` `2` `3` `4` | jump to a tab |
| `[` `]` | History: shorter / longer time range |
| `↑` `↓` / `j` `k`, `pgup` `pgdn`, `home` `end` | scroll (Usage, Tokens, History) · move the selection (Settings) |
| `space` / `enter` | toggle or cycle the selected setting (`←` `→` also work) |
| `r` | refresh everything now |
| `u` | install the new version (only when one is available) |
| `v` | switch between *used* and *left* |
| `q` / `ctrl+c` | quit |
| **mouse** | click the tabs, `⇅ used`, `⟳ refresh` and any setting; the wheel scrolls |

While the mouse is captured, hold **Shift** to select text with your terminal.

### Tokens and forecast

The **Tokens** tab keeps the main tab clean and answers two questions per tool.

![limitly tokens view](docs/tokens.png)

- **When will this limit run out?** Under every limit, one line says where it is headed at the current pace: `on track for 74% at reset`, or `⚠ limit in ~8h 43m (22:43) · 2d 20h before reset`. The estimate extrapolates the percentage the tool itself reports (from the readings limitly records, see History), not tokens: the limits weigh models, caching and peak hours in ways nobody can see from outside, so only the provider's own percentage is "what runs out". It says `collecting data` until it has seen enough, never counts down from a stale reading, and does not flip between verdicts on rounding noise.
- **How many tokens in this window?** Each limit shows the tokens spent since its window began (a per-model limit counts only that model); the bar splits them into what you sent (plain) and what came back (grey).
- **How many tokens overall?** Today, the last 5 hours, 7 and 30 days, a 24-hour sparkline, the share of each model and the cache reads on their own. *New* tokens are fresh input + cache writes + output; cache reads are listed separately because they would drown everything else.

### History

The **History** tab draws what limitly has recorded, in the same monochrome style. Pick a range with `[` `]` or by clicking: 24 h, 7 d, 30 d or 90 d.

![limitly history view](docs/history.png)

Each tool gets one bar chart of the tokens it used: 24 hourly columns on 24 h, 7 daily columns on 7 d, 10 stretches of 3 days on 30 d and 13 weekly columns on 90 d, the current period last. The title gives the total and the busiest column.

### Settings

![limitly settings view](docs/settings.png)

Every change is saved the moment you make it (you will see `✓ saved`) to `%APPDATA%\limitly\config.json`, so closing the terminal never loses anything. It is also safe to keep several panels open: each change is merged with what the other panels saved, and open panels pick up each other's changes within a couple of seconds. If the file ever becomes unreadable it is kept as `config.json.bad`, defaults are used, and you are told.

- **General**: refresh interval (1–15 min or manual) · show values as *used* / *left* · reset time *relative* / *absolute* / *both* · "updated" caption · show tools that aren't installed.
- **Updates**: automatic · notify only · off (see below).
- **Data**: record usage history · how long to keep it (30 days, 90 days, 1 year, forever) · count tokens from local logs · rebuild token statistics · forget recorded data (asks you to press twice).
- **Per tool**: show on the dashboard · plan badge · reset timers · count tokens · and one switch for every limit it reports (for example *Weekly · Opus*).

## Updating

limitly looks for a new release at most every 12 hours. **Settings → Updates → Install updates** chooses what happens:

| Mode | What it does |
|---|---|
| `automatic` (default) | downloads the release, verifies its SHA-256 against `checksums.txt`, checks that the new program answers `--version` and swaps it in. Open panels keep running the old version until you restart them; the header shows `↻ restart`. |
| `notify only` | shows `↑ v0.6.0` in the header; press `u` (or click it) to install. |
| `off` | never looks. |

`LIMITLY_NO_UPDATE_CHECK=1` also disables the automatic checks. Development builds and copies installed with `go install` or a package manager are never replaced; they only tell you. You can also run it by hand: `limitly update`, `limitly update --check` (exit 10 when there is news) or `limitly update --version v0.4.0` to go back. The old program is kept as `limitly.exe.old` until the next start, because Windows cannot delete a running program.

## How the numbers are obtained

`limitly` does not scrape websites and does not touch your tokens. It asks each vendor's own CLI, which authenticates itself:

| Tool | Source | Typical time |
|---|---|---|
| **Claude Code** | `claude -p "/usage"` — a local command: no model call, no tokens spent, no session saved — plus `claude auth status` once for the plan name | ~2 s |
| **Codex** | `codex app-server` (JSON-RPC `account/rateLimits/read`); if that fails, the newest rate-limit snapshot Codex itself wrote in `~/.codex/sessions` | ~2 s |
| **Antigravity** | `agy -p /usage --output-format json` | ~2 s |
| **Grok** | `grok usage --json` (starts Grok's background service, so it is asked at most every 10 min) | ~3 s |
| **GitHub Copilot** | see below: it has no command for the plan, so the CLI is driven in a hidden terminal | ~3 s, at most every 10 min |

**Copilot** is the odd one out: `copilot -p "/usage"` is sent to the model (and costs a call) and ACP only reports the current session, so the plan usage is only on the interactive `/usage` screen. `limitly` therefore runs Copilot CLI in a hidden pseudo-terminal with a private `COPILOT_HOME` (your own Copilot sessions, history and logs are never touched), confirms the folder-trust question for that run only, types `/usage` and reads the screen. Only the account **login names** are copied into the private home, never a credential: the token stays in the Windows credential store. The figure is account-wide, so it includes Visual Studio Code and every other Copilot client. This needs Windows for now and is refreshed at most every 10 minutes.

What it stores: only the resulting numbers, in `%LOCALAPPDATA%\limitly` (so a new window opens with data on screen, and several open panels share one set of calls). `claude auth status` also prints your account e-mail; it is read in memory for the plan name and discarded.

### Tokens and history: what is read and what is kept

Token counts come from the logs each tool already keeps on your computer: `~/.claude/projects` (Claude Code), `~/.codex/sessions` (Codex), `~/.copilot/session-state` (Copilot), `~/.grok/agent-host/sessions` (Grok) and `~/.gemini/antigravity-cli/brain` (Antigravity). limitly reads **only counters, the model name and the time** of each request: never a prompt, an answer, a file name or a project path. Those fields are never copied, so there is nothing of the sort to leak. What it keeps, in `%LOCALAPPDATA%\limitly\data`: the percentage and reset time of every reading (`history\`) and token totals per hour and model (`tokens\`). Nothing is sent anywhere. It keeps working when a tool later deletes its logs, because the totals are kept; the retention you choose in Settings → Data applies to both. Turn it all off with *Record usage history* and *Count tokens from local logs*, or erase it with *Forget recorded data*. Compressed Codex logs (`.zst`) are not read.

This section is about the usage numbers; the update check above is the only other thing limitly asks the network for. Child processes run hidden, at low priority, with a hard timeout, and are killed as a tree if they hang. If a CLI changes its output or a call fails, the panel keeps showing the last good data with a warning and backs off before trying again.

Tested with Claude Code 2.1.333, Codex CLI 0.172.0, Antigravity CLI 1.5.21, Grok 2.0.6 and GitHub Copilot CLI 1.0.118 on Windows 11. These are the vendors' own commands rather than a published API, so a future CLI update could change them — `limitly doctor` shows exactly what each source returned.

## Commands

```text
limitly                  open the panel
limitly --json           fetch fresh data and print it as JSON
limitly --json --cached  print the cached data as JSON (instant)
limitly --once           print a one-shot text summary
limitly update           install the newest release (--check: only look; --version vX.Y.Z: a given one)
limitly doctor           show what was detected, from where, and how long each source took
limitly config           print the path of the settings file
limitly render --demo    draw one frame with sample data (add: 100x30, usage|tokens|history|settings, 24h|7d|30d|90d, --color)
```

Override a CLI location with `LIMITLY_CLAUDE`, `LIMITLY_CODEX`, `LIMITLY_AGY`, `LIMITLY_GROK` or `LIMITLY_COPILOT`; relocate settings and cache with `LIMITLY_HOME`.

## Build and test

```powershell
go build ./cmd/limitly
go test ./...
```

Needs Go 1.26+. The TUI is built with [Bubble Tea](https://github.com/charmbracelet/bubbletea) v2 and [Lip Gloss](https://github.com/charmbracelet/lipgloss) v2. `scripts/release.ps1 vX.Y.Z` builds every platform archive and publishes the release.

## Roadmap

- Copilot on macOS / Linux (needs a pseudo-terminal runner there)
- macOS / Linux installer script and Homebrew / Scoop / winget packages

## License

**Free and open source.** `limitly` is released under the [MIT licence](LICENSE): use, copy, modify, share and even sell it, keeping the copyright notice. Versions 0.3.0 to 1.0.0 were published under the PolyForm Noncommercial License 1.0.0 and stay available under it; the MIT licence applies from the version after 1.0.0 (and to 0.1.0 and 0.2.0, which were always MIT).
