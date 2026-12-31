-- Todoist: MCP server.

connector {
  api = 2,
  name = "todoist",
  title = "Todoist",
  about = "Tasks, projects and labels in Todoist: search, read, create and complete",
  mcp = "https://ai.todoist.net/mcp",
  sign_in = oauth {
    authorize = "https://todoist.com/oauth/authorize",
    token = "https://todoist.com/oauth/access_token",
    register = "https://todoist.com/oauth/register",
    scopes = { "data:read_write" },
    params = { resource = "https://ai.todoist.net/mcp" },
  },
  setup = [[
Choose **Sign in** below. Your browser opens to authorize Todoist—no developer app or API key is needed.
]],
}
