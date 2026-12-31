# agentyard plugins

Plugins for [agentyard](https://github.com/guptap504/agentyard), one folder each. So far they're all connectors: they let your agents use a service, such as your mail, with a sign-in that no agent gets.

| | |
|---|---|
| [github](github/github.lua) | Search and read issues and pull requests, create an issue, comment |
| [gmail](gmail/gmail.lua) | Find and read mail, write drafts, send |
| [google_calendar](google_calendar/google_calendar.lua) | See what's on and when people are free, create and change events, answer invitations |
| [google_docs](google_docs/google_docs.lua) | Read documents, add to them, change words in place, create them |
| [google_drive](google_drive/google_drive.lua) | Find and read files, create, replace, move and share them |
| [google_sheets](google_sheets/google_sheets.lua) | Read and write cells, add rows, create spreadsheets |
| [google_slides](google_slides/google_slides.lua) | Read presentations, add, change and move slides, create them |

**To use one**, open **Connectors** in agentyard and choose **Add**. Adding a plugin copies it to `~/.agentyard/connectors`, where you can change it. A newer version here does nothing until you choose **Update**.

## Contributing one

1. In agentyard: **Connectors › New connector…**. The editor checks it as you type and lets you try each tool. [How to write one](https://github.com/guptap504/agentyard/blob/main/docs/connectors.md) is short, and an agent can do it.
2. Put it here as `<name>/<name>.lua`. The folder has the name the script declares.
3. Open a pull request, and say what you tried it with.

What it needs:

- `setup` tells somebody who has never seen the service how to sign in, step by step.
- `hosts` has only what it calls.
- A tool that changes something says `access = "write"`. Its `about` is enough for a person to say yes or no by.
- It returns the fields that matter, not all the service sends.
- A tool that changes something by its id also takes its name, and checks it: a person who's asked can't tell from an id what it is.
- No keys or names of your own.

The check on a pull request reads every plugin as agentyard does. To run it yourself, in a clone of agentyard:

```sh
go run ./internal/connectors/publish ~/code/agentyard-plugins /tmp/published
```

To use the plugins of your clone in agentyard, start it with `AGENTYARD_PLUGINS=~/code/agentyard-plugins` (the whole path).

## How agentyard gets them

Nobody clones this repository to use a plugin. When something is merged, a job writes to the branch [published](https://github.com/guptap504/agentyard-plugins/tree/published):

- `index.json`, the list: each plugin's name, what it's for, the hosts it calls, its tools, and its files with their SHA-256.
- `files/<sha256>.lua`, the plugins themselves. A file there never changes; a new version is a new file.

agentyard gets the list, and one file when you look at that plugin, which it checks against the list. `AGENTYARD_PLUGINS` can be the address of another such `index.json`, for a list of your own.

A plugin that needs more than the first agentyard with connectors can do says so, `api = 2`. An older agentyard then says that it needs a newer one.

## Trusting one

A plugin can call the hosts it names with your sign-in, and nothing else: no files, no programs. Within the service it does what it likes when an agent uses it, so what's merged here is read first. agentyard shows you what a plugin declares before you add it or take a newer one.
