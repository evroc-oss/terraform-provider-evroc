# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.13.0] - 2026-12-18

### Added
- `evroc_loadbalancer`: internal load balancers, with `scheme = "Internal"` and `frontend_network`. The addresses are in `zonal_addresses`
- `evroc_loadbalancer` data source: `scheme` and `zonal_addresses`

### Changed
- Use evroc Go SDK v0.15.0
- `evroc_loadbalancer`: `public_ip_ref` is only required for external load balancers
- `evroc_loadbalancer`: if creation times out, the error includes the reason the load balancer isn't ready

### Fixed
- Recognize a deleted resource when the API gives a 404 reason other than `NotFound`, such as `NOT_FOUND`
- `evroc_security_group`: the documentation for `remote_subnet` now says it needs an FQID

## [0.12.0] - 2026-12-09

### Added
- `evroc_lb_tls_route` resource and data source: route TLS connections by server name (SNI) to backend services that terminate TLS themselves
- `evroc_loadbalancer`: `TLS` listeners for TLS passthrough, referencing `evroc_lb_tls_route`

### Changed
- Use evroc Go SDK v0.13.0

### Security
- Build with Go 1.26.12 and `golang.org/x/net` v0.64.0 to fix `net/http` and HTTP/2 issues (GO-2026-7049, GO-2026-7051, GO-2026-7052).

## [0.11.0] - 2026-11-16

### Added
- `evroc_loadbalancer`: HTTP and HTTPS listeners with certificate references
- `evroc_lb_http_route` resource and data source: hostname, path, method, header, and query parameter matching
- `evroc_lb_certificate` resource and data source: certificate/key uploads and rotation, readiness, fingerprints, and expiry metadata
- Complete HTTPS load balancer example

### Changed
- Use evroc Go SDK v0.11.0; load balancer operations use API `v1alpha2`
- `evroc_loadbalancer`: allow multiple `route_refs` per listener for TCP, HTTP, and HTTPS.
- `evroc_lb_http_route`: leave collection sizes and string length limits to the API.
- `evroc_lb_backend_service`: send `IPv4` explicitly when `ip_protocol_selection` is omitted, matching the API default.

### Fixed
- `evroc_subnet`: wait for readiness and address allocation before completing creation, preventing incomplete state and import mismatches. Honor the creation timeout and retain the subnet in state if the wait fails.

## [0.10.2] - 2026-11-10

### Security
- Build with Go 1.26.11 to fix the `net/http` MaxBytesReader header race (GO-2026-6859).

### Fixed
- Provider: `organization`, `project` and `region` set in the provider block (or via `EVROC_ORGANIZATION`, `EVROC_PROJECT`, `EVROC_REGION`) now take precedence over the context in `config_file` or the evroc CLI profile in `~/.evroc/config.yaml`. Previously the CLI profile's project was used, so resources could be created in the wrong project.

## [0.10.1] - 2026-10-29

### Fixed
- `evroc_vpc`: wait for `Ready=True` before completing creation, ensuring IPv6 allocation and network provisioning have finished before dependent resources are created. Honor the creation timeout and retain the VPC in state if the wait fails.

## [0.10.0] - 2026-10-27

### Added
- `evroc_kms_key` resource and data source: generated keys, activation/suspension, automatic rotation and expiry policies, version metadata, import of existing keys, and scheduled deletion
- `evroc_service_account_credential`: HMAC-SigV4 credentials with sensitive one-time secrets; credential lookups report type, access key ID, and revocation time
- `evroc_think_shared_models`: discover invocation aliases, capabilities, and sunset dates
- `evroc_virtual_machine_console_logs`: explicit, sensitive access to the last 1,000 console lines
- `evroc_lb_backend_service`: configure `health_check.disable_proxy_protocol`; also exposed by the backend-service data source
- `evroc_organization_quota`: expose hotswap disk attachment limits and usage
- `evroc_roles`: expose resource kinds each role can be restricted to

### Changed
- Use evroc Go SDK v0.10.1; role bindings use IAM API `v1beta2`

### Fixed
- `evroc_disk_images`: `os_arch`, `default_size_amount` and `default_size_unit` are populated again

## [0.9.8] - 2026-10-26

### Security
- Build with Go 1.26.10, whose `crypto/x509` rejects certificate chains through the compromised eMudhra intermediate CAs (CVE-2026-111943).

## [0.9.7] - 2026-10-15

### Changed
- Build with Go 1.26 and `golang.org/x/net` v0.60.0, which carry the October 2026 security fixes

### Fixed
- `evroc_lb_backend_service`: `health_check` `interval`, `timeout`, `healthy_threshold`, `unhealthy_threshold` and `http.expected_statuses` take the server-side value when unset instead of showing a diff on every plan
- `evroc_lb_backend_service`: `health_check.target_port` defaults to the backend service `port` when unset, and `0` is rejected at plan time
- `evroc_disk`: default create timeout raised from 10 to 15 minutes
- `evroc_loadbalancer`, `evroc_lb_backend_pool`, `evroc_lb_backend_service`, `evroc_lb_l4_route`: updates retry on conflict when the object was modified concurrently (e.g. by the controller), re-reading it before each attempt, until the update timeout expires
- `evroc_hotswap_disk_attachment`: creation waits until the disk is detached from any other virtual machine, so a disk can move between virtual machines in one apply

## [0.9.6] - 2026-10-08

### Added
- `evroc_custom_disk_image` resource: register a bucket object as a custom disk image, tied to the bucket and bucket service account that hold it, optionally pinned to an object version
- `evroc_custom_disk_image` data source: look up an existing image by name; exposes its source bucket, object path and version, default disk size and readiness
- `evroc_bucket`, `evroc_bucket_service_account`: `fqid`
- `evroc_disk`: use registered custom images through the existing `image` attribute; resource and data-source reads preserve the full reference.
- `evroc_disk_images`: `rocky_10_1_1` and `sles_16_0_1`
- `evroc_organization_quota`: `compute_gpus` and `usage_gpus` expose GPU quota and usage per GPU model, so GPU quota can be checked at plan time; both are empty maps (not null) when the organization has no GPU quota or usage

### Changed
- Upgrade `evroc-go-sdk` to v0.9.2.

### Fixed
- `evroc_disk`: an `image` that is no longer offered fails at plan time instead of creating a blank disk
- `evroc_bucket`: changing `object_retention_mode` back to `Disabled`, or away from `Locking`, plans a replacement instead of failing at apply

### Documentation
- `evroc_custom_disk_image`: example of a Kubernetes node pool booted from a baked image, with the bucket, service account and version-pinned registration managed by Terraform
- `evroc_disk`: correct `image` examples
- `evroc_organization_quota`: example that checks GPU quota in a precondition before the boot disk is created

## [0.9.5] - 2026-09-25

### Fixed
- `evroc_virtual_machine`: reject deprecated `stack_type = "ipv4-only"` at plan time and update supported values in the docs

## [0.9.4] - 2026-09-22

### Fixed
- `evroc_loadbalancer`: add `backend_network` support for custom VPCs and subnets; network changes force replacement

### Documentation
- Document default networking and migration from CLI-created load balancers

## [0.9.3] - 2026-09-18

### Added
- `evroc_disk`: `size` can now be increased in place; decreasing it still forces a replacement

### Changed
- Docs: attributes that force replacement now say so in their description; `evroc_virtual_machine.placement_group` notes that changing it stops and restarts the VM

### Fixed
- `evroc_lb_backend_service`: `ip_protocol_selection` no longer shows a perpetual plan diff when unset
- e2e: stale `backend_count` check, script aborting before destroy, missing rebuild for dev overrides

### Security
- Bump `google.golang.org/grpc` to v1.83.2 (GO-2026-6348, GO-2026-6443)

## [0.9.2] - 2026-09-10

### Added

- `evroc_bucket_service_account` resources and data sources now expose S3 credentials directly as sensitive outputs; the separate credentials data source is deprecated

### Fixed

- Validate non-current-version lifecycle rules before apply and correct the storage example

## [0.9.1] - 2026-09-09

### Changed
- `evroc_virtual_machine`: `stack_type` can now be changed in place (the VM is stopped and restarted) instead of forcing a replacement

### Fixed
- `evroc_virtual_machine`: the stop and start requests around an update now retry on 409 Conflict, like the update itself, instead of failing the apply when the VM controller is still writing the object
- CI: enabled checksum verification for `govulncheck` toolchain downloads

## [0.9.0] - 2026-09-04

### Changed
- `evroc_role_binding` and `evroc_org_role_binding`: `name` is now derived automatically from `principal` (u-{user uuid} for users, sa-{project}.{service account name} for service accounts), matching the naming convention IAM now enforces server-side. `name` stays settable in config for backward compatibility, but any value is ignored — remove it at your convenience, it is no longer required

### Fixed
- `evroc_role_binding` and `evroc_org_role_binding`: Read/Update/Delete now fall back to the principal-derived name if the stored id 404s (e.g. after an IAM-side rename to the derived convention), instead of treating the resource as deleted

## [0.8.0] - 2026-08-18

### Added
- `evroc_bucket`: lifecycle policy support via `lifecycle_rule` blocks — expire current/non-current object versions, abort incomplete multipart uploads, and filter by prefix, size, or tags

### Changed
- `evroc_disk_images` and `evroc_compute_profiles` data sources now query the platform API instead of returning a hardcoded list, so they reflect the images and profiles actually offered. Named convenience attributes (e.g. `ubuntu_minimal_24_04_1`, `a1a_s`) are unchanged but are now empty when the platform does not offer that image or profile; newly offered entries without a named attribute appear in the `images`/`profiles` lists
- `evroc_disk_images` and `evroc_compute_profiles` expose a new computed `details` list with the live catalog data: OS image/version, architecture, and default disk size per image; vCPUs, memory, architecture, and GPU model/quantity/local disk per profile

### Breaking Changes
- Removed `evroc_permission_set` resource and data source — the PermissionSets API was removed upstream in favor of role bindings. Use `evroc_role_binding` (or `evroc_org_role_binding`) instead

### Dependencies
- evroc Go SDK v0.8.0

## [0.7.2] - 2026-07-16

### Changed
- Adapt `evroc_roles` data source for regenerated SDK IAM types (`RoleInfo.Id`, `*RoleInfo.Description`, `RoleInfoScope`)

### Dependencies
- evroc Go SDK v0.7.2

## [0.7.1] - 2026-07-14

### Changed
- Documentation now recommends service account authentication for CI/CD instead of username/password
- Removed username/password from all README examples, env var tables, and config file samples
- Added `service_account_id` and `service_account_secret` to the provider env var reference table
- Added missing IAM resources and data sources to the README tables

### Deprecated
- `username` and `password` provider attributes — use `service_account_id` and `service_account_secret` instead

### Documentation
- Provider and resource docs updated

## [0.7.0] - 2026-07-14

### Added
- `evroc_service_account` resource and data source — create and manage service accounts for headless/CI workloads
- `evroc_service_account_credential` resource and data source — generate secrets for service account authentication
- `evroc_role_binding` resource — assign IAM roles to users or service accounts (accepts short names like `computeOperator` or full FQIDs)
- `evroc_roles` data source — browse the IAM role catalog
- `evroc_organization_quota` data source — organization-level limits and current usage
- `evroc_project_quota` data source — project-level limits and current usage
- `evroc_bucket_service_account_secret` data source — retrieve S3 credentials for bucket service accounts
- Service account provider authentication via `service_account_id` + `service_account_secret` fields (JWT bearer flow for CI/CD and GitOps)

### Changed
- `evroc_lb_backend_service`: removed HTTPS health check type; added `ip_protocol_selection` field (IPv4/IPv6)

### Fixed
- Subnet import no longer drifts on computed status fields

### Dependencies
- evroc Go SDK v0.7.0

## [0.6.0] - 2026-06-23

### Breaking Changes
- **`evroc_security_group`**: Now requires `vpc_ref` (the VPC the security group belongs to). For existing configs using the default VPC, add `vpc_ref = "default-se-sto"`.
- **`evroc_virtual_machine`**: Now requires `subnet_ref` (the subnet the VM is attached to). For existing configs using the default subnet, add `subnet_ref = "default-se-sto-<zone>"` (e.g. `default-se-sto-a`).
- All compute and networking APIs migrated from v1beta1 to v1beta2. Existing state files will need `terraform state replace-provider` if upgrading from 0.5.x.

### Added
- `evroc_loadbalancer` resource and data source with listeners and route references
- `evroc_lb_backend_pool` resource and data source with VM backend references
- `evroc_lb_backend_service` resource and data source with health checks (TCP/HTTP/HTTPS)
- `evroc_lb_l4_route` resource and data source for L4 traffic routing
- `evroc_vpc` resource and data source with RFC 1918 CIDR validation, status fields (assigned CIDRs, subnets)
- `evroc_subnet` resource and data source with cross-field validation and IPv4/IPv6 usage stats
- `evroc_snapshot` resource and data source for disk snapshots
- `subnet_ref` field on `evroc_virtual_machine`
- `vpc_ref` field on `evroc_security_group`
- `snapshot` field on `evroc_disk` (mutually exclusive with `image`)
- `health_check` block on `evroc_lb_backend_service` (TCP, HTTP, HTTPS)
- Validators: `validateVPCCIDR` (RFC 1918), `validateSubnetCIDR` (/16-/29), `validateVPCStackType`
- `WaitForDeleted` on VPC and subnet delete

### Dependencies
- evroc Go SDK v0.6.0

## [0.5.3] - 2026-06-18

### Fixed
- VM updates retry on 409 Conflict caused by concurrent resource modifications (e.g. SG detach racing with VM update)
- Public IP move between VMs works in a single apply (wait for release, verify attachment)
- Public IP removal now works correctly (SDK v0.5.1 fix for omitempty serialization)

### Dependencies
- evroc Go SDK v0.5.1

## [0.5.2] - 2026-06-12

### Fixed
- Security group deletion no longer blocks when removing a SG from a VM and deleting it in the same apply (removed synchronous wait)
- Security group ordering on VMs no longer causes spurious diffs and "no updates to apply" errors (changed to unordered set)
- Public IP changes on VMs no longer force an unnecessary stop/start cycle

## [0.5.1] - 2026-06-10

### Fixed
- Object locking mode validator accepted `GOVERNANCE` and `COMPLIANCE` instead of the API-accepted values `Soft` and `Immutable`

## [0.5.0] - 2026-06-01

### Added
- `evroc_filestore` resource and data source — managed file system for shared storage

### Dependencies
- evroc Go SDK v0.5.0

## [0.4.3] - 2026-05-15

### Fixed
- Security group rule removal causing 422 error due to null/empty ghost entries in Terraform's set diff

## [0.4.2] - 2026-05-13

### Added
- `data_disks` attribute on `evroc_virtual_machine` resource and data source for managing additional data disks

### Changed
- README updated for official Terraform and OpenTofu registry listings

## [0.4.1] - 2026-05-06

### Added
- GPG signing of release artifacts (required for Terraform Registry publishing)

### Fixed
- Go version badge not rendering (changed `go 1.25.0` to `go 1.25` in go.mod)
- Cosign signature filename collision with GPG signature (renamed to `*.cosign.sig`)
- Outdated version references in README (replaced hardcoded `0.1.10` with current version)

## [0.4.0] - 2026-05-01

Initial public release of the evroc Terraform Provider.

### Added
- Complete resource support for evroc Cloud Platform:
  - `evroc_virtual_machine` - Virtual machine lifecycle management
  - `evroc_disk` - Persistent block storage volumes
  - `evroc_hotswap_disk_attachment` - Hotswap disk attachment to running VMs
  - `evroc_public_ip` - Public IPv4 address allocation
  - `evroc_security_group` - Network firewall rules (ingress/egress)
  - `evroc_placement_group` - VM placement strategies (spread)
  - `evroc_bucket` - S3-compatible object storage
  - `evroc_bucket_service_account` - Bucket access credentials
  - `evroc_project` - Project management
  - `evroc_permission_set` - User access control
  - `evroc_think_instance` - Dedicated AI inference instances
  - `evroc_think_api_key` - API key management for Think
- Data sources for all resources plus:
  - `evroc_disk_images` - Available OS images with named attributes
  - `evroc_compute_profiles` - VM sizes/flavors with named attributes
  - `evroc_think_models` - Available AI models
  - `evroc_think_sizes` - Available instance sizes
- `user_labels` support on all resources
- Cross-project resource management from a single provider instance
- Project creation with automatic wait for auth propagation
- Project deletion with wait for async cleanup
- Token-based authentication
- Automatic token refresh via refresh tokens
- Resource import support for all resources
- Acceptance tests for all resources with full CRUD coverage
- Example configurations covering common use cases
- Cosign-signed releases with SBOM and SLSA provenance attestations
- Multi-platform binaries (Linux, macOS, Windows, FreeBSD)

### Dependencies
- evroc Go SDK v0.4.0
- Terraform Plugin SDK v2.40.0
- Go 1.25.0

[Unreleased]: https://github.com/evroc-oss/terraform-provider-evroc/compare/v0.13.0...HEAD
[0.11.0]: https://github.com/evroc-oss/terraform-provider-evroc/releases/tag/v0.11.0
[0.10.2]: https://github.com/evroc-oss/terraform-provider-evroc/releases/tag/v0.10.2
[0.10.1]: https://github.com/evroc-oss/terraform-provider-evroc/releases/tag/v0.10.1
[0.9.7]: https://github.com/evroc-oss/terraform-provider-evroc/releases/tag/v0.9.7
[0.9.6]: https://github.com/evroc-oss/terraform-provider-evroc/releases/tag/v0.9.6
[0.9.5]: https://github.com/evroc-oss/terraform-provider-evroc/releases/tag/v0.9.5
[0.7.1]: https://github.com/evroc-oss/terraform-provider-evroc/releases/tag/v0.7.1
[0.5.1]: https://github.com/evroc-oss/terraform-provider-evroc/releases/tag/v0.5.1
[0.4.2]: https://github.com/evroc-oss/terraform-provider-evroc/releases/tag/v0.4.2
[0.4.1]: https://github.com/evroc-oss/terraform-provider-evroc/releases/tag/v0.4.1
[0.4.0]: https://github.com/evroc-oss/terraform-provider-evroc/releases/tag/v0.4.0
[0.4.3]: https://github.com/evroc-oss/terraform-provider-evroc/releases/tag/v0.4.3
[0.5.0]: https://github.com/evroc-oss/terraform-provider-evroc/releases/tag/v0.5.0
[0.7.0]: https://github.com/evroc-oss/terraform-provider-evroc/releases/tag/v0.7.0
[0.7.2]: https://github.com/evroc-oss/terraform-provider-evroc/releases/tag/v0.7.2
[0.9.0]: https://github.com/evroc-oss/terraform-provider-evroc/releases/tag/v0.9.0
[0.9.1]: https://github.com/evroc-oss/terraform-provider-evroc/releases/tag/v0.9.1
[0.9.2]: https://github.com/evroc-oss/terraform-provider-evroc/releases/tag/v0.9.2
[0.9.3]: https://github.com/evroc-oss/terraform-provider-evroc/releases/tag/v0.9.3
[0.9.4]: https://github.com/evroc-oss/terraform-provider-evroc/releases/tag/v0.9.4
[0.9.8]: https://github.com/evroc-oss/terraform-provider-evroc/releases/tag/v0.9.8
[0.10.0]: https://github.com/evroc-oss/terraform-provider-evroc/releases/tag/v0.10.0
[0.12.0]: https://github.com/evroc-oss/terraform-provider-evroc/releases/tag/v0.12.0
[0.13.0]: https://github.com/evroc-oss/terraform-provider-evroc/releases/tag/v0.13.0
