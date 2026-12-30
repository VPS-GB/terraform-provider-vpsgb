# Terraform 1.10 or later. A read-only child of the provider's token, derived
# afresh on every plan and apply and revoked when Terraform is done with it.
# Never in the plan or state.
ephemeral "vpsgb_token" "readonly" {
  scopes      = ["servers:read"]
  ttl_seconds = 900 # 60-86400; default an hour
  name        = "terraform: reporting"
}

# Use it where an ephemeral value may go: a provider block (here a second,
# least-privilege vpsgb provider), another ephemeral resource, or a
# write-only argument.
provider "vpsgb" {
  alias = "readonly"
  token = ephemeral.vpsgb_token.readonly.token
}

data "vpsgb_servers" "all" {
  provider = vpsgb.readonly
}
