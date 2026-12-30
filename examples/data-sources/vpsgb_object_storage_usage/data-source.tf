data "vpsgb_object_storage_usage" "now" {}

check "storage_headroom" {
  assert {
    condition     = coalesce(data.vpsgb_object_storage_usage.now.percent_of_allowance, 0) < 90
    error_message = "Object storage is over 90% of its allowance."
  }
}
