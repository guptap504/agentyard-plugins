-- Granola: MCP server.

connector {
  api = 2,
  name = "granola",
  title = "Granola",
  about = "Meeting notes and transcripts in Granola: search and read",
  mcp = "https://mcp.granola.ai/mcp",
  sign_in = oauth {
    authorize = "https://mcp-auth.granola.ai/oauth2/authorize",
    token = "https://mcp-auth.granola.ai/oauth2/token",
    register = "https://mcp-auth.granola.ai/oauth2/register",
    scopes = { "mcp", "offline_access" },
    params = { resource = "https://mcp.granola.ai/mcp" },
  },
  setup = [[
Choose **Sign in** below. Your browser opens to authorize Granola—no developer app or API key is needed.
]],
}
