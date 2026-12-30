data "vpsgb_game_server_plans" "all" {}

output "orderable" {
  value = [for p in data.vpsgb_game_server_plans.all.plans : p.code if p.orderable]
}
