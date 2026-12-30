data "vpsgb_game_server_schedules" "survival" {
  game_server_id = "VPSGB-GH-BCDF2345"
}

output "nightly_restart_configured" {
  value = anytrue([for s in data.vpsgb_game_server_schedules.survival.schedules :
  s.action == "restart" && s.frequency == "daily" && s.enabled])
}
