# 📋 Config Reference

Complete reference for all fields in the `config.yaml` file. See [config_example.yaml](../config_example.yaml) for a fully annotated example.

> 🇷🇺 [Русская версия](config-reference-ru.md)

## Table of Contents

- [`keenetic` — Router connection](#keenetic--router-connection)
- [`dataDir` — Data directory](#datadir--data-directory)
- [`routes` — Static routes](#routes--static-routes)
- [`dns.records` — Static DNS records](#dnsrecords--static-dns-records)
- [`dns.routes.groups` — DNS-routing groups](#dnsroutesgroups--dns-routing-groups)
- [`add-awg` / `update-awg` — WireGuard commands](#add-awg--update-awg--wireguard-commands)
- [`logs` — Logging](#logs--logging)
- [`cache` — Caching](#cache--caching)

---

## `keenetic` — Router connection

Required by every command.

| Field | Type | Required | Default | Description |
|---|---|---|---|---|
| `url` | string | ✅ | — | Router URL. Accepts IP address or KeenDNS hostname. Supports `http://` and `https://`. Example: `http://192.168.1.1` |
| `login` | string | ✅ | — | Router admin username. Overridden by `GOKEENAPI_KEENETIC_LOGIN` env var. |
| `password` | string | ✅ | — | Router admin password. Overridden by `GOKEENAPI_KEENETIC_PASSWORD` env var. |
| `tls_skip_verify` | bool | ❌ | `false` | Disable TLS certificate verification for the router connection only. External URL lists still require valid certificates. Enable when the router uses a self-signed certificate. |
| `timeout` | duration | ❌ | `30s` | HTTP request timeout for router API calls. Increase for routers with large IP route tables where requests (e.g. fetching static routes) exceed the default. Accepts Go duration strings: `30s`, `1m`, `2m`. |

---

## `dataDir` — Data directory

| Field | Type | Required | Default | Description |
|---|---|---|---|---|
| `dataDir` | string | ❌ | system default | Custom directory for application data files. Automatically set to `/etc/gokeenapi` when `GOKEENAPI_INSIDE_DOCKER` env var is present. |

---

## `routes` — Static routes

Used by: `add-routes`, `delete-routes`.

A list of per-interface routing configurations.

| Field | Type | Required | Description |
|---|---|---|---|
| `interfaceId` | string | ✅ | Target interface ID (e.g. `Wireguard0`). Run `show-interfaces` to list available IDs. |
| `bat-file` | list of strings | ❌ | Paths to local `.bat` files with `route add` commands. A `.yaml`/`.yml` path is expanded to the `bat-file` list it contains. Relative paths are resolved from the config file's directory. |
| `bat-url` | list of strings | ❌ | Remote URLs serving `.bat` files. A `.yaml`/`.yml` path is expanded to the `bat-url` list it contains. |

At least one of `bat-file` or `bat-url` should be provided per entry.

---

## `dns.records` — Static DNS records

Used by: `add-dns-records`, `delete-dns-records`.

A list of static DNS host entries to create in the router's local resolver. Each entry maps one domain name to one or more IPv4 addresses.

| Field | Type | Required | Description |
|---|---|---|---|
| `domain` | string | ✅ | Domain name to resolve (e.g. `myserver.local`). |
| `ip` | list of strings | ✅ | One or more IPv4 addresses the domain should resolve to. |

Example:

```yaml
dns:
  records:
    - domain: myserver.local
      ip:
        - 192.168.1.100
        - 192.168.1.101
    - domain: db.local
      ip:
        - 10.0.0.5
```

---

## `dns.routes.groups` — DNS-routing groups

Used by: `add-dns-routing`, `delete-dns-routing`.

A list of domain groups for policy-based routing. Each group creates an object-group and a dns-proxy route on the router. Requires Keenetic firmware ≥ 5.0.1.

Each entry is one of:

- a **group object**
- a **string path** to a `.yaml` file that contains a `groups:` list (shared groups across router configs)
- an **import object** with `file:` plus optional `interfaceId` override

**Group object fields:**

| Field | Type | Required | Description |
|---|---|---|---|
| `name` | string | ✅ | Unique name for the object-group on the router; whitespace and router command separators are rejected. |
| `interfaceId` | string | ✅ | Target interface for routing matched domain traffic (e.g. `Wireguard0`). Run `show-interfaces` to list available IDs. |
| `domain-file` | list of strings | ❌ | Paths to local `.txt` files with one domain, IPv4 address, or IPv4 subnet per line (lines starting with `#` are comments). A `.yaml`/`.yml` path is expanded to the `domain-file` list it contains. |
| `domain-url` | list of strings | ❌ | Remote URLs serving lists in the same format. A `.yaml`/`.yml` path is expanded to the `domain-url` list it contains. |
| `file` | string | ❌ | Path to a YAML file with a `groups:` list. When set, this entry is an import, not a group. Combined with `interfaceId`, every imported group uses that interface. |

At least one of `domain-file` or `domain-url` is required per real group (not per import).

`add-dns-routing` sorts and deduplicates all entries in a group, then places at most 300 in each router object-group. For example, 397 domains in `facebook` create `facebook` (300) and `facebook-2` (97), both routed through the configured interface. If the source changes, the command reconciles both groups; when it shrinks to 300 or fewer, it removes the obsolete `facebook-2` route and object-group. An empty source leaves existing groups unchanged. Names such as `facebook-2` are reserved for automatic chunks of `facebook`. Existing suffix groups are checked for contiguous names, plausible domain partitioning, and matching routes before updates or cleanup. An empty suffix group left by an interrupted run can be resumed. Changing `interfaceId` migrates both routes.

Domain entries are normalized to lowercase ASCII with IDNA; a trailing dot is removed. IPv4 addresses and subnets are supported; subnets are normalized to the network address. `full:` and `domain:` rules are accepted; `regexp:`, `keyword:`, and `include:` rules are skipped. A nonempty source with no usable entries is an error. Relative local paths in `domain-file` and `domain-url` inside imported groups files are resolved from the imported file's directory. A duplicate dns-proxy route for a group stops reconciliation until the ambiguous router state is resolved.

Example:

```yaml
dns:
  routes:
    groups:
      - name: streaming
        domain-file:
          - domains/netflix.txt
          - domains/youtube.txt
        domain-url:
          - https://example.com/spotify-domains.txt
        interfaceId: Wireguard0

      - name: work-vpn
        domain-file:
          - domains/internal.txt
        interfaceId: GigabitEthernet0/Vlan4

      # Import shared groups from a file (as-is)
      - common/shared_groups.yaml

      # Import the same file but force every group onto Wireguard1
      - file: common/shared_groups.yaml
        interfaceId: Wireguard1
```

---

## `add-awg` / `update-awg` — WireGuard commands

These commands do not read any command-specific section from the config file. They require only the `keenetic` connection block. The WireGuard configuration is supplied via the `--conf-file` CLI flag, which points to a standard WireGuard `.conf` file:

```ini
[Interface]
PrivateKey = <private-key>
Address = 10.0.0.2/32

[Peer]
PublicKey = <public-key>
Endpoint = vpn.example.com:51820
AllowedIPs = 0.0.0.0/0
```

| CLI flag | Required | Description |
|---|---|---|
| `--conf-file` | ✅ | Path to a WireGuard `.conf` file. |
| `--name` | ❌ (`add-awg` only) | Name for the new interface. Auto-generated if omitted. |
| `--interface-id` | ✅ (`update-awg` only) | ID of the existing interface to update. |
| `--ignore` | ❌ (`update-awg` only) | Comma-separated conf fields to leave unchanged, case-insensitive. Example: `MTU,Address,DNS`. Those keys are removed before import. |
| `--dry-run` | ❌ (`update-awg` only) | Print a unified diff of the visible interface fields and do not import. Ignored fields and the private key are not in the diff. Applying still sends the remaining file. |

---

## `logs` — Logging

| Field | Type | Required | Default | Description |
|---|---|---|---|---|
| `debug` | bool | ❌ | `false` | Enable debug-level logging. Also controllable with the `--debug` global flag. |

---

## `cache` — Caching

| Field | Type | Required | Default | Description |
|---|---|---|---|---|
| `urlTtl` | duration | ❌ | `1m` | How long to cache content downloaded from `bat-url` and `domain-url`. Accepts Go duration strings: `30s`, `5m`, `1h`. |

---

## See also

- [config_example.yaml](../config_example.yaml) — annotated router config
- [SCHEDULER.md](../SCHEDULER.md) — `scheduler.yaml` (separate file; not part of router `config.yaml`)
- [README.md](../README.md) — environment variables and command tutorials
