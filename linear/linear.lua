-- Linear: MCP server.

connector {
  api = 2,
  name = "linear",
  title = "Linear",
  about = "Issues, projects, cycles and teams in Linear: search, read, create and update",
  mcp = "https://mcp.linear.app/mcp",
  sign_in = oauth {
    authorize = "https://mcp.linear.app/authorize",
    token = "https://mcp.linear.app/token",
    register = "https://mcp.linear.app/register",
    scopes = { "read", "write" },
    params = { resource = "https://mcp.linear.app/mcp" },
  },
  setup = [[
Choose **Sign in** below. Your browser opens to authorize Linear—no developer app or API key is needed.
]],
}
