data "vpsgb_server" "web" {
  id = "VPSGB-VPS-7K2M9QX4"
}

output "web_state" {
  value = data.vpsgb_server.web.state
}
