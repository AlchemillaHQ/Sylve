// @ts-check
import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';
import sitemap from '@astrojs/sitemap';
import tailwindcss from '@tailwindcss/vite';
import svelte from '@astrojs/svelte';
import starlightOpenAPI, { openAPISidebarGroups } from 'starlight-openapi';
import starlightLlmsTxt from 'starlight-llms-txt';
import starlightPageActions from 'starlight-page-actions';
import promql from './src/syntaxes/promql.tmLanguage.json' with { type: 'json' };

const site = 'https://sylve.io';

// Site search uses Starlight's default Pagefind setup. `pagefind` is pinned to
// 1.5.0 in package.json because the 1.5.1+ indexer binary aborts on hosts with
// memory pages larger than 4 KiB. See the Search section in README.md.

// https://astro.build/config
export default defineConfig({
    output: 'static',
    site,
    redirects: {
        '/guides/deployments/simple-virtual-machine': '/guides/one-shot-guides/simple-virtual-machine',
        '/guides/deployments/technitium-dns-jail': '/guides/one-shot-guides/technitium-dns-jail',
        '/guides/deployments/jellyfin-jail': '/guides/one-shot-guides/jellyfin-jail',
        '/guides/deployments/rocky-linux-jail': '/guides/one-shot-guides/rocky-linux-jail',
        '/guides/one-shot-guides/zed-remote-dev': '/guides/advanced-topics/zed-remote-dev',
        '/guides/node/cli-console/jails/networking-shell': '/guides/node/cli-console/jails/networking',
        '/guides/node/settings/authentication/users/local': '/guides/node/authentication/users/pam',
        '/guides/node/authentication/users/local': '/guides/node/authentication/users/pam',
        '/guides/node/settings/authentication/users/pam': '/guides/node/authentication/users/pam',
        '/guides/node/settings/authentication/groups': '/guides/node/authentication/groups',
        '/guides/node/settings/system/notifications/transports': '/guides/node/system/notifications/transports',
        '/guides/node/settings/system/notifications/rules': '/guides/node/system/notifications/rules',
        '/guides/node/settings/system/services': '/guides/node/system/services',
        '/guides/node/settings/system/updates': '/guides/node/system/updates/packages',
        '/guides/node/system/updates': '/guides/node/system/updates/packages',
        '/guides/node/jails/updates': '/guides/node/jails/packages',
        '/guides/node/settings/system/tunables': '/guides/node/system/tunables',
        '/guides/node/settings/pci-passthrough': '/guides/node/system/pci-passthrough',
    },
    integrations: [
        sitemap(),
        starlight({
            title: 'Sylve',
            defaultLocale: 'root',
            locales: {
                root: {
                    label: 'English',
                    lang: 'en',
                },
            },
            favicon: '/favicon.svg',
            // Separate sidebars for the guides and the API reference.
            routeMiddleware: './src/starlightRouteData.ts',
            logo: {
                light: './src/assets/logo-black.svg',
                dark: './src/assets/logo-white.svg',
            },
            social: [
                {
                    icon: 'github',
                    label: 'GitHub',
                    href: 'https://github.com/AlchemillaHQ/Sylve',
                },
            ],
            components: {
                Head: './src/components/starlight/Head.astro',
                PageTitle: './src/components/starlight/PageTitle.astro',
                SiteTitle: './src/components/starlight/SiteTitle.astro',
            },
            plugins: [
                starlightOpenAPI([
                    {
                        base: 'api-reference',
                        schema: '../swagger/swagger.json',
                        sidebar: {
                            label: 'API Reference',
                            collapsed: true,
                            operations: {
                                badges: true,
                                labels: 'summary',
                            },
                            tags: {
                                sort: 'alphabetical',
                            },
                        },
                    },
                ]),
                // Keep `baseUrl` unset so this plugin provides the page UI while
                // `starlight-llms-txt` remains the sole owner of `/llms.txt`.
                starlightPageActions(),
                starlightLlmsTxt({
                    description:
                        'Official documentation for Sylve, an open-source management platform for FreeBSD virtual machines, jails, storage, networking, and system services.',
                    details:
                        'Hand-written documentation pages are also available as clean Markdown by replacing the trailing slash with `.md` (for example, `https://sylve.io/docs.md`).',
                    customSets: [
                        {
                            label: 'Node administration',
                            description: 'Guides for managing a Sylve node and its workloads.',
                            paths: ['guides/node/**'],
                        },
                        {
                            label: 'Data center administration',
                            description: 'Guides for clustering, backups, replication, and shared resources.',
                            paths: ['guides/data-center/**'],
                        },
                        {
                            label: 'One-shot guides',
                            description: 'End-to-end deployment and migration walkthroughs.',
                            paths: ['guides/one-shot-guides/**'],
                        },
                    ],
                    exclude: [
                        'guides/node/**',
                        'guides/data-center/**',
                        'guides/one-shot-guides/**',
                    ],
                    // Required because a pair of guides embed a Svelte network diagram.
                    rawContent: true,
                    optionalLinks: [
                        {
                            label: 'OpenAPI specification (JSON)',
                            url: `${site}/openapi.json`,
                            description: 'Machine-readable API definition in JSON format.',
                        },
                        {
                            label: 'OpenAPI specification (YAML)',
                            url: 'https://raw.githubusercontent.com/AlchemillaHQ/Sylve/refs/heads/master/docs/swagger/swagger.yaml',
                            description: 'Machine-readable API definition in YAML format.',
                        },
                    ],
                }),
            ],
            sidebar: [
                {
                    label: 'Start Here',
                    collapsed: false,
                    items: [
                        'docs',
                        'getting-started',
                        'upgrading',
                    ],
                },
                {
                    label: 'Contributing',
                    collapsed: false,
                    items: [
                        'guides/contributing/code-contributions',
                        'guides/contributing/docs-contributions',
                        'guides/contributing/translations',
                    ],
                },
                {
                    label: 'Guides',
                    collapsed: false,
                    items: [
                        'guides',
                        {
                            label: 'Node',
                            collapsed: false,
                            items: [
                                'guides/node',
                                'guides/node/notes',
                                'guides/node/terminal',
                                'guides/node/first-boot-bootstrap',
                                'guides/node/metrics',
                                {
                                    label: 'Network',
                                    collapsed: true,
                                    items: [
                                        'guides/node/network/objects',
                                        'guides/node/network/interfaces',
                                        {
                                            label: 'Switches',
                                            collapsed: true,
                                            items: [
                                                {
                                                    label: 'Manual',
                                                    slug: 'guides/node/network/switches/manual',
                                                },
                                                {
                                                    label: 'Standard',
                                                    slug: 'guides/node/network/switches/standard',
                                                },
                                            ],
                                        },
                                        'guides/node/network/routes',
                                        {
                                            label: 'Firewall',
                                            collapsed: true,
                                            items: [
                                                'guides/node/network/firewall/traffic',
                                                'guides/node/network/firewall/nat',
                                                'guides/node/network/firewall/advanced',
                                                'guides/node/network/firewall/logs',
                                            ],
                                        },
                                        {
                                            label: 'DHCP & DNS',
                                            collapsed: true,
                                            items: [
                                                'guides/node/network/dhcp-dns/ranges',
                                                'guides/node/network/dhcp-dns/leases',
                                                {
                                                    label: 'Config',
                                                    slug: 'guides/node/network/dhcp-dns/config',
                                                },
                                            ],
                                        },
                                        {
                                            label: 'VPN',
                                            collapsed: true,
                                            items: [
                                                {
                                                    label: 'WireGuard',
                                                    collapsed: true,
                                                    items: [
                                                        'guides/node/network/wireguard/server',
                                                        'guides/node/network/wireguard/clients',
                                                    ],
                                                },
                                            ],
                                        },
                                        {
                                            label: 'mDNS',
                                            collapsed: true,
                                            items: [
                                                'guides/node/network/mdns/records',
                                                'guides/node/network/mdns/settings',
                                            ],
                                        },
                                        'guides/node/network/global-config',
                                    ],
                                },
                                {
                                    label: 'Storage',
                                    collapsed: true,
                                    items: [
                                        'guides/node/storage/disks',
                                        {
                                            label: 'ZFS',
                                            collapsed: true,
                                            items: [
                                                'guides/node/storage/zfs/dashboard',
                                                'guides/node/storage/zfs/pools',
                                                {
                                                    label: 'Datasets',
                                                    collapsed: true,
                                                    items: [
                                                        {
                                                            label: 'File Systems',
                                                            slug: 'guides/node/storage/zfs/datasets/filesystems',
                                                        },
                                                        'guides/node/storage/zfs/datasets/volumes',
                                                        'guides/node/storage/zfs/datasets/snapshots',
                                                    ],
                                                },
                                            ],
                                        },
                                        {
                                            label: 'Explorer',
                                            slug: 'guides/node/storage/file-explorer',
                                        },
                                    ],
                                },
                                {
                                    label: 'Shares',
                                    collapsed: true,
                                    items: [
                                        {
                                            label: 'Samba',
                                            collapsed: true,
                                            items: [
                                                'guides/node/storage/samba/shares',
                                                'guides/node/storage/samba/audit-logs',
                                                'guides/node/storage/samba/settings',
                                            ],
                                        },
                                        {
                                            label: 'NFS',
                                            collapsed: true,
                                            items: [
                                                'guides/node/storage/nfs/shares',
                                                'guides/node/storage/nfs/settings',
                                            ],
                                        },
                                        {
                                            label: 'iSCSI',
                                            collapsed: true,
                                            items: [
                                                'guides/node/storage/iscsi/targets',
                                                'guides/node/storage/iscsi/initiators',
                                                'guides/node/storage/iscsi/settings',
                                            ],
                                        },
                                    ],
                                },
                                {
                                    label: 'Utilities',
                                    collapsed: true,
                                    items: [
                                        {
                                            label: 'Cloud Init Templates',
                                            slug: 'guides/node/utilities/cloud-init-templates',
                                        },
                                        'guides/node/utilities/downloader',
                                    ],
                                },
                                {
                                    label: 'Services',
                                    collapsed: true,
                                    items: [
                                        'guides/node/services/certificates',
                                        'guides/node/services/dynamic-dns',
                                        {
                                            label: 'Guard',
                                            collapsed: true,
                                            items: [
                                                'guides/node/services/guard/bans',
                                                'guides/node/services/guard/settings',
                                            ],
                                        },
                                    ],
                                },
                                {
                                    label: 'Directory Services',
                                    collapsed: true,
                                    items: [
                                        'guides/node/directory-services/active-directory',
                                        {
                                            label: 'Kerberos',
                                            collapsed: true,
                                            items: [
                                                'guides/node/directory-services/kerberos/realms',
                                                'guides/node/directory-services/kerberos/keytabs',
                                                'guides/node/directory-services/kerberos/settings',
                                            ],
                                        },
                                    ],
                                },
                                {
                                    label: 'Authentication',
                                    collapsed: true,
                                    items: [
                                        {
                                            label: 'Users',
                                            slug: 'guides/node/authentication/users/pam',
                                        },
                                        {
                                            label: 'Unix Groups',
                                            slug: 'guides/node/authentication/groups',
                                        },
                                    ],
                                },
                                {
                                    label: 'System',
                                    collapsed: true,
                                    items: [
                                        {
                                            label: 'Notifications',
                                            collapsed: true,
                                            items: [
                                                {
                                                    label: 'Transports',
                                                    slug: 'guides/node/system/notifications/transports',
                                                },
                                                {
                                                    label: 'Rules',
                                                    slug: 'guides/node/system/notifications/rules',
                                                },
                                            ],
                                        },
                                        {
                                            label: 'Updates',
                                            collapsed: true,
                                            items: [
                                                {
                                                    label: 'Packages',
                                                    slug: 'guides/node/system/updates/packages',
                                                },
                                                {
                                                    label: 'Sylve',
                                                    slug: 'guides/node/system/updates/sylve',
                                                },
                                                {
                                                    label: 'Audit',
                                                    slug: 'guides/node/system/updates/audit',
                                                },
                                                {
                                                    label: 'History',
                                                    slug: 'guides/node/system/updates/history',
                                                },
                                            ],
                                        },
                                        'guides/node/system/services',
                                        'guides/node/system/tunables',
                                        'guides/node/system/pci-passthrough',
                                    ],
                                },
                                {
                                    label: 'Virtual Machines',
                                    collapsed: true,
                                    items: [
                                        'guides/node/virtual-machines/creation',
                                        'guides/node/virtual-machines/summary',
                                        'guides/node/virtual-machines/console',
                                        'guides/node/virtual-machines/storage',
                                        'guides/node/virtual-machines/hardware',
                                        'guides/node/virtual-machines/network',
                                        'guides/node/virtual-machines/snapshots',
                                        'guides/node/virtual-machines/backups',
                                        'guides/node/virtual-machines/options',
                                        'guides/node/virtual-machines/permissions',
                                        'guides/node/virtual-machines/templates',
                                        'guides/node/virtual-machines/migration',
                                    ],
                                },
                                {
                                    label: 'Jails',
                                    collapsed: true,
                                    items: [
                                        'guides/node/jails/creation',
                                        'guides/node/jails/summary',
                                        'guides/node/jails/console',
                                        'guides/node/jails/hardware',
                                        'guides/node/jails/network',
                                        'guides/node/jails/snapshots',
                                        'guides/node/jails/packages',
                                        'guides/node/jails/backups',
                                        'guides/node/jails/options',
                                        'guides/node/jails/permissions',
                                        'guides/node/jails/templates',
                                        'guides/node/jails/migration',
                                    ],
                                },
                                {
                                    label: 'Containers',
                                    collapsed: true,
                                    items: [
                                        'guides/node/containers/creation',
                                        'guides/node/containers/applications',
                                        'guides/node/containers/summary',
                                        'guides/node/containers/console',
                                        'guides/node/containers/hardware',
                                        'guides/node/containers/network',
                                        'guides/node/containers/storage',
                                        'guides/node/containers/options',
                                        'guides/node/containers/networks',
                                        'guides/node/containers/images',
                                        'guides/node/containers/registries',
                                    ],
                                },
                                {
                                    label: 'CLI & Console',
                                    collapsed: true,
                                    items: [
                                        'guides/node/cli-console/getting-started',
                                        'guides/node/cli-console/tasks',
                                        'guides/node/cli-console/data-center',
                                        {
                                            label: 'Networking',
                                            collapsed: true,
                                            items: [
                                                'guides/node/cli-console/networking/objects',
                                                'guides/node/cli-console/networking/switches',
                                            ],
                                        },
                                        {
                                            label: 'Jails',
                                            collapsed: true,
                                            items: [
                                                'guides/node/cli-console/jails/creation',
                                                'guides/node/cli-console/jails/lifecycle',
                                                'guides/node/cli-console/jails/networking',
                                                'guides/node/cli-console/jails/shell-commands',
                                            ],
                                        },
                                        {
                                            label: 'Virtual Machines',
                                            collapsed: true,
                                            items: [
                                                'guides/node/cli-console/virtual-machines/creation',
                                                'guides/node/cli-console/virtual-machines/lifecycle',
                                                'guides/node/cli-console/virtual-machines/storage',
                                                'guides/node/cli-console/virtual-machines/networking',
                                                {
                                                    label: 'Configuration',
                                                    collapsed: true,
                                                    items: [
                                                        'guides/node/cli-console/virtual-machines/configuration/hardware',
                                                        'guides/node/cli-console/virtual-machines/configuration/options',
                                                    ],
                                                },
                                                {
                                                    label: 'Access',
                                                    collapsed: true,
                                                    items: [
                                                        'guides/node/cli-console/virtual-machines/access/consoles',
                                                        'guides/node/cli-console/virtual-machines/access/guest-agent',
                                                    ],
                                                },
                                                'guides/node/cli-console/virtual-machines/snapshots',
                                                'guides/node/cli-console/virtual-machines/templates',
                                                'guides/node/cli-console/virtual-machines/deletion',
                                            ],
                                        },
                                    ],
                                },
                            ],
                        },
                        {
                            label: 'Data Center',
                            collapsed: false,
                            items: [
                                'guides/data-center/summary',
                                'guides/data-center/notes',
                                'guides/data-center/cluster',
                                {
                                    label: 'Backups',
                                    collapsed: true,
                                    items: [
                                        'guides/data-center/backups/targets',
                                        'guides/data-center/backups/jobs',
                                        'guides/data-center/backups/events',
                                    ],
                                },
                                {
                                    label: 'Permissions',
                                    collapsed: true,
                                    items: [
                                        'guides/data-center/permissions/users',
                                        'guides/data-center/permissions/groups',
                                        'guides/data-center/permissions/grants',
                                        'guides/data-center/permissions/roles',
                                        'guides/data-center/permissions/realms',
                                    ],
                                },
                                {
                                    label: 'Replication',
                                    collapsed: true,
                                    items: [
                                        'guides/data-center/replication',
                                        'guides/data-center/replication/policies',
                                        'guides/data-center/replication/events',
                                    ],
                                },
                            ],
                        },
                        {
                            label: 'One-Shot Guides',
                            collapsed: false,
                            items: [
                                'guides/one-shot-guides/simple-virtual-machine',
                                'guides/one-shot-guides/import-vmware-vm',
                                'guides/one-shot-guides/simple-jail',
                                'guides/one-shot-guides/simple-container',
                                'guides/one-shot-guides/technitium-dns-jail',
                                'guides/one-shot-guides/jellyfin-container',
                                'guides/one-shot-guides/jellyfin-jail',
                                'guides/one-shot-guides/immich-containers',
                                'guides/one-shot-guides/jenkins-jail',
                                'guides/one-shot-guides/jenkins-container',
                                'guides/one-shot-guides/rocky-linux-jail',
                                'guides/one-shot-guides/kde-desktop-jail',
                                'guides/one-shot-guides/simple-samba-share',
                            ],
                        },
                        {
                            label: 'Topics',
                            collapsed: true,
                            items: [
                                'guides/advanced-topics/jailing-sylve',
                                'guides/advanced-topics/zed-remote-dev',
                            ],
                        },
                    ],
                },
                ...openAPISidebarGroups,
            ],
            customCss: ['./src/styles/global.css', './src/assets/landing.css'],
            // Shiki has no PromQL grammar; the metrics guide's queries use this one.
            expressiveCode: {
                shiki: { langs: [promql] },
            },
        }),
        svelte(),
    ],
    vite: {
        plugins: [tailwindcss()],
    },
});
