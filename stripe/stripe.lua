-- Stripe: MCP server.

connector {
  api = 2,
  name = "stripe",
  title = "Stripe",
  about = "Customers, payments, invoices, products and subscriptions in Stripe",
  mcp = "https://mcp.stripe.com",
  sign_in = oauth {
    authorize = "https://access.stripe.com/mcp/oauth2/authorize",
    token = "https://access.stripe.com/mcp/oauth2/token",
    register = "https://access.stripe.com/mcp/oauth2/register",
    scopes = { "mcp" },
    params = { resource = "https://mcp.stripe.com" },
  },
  setup = [[
Choose **Sign in** below. Your browser opens to authorize Stripe—no developer app or API key is needed.
]],
}
