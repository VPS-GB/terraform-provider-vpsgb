data "vpsgb_snapshots" "web" {
  server_id = "VPSGB-VPS-7K2M9QX4"
}

output "latest_snapshot" {
  value = try(data.vpsgb_snapshots.web.snapshots[length(data.vpsgb_snapshots.web.snapshots) - 1].name, null)
}
