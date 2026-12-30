# One per account. max_monthly_price is an optional ceiling: required only when
# the price cannot be shown at plan time (plan computed from another resource),
# and then the order is placed only at or below it.
resource "vpsgb_object_storage" "media" {
  plan              = "obj-50"
  max_monthly_price = "5.00"
}
