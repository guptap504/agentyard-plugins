-- Miro: MCP server.

connector {
  api = 2,
  name = "miro",
  title = "Miro",
  about = "Boards, diagrams and sticky notes in Miro: search, read and create",
  mcp = "https://mcp.miro.com/",
  sign_in = oauth {
    authorize = "https://mcp.miro.com/authorize",
    token = "https://mcp.miro.com/token",
    register = "https://mcp.miro.com/register",
    scopes = {
      "boards:read",
      "boards:write",
      "openid",
      "email",
    },
    params = { resource = "https://mcp.miro.com/" },
  },
  setup = [[
Choose **Sign in** below. Your browser opens to authorize Miro—no developer app or API key is needed.
]],
}
