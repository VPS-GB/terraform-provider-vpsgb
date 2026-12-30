data "vpsgb_game_servers" "production" {
  status = "active"
  group  = "production"
  tags   = { env = "live" }
}

output "game_server_ids" {
  value = [for g in data.vpsgb_game_servers.production.game_servers : g.id]
}
