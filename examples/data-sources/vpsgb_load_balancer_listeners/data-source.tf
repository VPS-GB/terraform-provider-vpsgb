data "vpsgb_load_balancer_listeners" "front" {
  load_balancer_id = "VPSGB-LBR-7K2M9QX4"
}

# Servers behind each port, by server reference.
output "servers_by_listener" {
  value = { for l in data.vpsgb_load_balancer_listeners.front.listeners : l.key => [for t in l.targets : t.server_id] }
}
