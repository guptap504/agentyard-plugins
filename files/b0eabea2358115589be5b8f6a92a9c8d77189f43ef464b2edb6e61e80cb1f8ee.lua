-- Sentry: MCP server.

connector {
  api = 2,
  name = "sentry",
  title = "Sentry",
  about = "Issues, stack traces, releases, alerts and performance data in Sentry",
  mcp = "https://mcp.sentry.dev/mcp",
  sign_in = oauth {
    authorize = "https://mcp.sentry.dev/oauth/authorize",
    token = "https://mcp.sentry.dev/oauth/token",
    register = "https://mcp.sentry.dev/oauth/register",
    scopes = {
      "org:read",
      "project:write",
      "team:write",
      "event:write",
      "alerts:write",
      "dashboard:read",
      "dashboard:write",
      "saved_query:read",
      "saved_query:write",
    },
    params = { resource = "https://mcp.sentry.dev/mcp" },
  },
  setup = [[
Choose **Sign in** below. Your browser opens to authorize Sentry—no developer app or API key is needed.
]],
}
