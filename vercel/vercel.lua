-- Vercel: MCP server.

connector {
  api = 2,
  name = "vercel",
  title = "Vercel",
  about = "Projects, deployments, domains and logs on Vercel",
  mcp = "https://mcp.vercel.com",
  sign_in = oauth {
    authorize = "https://vercel.com/oauth/authorize",
    token = "https://api.vercel.com/login/oauth/token",
    register = "https://api.vercel.com/login/oauth/register",
    scopes = { "openid", "offline_access" },
    params = { resource = "https://mcp.vercel.com/" },
  },
  setup = [[
Choose **Sign in** below. Your browser opens to authorize Vercel—no developer app or API key is needed.
]],
}
