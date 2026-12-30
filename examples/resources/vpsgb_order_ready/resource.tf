resource "vpsgb_order_ready" "front" {
  id      = vpsgb_load_balancer.front.id
  timeout = "1h"
}
