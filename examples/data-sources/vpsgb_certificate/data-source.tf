data "vpsgb_certificate" "shop" {
  id = "VPSGB-SSL-7K2M9QX4"
}

# Publish the DNS validation record wherever your DNS lives, e.g.:
# resource "cloudflare_dns_record" "dcv" {
#   name    = data.vpsgb_certificate.shop.validation.dns.name
#   type    = data.vpsgb_certificate.shop.validation.dns.type
#   content = data.vpsgb_certificate.shop.validation.dns.value
# }

output "certificate" {
  value = data.vpsgb_certificate.shop.certificate_pem
}
