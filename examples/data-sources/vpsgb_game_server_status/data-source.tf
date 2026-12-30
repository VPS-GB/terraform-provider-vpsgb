# Live: one sign-in to the server per read. state is "unknown" when it cannot be asked.
data "vpsgb_game_server_status" "survival" {
  id = "VPSGB-GH-BCDF2345"
}

output "players" {
  value = "${coalesce(data.vpsgb_game_server_status.survival.players_online, 0)} / ${coalesce(data.vpsgb_game_server_status.survival.player_slots, 0)}"
}
