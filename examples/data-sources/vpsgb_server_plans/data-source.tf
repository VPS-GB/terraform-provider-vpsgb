data "vpsgb_server_plans" "all" {}

# Every plan and what it costs, priced plans only.
output "prices" {
  value = { for p in data.vpsgb_server_plans.all.plans : p.code => p.price.amount if p.price != null }
}
