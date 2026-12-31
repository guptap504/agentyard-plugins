-- Webflow: MCP server.

connector {
  api = 2,
  name = "webflow",
  title = "Webflow",
  about = "Sites, CMS collections, items and pages in Webflow",
  mcp = "https://mcp.webflow.com/mcp",
  sign_in = oauth {
    authorize = "https://mcp.webflow.com/oauth/authorize",
    token = "https://mcp.webflow.com/oauth/token",
    register = "https://mcp.webflow.com/oauth/register",
    params = { resource = "https://mcp.webflow.com/mcp" },
  },
  setup = [[
Choose **Sign in** below. Your browser opens to authorize Webflow—no developer app or API key is needed.
]],
}
