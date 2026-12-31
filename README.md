# agentyard plugins

Plugins for [agentyard](https://github.com/guptap504/agentyard), one folder each—optionally grouped under a company folder such as `google/` or `microsoft/`. So far they're all connectors: they let your agents use a service, such as your mail, with a sign-in that no agent gets.

| | |
|---|---|
| [github](github/github.lua) | Search and read issues and pull requests, create an issue, comment |
| [gmail](google/gmail/gmail.lua) | Find and read mail, write drafts, send |
| [google_calendar](google/google_calendar/google_calendar.lua) | See what's on and when people are free, create and change events, answer invitations |
| [google_docs](google/google_docs/google_docs.lua) | Read documents, add to them, change words in place, create them |
| [google_drive](google/google_drive/google_drive.lua) | Find and read files, create, replace, move and share them |
| [google_sheets](google/google_sheets/google_sheets.lua) | Read and write cells, add rows, create spreadsheets |
| [google_slides](google/google_slides/google_slides.lua) | Read presentations, add, change and move slides, create them |
| [onedrive](microsoft/onedrive/onedrive.lua) | Find, list and read files, create, replace, move, trash and share them *(stand-in tested only)* |
| [outlook](microsoft/outlook/outlook.lua) | Find and read mail, write drafts and send, see what's on and manage events *(stand-in tested only)* |
| [sharepoint](microsoft/sharepoint/sharepoint.lua) | Find sites, read and write files in libraries, read and change list items *(stand-in tested only)* |
| [teams](microsoft/teams/teams.lua) | Read teams, channels and chats, search messages, post and reply *(stand-in tested only)* |

*Note: the four Microsoft 365 plugins (OneDrive, Outlook, SharePoint, Teams) have been validated and tested against stand-in servers only, not yet against a live Microsoft Entra / Graph account.*

**To use one**, open **Connectors** in agentyard and choose **Add**—you can make several connectors from one plugin, one per login. Adding a plugin copies it to `~/.agentyard/connectors`, where you can change it. A newer version here does nothing until you choose **Update**.

## Contributing one

The easiest way is with an agent in agentyard (works with any coding agent in it—Claude Code, Codex, Copilot, OpenCode, Antigravity, pi—with nothing else to install):

1. Fork or clone this repository.
2. In agentyard, add an agent in that folder.
3. Ask it for the plugin, such as `"write a plugin for <service>"`, as `<name>/<name>.lua` (or `<folder>/<name>/<name>.lua` when grouping several for one company, such as `google/gmail/gmail.lua`). Needs agentyard v0.12.1 or newer: every agent in agentyard has `plugin_check` and `plugin_try` to check and test the script by itself, without signing in or calling the service. If the service already has an MCP server on the web, you can add it via **Connectors › Add an MCP server…** instead (needs agentyard v0.12.2 or newer).
4. Try it once on the real service: in agentyard, **Connectors › Add a script…**, sign in, then **Edit › Try it**. Write tools change things for real—made-up answers don't prove the service behaves that way.
5. Open a pull request, and say what you tried it with.

See [CONNECTORS.md](CONNECTORS.md) for the script reference, MCP server plugins, details of `plugin_check` and `plugin_try`, and writing in the app's editor.

What a plugin needs:

- `<name>/<name>.lua`, where the folder matches the name the script declares—or `<group>/<name>/<name>.lua` (one level only) when there are several plugins for one company. A group folder's name is lower case letters, digits and `_` and has no `<group>.lua` of its own; plugin names must be unique across all folders.
- `setup` tells somebody who has never seen the service how to sign in, step by step.
- `hosts` has only what it calls (left out for an `mcp` plugin, which declares `api = 2` and `mcp` instead).
- A tool that changes something says `access = "write"`. Its `about` is enough for a person to say yes or no by.
- It returns the fields that matter, not all the service sends.
- A tool that changes something by its id also takes its name, and checks it: a person who's asked can't tell from an id what it is.
- No keys or names of your own.

Pull requests are checked in CI with Go (`go run .` and `go test ./...`); you only need Go if you want to validate without agentyard. To use the plugins of your clone in agentyard, start it with `AGENTYARD_PLUGINS=~/code/agentyard-plugins` (the whole path).

## How agentyard gets them

Nobody clones this repository to use a plugin. When something is merged, a job writes to the branch [published](https://github.com/guptap504/agentyard-plugins/tree/published):

- `index.json`, the list: each plugin's name, what it's for, the hosts it calls, its tools, and its files with their SHA-256.
- `files/<sha256>.lua`, the plugins themselves. A file there never changes; a new version is a new file.

agentyard gets the list, and one file when you look at that plugin, which it checks against the list. `AGENTYARD_PLUGINS` can be the address of another such `index.json`, for a list of your own.

A plugin that needs more than the first agentyard with connectors can do says so, `api = 2`. An older agentyard then says that it needs a newer one.

## Trusting one

A plugin can call the hosts it names with your sign-in, and nothing else: no files, no programs. Within the service it does what it likes when an agent uses it, so what's merged here is read first. agentyard shows you what a plugin declares before you add it or take a newer one.
