data "vpsgb_web_site_plans" "all" {}

output "orderable" {
  value = [for p in data.vpsgb_web_site_plans.all.plans : p.code if p.orderable]
}
