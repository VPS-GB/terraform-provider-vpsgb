# Browser SSH and RDP to every server on the account. At most one per account.
resource "vpsgb_bastion" "this" {
  on_destroy = "cancel"
}
