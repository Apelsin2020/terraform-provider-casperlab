# Terraform Provider for CasperLab

[Release 1.0.0](CHANGELOG.md) · [Security](SECURITY.md) · [MIT](LICENSE)

Inspect virtual servers, services and domains and manage DNS records using the [CasperLab API](https://lk.casperlab.ru/docs/api).

[Русское руководство](README.ru.md) · [Inventory](examples/inventory/main.tf) · [DNS example](examples/dns/main.tf)

## Local installation

The release bundle includes an unsigned local filesystem mirror and two examples. Keep the provider ZIP files inside the mirror intact. The address `casperlab/casperlab` identifies this local build. It has not been published to the public registry.

Set `CASPERLAB_API_TOKEN` in your environment using a personal API token with `vps:read`, `services:read` and `domains:read`. From the extracted bundle run:

```sh
terraform -chdir=examples/inventory init "-plugin-dir=../../mirror"
terraform -chdir=examples/inventory validate
terraform -chdir=examples/inventory plan
```

## Data sources

Each provides an `items` list sorted by numeric ID. Every item has `id`, `name` and `status`.

| Source | Extra fields | Scope |
| --- | --- | --- |
| `casperlab_vps` | `ip_address` | `vps:read` |
| `casperlab_services` | `type`, `expires_at` | `services:read` |
| `casperlab_domains` | `expires_at` | `domains:read` |

The provider fetches all VM and service pages. The API limits domains to the latest 500.

## Resource casperlab_dns_record

Use an active domain with managed DNS. Grant `domains:write` for changes. Applying a plan modifies the real DNS zone.

```hcl
resource "casperlab_dns_record" "demo" {
  domain_id = 42
  type      = "A"
  subdomain = "tf-demo"
  content   = "192.0.2.10"
}
```

All four fields are required. Changing the domain replaces the resource. Use uppercase A, AAAA, CNAME or TXT and a lowercase relative name, `@` for the apex or a wildcard. Optional `ttl` is 60–604800 seconds on zones with editable TTL. Use the same TTL for records sharing the same name and type.

Import an existing record with its exact values before managing it:

```sh
terraform import casperlab_dns_record.demo '42/A/tf-demo/192.0.2.10'
```

The API identifies a record by type, subdomain and content within a domain. An external content change makes the old identity disappear. Inspect the zone and reimport before applying. After a network failure, check the zone before retrying. Protect state and saved plans because they can contain IPs, names and TXT values.

## Development

Use Go 1.26.12 or newer. Run `go test ./...` and `go vet ./...`. Set `TF_CLI` to an absolute Terraform executable path to include the lifecycle test against a loopback API fixture. No real credentials are required.

Run `pwsh -File build.ps1` to create `dist/mirror`. When running examples from the source checkout, use `-plugin-dir=../../dist/mirror`.

## Service renewal

[casperlab_service_auto_renew](examples/renew/main.tf) manages `enabled` on an existing `service_id` with services:write. Import by service ID. Destroy leaves the current setting and service intact. Enabling renewal can trigger future charges.

## Managed resources in 0.3.0

Review the [example](examples/management/main.tf) with terraform plan. Grant read access for refresh as well as write scopes for changes.

* casperlab_vps places a paid order using product_id, region_id, iso_image_id, hostname, public ssh_keys and billing_period in months (0 for hourly). Uses orders, services and vps. Its ID is the service ID. vm_id may be 0 during provisioning. Changing product_id switches plans in place with reboot defaulting to false. Apply allow_destroy = true separately before cancelling and destroying all data.
* casperlab_snapshot takes vm_id and name. Wait for asynchronous creation or deletion before planning again.
* casperlab_backup_settings takes vm_id, enabled and schedule (daily or weekly).
* casperlab_firewall replaces the full rules list. Supply vm_id, enabled, policy_in (ACCEPT or DROP) and rules with type (in or out), action and optional proto, dport, source, comment and enable. Preserve SSH access.
* casperlab_ssl_auto_renew takes certificate_id and auto_renew. Destroy leaves SSL renewal, firewall and backup settings in place for their respective resources.
* casperlab_webhook manages HTTPS url, events, enabled and optional description. Destroy deletes the endpoint. Retrieve its signing secret in the portal. Protect state containing endpoint URLs.

Use the CLI or SDK for one-off operations such as restores, domain orders, hosting passwords and tickets. After a timeout check existing orders before retrying.

## Disks, networking and monitoring in 0.4.0

Set vm_id in the [infrastructure example](examples/infrastructure/main.tf) and inspect terraform plan. Apply requires vps:write. Paid additions are disabled by default. Setting buy_extras = true orders a disk, an extra IPv4 address and offsite backups.

| Resource | Arguments besides vm_id | Destroy behavior |
|---|---|---|
| casperlab_disk | size_gb sets total additional disk size. Growth only. | Deletes the disk and data with allow_destroy = true |
| casperlab_system_disk | size_gb sets final system disk size. Growth only. | Detaches from state |
| casperlab_ipv4 | Allocates an extra address with address and id outputs. | Releases with allow_destroy = true |
| casperlab_ipv6 | Enables primary IPv6 and returns address. A reboot may be needed. | Leaves enabled |
| casperlab_ptr | ip_id and ptr. Use a lowercase hostname without a trailing dot or an empty string to reset. | Leaves PTR in place |
| casperlab_offsite | enabled controls paid backups. Apply false to disable. | Leaves current settings and charges in place |
| casperlab_alerts | cpu, mem and disk from 50 to 100 percent or 0, down and cooldown_hours from 1 to 72. | Preserves settings |

Apply allow_destroy = true separately before deleting a disk or IPv4. This also permits replacement. Use CLI or SDK for one-off actions such as restores and renewals. Check remote state before retrying after timeouts.

## VPS management in 0.5.0

The [example](examples/vps-management/main.tf) replaces saved cloud-init for the next install. Paid template creation is disabled by default. Review terraform plan. Changes require vps:write.

| Resource | Usage |
|---|---|
| casperlab_vps_clone | Paid clone with source_vm_id, product_id, billing_period, hostname and public ssh_keys. Inherits the source region. Reading the new service requires services:read, cancellation requires services:write. The ID identifies the new service. |
| casperlab_image | Supply vm_id and name to create a paid template. Stop the VM first for consistency. |
| casperlab_iso | Supply name and a public HTTPS url without secrets. Optional vm_id selects a node. Monitor status until ready. |
| casperlab_user_data | Supply vm_id and user_data. An empty string clears saved data. Terraform stores the document in state even when hidden from plans. Keep passwords out. |
| casperlab_speed | Supply vm_id and mbps, monthly, charge from a single vps_traffic offer. Changed prices are rejected. Select the zero Mbps offer to disable. |

Apply allow_destroy = true separately before deleting clones, images and ISOs. Removing speed and cloud-init settings from state leaves settings and charges in place. Use SDK or CLI for reinstall, rescue, formatting, password and network resets and console sessions.

## Hosting in 0.6.0

[Configure Git and mail protection](examples/hosting/main.tf). Changes require `hosting:write`. Supply `service_id` for every resource and `domain` for all except plan, addons, ssh, ssh_key and cron. Prefix each name below with `casperlab_hosting_`.

| Resource | Arguments and outputs |
|---|---|
| `domain` | `domain` |
| `alias` | `alias` |
| `ssl`, `stats` | `enabled` |
| `git` | `repo_url`, `branch`, `composer` → `public_key` |
| `plan` | `product_id` |
| `addons` | `disk`, `sites`, `mailboxes`, `databases` |
| `php` | `template` |
| `php_settings` | `memory_limit_mb`, `upload_max_mb`, `max_execution_time`, `max_input_vars`, `display_errors` |
| `web` | `ssl_force`, `fastcgi_cache`, `template` |
| `redirect` | `redirect` (none/www/bare/url), `redirect_url` (url) |
| `ssh` | `console` |
| `mail_protection` | `antispam`, `antivirus` |
| `catchall` | `email` |
| `error_page` | `page` (404/50x), `content` |
| `staging` | `mode` (files/wordpress) → `status` |
| `ftp` | `username`, [`path`] |
| `http_auth` | `username` |
| `ssh_key` | `key` |
| `cron` | `min`, `hour`, `day`, `month`, `wday`, `command` |

Set `CASPERLAB_FTP_PASSWORD` and `CASPERLAB_HTTP_AUTH_PASSWORD` when creating accounts and `CASPERLAB_STATS_PASSWORD` when enabling statistics. Include a unique single-word comment in each OpenSSH public key. Use a unique combination of schedule and command for each cron job. Terraform stores commands in state, so keep secrets out of them.

Before deleting domain, alias, git, staging, ftp, http_auth, ssh_key or cron, apply `allow_destroy = true` separately. For other settings, destroy only stops management. Plan and add-on changes can incur charges that continue after removal from state. Configuring Git does not trigger deployment. Use the CLI or SDK for one-time actions such as deployments, restores and file transfers.

## Domains and monitoring in 1.0.0

[Example configuration](examples/portal/main.tf). Domain settings need domain_id and domains:write. Monitoring needs the monitoring service_id and services:write.

Apply allow_destroy = true separately before removing a hosting binding or forwarding. The mail resource replaces the full forwarding list. Destroying any other setting leaves its value unchanged. WHOIS privacy can incur charges. A contact change can require identification. With external DNS use enabled = true and records for keys. To disable use enabled = false without records. Use the CLI for payments, domain transfers and messages.

```text
casperlab_domain_nameservers    nameservers
casperlab_domain_lock           locked
casperlab_domain_privacy        enabled
casperlab_domain_contact        domain_contact_id
casperlab_domain_dnssec         enabled, records
casperlab_domain_hosting        service_id
casperlab_domain_forward        target_url, code (301/302)
casperlab_domain_mail_forwards  aliases { alias, targets }
casperlab_service_monitor       url, interval_minutes, keyword, paused
```
