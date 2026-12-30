data "vpsgb_certificate_approvers" "shop" {
  product = "ssl-gb-standard-dv"
  domain  = "shop.example.co.uk"
}

output "approvers" {
  value = data.vpsgb_certificate_approvers.shop.approvers
}
