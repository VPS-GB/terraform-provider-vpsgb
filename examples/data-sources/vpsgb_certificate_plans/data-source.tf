data "vpsgb_certificate_plans" "all" {}

output "orderable" {
  value = [for p in data.vpsgb_certificate_plans.all.plans : p.code if p.orderable]
}
