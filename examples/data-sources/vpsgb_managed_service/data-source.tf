data "vpsgb_managed_service" "monitoring" {
  id = "VPSGB-MS-ABCD2345"
}

output "monitoring_console" {
  value = data.vpsgb_managed_service.monitoring.console_url
}

output "change_pending" {
  value = data.vpsgb_managed_service.monitoring.pending_change != null
}
