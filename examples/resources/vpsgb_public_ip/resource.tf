# The server must be built before it can have a public address, so wait for it.
resource "vpsgb_public_ip" "web" {
  server_id  = vpsgb_order_ready.web.id
  on_destroy = "cancel" # destroying it releases the address, at once and for good
}

# The first month is invoiced when it is ordered; the address is attached once
# that is paid.
resource "vpsgb_order_ready" "web_ip" {
  id      = vpsgb_public_ip.web.id
  timeout = "2h"
}

output "web_address" {
  value = vpsgb_public_ip.web.address # null until it is attached
}
