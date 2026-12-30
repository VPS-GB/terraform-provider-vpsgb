# Key ids only: no read ever returns a secret.
data "vpsgb_object_storage_access_keys" "all" {}

output "access_key_ids" {
  value = [for k in data.vpsgb_object_storage_access_keys.all.access_keys : k.access_key_id]
}
