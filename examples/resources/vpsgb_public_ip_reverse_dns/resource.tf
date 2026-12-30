# mail.example.com's A record must already point at the address: create that
# record (with your DNS provider's resource) first and depend on it here.
resource "vpsgb_public_ip_reverse_dns" "mail" {
  public_ip_id = "VPSGB-PIP-7K2M9QX4"
  hostname     = "mail.example.com"
}
