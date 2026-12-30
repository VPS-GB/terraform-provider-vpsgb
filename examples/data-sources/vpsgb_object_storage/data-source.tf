data "vpsgb_object_storage" "this" {}

output "s3" {
  value = {
    endpoint   = data.vpsgb_object_storage.this.s3_endpoint
    region     = data.vpsgb_object_storage.this.s3_region
    path_style = data.vpsgb_object_storage.this.s3_path_style
  }
}
