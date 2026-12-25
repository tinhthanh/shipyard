# Vetgo privacy policy

Effective 25 December 2026.

This policy covers Vetgo: the desktop app for Windows and macOS, the `berth`
command and laptop agent, and `berthd`, the program that runs on the
computers you add ("boxes"). Vetgo is published by
[tinhthanh](https://github.com/tinhthanh) and is a fork of
[Shipyard](https://github.com/cosscom/shipyard), whose name still appears in
places.

## In short

- Vetgo has no account of its own, no ads, and no analytics, telemetry or
  crash reporting.
- What you do in Vetgo is kept on your own computer and boxes. The publisher
  runs no server that receives it and can't see it.
- Data leaves your computers when you use a service through Vetgo (a coding
  agent, GitHub, Linear and so on), and for the few automatic requests listed
  [below](#requests-vetgo-makes-by-itself).

## What is kept on your computers

Vetgo doesn't encrypt these files itself. Its state folder is readable only
by your user account; your disk's own encryption, if it is on, covers the
rest.

**On the computer with the app**

- Its private key, the addresses and fingerprints of the boxes you paired,
  and saved ports and routes.
- Your settings, saved prompts, projects, notifications and installed
  plugins.
- Prompts waiting for a box that is offline.
- Your Linear API key, if you connect Linear.
- A log of the laptop agent.
- Cookies and site data of pages you open in the app's browser tabs, as in
  any browser.

**On each box** (which can be the same computer)

- Its private key and the computers paired with it.
- Chats with agents: your prompts, the agents' replies, and what their tools
  read and printed. This can include code, file contents and anything else
  that appeared in the chat.
- A journal of events, such as sessions starting and agents finishing. It
  can include the commands sessions were started with, and so a task's first
  prompt.
- Projects, worktrees, automation runs, logs, screenshots agents took, and
  charts, notes and pages they made for you.
- Keys and tokens you give a feature, such as phone access or turn check.
- If you turn on the **Leadline** plugin: your development app's database
  statements with some of their values, its request traces and its logs.
- If you turn on the **Database** plugin: the addresses of your development
  databases, with their passwords.

Coding agents such as Claude Code and Codex also keep their own records and
logins, in their own folders. Vetgo reads those records to show chats and
token usage, and reads the account's name, email address, organization and
plan to show which account is in use. It shows them to you and sends them to
no one else.

## Between your computers

The app and your boxes talk directly over a connection encrypted with TLS
1.3, on which each side accepts only the key it was paired with. Terminals,
chats, files and commands travel over it. If you use Tailscale or SSH to
reach a box, the connection runs over that. Any computer you pair with a box
can do and see what your user account there can.

## Services you use through Vetgo

These receive data only when you use them. Their own terms and privacy
policies apply to what they receive.

| Service | When | What it receives |
| --- | --- | --- |
| The coding agent you run (Anthropic for Claude Code, OpenAI for Codex, or the provider of another agent) | You run an agent | Your prompts, and the code, files and command output the agent works with. The agent's own program sends this, under your account with that provider |
| GitHub | You use pull requests, issues, reviews, team setups, or automations that watch GitHub | The requests those features make, through your own `gh` login, and what you choose to post |
| Linear | You connect it with an API key | Requests for your issues, and comments you post. The key goes to Linear only |
| Tailscale | You sign in to a network in Vetgo | What Tailscale needs to connect that computer to your network |
| 1Password | You use `op://` secrets | Requests made by 1Password's own command on the box |
| Cloudflare | You share a port | The traffic of that port. Anyone with the public link can open it until you stop sharing |
| Vercel AI Gateway or OpenAI | You turn on **turn check** and choose one of them (it is off by default) | For each finished turn, up to: the first 4,000 characters of your prompt, the last 12,000 of the reply, and the session's title. What looks like a secret is replaced first |
| ntfy.sh, or your own ntfy server | You turn on phone notifications with ntfy | The notice: which agent needs you or finished, the names of the project, worktree and box, and a link to the session on your private network |
| `push.berthd.app`, run by Shipyard's publisher, and then Apple | You pair the Shipyard phone app and allow its notifications | The same names, the session's name, and the phone's sealed device token. Never what you or the agent wrote. By its published source, the relay stores none of it, and logs only the outcome and a shortened hash of the phone's key |
| Websites, webhooks and download sites | You open a page, set up a webhook, or install an agent, plugin or kit | What any site receives from a visit, and what you put in the webhook |

**Plugins** you install and allow run with the app's full access, and are
their authors' responsibility. So are commands, hooks and automations you or
your repository's configuration set up. Vetgo asks before it runs a plugin or
a repository's configuration for the first time, and again when it changes.

## Requests Vetgo makes by itself

Like any request, each shows the service your IP address. None carries an
identifier made by Vetgo.

- **Updates.** The app asks GitHub for the latest version when it opens and
  about every four hours, and downloads a newer one where it can update
  itself.
- **Plugin listing.** Opening **Settings → Plugins** reads the listing from
  GitHub.
- **Project pictures.** The sidebar loads the picture of each project's
  GitHub owner from GitHub, which shows GitHub that owner's name.
- **Team setups.** If `gh` is signed in on your computer, Vetgo asks GitHub,
  as you, whether the owners of your GitHub projects publish a team setup: at
  most once a day for each organization, and once a week for each person.
- **Chart libraries.** A page an agent made for you may use a common library,
  which Vetgo then downloads from jsDelivr.

GitHub hosts Vetgo's downloads and source, and handles those requests under
[its privacy statement](https://docs.github.com/site-policy/privacy-policies/github-general-privacy-statement).

## How long it is kept, and deleting it

| Data | Kept |
| --- | --- |
| Event journal | 14 days, or less past 256 MB |
| Finished automation runs | 30 days, and at most 100 for each automation |
| Leadline's recordings | 72 hours, or less past 2 GB |
| Charts, notes and pages agents made | Until you remove them or their worktree |
| Chats | Until you delete them from the box |
| Everything else above | Until you remove it in the app or delete its files |

- **A connection or key:** disconnect Linear in Settings → Integrations, and
  turn phone access or turn check off where you turned it on.
- **A paired computer:** remove it in Settings → Computers, or run
  `berthd revoke NAME` on the box. It can no longer connect.
- **A plugin's recordings:** choose **Remove data** or **Remove…** for it in
  the app.
- **Everything:** uninstalling the app leaves its data, so that installing it
  again carries on. To delete it, run `berth agent uninstall` on the computer
  and `berthd uninstall` on each box, quit Vetgo, then delete these folders:

| | State, chats and keys | Settings and plugins | The app's window and browser tabs |
| --- | --- | --- | --- |
| Windows | `%LOCALAPPDATA%\berth` | `%USERPROFILE%\.berth` | `%LOCALAPPDATA%\dev.berth.app` |
| macOS | `~/Library/Application Support/berth` | `~/.berth` | `~/Library/WebKit/dev.berth.app`, `~/Library/Caches/dev.berth.app`, `~/Library/Application Support/dev.berth.app` |
| Linux | `~/.config/berth` | `~/.berth` | |

A box in WSL keeps its data inside WSL, in the Linux folders. `~/.berth` can
also hold the logins of extra agent accounts you added, so deleting it signs
those out.

There is no Vetgo account to delete, and the publisher holds no copy of your
data to erase. For data a service above received, ask that service.

## Your choices

Everything in the services table is optional, apart from the provider of the
agent you choose to run. Turn check, phone access, sharing, Leadline and the
Database plugin are off until you turn them on. Signing `gh` out stops the
team setup requests and Vetgo's other use of your GitHub login.

## Changes

This page changes when what Vetgo does with data changes. The date at the top
says when it last did, and
[its history](https://github.com/tinhthanh/shipyard/commits/main/PRIVACY.md)
shows every earlier version.

## Contact

Ask in [an issue](https://github.com/tinhthanh/shipyard/issues). Issues are
public: leave out anything private.
