data "vpsgb_managed_services" "backup" {
  plan = "backup-servers"
}

output "monthly_backup_spend" {
  value = [for m in data.vpsgb_managed_services.backup.managed_services : m.price.recurring.amount]
}
