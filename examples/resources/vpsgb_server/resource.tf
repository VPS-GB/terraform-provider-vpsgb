# The plan shows the price (from POST /quotes); the apply orders at exactly
# that price or not at all. Nothing is invoiced until VPS GB approves the
# order; the monthly charge starts then.
resource "vpsgb_server" "web" {
  name             = "web-1"
  plan             = "AG-2.8"
  image            = "debian-12"
  ssh_public_key   = file("~/.ssh/id_ed25519.pub")
  client_reference = "web-1" # find it again if an apply loses the answer
  tags             = { env = "prod" }

  # A destroy plan fails unless this is "cancel". Then destroying it cancels
  # it: billing stops, and it is deleted with its disk after 7 days' notice.
  # on_destroy = "cancel"
}

# Wait for it to be running (it may span payment and review).
resource "vpsgb_order_ready" "web" {
  id      = vpsgb_server.web.id
  timeout = "2h"
}

# To stop managing it without cancelling it:
#
# removed {
#   from = vpsgb_server.web
#   lifecycle { destroy = false }
# }
