data "vpsgb_game_server" "survival" {
  id = "VPSGB-GH-BCDF2345"
}

output "connect_to" {
  value = data.vpsgb_game_server.survival.connect_address
}
