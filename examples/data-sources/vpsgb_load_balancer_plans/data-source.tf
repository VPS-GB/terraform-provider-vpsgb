data "vpsgb_load_balancer_plans" "all" {}

output "orderable" {
  value = [for p in data.vpsgb_load_balancer_plans.all.plans : p.code if p.orderable]
}
