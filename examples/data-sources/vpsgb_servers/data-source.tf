# Filters combine with AND; tags must all match.
data "vpsgb_servers" "prod_web" {
  status = "active"
  group  = "web"
  tags   = { env = "prod" }
}

output "prod_web_ipv4" {
  value = [for s in data.vpsgb_servers.prod_web.servers : s.ipv4]
}
