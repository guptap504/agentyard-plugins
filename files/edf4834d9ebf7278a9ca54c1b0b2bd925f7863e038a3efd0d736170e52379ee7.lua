-- GitHub: MCP server.

connector {
  api = 2,
  name = "github",
  title = "GitHub",
  about = "Repositories, issues, pull requests, code and workflows on GitHub",
  mcp = "https://api.githubcopilot.com/mcp/",
  sign_in = oauth {
    authorize = "https://github.com/login/oauth/authorize",
    token = "https://github.com/login/oauth/access_token",
    scopes = {
      "repo",
      "read:org",
      "read:user",
      "user:email",
      "read:packages",
      "write:packages",
      "read:project",
      "project",
      "gist",
      "notifications",
      "offline_access",
    },
    params = { resource = "https://api.githubcopilot.com/mcp/" },
  },
  setup = [[
1. Open [New OAuth App](https://github.com/settings/applications/new) on GitHub (*Settings › Developer settings › OAuth Apps*).
2. Give it a name such as `agentyard`, set **Homepage URL** to `http://127.0.0.1`, and set **Authorization callback URL** to `http://127.0.0.1`.
3. Choose **Register application**, then copy the **Client ID**.
4. Choose **Generate a new client secret** and copy the secret (GitHub shows it only once).
5. Paste both below and choose **Sign in**.

You can revoke access any time in [your GitHub authorized OAuth apps](https://github.com/settings/applications).
]],
}
