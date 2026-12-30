# A certificate from your own CSR: the key never leaves your machine. Paid once
# for twelve months; validation starts when the invoice is paid, and
# `validation` shows the DNS record to publish once the authority has it.
resource "tls_private_key" "shop" {
  algorithm = "RSA"
  rsa_bits  = 2048
}

resource "tls_cert_request" "shop" {
  private_key_pem = tls_private_key.shop.private_key_pem
  subject {
    common_name = "shop.example.com"
  }
}

resource "vpsgb_certificate" "shop" {
  product           = "ssl-gb-lite-dv"
  common_name       = "shop.example.com"
  csr               = tls_cert_request.shop.cert_request_pem
  validation_method = "dns_cname"
}
