data "vpsgb_server_image" "ubuntu" {
  os_family  = "ubuntu"
  os_version = "24.04"
}

output "image_code" {
  value = data.vpsgb_server_image.ubuntu.code
}
