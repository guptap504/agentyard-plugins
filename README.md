# agentyard plugins

Plugins for [agentyard](https://github.com/guptap504/agentyard), one folder each—optionally grouped under a company folder such as `google/` or `microsoft/`. So far they're all connectors: they let your agents use a service, such as your mail, with a sign-in that no agent gets.

| | |
|---|---|
| [airtable](airtable/airtable.lua) | Bases, tables, records and comments in Airtable *(MCP)* |
| [atlassian](atlassian/atlassian.lua) | Jira issues and Confluence pages in Atlassian *(MCP)* |
| [aws_knowledge](aws_knowledge/aws_knowledge.lua) | Search and read official AWS documentation *(MCP, no sign-in)* |
| [calendly](calendly/calendly.lua) | Scheduling, events and contacts in Calendly *(MCP)* |
| [canva](canva/canva.lua) | Designs, templates, folders and assets in Canva *(MCP)* |
| [clickup](clickup/clickup.lua) | Tasks, lists, spaces and docs in ClickUp *(MCP)* |
| [cloudflare](cloudflare/cloudflare.lua) | Workers, DNS, R2, KV and account resources on Cloudflare *(MCP)* |
| [context7](context7/context7.lua) | Up-to-date documentation and code examples for libraries *(MCP, no sign-in)* |
| [deepwiki](deepwiki/deepwiki.lua) | Search and read documentation for public GitHub repos *(MCP, no sign-in)* |
| [discord](discord/discord.lua) | Servers, channels and messages in Discord: read, post, reply, react and delete, and chat with agents *(api = 5, stand-in tested only)* |
| [figma](figma/figma.lua) | Designs, components, variables and styles in Figma *(MCP)* |
| [github](github/github.lua) | Repositories, issues, pull requests, code and workflows on GitHub *(MCP)* |
| [gitlab](gitlab/gitlab.lua) | Projects, issues, merge requests and pipelines on GitLab *(MCP)* |
| [gmail](google/gmail/gmail.lua) | Find and read mail, write drafts, send |
| [google_calendar](google/google_calendar/google_calendar.lua) | See what's on and when people are free, create and change events, answer invitations |
| [google_docs](google/google_docs/google_docs.lua) | Read documents, add to them, change words in place, create them |
| [google_drive](google/google_drive/google_drive.lua) | Find and read files, create, replace, move and share them |
| [google_sheets](google/google_sheets/google_sheets.lua) | Read and write cells, add rows, create spreadsheets |
| [google_slides](google/google_slides/google_slides.lua) | Read presentations, add, change and move slides, create them |
| [granola](granola/granola.lua) | Meeting notes and transcripts in Granola *(MCP)* |
| [intercom](intercom/intercom.lua) | Conversations, contacts and help articles in Intercom *(MCP)* |
| [linear](linear/linear.lua) | Issues, projects, cycles and teams in Linear *(MCP)* |
| [microsoft_learn](microsoft/microsoft_learn/microsoft_learn.lua) | Search and read official Microsoft documentation *(MCP, no sign-in)* |
| [miro](miro/miro.lua) | Boards, diagrams and sticky notes in Miro *(MCP)* |
| [monday](monday/monday.lua) | Boards, items and updates in monday.com *(MCP)* |
| [neon](neon/neon.lua) | Serverless Postgres projects, branches and SQL queries on Neon *(MCP)* |
| [notion](notion/notion.lua) | Pages, databases and comments in Notion *(MCP)* |
| [onedrive](microsoft/onedrive/onedrive.lua) | Find, list and read files, create, replace, move, trash and share them *(stand-in tested only)* |
| [outlook](microsoft/outlook/outlook.lua) | Find and read mail, write drafts and send, see what's on and manage events *(stand-in tested only)* |
| [posthog](posthog/posthog.lua) | Product analytics, insights, feature flags and experiments in PostHog *(MCP)* |
| [sentry](sentry/sentry.lua) | Issues, stack traces, releases, alerts and performance data in Sentry *(MCP)* |
| [sharepoint](microsoft/sharepoint/sharepoint.lua) | Find sites, read and write files in libraries, read and change list items *(stand-in tested only)* |
| [slack](slack/slack.lua) | Channels, messages and threads in Slack: read, search, post, reply and react, and chat with agents *(api = 5, stand-in tested only)* |
| [stripe](stripe/stripe.lua) | Customers, payments, invoices, products and subscriptions in Stripe *(MCP)* |
| [supabase](supabase/supabase.lua) | Projects, Postgres databases, migrations, edge functions and logs on Supabase *(MCP)* |
| [teams](microsoft/teams/teams.lua) | Read teams, channels and chats, search messages, post and reply *(stand-in tested only)* |
| [telegram](telegram/telegram.lua) | Send, reply, edit and delete messages, send photos, look up bot and chat info *(tools stand-in tested only)*, and chat with agents *(api = 5)* |
| [todoist](todoist/todoist.lua) | Tasks, projects and labels in Todoist *(MCP)* |
| [vercel](vercel/vercel.lua) | Projects, deployments, domains and logs on Vercel *(MCP)* |
| [webflow](webflow/webflow.lua) | Sites, CMS collections, items and pages in Webflow *(MCP)* |
| [zapier](zapier/zapier.lua) | Connected apps and actions configured in Zapier MCP *(MCP)* |

*Note: plugins marked **MCP** require agentyard v0.12.2 or newer (their OAuth/discovery endpoints were probed live; GitHub and Notion were tested end-to-end). Discord, Slack, and Telegram include `chat { … }` to write to your agents and require `api = 5`. The four Microsoft 365 Lua plugins, Discord, Slack, and Telegram's tools have been tested against stand-in servers only (Telegram chat with agents has been tested live).*

**To use one**, open **Connectors** in agentyard and choose **Add**—you can make several connectors from one plugin, one per login. Adding a plugin copies it to `~/.agentyard/connectors`, where you can change it. A newer version here does nothing until you choose **Update**.

## Contributing one

The easiest way is with an agent in agentyard (works with any coding agent in it—Claude Code, Codex, Copilot, OpenCode, Antigravity, pi—with nothing else to install):

1. Fork or clone this repository.
2. In agentyard, add an agent in that folder.
3. Ask it for the plugin, such as `"write a plugin for <service>"`, as `<name>/<name>.lua` (or `<folder>/<name>/<name>.lua` when grouping several for one company, such as `google/gmail/gmail.lua`). Needs agentyard v0.12.1 or newer: every agent in agentyard has `plugin_check` and `plugin_try` to check and test the script by itself, without signing in or calling the service. If the service already has an MCP server on the web, you can add it via **Connectors › Add an MCP server…** instead (needs agentyard v0.12.2 or newer).
4. Try it once on the real service: in agentyard, **Connectors › Add a script…**, sign in, then **Edit › Try it**. Write tools change things for real—made-up answers don't prove the service behaves that way.
5. Open a pull request, and say what you tried it with.

See [CONNECTORS.md](CONNECTORS.md) for the script reference, `chat { … }` plugins, MCP server plugins, details of `plugin_check` and `plugin_try`, and writing in the app's editor.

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
