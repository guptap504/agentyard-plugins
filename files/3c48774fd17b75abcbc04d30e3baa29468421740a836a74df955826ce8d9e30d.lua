-- Neon: MCP server.

connector {
  api = 2,
  name = "neon",
  title = "Neon",
  about = "Serverless Postgres projects, branches and SQL queries on Neon",
  mcp = "https://mcp.neon.tech/mcp",
  sign_in = oauth {
    authorize = "https://mcp.neon.tech/api/authorize",
    token = "https://mcp.neon.tech/api/token",
    register = "https://mcp.neon.tech/api/register",
    params = { resource = "https://mcp.neon.tech/mcp" },
  },
  setup = [[
Choose **Sign in** below. Your browser opens to authorize Neon—no developer app or API key is needed.
]],
}
