data "vpsgb_public_ips" "live" {
  status = "active"
}

# Address by the server or load balancer it is on.
output "addresses" {
  value = { for ip in data.vpsgb_public_ips.live.public_ips : coalesce(ip.server_id, ip.load_balancer_id, ip.id) => ip.address }
}
