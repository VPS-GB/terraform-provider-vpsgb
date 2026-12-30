data "vpsgb_game_titles" "databases" {
  category = "databases"
}

output "orderable_databases" {
  value = [for t in data.vpsgb_game_titles.databases.titles : t.code if t.orderable]
}
