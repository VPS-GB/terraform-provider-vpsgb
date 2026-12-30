data "vpsgb_ssh_keys" "all" {}

output "key_fingerprints" {
  value = { for k in data.vpsgb_ssh_keys.all.ssh_keys : k.name => k.fingerprint }
}
