data "vpsgb_object_storage_buckets" "all" {}

output "public_buckets" {
  value = [for b in data.vpsgb_object_storage_buckets.all.buckets : b.public_url if b.public]
}
