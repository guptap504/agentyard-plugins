-- Supabase: MCP server.

connector {
  api = 2,
  name = "supabase",
  title = "Supabase",
  about = "Projects, Postgres databases, migrations, edge functions and logs on Supabase",
  mcp = "https://mcp.supabase.com/mcp",
  sign_in = oauth {
    authorize = "https://api.supabase.com/v1/oauth/authorize",
    token = "https://api.supabase.com/v1/oauth/token",
    register = "https://api.supabase.com/platform/oauth/apps/register",
    scopes = {
      "organizations:read",
      "projects:read",
      "projects:write",
      "database:write",
      "database:read",
      "analytics:read",
      "secrets:read",
      "edge_functions:read",
      "edge_functions:write",
      "environment:read",
      "environment:write",
      "storage:read",
      "storage:write",
    },
    params = { resource = "https://mcp.supabase.com/mcp" },
  },
  setup = [[
Choose **Sign in** below. Your browser opens to authorize Supabase—no developer app or API key is needed.
]],
}
