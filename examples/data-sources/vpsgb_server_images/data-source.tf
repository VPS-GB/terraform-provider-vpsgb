data "vpsgb_server_images" "all" {}

output "orderable_images" {
  value = [for i in data.vpsgb_server_images.all.images : i.code if i.orderable]
}
