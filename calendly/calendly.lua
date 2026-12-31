-- Calendly: MCP server.

connector {
  api = 2,
  name = "calendly",
  title = "Calendly",
  about = "Scheduling, events and contacts in Calendly",
  mcp = "https://mcp.calendly.com/mcp",
  sign_in = oauth {
    authorize = "https://calendly.com/oauth/authorize",
    token = "https://calendly.com/oauth/token",
    register = "https://calendly.com/oauth/register",
    scopes = {
      "mcp:contacts:read",
      "mcp:contacts:write",
      "mcp:notetaker:read",
      "mcp:scheduling:read",
      "mcp:scheduling:write",
    },
    params = { resource = "https://mcp.calendly.com/" },
  },
  setup = [[
Choose **Sign in** below. Your browser opens to authorize Calendly—no developer app or API key is needed.
]],
}
