data "vpsgb_web_sites" "production" {
  status = "active"
  group  = "production"
}

output "domains" {
  value = [for s in data.vpsgb_web_sites.production.web_sites : s.domain]
}
