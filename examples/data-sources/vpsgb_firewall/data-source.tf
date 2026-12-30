data "vpsgb_firewall" "account" {}

output "open_ports" {
  value = [for r in data.vpsgb_firewall.account.rules : "${r.protocol}/${coalesce(r.port, "*")}"]
}
