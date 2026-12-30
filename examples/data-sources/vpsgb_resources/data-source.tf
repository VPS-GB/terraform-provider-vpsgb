# Everything in the production group that is tagged env = prod.
data "vpsgb_resources" "prod" {
  group = "production"
  tags  = { env = "prod" }
}

# Anything waiting on you (a payment, a domain validation, a consent).
data "vpsgb_resources" "waiting" {
  status = "awaiting_customer"
}

output "to_do" {
  value = { for r in data.vpsgb_resources.waiting.resources : r.id => r.required_action.instructions }
}
