# Nothing can reach a website's SFTP login until an address is allowed.
resource "vpsgb_web_site_sftp_address" "office" {
  web_site_id = "VPSGB-WEB-7K2M9QX4"
  cidr        = "203.0.113.10/32"
}
