-- Cloudflare: MCP server.

connector {
  api = 2,
  name = "cloudflare",
  title = "Cloudflare",
  about = "Workers, DNS, R2, KV and account resources on Cloudflare",
  mcp = "https://mcp.cloudflare.com/mcp",
  sign_in = oauth {
    authorize = "https://mcp.cloudflare.com/authorize",
    token = "https://mcp.cloudflare.com/token",
    register = "https://mcp.cloudflare.com/register",
    scopes = { "user:read", "account:read", "offline_access" },
    params = { resource = "https://mcp.cloudflare.com/mcp" },
  },
  setup = [[
Choose **Sign in** below. Your browser opens to authorize Cloudflare—no developer app or API key is needed.
]],
}
