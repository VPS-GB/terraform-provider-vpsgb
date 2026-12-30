# Terraform 1.14 or later. Run on demand:
#   terraform apply -invoke=action.vpsgb_server_power.restart_web
action "vpsgb_server_power" "restart_web" {
  config {
    server_id = "VPSGB-VPS-7KQ2M9XA"
    action    = "reboot" # start | stop | reboot (always a clean restart)
  }
}

# ...or after something changes, e.g. a firewall rule set:
resource "terraform_data" "after_firewall_change" {
  input = vpsgb_server_firewall.db.rule
  lifecycle {
    action_trigger {
      events  = [after_update]
      actions = [action.vpsgb_server_power.restart_web]
    }
  }
}
