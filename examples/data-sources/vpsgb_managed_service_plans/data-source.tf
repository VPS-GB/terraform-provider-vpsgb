data "vpsgb_managed_service_plans" "all" {}

output "orderable" {
  value = [for p in data.vpsgb_managed_service_plans.all.plans : p.code if p.orderable]
}
