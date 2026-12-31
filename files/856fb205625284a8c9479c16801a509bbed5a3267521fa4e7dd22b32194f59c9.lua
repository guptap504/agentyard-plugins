-- Intercom: MCP server.

connector {
  api = 2,
  name = "intercom",
  title = "Intercom",
  about = "Conversations, contacts and help articles in Intercom",
  mcp = "https://mcp.intercom.com/mcp",
  sign_in = oauth {
    authorize = "https://mcp.intercom.com/authorize",
    token = "https://mcp.intercom.com/token",
    register = "https://mcp.intercom.com/register",
    scopes = { "mcp", "operator" },
    params = { resource = "https://mcp.intercom.com/mcp" },
  },
  setup = [[
Choose **Sign in** below. Your browser opens to authorize Intercom—no developer app or API key is needed.
]],
}
