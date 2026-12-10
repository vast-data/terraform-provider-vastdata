## 5.0.0

NEW RESOURCES:

* **vastdata_de_engine**: Enable and manage VAST Data Engine on a tenant.
* **vastdata_de_kubernetes_cluster**: Register and manage Kubernetes clusters for Data Engine.
* **vastdata_de_kubernetes_secret**: Manage Kubernetes secrets referenced by Data Engine workloads.
* **vastdata_de_container_registry**: Register and manage container registries for Data Engine function images.
* **vastdata_de_mtls_authentication_credential**: Manage Data Engine mTLS authentication credentials (supports in-place certificate rotation).
* **vastdata_de_function**: Manage Data Engine serverless functions and revisions.
* **vastdata_de_schedule_trigger**: Manage schedule (cron) triggers for Data Engine pipelines.
* **vastdata_de_element_trigger**: Manage element triggers for Data Engine pipelines.
* **vastdata_de_pipeline**: Manage Data Engine pipelines wiring functions and triggers.

NEW DATA SOURCES:

* **vastdata_de_kubernetes_cluster**: Look up a Data Engine Kubernetes cluster.
* **vastdata_de_container_registry**: Look up a Data Engine container registry.
* **vastdata_de_mtls_authentication_credential**: Look up a Data Engine mTLS authentication credential.
* **vastdata_de_function**: Look up a Data Engine function.
* **vastdata_de_schedule_trigger**: Look up a Data Engine schedule trigger.
* **vastdata_de_element_trigger**: Look up a Data Engine element trigger.
* **vastdata_de_pipeline**: Look up a Data Engine pipeline.
* **vastdata_de_traces**: Query Data Engine execution traces with filtering and cursor pagination.
* **vastdata_de_logs**: Query Data Engine function/pipeline logs with severity, scope, and message filtering.
* **vastdata_de_metrics**: Query aggregated Data Engine metrics over a time window.
* **vastdata_de_metric_names**: Discover available Data Engine metric names and metadata.
* **vastdata_de_trace_tree**: Inspect the root trace and function spans for a given `trace_id`.
* **vastdata_de_span_logs**: Query ordered log records for a specific trace/span.
* **vastdata_de_count_functions**: Count functions active within an epoch-microsecond time window.

ENHANCEMENTS:

* **vastdata_tenant_client_metrics**: Add the ability to disable this resource (TERF-139).
* **vastdata_vip_pool**, **vastdata_dns**: A standard create (without `allocate`) adopts an existing object with the same name instead of failing because it already exists.

BUG FIXES:

* **vastdata_topic**: Include `tenant_id` on topic show/delete so destroy works for non-default tenants (previously DELETE omitted `tenant_id`, got 404, and Terraform still reported Destruction complete).
* **vastdata_view_policy**: Fixed refresh hanging or running out of memory when NFS IP list fields contain wide CIDRs (e.g. `0.0.0.0/0`, `10.0.0.0/8`, IPv6 `/64`). IP lists are now compared as merged address ranges instead of being expanded host-by-host, and `*` (which VMS returns for `0.0.0.0/0` or `::/0`) matches a list holding only that full-family range. The same drift protection now also covers `read_only`, `read_write`, `s3_read_only`, `s3_read_write`, `smb_read_only`, `smb_read_write` and `trash_access` (TERF-233).
* **vastdata_cluster_ekm**: Call `POST /clusters/{id}/set_certificates/` with the full EKM configuration on update instead of sending a partial diff to `add_ekm` (which omitted unchanged `encryption_type`, `ekm_servers`, and `ekm_auth_domain` and failed with HTTP 400 `INTERNAL encryption type does not allow following parameters`) (TERF-322).
* **vastdata_view**: Destroy drops the view's database schemas first, so Kafka and DATABASE views can be deleted (TERF-299).
* **vastdata_vip_pool**: A pool without `tenant_id` is created for all tenants; the provider now sends `"tenant_id": null`, which VMS requires, instead of omitting the key and binding the pool to the default tenant (TERF-333).
* **vastdata_license**: Changing `license_key` replaces the license instead of planning an update that changed nothing (TERF-334), and a license deleted outside Terraform is planned for recreation (TERF-335).

## 4.1.1

BUG FIXES:

* **vastdata_quota**: Stop sending `is_group` inside embedded `user_quotas` / `group_quotas` (VMS upsert fails with `column "is_group" of relation "permissions_userquota" does not exist`).

## 4.1.0

BREAKING CHANGES:

* **Write-only secrets + `*_md5` fingerprints**: Selected sensitive attributes are now **write-only** and are **removed from Terraform state** on first upgrade. A computed `<field>_md5` fingerprint is stored instead so changes can still be planned. Anyone reading those secrets from state (outputs, remote state data sources, automation) will break — keep the real values in config/variables/secret stores, not state.
  * Affected (secret cleared from state; `*_md5` kept): `vastdata_administrator_manager.password` (+ `password_retype`), `vastdata_user.password`, `vastdata_manager_password.password`, `vastdata_ldap.bindpw`, `vastdata_active_directory.bindpw`, `vastdata_kerberos_keytab.admin_password`, `vastdata_bgp_config.md5_password`, `vastdata_event_definition_config.smtp_password`, `vastdata_callhome_config` (`proxy_password`, `aws_s3_ak`, `aws_s3_sk`, `cloud_api_key`, `uplink_password`, `uplink_token`), `vastdata_s3_replication_peer` (`access_key`, `secret_key`), `vastdata_support_bundles_queue` (`access_key`, `secret_key`), `vastdata_license.license_key`, `vastdata_certificate` / `vastdata_tls_certificate` / `vastdata_vms_certificate` / `vastdata_s3_certificate` / `vastdata_nfs_certificate` PEM fields, `vastdata_cluster` / `vastdata_cluster_ekm` private-key and cert material.

NEW RESOURCES:

* **vastdata_vms_certificate**: Manage the VMS web/API TLS certificate with write-only PEM certificate and private key.
* **vastdata_s3_certificate**: Manage the S3 HTTPS endpoint certificate with write-only PEM certificate and private key (VAST 5.4+).
* **vastdata_nfs_certificate**: Manage the NFSv4 RPC-with-TLS certificate with write-only PEM certificate and private key (VAST 5.4+).
* **vastdata_callhome_config**: Manage Call Home / Uplink settings (`obfuscated`, `cloud_enabled`, proxy, etc.) via `/callhomeconfigs/{id}/`. Create adopts the existing config (no POST); destroy is a no-op. Optional `uplink_email` / `uplink_password` / `uplink_token` register the cluster with VAST Uplink.
* **vastdata_license**: Apply and manage capacity license keys via POST/GET/DELETE `/licenses/` (write-only `license_key`).
* **vastdata_vms_network_settings**: Manage VMS network settings (upstream DNS, NTP, gateways, MTUs, hosts, management VIPs) via `/vms/{id}/network_settings/`.

ENHANCEMENTS:

* **vastdata_cluster**: Removing the resource from configuration or running `terraform destroy` clears Terraform state only and does not call DELETE on the cluster.
* **vastdata_tenant**: Added optional `delete_local_provider` to remove the VMS auto-created local provider on tenant destroy and on failed create rollback. Looks up the provider by tenant name or `provider-<tenant_name>`; skipped when `local_provider_id` is set in config during create rollback; missing providers are ignored.

## 4.0.1

BUG FIXES:

* **vastdata_vip_pool**: Retry delete on `503 SERVICE_UNAVAILABLE` while an associated replication peer is still being removed asynchronously (TERF-269).
* **vastdata_replication_peer**: Retry delete on HTTP 400 while a deleted protected path’s protection policy still references the peer (TERF-270).

## 4.0.0

NOTES:

* New resources and data sources require **VAST 5.5.0+**.

BUG FIXES:

* **Async task polling**: Retry transient network errors (e.g. `connection reset by peer`) and temporary API unavailability while waiting on async tasks, so long-running operations such as `vastdata_compute_cluster` create are not aborted by a single VMS blip (TERF-264).

NEW RESOURCES:

* **vastdata_blob_expansion**: Manage blob expansion pipelines for VAST Database tables
* **vastdata_certificate**: Manage server TLS credentials for webhook, Kafka TLS, Kafka mTLS, etc.
* **vastdata_compute_cluster**: Manage VAST compute clusters
* **vastdata_compute_cluster_control**: Trigger compute cluster lifecycle actions (start, stop, certificate rotation, etc.)
* **vastdata_quota_group**: Manage quota groups and assign quotas to them
* **vastdata_support_bundles_queue**: Manage support bundle harvest queue entries
* **vastdata_tenant_metric_labels**: Manage tenant metric label definitions
* **vastdata_tenant_metric_label_values**: Manage per-tenant metric label values
* **vastdata_tenant_metric_label_values_bulk**: Bulk-manage per-tenant metric label values
* **vastdata_tls_certificate**: Manage CA certificates for client mTLS, optionally per tenant.

NEW DATA SOURCES:

* **vastdata_blob_expansion**: Look up blob expansion configurations
* **vastdata_certificate**: Look up cluster certificates
* **vastdata_compute_cluster**: Look up compute clusters
* **vastdata_compute_cluster_dashboard**: Read compute cluster dashboard data
* **vastdata_compute_cluster_deployments**: List compute cluster deployments
* **vastdata_compute_cluster_events**: List compute cluster events
* **vastdata_compute_cluster_namespaces**: List compute cluster namespaces
* **vastdata_compute_cluster_nodes**: List compute cluster nodes
* **vastdata_compute_cluster_pods**: List compute cluster pods
* **vastdata_compute_cluster_replica_sets**: List compute cluster replica sets
* **vastdata_compute_cluster_services**: List compute cluster services
* **vastdata_compute_cluster_tenants**: List compute cluster tenants
* **vastdata_quota_group**: Look up quota groups
* **vastdata_support_bundles_queue**: Look up support bundle queue entries
* **vastdata_tenant_metric_labels**: Look up tenant metric label definitions
* **vastdata_tenant_metric_label_values**: Look up per-tenant metric label values
* **vastdata_tenant_metric_label_values_bulk**: Look up bulk tenant metric label values
* **vastdata_tls_certificate**: Look up TLS certificates

ENHANCEMENTS:

* **vastdata_cluster**: Added `s3_true_ip_config` sub-resource for S3 true client IP configuration (TERF-253) — requires VAST 5.5.0+
* **vastdata_view**: Added `s3_cors_config` support for S3 bucket CORS rules — requires VAST 5.5.0+
* **vastdata_vip_pool**: Added automatic IP allocation via `ips_count` using allocate/reallocate APIs (TERF-247) — requires VAST 5.5.0+
* **vastdata_dns**: Added automatic VIP assignment via `allocate` flag (TERF-241) — requires VAST 5.5.0+
* **vastdata_tenant**: Added `get_views_count` / `view_count` sub-resource (TERF-243) — requires VAST 5.5.0+
* **vastdata_user_key**: Added optional user-provided `access_key` and `secret_key` on create and update for local users; credential changes on update replace the key via delete and recreate (TERF-248)

## 3.2.2

* **vastdata_quota**: Fixed hard_limit / soft_limit drift on zero values (TERF-234)
* **lifecycle_rule**: Fixed search by view_id (TERF-236)


BUG FIXES:

## 3.2.1

BUG FIXES:

* **vastdata_replication_peer**: Retry on `HANDSHAKE_IN_PROGRESS` error (TERF-232)
* **vastdata_view_policy**: Fixed drift of nfs_no_squash, nfs_read_write (TERF-233)
* **vastdata_tenant**:  Normalized vippools tuples from All-Tenants API response (TERF-229)


## 3.2.0

BUG FIXES:

* **migration script**: Fixed `verify_migrate_mode_support` incorrectly reporting the provider as too old when the cluster is unreachable.
* **vastdata_topic**: Fixed compatibility issue with older VAST versions where the Topics API returns 404 instead of 400 for missing topics. (TERF-224)
* **vastdata_cnode_bgp_config**: Fixed drift after import. (TERF-228)

NEW RESOURCES:

* **vastdata_webhook**: Manage VAST cluster configuration


## 3.1.1

BUG FIXES:

* **vastdata_s3_policy**: Fixed `ImportState` and `Read` failing with "Duplicate Set Element" error when the cluster API returns empty-string principals. (TERF-223)
* **vastdata_view**:  removing Computed 'qos_policy' field allows Terraform to plan a change when the user sets them to null. (TERF-225)'

## 3.1.0

BUG FIXES:

* **vastdata_cnode_bgp_config**: Fixed PATCH request failing with 400 "This field may not be blank" when BGP address fields (`port1_self_address`, `port1_peer_address`, `port2_self_address`, `port2_peer_address`, `self_asn`) are empty strings. (TERF-218)
* **vastdata_protected_path**: Fixed update failing with 400 "Can't modify exported path for protected path" when a linked `protection_policy` is modified. The API returns `target_exported_dir: null` after creation, causing Terraform to detect drift and attempt to PATCH the immutable field. (TERF-220)
* **vastdata_protected_path**: Fixed `remote_tenant_name` being read-only, preventing edits on the Protected Path resource. (TERF-213)
* **vastdata_qos_policy**: Fixed perpetual drift after creating a `VIEW`-type QoS policy. The API returns `is_default: null` instead of the submitted `false`, causing Terraform to detect a change on every plan. (TERF-221)
* **vastdata_view**: Fixed Terraform not detecting `share_acl` changes made outside of Terraform (e.g., via the GUI). When `share_acl` permissions were modified through the VAST management UI, `terraform plan` incorrectly reported "No changes" instead of detecting the drift and reverting to the declared configuration. (TERF-210)
* **vastdata_administrator_manager**: Fixed false drift detection on the `password` field. `terraform plan` reported changes on the `password` attribute even when no modifications were made, because the sensitive field was being compared against the API response. (TERF-214)
* **vastdata_view**: Fixed validation error when importing a BLOCK view whose `alias` does not start with `/`. The "must start with '/'" validator was incorrectly applied to the `alias` field, which does not require a leading slash for BLOCK protocol views. (TERF-211)

ENHANCEMENTS:

* Added `UseStateForUnknown` plan modifier for all computed fields to reduce noise during field updates.
* Added support for `X-Tenant-Name` header in login flow (TERF-86).
* Embedded migration mode in the Terraform provider via the `VASTDATA_MIGRATE_MODE` environment variable. See the [How Migrate Mode Works](migration/README.md).
* **vastdata_kafkabroker**: Added `guid` field.
* **vastdata_ldap**: Added `netgroup_searchbase` field.
* **vastdata_s3_lifecycle_rule**: Added `tags` field.
* **vastdata_tenant**: Added `list_open_handles_task` field.
* **vastdata_view_policy**: Added `smb_recursive_change_notify` field.

KNOWN ISSUES:

* **vastdata_view**: `share_acl.acl[].fqdn` may reset from `"All"` to `""` (empty string) after view creation for the bucket owner's ACL entry (TERF-222). The VAST API returns a modified value for `fqdn` on subsequent GET requests, causing `terraform plan` to show perpetual drift.

## 3.0.7

BUG FIXES:

* **vastdata_quota**: Fixed `default_user_quota` and `default_group_quota` fields incorrectly marked as read-only.
* **vastdata_view_policy**: Fixed `protocols_audit` field incorrectly marked as read-only.
*  Fixed drift detection not reverting changes made through VAST UI. Resources now properly detect and revert manual changes made outside of Terraform, ensuring infrastructure state consistency.

ENHANCEMENTS:

* **vastdata_s3_policy_attachment**: Added `group_sid` field to support groups that may not have valid POSIX GIDs (e.g., `gid = -1`).

## 3.0.6

ENHANCEMENTS:

* Use bearer token auth instead of basic auth

## 3.0.5

BUG FIXES:

* **vastdata_nonlocal_user**: Fixed `access_keys` field schema generation. The field was missing from the resource schema because PATCH request body schema was used instead of PATCH response schema. Now correctly uses the PATCH response schema which includes computed fields like `access_keys`.
*  Fixed GUID fallback mechanism not updating `id` in state.

## 3.0.4

BUG FIXES:

* Populate required fields during import
* **vastdata_protected_path**: Fixed drift during import

## 3.0.3

BUG FIXES:

* **vastdata_protected_path**: Fixed `estimated_read_only_time` field type inconsistency. The field changed from String to Number between v2.1.1 and v3.0.0, which prevented Terraform from automatically converting existing state. The field is now forced to always be a string type, ensuring compatibility and preventing import/state migration issues.
* **vastdata_administrator_manager**: Fixed import error where the `roles` field was returning objects with `{id, name}` structure instead of just role IDs. Import now properly converts roles to a slice of IDs, resolving "unexpected type map[string]interface {} for int" errors during resource import operations.

## 3.0.2

ENHANCEMENTS:

* **vastdata_view_policy**: fixed drift due to VMS ips optimization (ORION-288457)

## 3.0.1

ENHANCEMENTS:

* **Documentation**: Added missing breaking changes to v3.0.0 release notes.
* **Schema Descriptions**: Updated OpenAPI schema processing to restore missing property descriptions.


## 3.0.0

BREAKING CHANGES:

* **vastdata_user**: `local_provider_id` is now a **required** field (was optional in v2.x). All user resources must specify a local provider.
* **vastdata_group**: `local_provider_id` is now a **required** field (was optional in v2.x). All group resources must specify a local provider.
* **vastdata_view_policy**: `vip_pools` attribute (Set of Number) has been replaced with `permission_per_vip_pool` (Map of String). Users must migrate their configurations to use the new attribute format.
* **vastdata_view_policy**: `protocols_audit` attribute is now **read-only** (was optional/configurable in v2.x). This attribute is now computed from the cluster settings and cannot be set directly on the view policy. Use the `protocols` attribute instead for specifying which protocols to audit.
* **vastdata_protected_path**: `tenant_id` is now a **required** field (was optional in v2.x). All protected path resources must specify a tenant ID.
* **vastdata_protected_path**: `target_exported_dir` is now a **required** field (was optional in v2.x). All protected path resources must specify a target export directory.

NEW RESOURCES:

* **vastdata_cluster**: Manage VAST cluster configuration
* **vastdata_cluster_ekm**: Manage cluster external key management
* **vastdata_cnode**: Manage VAST cluster nodes
* **vastdata_cnode_bgp_config**: Manage BGP configuration for cluster nodes
* **vastdata_iam_role**: Manage IAM roles
* **vastdata_kerberos**: Manage Kerberos configuration
* **vastdata_kerberos_keytab**: Manage Kerberos keytab files
* **vastdata_manager_password**: Manage VMS manager passwords
* **vastdata_oidc**: Manage OIDC authentication configuration
* **vastdata_rack**: Manage VAST rack configuration
* **vastdata_rack_bgp_config**: Manage BGP configuration for racks
* **vastdata_supported_drives**: Manage supported drive configurations
* **vastdata_tenant_nfs4_delegation**: Manage NFS4 delegation settings for tenants
* **vastdata_topic**: Manage Kafka topics

ENHANCEMENTS:

* **vastdata_nonlocal_user**: Added support for searching users by `sid` field
* **vastdata_nonlocal_user_key**: Added support for searching users by `sid` field; Improved documentation to correctly show usage with non-local users
* **vastdata_s3_policy_attachment**: Added support for searching users/groups by `sid` field; Improved documentation and examples to correctly reference non-local users/groups instead of local users
* **vastdata_active_directory**: Enhanced Active Directory integration capabilities
* **vastdata_block_host_mapping**: Improved block host mapping configuration
* **Provider HTTP Client**: Added support for `HTTPS_PROXY`, `HTTP_PROXY`, and `NO_PROXY` environment variables for proxy configuration
* **Import Operations**: Enhanced import logic to prevent drift by only populating computed and required fields (optional fields remain null after import)


## 2.1.1

ENHANCEMENTS:

* **vastdata_s3_policy_attachment**: Added support for `username` and `groupname` attributes as alternatives to `uid` and `gid` for identifying users and groups

## 2.1.0

ENHANCEMENTS:

* **vastdata_vip_pool**: Added client monitoring support for VIP pool connectivity monitoring
* **vastdata_volume**: Added volume monitoring capabilities
* **vastdata_vms**: Added management data interface configuration for L3 networks
* **vastdata_s3_policy_attachment**: get s3_policy_attachment by `s3_policy_guid`; added import support

## 2.0.1

BUG FIXES:

* **vastdata_nonlocal_user**: Fixed `uid` and `vid` attributes being incorrectly marked as non computed for nonlocal_user resource
* 
## 2.0.0

NOTES:

* The provider has been **fully rewritten** using the new [Terraform Plugin Framework](https://developer.hashicorp.com/terraform/plugin/framework), replacing the legacy SDKv2 implementation.

* The provider now supports **dynamic schema generation** by parsing the VAST OpenAPI specification at runtime. This enables easier exposure of VAST API endpoints as Terraform resources and data sources, significantly improving coverage and maintainability.

BREAKING CHANGES:

* Legacy resources defined using SDKv2 have been removed or migrated to the new Plugin Framework format. You may need to review their configurations for compatibility, especially if relying on custom behaviors or non-standard attributes.
* We've prepared a migration script that automatically converts your existing configuration files into the format supported by the new Terraform provider. You can find the usage instructions [here](migration/README.md)

ENHANCEMENTS:

* Improved maintainability and extensibility via the Plugin Framework.
* Consistent handling of resource plans, state, and diagnostics.
* Enhanced API errors handling and validation using [go-vast-client](https://github.com/vast-data/go-vast-client) library.