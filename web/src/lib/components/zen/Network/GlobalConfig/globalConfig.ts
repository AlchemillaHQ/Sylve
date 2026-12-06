/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { getNetworkGlobalConfig } from '$lib/api/network/global-config';
import { getInterfaces } from '$lib/api/network/iface';
import { getSwitches } from '$lib/api/network/switch';
import { canReadHost } from '$lib/stores/permissions.svelte';
import type { APIResponse } from '$lib/types/common';
import type { HostAliasSchema, NetworkGlobalConfig } from '$lib/types/network/global-config';
import { IfaceSchema, type Iface } from '$lib/types/network/iface';
import { SwitchListSchema, type SwitchList } from '$lib/types/network/switch';
import { SEVEN_DAYS } from '$lib/utils';
import { asResult, cachedFetch, getAPIErrorText } from '$lib/utils/http';
import { isValidIPv4, isValidIPv6 } from '$lib/utils/string';
import type { z } from 'zod/v4';
import { errorCode } from '../../Shares/shared';

type HostAlias = z.infer<typeof HostAliasSchema>;

export type GlobalConfigData = {
	hostname: string;
	config: NetworkGlobalConfig | APIResponse;
	interfaces: Iface[] | APIResponse | null;
	switches: SwitchList | APIResponse | null;
};

export async function loadGlobalConfig(
	node: string
): Promise<GlobalConfigData & { zen: true; denied: boolean }> {
	if (!(await canReadHost(node))) {
		return {
			zen: true,
			denied: true,
			hostname: node,
			config: { status: 'error', message: 'denied', error: 'permission_denied' },
			interfaces: null,
			switches: null
		};
	}
	const options = { hostname: node };
	const [config, interfaces, switches] = await Promise.all([
		asResult(getNetworkGlobalConfig(options)),
		cachedFetch(
			'network-interfaces',
			() => getInterfaces(options),
			SEVEN_DAYS,
			false,
			node,
			IfaceSchema.array()
		),
		cachedFetch(
			'network-switches',
			() => getSwitches(node),
			SEVEN_DAYS,
			false,
			node,
			SwitchListSchema
		)
	]);
	return { zen: true, denied: false, hostname: node, config, interfaces, switches };
}

type HostDraft = { key: number; address: string; hostname: string; aliases: string[] };

export type Draft = {
	manualDNS: boolean;
	dnsServers: string[];
	searchOverride: boolean;
	searchDomains: string[];
	hosts: HostDraft[];
};

let nextKey = 0;

export function hostDraft(alias?: HostAlias): HostDraft {
	return {
		key: nextKey++,
		address: alias?.address ?? '',
		hostname: alias?.hostname ?? '',
		aliases: [...(alias?.aliases ?? [])]
	};
}

export function draftOf(config: NetworkGlobalConfig): Draft {
	return {
		manualDNS: config.dnsMode === 'manual',
		dnsServers: [...config.dnsServers],
		searchOverride: config.searchDomainsOverride,
		searchDomains: [...config.searchDomains],
		hosts: config.hostAliases.map((alias) => hostDraft(alias))
	};
}

function filledHosts(draft: Draft): HostDraft[] {
	return draft.hosts.filter(
		(host) => host.address.trim() || host.hostname.trim() || host.aliases.length
	);
}

export function requestOf(draft: Draft, revision: number) {
	return {
		expectedRevision: revision,
		dnsMode: draft.manualDNS ? ('manual' as const) : ('os' as const),
		dnsServers: draft.manualDNS ? draft.dnsServers : [],
		searchDomainsOverride: draft.searchOverride,
		searchDomains: draft.searchOverride ? draft.searchDomains : [],
		hostAliases: filledHosts(draft).map((host) => ({
			address: host.address.trim(),
			hostname: host.hostname.trim().toLowerCase(),
			aliases: host.aliases.map((name) => name.toLowerCase())
		}))
	};
}

const DOMAIN = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)*$/i;

function ipFamily(value: string): 'v4' | 'v6' | '' {
	if (isValidIPv4(value)) return 'v4';
	if (isValidIPv6(value)) return 'v6';
	return '';
}

function unusableAddress(address: string): boolean {
	const lower = address.toLowerCase();
	return (
		address === '0.0.0.0' ||
		address === '255.255.255.255' ||
		/^(22[4-9]|23\d)\./.test(address) ||
		/^[0:]+$/.test(lower) ||
		lower.startsWith('ff')
	);
}

export function dnsServerIssue(value: string): string {
	const [address, zone, ...rest] = value.split('%');
	const family = ipFamily(address);
	if (!family || rest.length || unusableAddress(address)) return 'Use an IPv4 or IPv6 address';
	const linkLocal = /^fe[89ab]/i.test(address);
	if (zone !== undefined && (!linkLocal || !/^[a-zA-Z0-9_.-]{1,32}$/.test(zone))) {
		return 'Only link-local addresses take %interface';
	}
	if (linkLocal && zone === undefined) return 'Add the interface, like %bridge0';
	return '';
}

export function nameIssue(value: string): string {
	const name = value.trim().replace(/\.$/, '');
	if (!name) return 'Required';
	if (ipFamily(name)) return 'Use a name, not an address';
	if (name.length > 253 || !DOMAIN.test(name)) return 'Use letters, digits, hyphens and dots';
	return '';
}

function addressIssue(value: string): string {
	const address = value.trim();
	if (!address) return 'Required';
	if (address.includes('%')) return 'Leave out the %interface';
	if (!ipFamily(address) || unusableAddress(address)) return 'Use an IPv4 or IPv6 address';
	return '';
}

export type HostField = 'address' | 'hostname' | 'aliases';
type HostProblems = Partial<Record<HostField, string>>;

type Problems = {
	dnsServers: string;
	searchDomains: string;
	hosts: HostProblems[];
};

export function problemsOf(draft: Draft, otherHosts: HostAlias[]): Problems {
	const searchLength = draft.searchDomains.join(' ').length;
	const lowered = draft.searchDomains.map((domain) => domain.toLowerCase().replace(/\.$/, ''));
	const owners = new Map<string, string>();
	for (const entry of otherHosts) {
		for (const name of [entry.hostname, ...entry.aliases]) {
			owners.set(`${ipFamily(entry.address)}/${name.toLowerCase()}`, entry.address);
		}
	}
	const seen = new Set<string>();
	const hosts = draft.hosts.map((host): HostProblems => {
		if (!host.address.trim() && !host.hostname.trim() && !host.aliases.length) return {};
		const problems: HostProblems = { address: addressIssue(host.address) };
		const family = ipFamily(host.address.trim());
		const names = [host.hostname, ...host.aliases].map((name) => name.trim().toLowerCase());
		names.forEach((name, position) => {
			const field: HostField = position === 0 ? 'hostname' : 'aliases';
			if (problems[field]) return;
			const issue = position === 0 ? nameIssue(name) : name ? nameIssue(name) : '';
			if (issue) {
				problems[field] = position === 0 ? issue : `${name}: ${issue}`;
				return;
			}
			const key = `${family}/${name}`;
			const existing = owners.get(key);
			if (family && existing && existing !== host.address.trim()) {
				problems[field] = `${name} is already in /etc/hosts for ${existing}`;
			} else if (family && seen.has(key)) {
				problems[field] = `${name} is used twice`;
			}
			seen.add(key);
		});
		if (!problems.aliases && host.aliases.length > 16) problems.aliases = 'Use at most 16';
		return problems;
	});
	return {
		dnsServers: !draft.manualDNS
			? ''
			: !draft.dnsServers.length
				? 'Required'
				: draft.dnsServers.length > 3
					? 'Use at most three'
					: draft.dnsServers.map(dnsServerIssue).find(Boolean)
						? 'One isn’t a DNS server address'
						: '',
		searchDomains: !draft.searchOverride
			? ''
			: draft.searchDomains.length > 6
				? 'Use at most six'
				: draft.searchDomains.map(nameIssue).find(Boolean)
					? 'One isn’t a domain'
					: new Set(lowered).size !== lowered.length
						? 'One is listed twice'
						: searchLength > 255
							? 'Use at most 255 characters in total'
							: '',
		hosts
	};
}

export function hasProblems(problems: Problems): boolean {
	return Boolean(
		problems.dnsServers ||
		problems.searchDomains ||
		problems.hosts.some((host) => Object.values(host).some(Boolean))
	);
}

export type ServerProblem =
	| { field: 'dnsServers' | 'searchDomains'; message: string }
	| { field: 'host'; row: number; part: HostField; message: string };

const ENTRY_MESSAGES: Record<string, string> = {
	invalid_global_dns_server: 'isn’t a DNS server address',
	duplicate_global_dns_server: 'is listed twice',
	invalid_global_search_domain: 'isn’t a domain',
	duplicate_global_search_domain: 'is listed twice',
	invalid_global_host_address: 'isn’t a usable address',
	invalid_global_host_name: 'isn’t a valid name',
	duplicate_global_host_name: 'is used twice',
	too_many_global_host_names: 'Use at most 16',
	global_host_alias_conflicts_with_unmanaged_entry: 'is already in /etc/hosts'
};

export function serverProblem(response: APIResponse, draft: Draft): ServerProblem | null {
	const code = errorCode(response);
	const data = response.data as { field?: string; index?: number; value?: string } | undefined;
	const message = ENTRY_MESSAGES[code];
	if (!message || !data?.field) return null;
	const text = data.value ? `${data.value} ${message}` : message;
	if (data.field === 'dnsServers' || data.field === 'searchDomains') {
		return { field: data.field, message: text };
	}
	const host = filledHosts(draft)[data.index ?? -1];
	if (!host) return null;
	const part = data.field.replace('hostAliases.', '') as HostField;
	return { field: 'host', row: draft.hosts.indexOf(host), part, message: text };
}

const MESSAGES: Record<string, string> = {
	global_config_revision_conflict:
		'Someone else changed these settings. Reset to see their changes, then make yours again.',
	global_resolver_not_resolvconf_managed:
		'resolv.conf on this node isn’t written by resolvconf, so Sylve can’t manage DNS.',
	global_dns_apply_failed: 'resolvconf couldn’t apply the DNS settings. Nothing was changed.',
	global_dns_apply_verification_failed:
		'The resolver didn’t take the new DNS servers. Nothing was changed.',
	global_search_domain_apply_verification_failed:
		'The resolver didn’t take the new search domains. Nothing was changed.',
	global_config_write_failed: 'A configuration file couldn’t be written. Nothing was changed.',
	global_config_file_not_regular:
		'/etc/hosts or a resolver file isn’t a regular file, so Sylve won’t change it.',
	global_config_managed_block_invalid:
		'The Sylve section in /etc/hosts or resolvconf.conf is damaged. Fix it by hand first.'
};

export function requestError(response: APIResponse, fallback: string): string {
	return MESSAGES[errorCode(response)] ?? getAPIErrorText(response, fallback);
}

export const WARNINGS: Record<string, string> = {
	global_resolver_unreadable: 'The DNS servers in use couldn’t be read.',
	global_hosts_unreadable: '/etc/hosts couldn’t be read.',
	global_ipv4_gateway_unreadable: 'The IPv4 default gateway couldn’t be read.',
	global_ipv6_gateway_unreadable: 'The IPv6 default gateway couldn’t be read.'
};
