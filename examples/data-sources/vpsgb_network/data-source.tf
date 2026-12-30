data "vpsgb_network" "private" {}

output "private_cidr" {
  value = data.vpsgb_network.private.cidr
}
