resource "americancloud_object_storage_unit" "media" {
  name           = "mediaassets"
  max_size_gb    = 100 # omit for unlimited
  usage_alert_gb = 80  # one email when usage reaches 80 GB; omit for no alert
}

# The unit's S3 credentials are computed, sensitive outputs:
#   americancloud_object_storage_unit.media.access_key
#   americancloud_object_storage_unit.media.secret_key
# Use them with any S3 client against the endpoint:
#   https://a2-west.americancloud.com
