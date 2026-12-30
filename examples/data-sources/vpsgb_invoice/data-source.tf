data "vpsgb_invoice" "first" {
  id = data.vpsgb_resource.lb.payment.invoice_id
}

data "vpsgb_resource" "lb" {
  id = "VPSGB-LBR-42UZNQWE"
}
