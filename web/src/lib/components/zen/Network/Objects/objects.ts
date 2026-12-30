/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { APIResponse } from '$lib/types/common';
import type {
	NetworkObject,
	NetworkObjectKind,
	NetworkObjectUsage
} from '$lib/types/network/object';
import { getAPIErrorText } from '$lib/utils/http';
import {
	networkObjectFamily,
	networkObjectValueCode,
	objectLists
} from '$lib/utils/network/object';
import { networkObjectUsageTypes } from '$lib/utils/network/object-usage';
import { errorCode } from '../../Shares/shared';

export type ObjectsData = {
	hostname: string;
	objects: NetworkObject[] | APIResponse;
	fresh: boolean;
};

export type Field = 'name' | 'type' | 'values';

export type State = { label: string; tone: 'good' | 'muted' | 'warning'; detail: string };

type TypeChoice = {
	value: NetworkObjectKind;
	label: string;
	icon: string;
	description: string;
	placeholder: string;
	hint: string;
};

export const TYPE_CHOICES: TypeChoice[] = [
	{
		value: 'Host',
		label: 'Host',
		icon: 'icon-[mdi--ip-outline]',
		description: 'IP addresses',
		placeholder: '192.168.1.10',
		hint: 'IP addresses, either all IPv4 or all IPv6.'
	},
	{
		value: 'Network',
		label: 'Network',
		icon: 'icon-[lucide--network]',
		description: 'Subnets in CIDR form',
		placeholder: '192.168.1.0/24',
		hint: 'Networks in CIDR form, like 192.168.1.0/24, either all IPv4 or all IPv6.'
	},
	{
		value: 'Port',
		label: 'Port',
		icon: 'icon-[lucide--plug]',
		description: 'Ports and port ranges',
		placeholder: '443',
		hint: 'Ports from 1 to 65535. Write a range as start:end, like 8000:8100.'
	},
	{
		value: 'Mac',
		label: 'MAC',
		icon: 'icon-[lucide--ethernet-port]',
		description: 'Hardware addresses',
		placeholder: '02:00:00:aa:bb:cc',
		hint: 'MAC addresses for guests, switches and DHCP leases.'
	},
	{
		value: 'DUID',
		label: 'DUID',
		icon: 'icon-[lucide--id-card]',
		description: 'DHCPv6 client IDs',
		placeholder: '00:01:00:01:aa:bb',
		hint: 'DHCP unique identifiers written as hex bytes, used to reserve IPv6 addresses.'
	},
	{
		value: 'FQDN',
		label: 'FQDN',
		icon: 'icon-[lucide--globe]',
		description: 'Domain names',
		placeholder: 'example.com',
		hint: 'Domain names. Their addresses are looked up when you save and again every 5 minutes.'
	},
	{
		value: 'List',
		label: 'List',
		icon: 'icon-[lucide--list-checks]',
		description: 'Lists from URLs',
		placeholder: 'https://example.com/list.txt',
		hint: 'Up to 16 URLs of lists with one address, network or domain name per line. They’re downloaded when you save and again every 5 minutes.'
	},
	{
		value: 'Country',
		label: 'Country',
		icon: 'icon-[lucide--flag]',
		description: 'Country codes',
		placeholder: 'DE',
		hint: 'Two-letter country codes. Firewall rules can’t use country objects.'
	}
];

export const LIST_PRESETS = [
	{ label: 'FireHOL', items: objectLists('firehol') },
	{ label: 'Cloudflare', items: objectLists('cloudflare') },
	{ label: 'AbuseIPDB', items: objectLists('abusedb') }
];

export function typeChoice(type: NetworkObjectKind): TypeChoice {
	return TYPE_CHOICES.find((choice) => choice.value === type) ?? TYPE_CHOICES[0];
}

export function isDynamic(type: NetworkObjectKind): boolean {
	return type === 'FQDN' || type === 'List';
}

export function objectValues(object: NetworkObject): string[] {
	return (object.entries ?? []).map((entry) => entry.value);
}

export function addresses(count: number): string {
	return `${count.toLocaleString()} ${count === 1 ? 'address' : 'addresses'}`;
}

function joinList(parts: string[]): string {
	if (parts.length < 2) return parts.join('');
	return `${parts.slice(0, -1).join(', ')} and ${parts[parts.length - 1]}`;
}

const USAGE_NOUNS: Record<NetworkObjectUsage['type'], [string, string]> = {
	vm: ['VM', 'VMs'],
	jail: ['jail', 'jails'],
	switch: ['switch', 'switches'],
	dhcp: ['DHCP lease', 'DHCP leases'],
	'firewall-traffic': ['traffic rule', 'traffic rules'],
	'firewall-nat': ['NAT rule', 'NAT rules'],
	route: ['static route', 'static routes']
};

export function usageIcon(usage: NetworkObjectUsage): string {
	return networkObjectUsageTypes[usage.type].icon;
}

export function usageKind(usage: NetworkObjectUsage): string {
	const noun = USAGE_NOUNS[usage.type][0];
	return noun.charAt(0).toUpperCase() + noun.slice(1);
}

export function usageName(usage: NetworkObjectUsage): string {
	return usage.name.trim() || `${usageKind(usage)} ${usage.id}`;
}

function usageSummary(usedBy: NetworkObjectUsage[]): string {
	const counts = new Map<NetworkObjectUsage['type'], number>();
	for (const usage of usedBy) counts.set(usage.type, (counts.get(usage.type) ?? 0) + 1);
	return joinList(
		[...counts].map(([type, count]) => `${count} ${USAGE_NOUNS[type][count === 1 ? 0 : 1]}`)
	);
}

export function inUseReason(object: NetworkObject): string {
	if (object.usedBy.length) return `It’s used by ${usageSummary(object.usedBy)}`;
	return object.isUsed ? 'It’s in use' : '';
}

const SOURCE_ERRORS: Record<string, string | ((type: NetworkObjectKind) => string)> = {
	network_object_source_unavailable: (type) =>
		type === 'FQDN' ? 'A domain name couldn’t be looked up' : 'A list couldn’t be downloaded',
	network_object_source_invalid: 'A list has lines that aren’t addresses, networks or domain names',
	network_object_source_too_large: 'The lists are larger than 64 MiB together',
	network_object_source_redirect_limit: 'A list redirects too many times',
	network_object_source_redirect_invalid: 'A list redirects to an address that isn’t allowed',
	network_object_refresh_timeout: (type) =>
		type === 'FQDN' ? 'Looking up the names took too long' : 'Downloading the lists took too long'
};

const ONE_VALUE = (user: string) => `${user} uses it, so it needs exactly one value`;

const TABLE_FULL = 'The firewall doesn’t have room for this many addresses';

const FIELD_ERRORS: Record<string, [Field, string]> = {
	network_object_name_required: ['name', 'Enter a name'],
	network_object_name_too_long: ['name', 'Use at most 128 characters'],
	network_object_name_conflict: ['name', 'Another object uses this name'],
	invalid_network_object_type: ['type', 'Choose a type'],
	network_object_type_in_use: ['type', 'It’s in use, so its type can’t change'],
	network_object_invalid_traffic_rule: [
		'values',
		'A traffic rule that uses it would match nothing'
	],
	network_object_invalid_nat_rule: ['values', 'A NAT rule that uses it can’t take these values'],
	firewall_table_entries_exceeded: ['values', TABLE_FULL],
	network_object_values_required: ['values', 'Add at least one value'],
	network_object_value_required: ['values', 'Remove the empty values'],
	too_many_network_object_values: ['values', 'Use at most 1,024 values'],
	too_many_network_object_list_sources: ['values', 'Use at most 16 URLs'],
	network_object_value_too_long: ['values', 'Use values of at most 2,048 characters'],
	network_object_request_too_large: ['values', 'There are too many values to save at once'],
	invalid_network_object_host_value: [
		'values',
		'Use IP addresses like 192.168.1.10 or 2001:db8::10'
	],
	mixed_network_object_host_families: ['values', 'Use only IPv4 or only IPv6 addresses'],
	invalid_network_object_network_value: [
		'values',
		'Use networks like 192.168.1.0/24 or 2001:db8::/64'
	],
	mixed_network_object_network_families: ['values', 'Use only IPv4 or only IPv6 networks'],
	invalid_network_object_port_value: ['values', 'Use ports like 443 or ranges like 8000:8100'],
	invalid_network_object_country_value: ['values', 'Use two-letter country codes like DE'],
	invalid_network_object_mac_value: ['values', 'Use MAC addresses like 02:00:00:aa:bb:cc'],
	invalid_network_object_fqdn_value: ['values', 'Use domain names like example.com'],
	invalid_network_object_duid_value: ['values', 'Use hex bytes like 00:01:00:01:aa:bb'],
	invalid_network_object_list_url: ['values', 'Use URLs like https://example.com/list.txt'],
	invalid_network_object_list_url_scheme: ['values', 'Use http or https URLs'],
	network_object_list_credentials_not_allowed: [
		'values',
		'Remove user names and passwords from the URLs'
	],
	network_object_vm_requires_one_mac: ['values', ONE_VALUE('A VM')],
	network_object_jail_requires_one_value: ['values', ONE_VALUE('A jail')],
	network_object_dhcp_requires_one_mac: ['values', ONE_VALUE('A DHCP lease')],
	network_object_dhcp_requires_one_host: ['values', ONE_VALUE('A DHCP lease')],
	network_object_dhcp_requires_one_duid: ['values', ONE_VALUE('A DHCP lease')],
	network_object_dhcp_requires_one_value: ['values', ONE_VALUE('A DHCP lease')],
	network_object_dhcp_requires_six_byte_mac: [
		'values',
		'A DHCP reservation uses it, so use a 6-byte MAC address'
	],
	network_object_dhcp_invalid_duid: ['values', 'A DHCP reservation uses it, so use a valid DUID'],
	network_object_dhcp_duplicate_ip: [
		'values',
		'A DHCP reservation uses it, and another reservation already has this address'
	],
	network_object_switch_requires_one_mac: ['values', ONE_VALUE('A switch')],
	network_object_switch_requires_one_host: ['values', ONE_VALUE('A switch')],
	network_object_route_requires_one_value: ['values', ONE_VALUE('A static route')],
	network_object_switch_mac_in_use: [
		'values',
		'A switch uses it as its MAC address, so it can’t change'
	],
	network_object_switch_invalid_addresses: [
		'values',
		'The switches that use it can’t take these networks'
	],
	network_object_active_vm_conflict: ['values', 'Stop the VM that uses it first']
};

const VALUE_PROBLEMS: Record<string, string> = {
	network_object_value_too_long: 'It’s longer than 2,048 characters',
	invalid_network_object_host_value: 'It isn’t an IP address',
	invalid_network_object_network_value: 'It isn’t a network in CIDR form',
	invalid_network_object_port_value: 'It isn’t a port or a start:end range',
	invalid_network_object_country_value: 'It isn’t a two-letter country code',
	invalid_network_object_mac_value: 'It isn’t a MAC address',
	invalid_network_object_fqdn_value: 'It isn’t a domain name',
	invalid_network_object_duid_value: 'It isn’t a DUID in hex bytes',
	invalid_network_object_list_url: 'It isn’t a URL',
	invalid_network_object_list_url_scheme: 'Use http or https',
	network_object_list_credentials_not_allowed: 'Remove the user name and password'
};

const REQUEST_ERRORS: Record<string, string> = {
	network_object_not_found: 'The object no longer exists.',
	network_object_in_use: 'It’s in use. Remove it from everything that uses it first.',
	invalid_network_object_request: 'Check the name, type and values, then try again.',
	network_object_operation_failed: 'The change couldn’t be applied. The logs have details.'
};

function sourceError(code: string, type: NetworkObjectKind): string {
	const message = SOURCE_ERRORS[code];
	return typeof message === 'function' ? message(type) : (message ?? '');
}

export function codeMessage(code: string): string {
	return code ? (FIELD_ERRORS[code]?.[1] ?? code) : '';
}

export function valueProblem(type: NetworkObjectKind, value: string, family: 4 | 6 | null): string {
	const code = networkObjectValueCode(type, value);
	if (code) return VALUE_PROBLEMS[code] ?? codeMessage(code);
	const own = networkObjectFamily(type, value);
	if (family && own && own !== family) {
		return `It’s IPv${own}, but the first ${type === 'Host' ? 'address' : 'network'} is IPv${family}`;
	}
	return '';
}

export function firstFamily(type: NetworkObjectKind, values: string[]): 4 | 6 | null {
	for (const value of values) {
		const family = networkObjectFamily(type, value);
		if (family) return family;
	}
	return null;
}

export function fieldError(
	response: APIResponse,
	type: NetworkObjectKind
): { field: Field; message: string } | null {
	const code = errorCode(response);
	const field = FIELD_ERRORS[code];
	if (field) return { field: field[0], message: field[1] };
	const source = sourceError(code, type);
	return source ? { field: 'values', message: source } : null;
}

export function requestError(response: APIResponse, fallback: string): string {
	const code = errorCode(response);
	const field = FIELD_ERRORS[code];
	if (field) return `${field[1]}.`;
	return REQUEST_ERRORS[code] ?? getAPIErrorText(response, fallback);
}

const RELATIVE = new Intl.RelativeTimeFormat('en', { numeric: 'auto' });

function ago(iso: string, now: number): string {
	const minutes = Math.floor((now - Date.parse(iso)) / 60_000);
	if (!Number.isFinite(minutes)) return '';
	if (minutes < 1) return 'Just now';
	const text =
		minutes < 60
			? RELATIVE.format(-minutes, 'minute')
			: minutes < 1440
				? RELATIVE.format(-Math.floor(minutes / 60), 'hour')
				: RELATIVE.format(-Math.floor(minutes / 1440), 'day');
	return text.charAt(0).toUpperCase() + text.slice(1);
}

const REFRESH_ERRORS: Record<string, string> = {
	firewall_apply_failed: 'The firewall couldn’t use the new addresses',
	firewall_table_entries_exceeded: TABLE_FULL,
	network_object_refresh_invalid_nat_rule: 'A NAT rule that uses it can’t take the new addresses',
	network_object_refresh_invalid_traffic_rule: 'A traffic rule that uses it would match nothing'
};

export function refreshState(object: NetworkObject, now: number): State | null {
	if (!isDynamic(object.type)) return null;
	const at = object.lastRefreshAt;
	const last = at ? ago(at, now) : '';
	if (object.lastRefreshError) {
		const code = object.lastRefreshError.split(':')[0].trim();
		const reason =
			sourceError(code, object.type) || REFRESH_ERRORS[code] || 'The last refresh failed';
		return {
			label: 'Failed',
			tone: 'warning',
			detail: last ? `${reason}. Last refreshed ${last.toLowerCase()}.` : `${reason}.`
		};
	}
	if (at) {
		return {
			label: last,
			tone: 'good',
			detail: `Refreshed ${new Date(at).toLocaleString()}. It’s refreshed every 5 minutes.`
		};
	}
	return { label: 'Pending', tone: 'muted', detail: 'It hasn’t been refreshed yet.' };
}
