data "vpsgb_certificates" "expired" {
  status = "expired"
}

output "to_replace" {
  value = [for c in data.vpsgb_certificates.expired.certificates : c.common_name]
}
