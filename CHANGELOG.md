# Changelog

All notable changes to the American Cloud Terraform provider are documented here.
The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and
this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.11.2] - 2026-12-29

### Fixed

- The resources that have no API route for one item now share one list of their parent when
  Terraform reads them at the same time, as `americancloud_dns_record` does since 0.11.1:
  `americancloud_dns_zone`, `americancloud_firewall_rule`, `americancloud_port_forwarding_rule`,
  `americancloud_load_balancer_rule`, `americancloud_ssh_key`, `americancloud_object_storage_unit`
  and `americancloud_object_storage_access_key`. Before, each resource requested the list for
  itself, and a plan with many rules on one public IP was slow or failed with `429`.

## [0.11.1] - 2026-12-29

### Fixed

- `americancloud_dns_record`: the records of one zone share one list of the
  zone when Terraform reads them at the same time. Before, each record
  requested the list for itself, and a plan for a zone with many records was
  slow or failed with `429`.

## [0.11.0] - 2026-12-29

Tracks `americancloud-sdk-go` 1.14.0 and API 1.14.0. No resource, data source
or attribute is removed or renamed. No change forces a replacement.

### Fixed

- `americancloud_dns_record`: a record stays in state when the API stores a
  different spelling of its `name` or its `content`. The API stores a name in
  lower case, an IP address in its short form, a CNAME, MX, NS or SRV target
  with no final dot, and a TXT value with no outer quotation marks. Before,
  the next plan removed such a record from state and planned a new create.
- `americancloud_dns_record`: a `priority`, a `weight` or a `port` on a record
  type that does not hold it stays in state. Before, each plan replaced the
  record.
- `americancloud_dns_record`: the destroy of an MX or SRV record removes only
  that record when a second record of the name has the same target. The
  `priority`, the `weight` and the `port` now select the record.
- `americancloud_dns_record`: with `create_before_destroy`, a change of a
  CNAME target keeps the new record. Before, the delete of the old record
  removed the new one.
- `americancloud_dns_record`: a record leaves state when its zone is gone.
  Before, each plan failed with a read error.
- `americancloud_dns_record`: the import of an MX or SRV record selects one
  record when several records of the name have the same target. Add the
  numbers to the import ID: `zoneId/name/MX/content/priority` or
  `zoneId/name/SRV/content/priority/weight/port`. An ID that matches more than
  one record stops the import with an error. Before, the import took the
  first match.

### Changed

- `americancloud_dns_record`: a name can hold several A, AAAA and SRV records,
  one for each resource. Before, a second record replaced the first one.
- `americancloud_dns_record`: the create of an A, AAAA, MX, NS, SRV or TXT
  record that exists already fails with `409`. To manage such a record, use
  `terraform import`.
- `americancloud_dns_record`: the `priority`, the `weight` and the `port`
  identify an MX or SRV record. When one of them changes outside Terraform,
  the plan creates the record of the configuration again. Remove the changed
  record, or import it.
- `americancloud_dns_record`: a `name` with a final dot fails at plan time.
  Give the name relative to the zone, or `@` for the zone apex.
- `americancloud_dns_record`: all records with the same name and type share
  one TTL. Give them the same `ttl`. The description says so.
- `americancloud-sdk-go` 1.13.0 → 1.14.0.

### Security

- Built with Go 1.26.12 and `golang.org/x/net` 0.64.0, which fix advisories in
  the standard library and in `x/net`.

## [0.10.0] - 2026-12-21

Tracks `americancloud-sdk-go` 1.13.0 and API 1.13.0. No resource, data source
or attribute is removed or renamed. No change forces a replacement.

### Added

- `americancloud_object_storage_unit`: `usage_alert_gb`, the usage level in GB
  at which the account gets one email alert. It is a whole number from 1 to
  1,000,000, and it changes in place. Remove it to remove the alert. The alert
  does not limit storage. `terraform import` reads the value.
- `americancloud_vm`: computed `legacy_plan`. It is `true` for a VM on an older
  fixed-size plan.

### Changed

- `americancloud-sdk-go` 1.11.1 → 1.13.0.
- `americancloud_vm`: a change of `vcpu` or `memory_mb` on a VM whose
  `legacy_plan` is `true` fails at `apply` with a message that says to move
  the VM to a current plan in the console. The VM does not change. Before API
  1.12.0, the API answered `500`.

## [0.9.0] - 2026-12-17

Tracks `americancloud-sdk-go` 1.11.1 and API 1.11.1. No resource, data source
or attribute is added, removed or renamed. No change forces a replacement.

### Action needed: `americancloud_firewall_rule` with `type = "Egress"`

- `type` accepts only `"Ingress"`. A configuration with `type = "Egress"` now
  fails at `plan`, with a message that names `americancloud_egress_rule`.
- The reason: this resource always makes an inbound rule. Before API 1.11.1, a
  rule with `type = "Egress"` was created as an inbound rule that opened the
  ports to `source_cidr_list`. It did not control outbound traffic. From API
  1.11.1, the API refuses `Egress` on this route.
- If your configuration has `type = "Egress"`: check that you want the inbound
  rule. If not, remove the resource, and use `americancloud_egress_rule` for
  outbound control. If you want it, set `type = "Ingress"` or remove the
  attribute. This edit does not replace the rule.

### Changed

- `americancloud-sdk-go` 1.10.1 → 1.11.1.
- `americancloud_firewall_rule`: `type` is deprecated and has no effect. The
  provider does not send it to the API. A change of `type` no longer replaces
  the rule. The state shows `Ingress` for each rule.
- `americancloud_port_forwarding_rule`: the `tier_id` description now says
  that the first rule on a VPC public IP sets the tier of the IP, and that
  each later rule on that IP uses the same tier. From API 1.11.1, a different
  `tier_id`, or a VM with no interface on that tier, fails at `apply` with a
  message that says why.
- `americancloud_kubernetes_cluster`: the `control_package` and
  `worker_package` descriptions now say that the two packages must have the
  same tier. From API 1.11.1, the API refuses a cluster with two tiers. The
  example uses two packages of one tier.
- `americancloud_dns_record`: the `ttl` description now says that an omitted
  `ttl` gives 14400 seconds. The text said "zone default" before.
- API answers that are different in this version. An `apply` shows the status
  and the message of the API:
  - `americancloud_firewall_rule`, `americancloud_port_forwarding_rule` and
    `americancloud_load_balancer_rule`: a rule that conflicts with a rule of
    the public IP answers `409` with a message that says what conflicts.
    Before, most of these answers were a `500`.

## [0.8.1] - 2026-12-08

Tracks `americancloud-sdk-go` 1.10.1 and API 1.10.1. No resource, data source
or attribute is added, removed or renamed. No change forces a replacement.

### Changed

- `americancloud-sdk-go` 1.8.0 → 1.10.1.
- `americancloud_vm`: the description of `root_disk_gb` now points to the
  minimum of the VM package (`min_root_disk_gb` of the
  `americancloud_vm_package` data source). The text said 25 GB before, which
  is not correct for each package.
- The examples use a root disk of 30 GB, the minimum of the current VM
  packages. They used 25 GB before.
- API answers that are different in this version. An `apply` shows the status
  and the message of the API:
  - `americancloud_vm`, `americancloud_block_storage` and
    `americancloud_public_ip`: a create, or a VM resize, gets a `409` with
    `code` `resource_limit_reached` when the request does not fit the
    resource limit of the account. The same request gets the same answer.
    Contact support to raise the limit, or remove resources that the account
    no longer uses.
  - `americancloud_vm` and `americancloud_kubernetes_cluster`: a create gets
    a `400` with `code` `network_not_found` for a network that is not in the
    account or is in a different region.
  - `americancloud_egress_rule`: a create or an update gets a `409` with
    `code` `egress_rule_overlap` when the rule conflicts with a different
    rule of the network.

## [0.8.0] - 2026-11-10

Tracks `americancloud-sdk-go` 1.8.0 and API 1.8.0.

### Added

- `api_token` provider attribute, or `AMERICANCLOUD_API_TOKEN`: authenticate
  with an American Cloud API token. Create one at
  [console.americancloud.com/api-tokens](https://console.americancloud.com/api-tokens)
  with the Full access preset. The token is the credential for new
  configurations.

### Changed

- `api_client_id` and `api_client_secret` are the legacy API key pair. They
  keep working unchanged. A configuration that sets a token and the pair is
  refused, as the API refuses a request with two credentials.
- `americancloud-sdk-go` 1.7.2 → 1.8.0.

## [0.7.0] - 2026-10-29

### Added

- `americancloud_kubernetes_cluster`: `control_package` and `worker_package`
  set a package for the control-plane nodes and for the workers. Set `package`
  alone for every node, `package` with one override, or both overrides without
  `package`. The plan refuses any other combination.

### Changed

- Built against `americancloud-sdk-go` 1.7.2 (API platform 1.7.2).
- `americancloud_kubernetes_cluster` `package` is optional. A cluster made with
  0.6.0 plans no change: the new attributes read their values from the API and
  do not force a replacement.
- `americancloud_kubernetes_cluster` `worker_nodes` must be at least 1. The API
  refuses 0.

### Security

- Built with Go 1.26.10 and `golang.org/x/net` 0.60.0, which fix advisories in
  the standard library and in `x/net`.

## [0.6.0] - 2026-10-10

### Changed

- Built against `americancloud-sdk-go` 1.6.0 (API platform 1.6.0).
- The API now protects the rules that a managed Kubernetes cluster depends on.
  A plan that removes or changes the cluster's port 6443 load balancer rule, its
  port 2222+ SSH forwarding rules or the firewall rules that open them, releases
  the cluster's public IP, or changes the source NAT address of its network is
  refused by the API with a message that names the cluster. Scaling or upgrading
  a cluster whose port 6443 rule is already gone is refused the same way, with
  nothing changed.
- `americancloud_kubernetes_cluster` reads `kubeconfig` with a read-write API
  key only. The API now requires manage access for it. With a read-only key the
  apply still succeeds; the provider warns that the kubeconfig needs a read-write
  key and leaves the attribute empty.
- `americancloud_object_storage_unit` `name` accepts hyphens and underscores:
  letters, digits, hyphens and underscores, up to 100 characters, starting and
  ending with a letter or digit. The names `anonymous` and `RGW` followed by 17
  digits are reserved. The documentation said alphanumeric only.
- A create of `americancloud_vm` or `americancloud_kubernetes_cluster` reads
  its record at once. The API returns the new resource right after create, so
  the first poll no longer waits through a not-found window.

## [0.5.0] - 2026-10-05

### Added

- New resource `americancloud_object_storage_access_key`: an extra S3 access key
  for an object storage unit. Every key of a unit works at the same time, so each
  application can have its own key, and you can rotate one key without touching
  the others. A unit holds up to 10 keys. Changing `storage_unit_id` or `label`
  replaces the key. `secret_key` is sensitive. Import with
  `<storage_unit_id>/<access_key>`. The unit's original key stays the
  `access_key`/`secret_key` of `americancloud_object_storage_unit`.
- When the API answers that another key request for the same unit is running, or
  that you sent too many key requests, the provider waits and retries until the
  create or delete timeout. Several keys on one unit in one apply therefore work
  with the default parallelism.

### Changed

- Built against `americancloud-sdk-go` 1.5.0 (API platform 1.5.0).
- The `americancloud_object_storage_unit` documentation says that its
  `access_key`/`secret_key` are the unit's original key.
- The `egress_rule` and `isolated_network` documentation now lists the
  `action` and `default_egress_policy` attributes.

### Security

- The provider now builds with Go 1.26.8. This release includes the Go fixes for
  `crypto/tls`, `net/http`, `net/url` and `encoding/asn1`.
- Updated `google.golang.org/grpc` to v1.83.2, `golang.org/x/net` to v0.59.0 and
  `golang.org/x/text` to v0.42.0. These versions fix the known advisories in the
  plugin server and in host-name handling. The provider behavior does not change.

## [0.4.1] - 2026-09-30

### Changed

- **`vm.keypairs`** — the description now names `cloud` as the default login
  user on the Linux images (`ssh cloud@<public-ip>`). It said `root` before.
  Nothing in the provider behavior changes.

## [0.4.0] - 2026-08-26

### Added

- **`isolated_network.default_egress_policy`** — how outbound traffic is treated
  when the network has no egress rules. `allow` permits all outbound traffic and
  each egress rule blocks what it matches; `deny` blocks all outbound traffic and
  each egress rule permits what it matches. The platform fixes it when the
  network is created and it cannot be changed afterwards, so the attribute is
  read-only.
- **`egress_rule.action`** — whether the rule permits or blocks the traffic it
  matches, `allow` or `deny`. The rule's network decides this through its
  `default_egress_policy`, not the rule itself. Read-only.
- Deleting a VM or a block storage volume whose disk still has snapshots now
  reports which snapshots block it, by name and id, instead of the raw API
  error. Delete those snapshots, then retry.

### Changed

- SDK pin bumped to `americancloud-sdk-go` v1.4.0 (API 1.4.0).
- `vm.subscription_period` reads a now-optional API field. The platform omits it
  for a few moments after a VM is created, while the billing term is recorded.
  Your configuration is unaffected: the attribute keeps the value you set, and a
  refresh in that window no longer fails.

## [0.3.0] - 2026-07-27

### Added

- **`port_forwarding_rule.tier_id`** — the VPC tier a rule applies to, for a
  public IP reserved in a VPC. Set it only when the target VM has interfaces in
  more than one tier of that VPC; otherwise the platform determines the tier
  from the VM. Ignored for IPs in an isolated network. Create-only: the platform
  does not echo it back, so it forces replacement and is not recoverable by
  `terraform import`.

### Changed

- SDK pin bumped to `americancloud-sdk-go` 1.3.3 (API platform 1.3.3).
- **`vm.network` behavior note.** When `network` is omitted, the platform
  auto-creates an isolated network for the VM. That auto-created network is now
  tied to the VM's lifecycle: destroying the VM (when no other VMs remain on the
  network) deletes the network and releases its public IPs, instead of leaving
  it behind. No schema change — declare an `isolated_network` resource and
  reference it from `vm.network` to keep a network across a VM's lifetime (a
  network you supply is never auto-deleted).

## [0.2.0] - 2026-06-05

### Added

- **Network rule resources** completing the connectivity story for VMs on
  managed networks:
  - `port_forwarding_rule` — forward a public-IP port to a VM port. Pairs with
    `firewall_rule` on the same IP (forwarding routes the traffic, the
    firewall admits it). Immutable; composite import `ipId/ruleId`;
    `open_firewall` is create-only and not recoverable on import.
  - `egress_rule` — outbound rules on **isolated networks** (VPC tiers use
    ACLs). `source_cidr_list` is the *source* of the traffic and must fall
    within the network's CIDR; scope destinations with `dest_cidr_list`.
    Immutable — the platform's egress update replaces the rule under a new id,
    so the provider models every change as a replacement.
  - `network_acl` + `network_acl_rule` — VPC traffic policy. Attach a list to
    a tier via `vpc_tier.acl_id`; rules evaluate in ascending `number` order
    (platform-assigned when omitted). Deleting a list deletes its rules, and
    the rule resource tolerates that cascade on destroy.
  - `load_balancer_rule` — balance a public-IP port across backend VMs.
    `name`, `algorithm`, `description`, and the `instance_ids` backend set
    update in place; ports, protocol, source CIDR, and the IP replace the
    rule. `description` is not echoed by the platform and is not recoverable
    on import.

## [0.1.0] - 2026-06-05

Initial public release. Built on `terraform-plugin-framework` over the
exact-pinned `americancloud-sdk-go` 1.3.1 (API platform 1.3.1). Authentication
via the `AMERICANCLOUD_API_CLIENT_ID` / `AMERICANCLOUD_API_CLIENT_SECRET`
environment variables or provider-block overrides.

### Added

- **Resources (13):** `vm`, `kubernetes_cluster`, `block_storage`, `snapshot`,
  `object_storage_unit`, `isolated_network`, `vpc_network`, `vpc_tier`,
  `public_ip`, `firewall_rule`, `dns_zone`, `dns_record`, `ssh_key`.
- **Data sources (3):** `region`, `image`, `vm_package` (by-label lookups).
- **VM access configuration:** `keypairs` (SSH key names), `user_data`
  (plain-text cloud-init — the provider base64-encodes it for the API),
  `tags`, and `network_access` (create-time inbound port opening + egress
  allow-all on a platform-created network; conflicts with `network`, which is
  optional — omitting it auto-creates an isolated network). All four are
  create-only and not recoverable by `terraform import` (an import under a
  config that sets them plans a replacement).
- **In-place updates wherever the platform supports them** — no
  destroy-and-recreate for: `vm.vcpu` / `vm.memory_mb` (scale),
  `vm.root_disk_gb` (grow-only resize), `kubernetes_cluster.worker_nodes`
  (scale) and `kubernetes_cluster.version` (upgrade-only),
  `block_storage.size_gb` (grow-only), `object_storage_unit.max_size_gb`
  (set, raise, or lift), and network/tier/VPC names and descriptions. The
  platform reboots a VM to apply a scale/resize.
- **Reliable full-stack `terraform destroy`:** deletes block until the
  resource is actually gone and retry the platform's transient 409/504
  responses while a just-deleted dependent (a VM's NIC on its network, a tier
  on its VPC, a snapshot's volume) releases its hold — a VM + network +
  volume + snapshot stack tears down in a single run.
- **Clean `terraform import` round-trips** for every resource, with documented
  exceptions where the API doesn't echo the configured form
  (`vm.vm_package`, `kubernetes_cluster.network_id` / `keypair`,
  `object_storage_unit.max_size_gb`, and the VM access fields above) — the
  first apply after import converges without replacement.
- `object_storage_unit` exposes its S3 credentials as computed, sensitive
  `access_key` / `secret_key` outputs (fetched after create, backfilled on
  refresh/import). Out-of-band quota changes are not drift-detected — the API
  does not echo quotas back; tracked API-side.
- Plan-time validation: `public_ip` requires exactly one of `network_id` /
  `vpc_id`; `vm.root_disk_gb` enforces the 25 GB minimum;
  `block_storage.size_gb` enforces the 5 GiB minimum; ports, protocols, and
  enums are validated against the API's accepted values.
- Configurable `timeouts` (`create` / `delete`, plus `update` on
  `kubernetes_cluster`) on `vm` and `kubernetes_cluster`.
- SDK coverage gate: every method of a covered SDK namespace is mapped to a
  resource/data source or explicitly recorded as not-exposed with a reason,
  so SDK surface growth fails the build instead of drifting silently.
