# DNS records have no server-side id; import by composite id zoneId/name/type/content.
terraform import americancloud_dns_record.www "11111111-1111-1111-1111-111111111111/www/A/203.0.113.10"

# An MX ID can end with the priority, and an SRV ID with the priority, the weight and the port.
# These numbers select one record when several records of the name have the same target.
terraform import americancloud_dns_record.mx "11111111-1111-1111-1111-111111111111/@/MX/mail.example.com/10"
terraform import americancloud_dns_record.sip "11111111-1111-1111-1111-111111111111/_sip._tcp/SRV/sip.example.com/10/5/5060"
