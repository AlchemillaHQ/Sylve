import type { ListsType, NetworkObject, NetworkObjectKind } from '$lib/types/network/object';
import { Address6 } from 'ip-address';
import { isValidIPv4, isValidIPv6 } from '../string';

export function generateIPOptions(
	networkObjects: NetworkObject[] | undefined,
	type: string,
	markValue: boolean = false
): { label: string; value: string }[] {
	if (!networkObjects || networkObjects.length === 0) {
		return [];
	}

	const options = [] as { label: string; value: string }[];
	const objects = networkObjects?.filter((obj) => obj.type === 'Host');
	if (!objects || objects.length === 0) {
		return [];
	}

	for (const object of objects) {
		if (object.entries && object.entries.length === 1) {
			for (const entry of object.entries) {
				const validator = type.toLowerCase() == 'ipv4' ? isValidIPv4 : isValidIPv6;
				if (validator(entry.value)) {
					options.push({
						label: `${object.name} (${entry.value})`,
						value: markValue ? `ip-${object.id.toString()}` : object.id.toString()
					});
				}
			}
		}
	}

	return options;
}

export function generateNetworkOptions(
	networkObjects: NetworkObject[] | undefined,
	type: string,
	markValue: boolean = false
): { label: string; value: string }[] {
	if (!networkObjects || networkObjects.length === 0) {
		return [];
	}

	const options = [] as { label: string; value: string }[];
	const objects = networkObjects?.filter((obj) => obj.type === 'Network');
	if (!objects || objects.length === 0) {
		return [];
	}

	for (const object of objects) {
		if (object.entries && object.entries.length > 0) {
			for (const entry of object.entries) {
				if (type.toLowerCase() === 'ipv4' && isValidIPv4(entry.value, true)) {
					options.push({
						label: `${object.name} (${entry.value})`,
						value: markValue ? `ip-${object.id.toString()}` : object.id.toString()
					});
				} else if (type.toLowerCase() === 'ipv6' && isValidIPv6(entry.value, true)) {
					options.push({
						label: `${object.name} (${entry.value})`,
						value: markValue ? `ip-${object.id.toString()}` : object.id.toString()
					});
				}
			}
		}
	}

	return options;
}

export function generateMACOptions(
	networkObjects: NetworkObject[] | undefined,
	markValue: boolean = false
): { label: string; value: string }[] {
	if (!networkObjects || networkObjects.length === 0) {
		return [];
	}

	const options = [] as { label: string; value: string }[];
	const objects = networkObjects?.filter((obj) => obj.type === 'Mac');
	if (!objects || objects.length === 0) {
		return [];
	}

	for (const object of objects) {
		if (object.entries && object.entries.length > 0) {
			for (const entry of object.entries) {
				options.push({
					label: `${object.name} (${entry.value})`,
					value: markValue ? `mac-${object.id.toString()}` : object.id.toString()
				});
			}
		}
	}

	return options;
}

export function generateDUIDOptions(
	networkObjects: NetworkObject[] | undefined,
	markValue: boolean = false
): { label: string; value: string }[] {
	if (!networkObjects || networkObjects.length === 0) {
		return [];
	}
	const options = [] as { label: string; value: string }[];
	const objects = networkObjects?.filter((obj) => obj.type === 'DUID');
	if (!objects || objects.length === 0) {
		return [];
	}

	for (const object of objects) {
		if (object.entries && object.entries.length > 0) {
			for (const entry of object.entries) {
				options.push({
					label: `${object.name} (${entry.value})`,
					value: markValue ? `duid-${object.id.toString()}` : object.id.toString()
				});
			}
		}
	}

	return options;
}

export function objectLists(t: ListsType): { label: string; value: string }[] {
	switch (t) {
		case 'firehol':
			return [
				{
					label: 'FireHOL Level 1 (Safe)',
					value: 'https://iplists.firehol.org/files/firehol_level1.netset'
				},
				{
					label: 'FireHOL Level 2 (Balanced)',
					value: 'https://iplists.firehol.org/files/firehol_level2.netset'
				},
				{
					label: 'FireHOL Level 3 (Paranoid)',
					value: 'https://iplists.firehol.org/files/firehol_level3.netset'
				}
			];
		case 'cloudflare':
			return [
				{
					label: 'Cloudflare IPs (IPv4)',
					value: 'https://www.cloudflare.com/ips-v4'
				},
				{
					label: 'Cloudflare IPs (IPv6)',
					value: 'https://www.cloudflare.com/ips-v6'
				}
			];
		case 'abusedb':
			return [
				{
					label: 'AbuseDB (1 Day)',
					value: 'https://iplists.firehol.org/files/abuseipdb_1d.ipset'
				},
				{
					label: 'AbuseDB (30 Days)',
					value: 'https://iplists.firehol.org/files/abuseipdb_30d.ipset'
				}
			];
		case 'netapi':
			return [
				{
					label: 'NetAPI Honeypot Attackers (48 Hours)',
					value: 'https://netapi.com/api2/?method=compromised&dataset_type=ip'
				}
			];
		default:
			return [];
	}
}

const NETWORK_OBJECT_NAME_MAX_BYTES = 128;
export const NETWORK_OBJECT_MAX_VALUES = 1024;
const NETWORK_OBJECT_VALUE_MAX_BYTES = 2048;
export const NETWORK_OBJECT_MAX_LIST_SOURCES = 16;

const IPV4_OCTET = '(25[0-5]|2[0-4]\\d|1\\d\\d|[1-9]?\\d)';
const IPV4 = new RegExp(`^${IPV4_OCTET}(\\.${IPV4_OCTET}){3}$`);
const FQDN =
	/^([a-zA-Z0-9]{1}[a-zA-Z0-9-]{0,62})(\.[a-zA-Z0-9]{1}[a-zA-Z0-9-]{0,62})*?(\.[a-zA-Z]{1}[a-zA-Z0-9]{0,62})\.?$/;
const HEX = /^[0-9a-fA-F]+$/;

function byteLength(value: string): number {
	return new TextEncoder().encode(value).length;
}

function ipFamily(value: string): 4 | 6 | null {
	if (IPV4.test(value)) return 4;
	if (!value.includes(':') || /[%/\s]/.test(value)) return null;
	try {
		return new Address6(value).isMapped4() ? 4 : 6;
	} catch {
		return null;
	}
}

function cidrFamily(value: string): 4 | 6 | null {
	const [address, prefix, ...rest] = value.split('/');
	if (rest.length || prefix === undefined || !/^\d{1,3}$/.test(prefix)) return null;
	const family = ipFamily(address);
	if (!family) return null;
	return Number(prefix) <= (address.includes(':') ? 128 : 32) ? family : null;
}

function isPortToken(value: string): boolean {
	const parts = value.split(':');
	if (parts.length > 2 || parts.some((part) => !/^\d+$/.test(part))) return false;
	const [start, end = start] = parts.map(Number);
	return start >= 1 && end <= 65535 && start <= end;
}

function isMAC(value: string): boolean {
	const separator = [':', '-'].includes(value[2]) ? value[2] : value[4] === '.' ? '.' : '';
	const groups = separator ? value.split(separator) : [value];
	const width = separator === '.' ? 4 : separator ? 2 : value.length;
	const octets = (groups.length * width) / 2;
	return (
		width % 2 === 0 &&
		[6, 8, 20].includes(octets) &&
		groups.every((group) => group.length === width && HEX.test(group))
	);
}

function isDUID(value: string): boolean {
	const hex = value.replaceAll(':', '');
	return hex.length >= 4 && hex.length % 2 === 0 && HEX.test(hex);
}

function listURLCode(value: string): string {
	if (!/^[a-z][a-z0-9+.-]*:\/\/[^/]/i.test(value)) return 'invalid_network_object_list_url';
	let url: URL;
	try {
		url = new URL(value);
	} catch {
		return 'invalid_network_object_list_url';
	}
	if (!url.hostname) return 'invalid_network_object_list_url';
	if (url.protocol !== 'http:' && url.protocol !== 'https:') {
		return 'invalid_network_object_list_url_scheme';
	}
	if (url.username || url.password) return 'network_object_list_credentials_not_allowed';
	return '';
}

export function networkObjectNameCode(name: string): string {
	const trimmed = name.trim();
	if (!trimmed) return 'network_object_name_required';
	if (byteLength(trimmed) > NETWORK_OBJECT_NAME_MAX_BYTES) return 'network_object_name_too_long';
	return '';
}

export function networkObjectValueCode(type: NetworkObjectKind, value: string): string {
	const trimmed = value.trim();
	if (!trimmed) return 'network_object_value_required';
	if (byteLength(trimmed) > NETWORK_OBJECT_VALUE_MAX_BYTES) return 'network_object_value_too_long';
	switch (type) {
		case 'Host':
			return ipFamily(trimmed) ? '' : 'invalid_network_object_host_value';
		case 'Network':
			return cidrFamily(trimmed) ? '' : 'invalid_network_object_network_value';
		case 'Port':
			return isPortToken(trimmed) ? '' : 'invalid_network_object_port_value';
		case 'Country':
			return /^[a-zA-Z]{2}$/.test(trimmed) ? '' : 'invalid_network_object_country_value';
		case 'Mac':
			return isMAC(trimmed) ? '' : 'invalid_network_object_mac_value';
		case 'FQDN':
			return FQDN.test(trimmed) ? '' : 'invalid_network_object_fqdn_value';
		case 'DUID':
			return isDUID(trimmed) ? '' : 'invalid_network_object_duid_value';
		case 'List':
			return listURLCode(trimmed);
	}
}

export function networkObjectFamily(type: NetworkObjectKind, value: string): 4 | 6 | null {
	if (type === 'Host') return ipFamily(value.trim());
	if (type === 'Network') return cidrFamily(value.trim());
	return null;
}

export function networkObjectValuesCode(type: NetworkObjectKind, values: string[]): string {
	if (values.length === 0) return 'network_object_values_required';
	if (values.length > NETWORK_OBJECT_MAX_VALUES) return 'too_many_network_object_values';
	if (type === 'List' && values.length > NETWORK_OBJECT_MAX_LIST_SOURCES) {
		return 'too_many_network_object_list_sources';
	}
	const families = new Set<number>();
	for (const value of values) {
		const code = networkObjectValueCode(type, value);
		if (code) return code;
		const family = networkObjectFamily(type, value);
		if (family) families.add(family);
	}
	if (families.size > 1) {
		return type === 'Host'
			? 'mixed_network_object_host_families'
			: 'mixed_network_object_network_families';
	}
	return '';
}
