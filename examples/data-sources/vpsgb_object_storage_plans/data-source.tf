data "vpsgb_object_storage_plans" "all" {}

output "orderable" {
  value = [for p in data.vpsgb_object_storage_plans.all.plans : p.code if p.orderable]
}
