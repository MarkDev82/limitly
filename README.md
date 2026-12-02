# Limitly

> **know your limits**

**One terminal panel for the usage limits of your AI coding CLIs** — Claude Code, Codex, Antigravity, Grok and GitHub Copilot — with live percentages and reset timers, detected automatically from your machine.

[Español](README.es.md)

![limitly usage view](docs/usage.png)

If you keep several agents open at once, each with its own 5-hour window, weekly cap and reset time, `limitly` puts all of them on one screen. It looks and behaves like the AI CLIs you already use: a full-window panel that fits your terminal, keyboard **and** mouse control, and a settings page to choose what you see.

- **Automatic.** Finds `claude`, `codex`, `agy`, `grok` and `copilot` on your machine. Nothing to configure.
- **Fast.** A single ~5 MB binary; the panel opens instantly from cache and refreshes in the background.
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

- **Go**: `go install github.com/MarkDev82/limitly/cmd/limitly@latest`
- **Manual**: download the archive for your platform from [Releases](https://github.com/MarkDev82/limitly/releases), check it against `checksums.txt` and put the binary on your PATH.

> macOS and Linux: the code is cross-platform and release archives are built for both, but only Windows is tested and has an installer so far.

## Using it

| | |
|---|---|
| `tab` / `shift+tab`, `←` `→` | switch between **Usage** and **Settings** |
| `↑` `↓` / `j` `k`, `pgup` `pgdn`, `home` `end` | scroll (Usage) · move the selection (Settings) |
| `space` / `enter` | toggle or cycle the selected setting (`←` `→` also work) |
| `r` | refresh everything now |
| `u` | install the new version (only when one is available) |
| `v` | switch between *used* and *left* |
| `q` / `ctrl+c` | quit |
| **mouse** | click the tabs, `⇅ used`, `⟳ refresh` and any setting; the wheel scrolls |

While the mouse is captured, hold **Shift** to select text with your terminal.

![limitly settings view](docs/settings.png)

### Settings

Every change is saved the moment you make it (you will see `✓ saved`) to `%APPDATA%\limitly\config.json`, so closing the terminal never loses anything. It is also safe to keep several panels open: each change is merged with what the other panels saved, and open panels pick up each other's changes within a couple of seconds. If the file ever becomes unreadable it is kept as `config.json.bad`, defaults are used, and you are told.

- **General**: refresh interval (1–15 min or manual) · show values as *used* / *left* · reset time *relative* / *absolute* / *both* · "updated" caption · show tools that aren't installed.
- **Per tool**: show on the dashboard · plan badge · reset timers · and one switch for every limit it reports (for example *Weekly · Opus*).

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
limitly render --demo    draw one frame with sample data (add: 100x30, settings, --color)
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
- optional local token statistics per day and per model
- burn-rate hints ("at this pace you'll hit the limit in…")

## License

**Free to use, not to sell.** `limitly` is released under the [PolyForm Noncommercial License 1.0.0](LICENSE): you may use, copy, modify and share it for any noncommercial purpose (personal use, study, hobby projects, charities, schools, research, public institutions), but you may not use it to make a profit. This is a source-available licence, not an OSI "open source" one. Versions 0.1.0 and 0.2.0 were published earlier under the MIT licence and remain available under it.
