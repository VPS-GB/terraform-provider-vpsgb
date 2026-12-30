# A snapshot of a server's disk. Create waits until it is written.
resource "vpsgb_snapshot" "before_upgrade" {
  server_id = "VPSGB-VPS-7KQ2M9XA"
  label     = "before 26.04 upgrade"
}
