data "vpsgb_web_site_sftp_addresses" "blog" {
  web_site_id = "VPSGB-WEB-7K2M9QX4"
}

output "allowed" {
  value = data.vpsgb_web_site_sftp_addresses.blog.sftp_addresses[*].cidr
}
