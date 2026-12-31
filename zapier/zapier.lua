-- Zapier: MCP server.

connector {
  api = 2,
  name = "zapier",
  title = "Zapier",
  about = "Connected apps and actions configured in Zapier MCP",
  mcp = "https://mcp.zapier.com/api/v1/connect",
  sign_in = oauth {
    authorize = "https://mcp.zapier.com/oauth/authorize",
    token = "https://mcp.zapier.com/api/v1/oauth/token",
    register = "https://mcp.zapier.com/api/v1/oauth/register",
    scopes = { "openid", "profile", "email" },
    params = { resource = "https://mcp.zapier.com/api/v1/connect" },
  },
  setup = [[
Choose **Sign in** below. Your browser opens to authorize Zapier—configure which app actions to expose in Zapier MCP.
]],
}
