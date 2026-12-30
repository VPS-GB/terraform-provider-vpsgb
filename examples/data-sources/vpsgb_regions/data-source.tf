data "vpsgb_regions" "all" {}

output "region_ids" {
  value = [for r in data.vpsgb_regions.all.regions : r.id]
}
