# BETA: players cannot reach a game server from the internet yet. The first
# month is invoiced when it is ordered; it is built once paid.
resource "vpsgb_game_server" "world" {
  title = "beammp"
  plan  = "gh-2"
  name  = "Our world"
}
