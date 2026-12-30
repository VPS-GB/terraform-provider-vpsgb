data "vpsgb_resource" "cert" {
  id = "VPSGB-SSL-3T3BC8EA"
}

output "cert_monthly" {
  value = data.vpsgb_resource.cert.price.recurring # null: certificates are one-off
}
