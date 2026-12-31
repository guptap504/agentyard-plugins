-- ClickUp: MCP server.

connector {
  api = 2,
  name = "clickup",
  title = "ClickUp",
  about = "Tasks, lists, spaces and docs in ClickUp: search, read, create and update",
  mcp = "https://mcp.clickup.com/mcp",
  sign_in = oauth {
    authorize = "https://mcp.clickup.com/oauth/authorize",
    token = "https://mcp.clickup.com/oauth/token",
    register = "https://mcp.clickup.com/oauth/register",
    scopes = { "read", "write" },
    params = { resource = "https://mcp.clickup.com/mcp" },
  },
  setup = [[
Choose **Sign in** below. Your browser opens to authorize ClickUp—no developer app or API key is needed.
]],
}
