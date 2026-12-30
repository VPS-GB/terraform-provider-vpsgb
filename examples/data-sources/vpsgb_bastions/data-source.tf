data "vpsgb_bastions" "live" {
  status = "active"
}

# Add this to a server's authorized_keys to let the Bastion in.
output "bastion_key" {
  value = one(data.vpsgb_bastions.live.bastions[*].bastion_public_key)
}
