-- monday.com: MCP server.

connector {
  api = 2,
  name = "monday",
  title = "monday.com",
  about = "Boards, items and updates in monday.com: search, read and update",
  mcp = "https://mcp.monday.com/mcp",
  sign_in = oauth {
    authorize = "https://auth.monday.com/oauth2/authorize",
    token = "https://auth.monday.com/oauth_ms/oauth/token",
    register = "https://auth.monday.com/oauth_ms/oauth/register",
    params = { resource = "https://mcp.monday.com/mcp" },
  },
  setup = [[
Choose **Sign in** below. Your browser opens to authorize monday.com—no developer app or API key is needed.
]],
}
