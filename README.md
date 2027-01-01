# Sylve

[![Discord](https://img.shields.io/discord/1075365732143071232?label=Discord&logo=discord&color=5865F2)](https://chat.sylve.io)
[![CI](https://github.com/AlchemillaHQ/Sylve/actions/workflows/ci.yaml/badge.svg)](https://github.com/AlchemillaHQ/Sylve/actions/workflows/ci.yaml)
[![Documentation](https://img.shields.io/badge/Documentation-sylve.io-blue)](https://sylve.io/docs)
[![Release](https://img.shields.io/github/v/release/AlchemillaHQ/Sylve?label=release)](https://github.com/AlchemillaHQ/Sylve/releases)
[![License](https://img.shields.io/badge/license-BSD--2--Clause-green)](LICENSE)

https://github.com/user-attachments/assets/61ed410e-58f6-405f-80da-c4a6bcb469b8

Sylve is an open-source web interface for running FreeBSD servers. It manages **Bhyve virtual machines**, **jails**, **Podman containers**, **ZFS storage**, networking and firewalling, and brings several hosts together in a **cluster** with backups, replication and failover. Each part of the system stays FreeBSD-native: Sylve drives the tools FreeBSD already has, so you don't have to configure each one by hand.

The backend is written in **Go** and the frontend in **SvelteKit**.

**[Documentation](https://sylve.io/docs)** · **[Getting Started](https://sylve.io/getting-started/)** · **[Release notes for v0.3.2](docs/changelogs/v0.3.2.md)** · **[Discord](https://chat.sylve.io)**

## Two interfaces

Sylve has two interfaces over the same features, and you can switch between them at any time from the user menu.

| Commander | Zen |
| --- | --- |
| ![Commander: a resource tree of the data center, nodes and guests on the left, and the node Summary with usage meters and charts](docs/app-docs/src/content/docs/getting-started-assets/interface-modes.webp) | ![Zen: a sidebar of sections and the node Summary as a dashboard of CPU, memory, network, storage and workload panels](docs/app-docs/src/content/docs/getting-started-assets/interface-modes-zen.webp) |
| A resource tree, context menus and a task log, familiar if you have used Proxmox VE. | A sidebar of sections and dashboard pages, familiar if you have used TrueNAS. |

## Features

| Area | Highlights |
| --- | --- |
| **Virtual machines** | Bhyve through libvirt, UEFI boot with experimental legacy BIOS support (CSMWrap), virtual TPMs, PCI passthrough, cloud-init templates, VNC and serial consoles, snapshots, and migration between nodes |
| **Jails** | FreeBSD and Linux jails, templates, package management, resource limits, snapshots, and migration |
| **Containers** | Podman containers and stacks, an app catalog, private registries, and image update checks |
| **Storage** | ZFS pools and datasets, disks and S.M.A.R.T., a file explorer, Samba, NFS, and iSCSI |
| **Networking** | Switches with VLAN filtering, DHCP and DNS, routes, the PF firewall and NAT, WireGuard, and mDNS |
| **Clustering** | Clusters over mutual TLS, scheduled ZFS backups to SSH targets, and replication with automatic failover and fencing |
| **Access** | Role-based permissions, OpenID Connect and PAM sign-in, passkeys, two-factor authentication, Active Directory and Kerberos, and an audit log |
| **Operations** | Dashboards and metrics, notifications, certificates with Let's Encrypt, Dynamic DNS, a web terminal, and the `sylve` CLI |

## Installation

### New host: the ISO installer (recommended)

[Download the FreeBSD + Sylve 15-STABLE installer](https://github.com/AlchemillaHQ/Sylve/releases/download/tip/FreeBSD%2BSylve-15-STABLE-Installer-amd64.iso) and boot it. It installs FreeBSD, Sylve and the recommended packages, sets up ZFS or UFS storage with optional GELI encryption, and creates the first network switch. It runs on amd64 with BIOS or UEFI, and supports [unattended installs](installer/docs/autoinstall.md).

When the host reboots, open `https://<host>:8181` and sign in with the administrator account you set in the installer.

### Existing FreeBSD host

Install the package, enable the service, and start it:

```sh
pkg install sylve
service sylve enable
service sylve start
```

Or build the port instead: `cd /usr/ports/sysutils/sylve && make install clean`.

The package installs Sylve itself, without optional dependencies. Install the packages for the features you use, or all of them:

```sh
pkg install libvirt bhyve-firmware swtpm qemu-tools samba423 dnsmasq podman cni-dnsname
```

| Packages | Needed for |
| --- | --- |
| `libvirt`, `bhyve-firmware`, `swtpm`, `qemu-tools` | Virtual machines |
| `samba4XX` | SMB shares |
| `dnsmasq` | Managed DHCP and DNS |
| `podman`, `cni-dnsname` | Containers |

Open `https://<host>:8181` and sign in as `admin` with password `admin`. Change the password before exposing the host to an untrusted network.

For configuration, first workloads and the other installation methods, see [Getting Started](https://sylve.io/getting-started/).

## Building from source

On FreeBSD, with Git, Go, Node.js and npm installed (`pkg install git-lite go node npm`):

```sh
git clone https://github.com/AlchemillaHQ/Sylve.git
cd Sylve
make
```

The `sylve` binary is written to `bin/`. On amd64, the first build downloads the CSMWrap boot helper; see the [CSMWrap instructions](third-party/csmwrap/README.md) to build it from source instead. To build the ISO, see the [installer README](installer/README.md).

## Contributing

Contributions are welcome. Read the [contributor guide](https://sylve.io/guides/contributing/code-contributions/) and the [LLM policy](docs/LLM_POLICY.md) before opening a pull request, and join us on [Discord](https://chat.sylve.io) for questions.

## Sponsors

Sylve is sponsored by:

<p align="center">
  <a href="https://freebsdfoundation.org"><picture><source media="(prefers-color-scheme: dark)" srcset="./docs/sponsors/FreeBSD-White.png"><img src="./docs/sponsors/FreeBSD-Red.png" alt="FreeBSD Foundation" width="200"/></picture></a>
  &emsp;&emsp;&emsp;
  <a href="https://alchemilla.io"><picture><source media="(prefers-color-scheme: dark)" srcset="./docs/sponsors/Alchemilla-White.png"><img src="./docs/sponsors/Alchemilla-Dark.png" alt="Alchemilla" width="150"/></picture></a>
  &emsp;&emsp;&emsp;
  <a href="https://iptechnics.com"><picture><source media="(prefers-color-scheme: dark)" srcset="./docs/sponsors/IP-Technics-White.png"><img src="./docs/sponsors/IP-Technics-Dark.png" alt="IPTechnics" width="150"/></picture></a>
</p>

You can also support the project through [GitHub Sponsors](https://github.com/sponsors/AlchemillaHQ).

## License

Sylve is licensed under the [BSD 2-Clause License](LICENSE).
