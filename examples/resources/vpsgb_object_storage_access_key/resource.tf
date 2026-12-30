# Free; at most 10 per account. The secret is in state (sensitive): use an
# encrypted backend. A new description replaces the key.
resource "vpsgb_object_storage_access_key" "backups" {
  description = "restic backups"
}

data "vpsgb_object_storage" "this" {}

output "s3_endpoint" {
  value = data.vpsgb_object_storage.this.s3_endpoint
}

output "access_key_id" {
  value = vpsgb_object_storage_access_key.backups.access_key_id
}

output "secret_access_key" {
  value     = vpsgb_object_storage_access_key.backups.secret_access_key
  sensitive = true
}
