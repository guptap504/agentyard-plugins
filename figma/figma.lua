-- Figma: MCP server.

connector {
  api = 2,
  name = "figma",
  title = "Figma",
  about = "Designs, components, variables and styles in Figma",
  mcp = "https://mcp.figma.com/mcp",
  sign_in = oauth {
    authorize = "https://www.figma.com/oauth/mcp",
    token = "https://api.figma.com/v1/oauth/token",
    register = "https://api.figma.com/v1/oauth/mcp/register",
    scopes = { "mcp:connect" },
    params = { resource = "https://mcp.figma.com/mcp" },
  },
  setup = [[
Choose **Sign in** below. Your browser opens to authorize Figma—no developer app or API key is needed.
]],
}
