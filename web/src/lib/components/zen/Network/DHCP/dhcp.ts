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
	DHCPConfig,
	DHCPConfigRequest,
	DHCPLeaseRequest,
	DHCPRange,
	DHCPRangeRequest,
	DHCPStaticLease,
	FileLease,
	Leases
} from '$lib/types/network/dhcp';
import type { Iface } from '$lib/types/network/iface';
import type { NetworkObject } from '$lib/types/network/object';
import type { SwitchList } from '$lib/types/network/switch';
import { getAPIErrorText } from '$lib/utils/http';
import { Address4, Address6 } from 'ip-address';
import { errorCode } from '../../Shares/shared';
import { interfaceAddresses } from '../Interfaces/interfaces';

export type DHCPData = {
	hostname: string;
	config: DHCPConfig | APIResponse | null;
	ranges: DHCPRange[] | APIResponse | null;
	leases: Leases | APIResponse | null;
	interfaces: Iface[] | APIResponse;
	switches: SwitchList | APIResponse | null;
	fresh: {
		config: boolean;
		ranges: boolean;
		leases: boolean;
		interfaces: boolean;
		switches: boolean;
	};
};

export type Family = DHCPRange['type'];
export type Target = { objectId: number } | { value: string };

type Subnet = {
	cidr: string;
	family: Family;
	network: bigint;
	last: bigint;
	host: bigint;
	hostBits: number;
};

export type DHCPSwitch = {
	key: string;
	kind: 'standard' | 'manual';
	id: number;
	name: string;
	iface: string;
	layer2: boolean;
	slaac: boolean;
	subnets: Subnet[];
};

export const FAMILY_LABEL: Record<Family, string> = { ipv4: 'IPv4', ipv6: 'IPv6' };

export function familyOf(value: string): Family | null {
	const host = value.trim().split('/')[0] ?? '';
	if (Address4.isValid(host) && /^[\d.]+$/.test(host)) return 'ipv4';
	if (Address6.isValid(host) && !host.includes('%') && !host.includes('.')) return 'ipv6';
	return null;
}

function addressValue(value: string): bigint | null {
	const family = familyOf(value);
	if (!family || value.includes('/')) return null;
	return family === 'ipv4'
		? new Address4(value.trim()).bigInt()
		: new Address6(value.trim()).bigInt();
}

function subnetOf(cidr: string): Subnet | null {
	const family = familyOf(cidr);
	if (!family) return null;
	try {
		const address = family === 'ipv4' ? new Address4(cidr) : new Address6(cidr);
		if (address.isLinkLocal()) return null;
		return {
			cidr,
			family,
			network: address.startAddress().bigInt(),
			last: address.endAddress().bigInt(),
			host: address.bigInt(),
			hostBits: (family === 'ipv4' ? 32 : 128) - address.subnetMask
		};
	} catch {
		return null;
	}
}

export function subnetLabel(subnet: Subnet): string {
	const [ip, bits] = subnet.cidr.split('/');
	const network =
		subnet.family === 'ipv4'
			? Address4.fromBigInt(subnet.network).correctForm()
			: Address6.fromBigInt(subnet.network).correctForm();
	return `${network}/${bits} (this node is ${ip})`;
}

export function dhcpSwitches(switches: SwitchList | null, interfaces: Iface[]): DHCPSwitch[] {
	const byName = new Map(interfaces.map((iface) => [iface.name, iface]));
	const subnets = (iface: string) =>
		interfaceAddresses(byName.get(iface) ?? ({} as Iface))
			.filter((address) => address.cidr.includes('/'))
			.map((address) => subnetOf(address.cidr))
			.filter((subnet): subnet is Subnet => subnet !== null);
	const list: DHCPSwitch[] = [];
	for (const sw of switches?.standard ?? []) {
		const iface = !sw.vlanFiltering
			? sw.bridgeName
			: sw.hostVlan === null
				? ''
				: `${sw.bridgeName}.${sw.hostVlan}`;
		if (sw.bridgeName.startsWith('sylc')) continue;
		list.push({
			key: `standard:${sw.id}`,
			kind: 'standard',
			id: sw.id,
			name: sw.name,
			iface,
			layer2: iface === '',
			slaac: sw.slaac,
			subnets: iface ? subnets(iface) : []
		});
	}
	for (const sw of switches?.manual ?? []) {
		if (sw.bridge.startsWith('sylc')) continue;
		list.push({
			key: `manual:${sw.id}`,
			kind: 'manual',
			id: sw.id,
			name: sw.name,
			iface: sw.bridge,
			layer2: false,
			slaac: false,
			subnets: subnets(sw.bridge)
		});
	}
	return list.sort((a, b) => a.name.localeCompare(b.name, undefined, { numeric: true }));
}

export function enabledSwitchKeys(config: DHCPConfig | null): Set<string> {
	return new Set([
		...(config?.standardSwitches ?? []).map((sw) => `standard:${sw.id}`),
		...(config?.manualSwitches ?? []).map((sw) => `manual:${sw.id}`)
	]);
}

export function rangeSwitchKey(
	range: Pick<DHCPRange, 'standardSwitchId' | 'manualSwitchId'>
): string {
	return range.standardSwitchId
		? `standard:${range.standardSwitchId}`
		: `manual:${range.manualSwitchId}`;
}

function usable(subnet: Subnet, value: bigint): boolean {
	if (value < subnet.network || value > subnet.last) return false;
	if (subnet.hostBits < 2) return true;
	return value !== subnet.network && (subnet.family === 'ipv6' || value !== subnet.last);
}

export function switchSubnets(sw: DHCPSwitch | undefined, family: Family): Subnet[] {
	return (sw?.subnets ?? []).filter((subnet) => subnet.family === family);
}

type AddressProblem = '' | 'noAddress' | 'outside' | 'switchAddress';

function addressProblem(subnets: Subnet[], start: bigint, end: bigint): AddressProblem {
	if (!subnets.length) return 'noAddress';
	if (subnets.some((subnet) => start <= subnet.host && subnet.host <= end)) return 'switchAddress';
	return subnets.some((subnet) => usable(subnet, start) && usable(subnet, end)) ? '' : 'outside';
}

export function poolSuggestion(sw: DHCPSwitch | undefined, family: Family): [string, string] {
	const ipv6 = family === 'ipv6';
	const fallback: [string, string] = ipv6
		? ['fd00::100', 'fd00::1ff']
		: ['192.168.1.100', '192.168.1.199'];
	const subnet = switchSubnets(sw, family)[0];
	if (!subnet || subnet.hostBits < 3) return fallback;
	const wide = subnet.last - subnet.network >= 255n;
	let start = subnet.network + (wide ? (ipv6 ? 0x100n : 100n) : 2n);
	let end = wide ? subnet.network + (ipv6 ? 0x1ffn : 199n) : subnet.last - 1n;
	if (subnet.host >= start && subnet.host <= end) {
		if (subnet.host < end) start = subnet.host + 1n;
		else end = subnet.host - 1n;
	}
	if (start >= end) return fallback;
	const build = (value: bigint) =>
		ipv6 ? Address6.fromBigInt(value).correctForm() : Address4.fromBigInt(value).correctForm();
	return [build(start), build(end)];
}

export type Unit = 'never' | 's' | 'm' | 'h' | 'd';
const UNIT_SECONDS: Record<Exclude<Unit, 'never'>, number> = { s: 1, m: 60, h: 3600, d: 86400 };
export const UNIT_LABEL: Record<Unit, string> = {
	never: 'Never Expires',
	s: 'Seconds',
	m: 'Minutes',
	h: 'Hours',
	d: 'Days'
};

function leaseTimeParts(seconds: number): { amount: string; unit: Unit } {
	if (seconds === 0) return { amount: '', unit: 'never' };
	for (const unit of ['d', 'h', 'm'] as const) {
		if (seconds % UNIT_SECONDS[unit] === 0)
			return { amount: String(seconds / UNIT_SECONDS[unit]), unit };
	}
	return { amount: String(seconds), unit: 's' };
}

function leaseTimeSeconds(amount: string, unit: Unit): number | null {
	if (unit === 'never') return 0;
	const trimmed = amount.trim();
	if (!/^\d+$/.test(trimmed)) return null;
	return Number(trimmed) * UNIT_SECONDS[unit];
}

export function formatLeaseTime(seconds: number): string {
	if (seconds === 0) return 'Never expires';
	const parts: string[] = [];
	let rest = seconds;
	for (const [unit, label] of [
		[86400, 'd'],
		[3600, 'h'],
		[60, 'min'],
		[1, 's']
	] as const) {
		if (rest >= unit) {
			parts.push(`${Math.floor(rest / unit)} ${label}`);
			rest %= unit;
		}
	}
	return parts.slice(0, 2).join(' ');
}

export type Mode = 'dhcp' | 'both' | 'slaac';

export const MODES: { value: Mode; label: string; description: string }[] = [
	{ value: 'dhcp', label: 'DHCPv6', description: 'Addresses from the pool' },
	{ value: 'both', label: 'DHCPv6 + SLAAC', description: 'A pool address and their own' },
	{ value: 'slaac', label: 'SLAAC Only', description: 'Clients make their own address' }
];

export function rangeMode(range: Pick<DHCPRange, 'type' | 'raOnly' | 'slaac'>): Mode {
	if (range.type === 'ipv4') return 'dhcp';
	return range.raOnly ? 'slaac' : range.slaac ? 'both' : 'dhcp';
}

export function modeLabel(range: DHCPRange): string {
	if (range.type === 'ipv4') return 'DHCP';
	const label = MODES.find((mode) => mode.value === rangeMode(range))?.label ?? '';
	return range.noDefaultRouter ? `${label}, No Default Router` : label;
}

export type Health = { label: string; detail: string; tone: 'good' | 'warning' | 'muted' };

export function rangeHealth(
	range: DHCPRange,
	sw: DHCPSwitch | undefined,
	context: { serviceOn: boolean; addressesKnown: boolean; switchesKnown: boolean }
): Health {
	if (!context.serviceOn) {
		return {
			label: 'Server Off',
			detail: 'The DHCP server is turned off in Services',
			tone: 'muted'
		};
	}
	if (!context.switchesKnown) return { label: 'Configured', detail: '', tone: 'muted' };
	if (!sw) {
		return {
			label: 'No Switch',
			detail: 'Its switch no longer exists, so nothing is served',
			tone: 'warning'
		};
	}
	if (!context.addressesKnown) return { label: 'Configured', detail: '', tone: 'muted' };
	const subnets = switchSubnets(sw, range.type);
	if (!subnets.length) {
		return {
			label: 'No Address',
			detail: `The switch has no ${FAMILY_LABEL[range.type]} address, so clients get nothing from this range`,
			tone: 'warning'
		};
	}
	const start = addressValue(range.startIp);
	const end = addressValue(range.endIp);
	if (start !== null && end !== null) {
		const problem = addressProblem(subnets, start, end);
		if (problem === 'outside') {
			return {
				label: 'Outside Subnet',
				detail: 'The pool no longer fits the switch’s subnet. Edit it to match.',
				tone: 'warning'
			};
		}
		if (problem === 'switchAddress') {
			return {
				label: 'Overlaps Node',
				detail: 'The pool includes this node’s own address. Edit it to leave that out.',
				tone: 'warning'
			};
		}
	}
	return { label: 'Serving', detail: '', tone: 'good' };
}

export type RangeDraft = {
	switchKey: string;
	family: Family;
	mode: Mode;
	start: string;
	end: string;
	amount: string;
	unit: Unit;
	router: boolean | null;
};
export type RangeField = 'switch' | 'pool' | 'leaseTime';

export function rangeDraft(range?: DHCPRange): RangeDraft {
	if (!range)
		return {
			switchKey: '',
			family: 'ipv4',
			mode: 'dhcp',
			start: '',
			end: '',
			amount: '12',
			unit: 'h',
			router: null
		};
	return {
		switchKey: rangeSwitchKey(range),
		family: range.type,
		mode: rangeMode(range),
		start: range.startIp,
		end: range.endIp,
		...leaseTimeParts(range.expiry),
		router: !range.noDefaultRouter
	};
}

export function rangeRequest(draft: RangeDraft): DHCPRangeRequest {
	const [kind, id] = draft.switchKey.split(':');
	const pool = draft.family === 'ipv4' || draft.mode !== 'slaac';
	return {
		type: draft.family,
		startIp: pool ? draft.start.trim() : '',
		endIp: pool ? draft.end.trim() : '',
		expiry: leaseTimeSeconds(draft.amount, draft.unit) ?? 0,
		raOnly: draft.family === 'ipv6' && draft.mode === 'slaac',
		slaac: draft.family === 'ipv6' && draft.mode === 'both',
		noDefaultRouter: draft.family === 'ipv6' && draft.router !== null ? !draft.router : undefined,
		standardSwitch: kind === 'standard' ? Number(id) : undefined,
		manualSwitch: kind === 'manual' ? Number(id) : undefined
	};
}

function noAddressText(family: Family): string {
	return `It has no ${FAMILY_LABEL[family]} address`;
}

export function rangeProblems(
	draft: RangeDraft,
	sw: DHCPSwitch | undefined
): Partial<Record<RangeField, string>> {
	const subnets = switchSubnets(sw, draft.family);
	const problems: Partial<Record<RangeField, string>> = {};
	if (!draft.switchKey) problems.switch = 'Required';
	else if (sw && !subnets.length) problems.switch = noAddressText(draft.family);
	const seconds = leaseTimeSeconds(draft.amount, draft.unit);
	if (seconds === null)
		problems.leaseTime = draft.amount.trim() ? 'Use a whole number' : 'Required';
	else if (draft.unit !== 'never' && seconds < 120) problems.leaseTime = 'Use at least 2 minutes';
	else if (seconds > 4294967295) problems.leaseTime = 'It’s too long';
	if (draft.family === 'ipv6' && draft.mode === 'slaac') return problems;
	const start = draft.start.trim();
	const end = draft.end.trim();
	const name = FAMILY_LABEL[draft.family];
	if (start && familyOf(start) !== draft.family)
		problems.pool = `The start isn’t an ${name} address`;
	else if (end && familyOf(end) !== draft.family)
		problems.pool = `The end isn’t an ${name} address`;
	else if (!start || !end) problems.pool = 'Required';
	else {
		const low = addressValue(start) ?? 0n;
		const high = addressValue(end) ?? 0n;
		if (low >= high) problems.pool = 'The start must come before the end';
		else if (subnets.length) {
			const problem = addressProblem(subnets, low, high);
			if (problem === 'switchAddress') problems.pool = 'It includes this node’s address';
			else if (problem === 'outside') problems.pool = 'It’s outside the switch’s subnet';
		}
	}
	return problems;
}

export type LeaseDraft = {
	rangeId: number | null;
	hostname: string;
	identity: Target;
	ip: Target;
	comments: string;
};
export type LeaseField = 'range' | 'hostname' | 'identity' | 'ip' | 'comments';

function objectValue(objects: Map<number, NetworkObject>, target: Target): string {
	if ('value' in target) return target.value.trim();
	return objects.get(target.objectId)?.entries?.[0]?.value?.trim() ?? '';
}

export function leaseDraft(lease?: DHCPStaticLease): LeaseDraft {
	if (!lease) {
		return {
			rangeId: null,
			hostname: '',
			identity: { value: '' },
			ip: { value: '' },
			comments: ''
		};
	}
	const identityObject = lease.macObjectId ?? lease.duidObjectId ?? null;
	return {
		rangeId: lease.dhcpRangeId,
		hostname: lease.hostname,
		identity:
			identityObject !== null
				? { objectId: identityObject }
				: { value: lease.macRaw || lease.duidRaw },
		ip: lease.ipObjectId ? { objectId: lease.ipObjectId } : { value: lease.ipRaw },
		comments: lease.comments ?? ''
	};
}

export function leaseRequest(draft: LeaseDraft, range: DHCPRange | undefined): DHCPLeaseRequest {
	const ipv6 = range?.type === 'ipv6';
	const objectId = 'objectId' in draft.identity ? draft.identity.objectId : null;
	const raw = 'value' in draft.identity ? draft.identity.value.trim() : '';
	return {
		hostname: draft.hostname.trim(),
		comments: draft.comments,
		ipId: 'objectId' in draft.ip ? draft.ip.objectId : null,
		ipRaw: 'value' in draft.ip ? draft.ip.value.trim() : '',
		macId: ipv6 ? null : objectId,
		macRaw: ipv6 ? '' : raw,
		duidId: ipv6 ? objectId : null,
		duidRaw: ipv6 ? raw : '',
		dhcpRangeId: draft.rangeId ?? 0
	};
}

const HOSTNAME = /^[A-Za-z0-9](?:[A-Za-z0-9_-]{0,61}[A-Za-z0-9])?$/;
const MAC =
	/^(?:[0-9a-f]{2}([:-])(?:[0-9a-f]{2}\1){4}[0-9a-f]{2}|(?:[0-9a-f]{4}\.){2}[0-9a-f]{4})$/i;

function hostnameProblem(value: string): string {
	const hostname = value.trim();
	if (!hostname) return 'Required';
	if (hostname.length > 63) return 'Use at most 63 characters';
	if (!HOSTNAME.test(hostname) || hostname.includes('--') || hostname.includes('__')) {
		return 'Use letters, digits, - and _';
	}
	return '';
}

function identityProblem(value: string, family: Family): string {
	if (family === 'ipv4') return MAC.test(value) ? '' : 'It isn’t a MAC address';
	const digits = value.replaceAll(':', '');
	return /^(?:[0-9a-f]{2}){2,}$/i.test(digits) ? '' : 'It isn’t a DUID';
}

function suggestedHostname(value: string): string {
	const cleaned = value
		.trim()
		.split('.')[0]
		.replace(/[^A-Za-z0-9_-]+/g, '-')
		.replace(/[-_]{2,}/g, '-')
		.replace(/^[-_]+|[-_]+$/g, '')
		.slice(0, 63)
		.replace(/[-_]+$/, '');
	return hostnameProblem(cleaned) ? '' : cleaned;
}

export function leaseProblems(
	draft: LeaseDraft,
	range: DHCPRange | undefined,
	sw: DHCPSwitch | undefined,
	objects: Map<number, NetworkObject>
): Partial<Record<LeaseField, string>> {
	const problems: Partial<Record<LeaseField, string>> = {};
	if (draft.rangeId === null) problems.range = 'Required';
	else if (range && rangeMode(range) === 'slaac')
		problems.range = 'It’s SLAAC only, so it hands out no addresses';
	problems.hostname = hostnameProblem(draft.hostname);
	if (new TextEncoder().encode(draft.comments).length > 4096)
		problems.comments = 'Use at most 4096 bytes';
	if (!range) return problems;
	const identity = objectValue(objects, draft.identity);
	if (!identity) problems.identity = 'value' in draft.identity ? 'Required' : 'The object is empty';
	else if ('value' in draft.identity) problems.identity = identityProblem(identity, range.type);
	const ip = objectValue(objects, draft.ip);
	if (!ip) problems.ip = 'value' in draft.ip ? 'Required' : 'The object is empty';
	else if (familyOf(ip) !== range.type || ip.includes('/')) {
		problems.ip = `It isn’t an ${FAMILY_LABEL[range.type]} address`;
	} else {
		const subnets = switchSubnets(sw, range.type);
		const value = addressValue(ip) ?? 0n;
		const problem = subnets.length ? addressProblem(subnets, value, value) : '';
		if (problem === 'switchAddress') problems.ip = 'It’s this node’s address';
		else if (problem === 'outside') problems.ip = 'It’s outside the switch’s subnet';
	}
	return problems;
}

export function identityObjects(objects: NetworkObject[], family: Family): NetworkObject[] {
	const type = family === 'ipv4' ? 'Mac' : 'DUID';
	return objects.filter((object) => object.type === type && object.entries?.length === 1);
}

export function ipObjects(objects: NetworkObject[], family: Family): NetworkObject[] {
	return objects.filter(
		(object) =>
			object.type === 'Host' &&
			object.entries?.length === 1 &&
			familyOf(object.entries[0].value) === family &&
			!object.entries[0].value.includes('/')
	);
}

function hex(value: string): string {
	return value.toLowerCase().replace(/[^0-9a-f]/g, '');
}

function canonicalIP(value: string): string {
	const number = addressValue(value);
	return number === null ? value.trim().toLowerCase() : `${familyOf(value)}:${number}`;
}

export type LeaseRow = {
	key: string;
	kind: 'reserved' | 'dynamic';
	hostname: string;
	ip: string;
	family: Family;
	identity: string;
	identityObject: NetworkObject | null;
	ipObject: NetworkObject | null;
	range: DHCPRange | undefined;
	lease: DHCPStaticLease | undefined;
	active: FileLease | undefined;
};

function leaseIP(lease: DHCPStaticLease): string {
	return lease.ipRaw || lease.ipObject?.entries?.[0]?.value || '';
}

function leaseIdentity(lease: DHCPStaticLease): string {
	return (
		lease.macRaw ||
		lease.macObject?.entries?.[0]?.value ||
		lease.duidRaw ||
		lease.duidObject?.entries?.[0]?.value ||
		''
	);
}

function fileIdentity(lease: FileLease): string {
	return lease.mac || lease.duid;
}

function rangeFor(ranges: DHCPRange[], ip: string): DHCPRange | undefined {
	const family = familyOf(ip);
	const value = addressValue(ip);
	if (!family || value === null) return undefined;
	return ranges.find((range) => {
		if (range.type !== family || !range.startIp || !range.endIp) return false;
		const start = addressValue(range.startIp);
		const end = addressValue(range.endIp);
		return start !== null && end !== null && start <= value && value <= end;
	});
}

export function leaseRows(leases: Leases, ranges: DHCPRange[]): LeaseRow[] {
	const byRange = new Map(ranges.map((range) => [range.id, range]));
	const claimed = new Set<FileLease>();
	const rows: LeaseRow[] = leases.db.map((lease) => {
		const ip = leaseIP(lease);
		const identity = leaseIdentity(lease);
		const active = leases.file.find(
			(file) =>
				!claimed.has(file) &&
				canonicalIP(file.ip) === canonicalIP(ip) &&
				hex(fileIdentity(file)) === hex(identity)
		);
		if (active) claimed.add(active);
		const range = byRange.get(lease.dhcpRangeId);
		return {
			key: `reserved:${lease.id}`,
			kind: 'reserved',
			hostname: lease.hostname,
			ip,
			family: range?.type ?? familyOf(ip) ?? 'ipv4',
			identity: identity.toLowerCase(),
			identityObject: lease.macObject ?? lease.duidObject ?? null,
			ipObject: lease.ipObject ?? null,
			range,
			lease,
			active
		};
	});
	for (const file of leases.file) {
		if (claimed.has(file)) continue;
		rows.push({
			key: `dynamic:${file.ip}:${fileIdentity(file)}`,
			kind: 'dynamic',
			hostname: file.hostname,
			ip: file.ip,
			family: familyOf(file.ip) ?? 'ipv4',
			identity: fileIdentity(file).toLowerCase(),
			identityObject: null,
			ipObject: null,
			range: rangeFor(ranges, file.ip),
			lease: undefined,
			active: file
		});
	}
	return rows;
}

export function reserveDraft(
	row: LeaseRow,
	ranges: DHCPRange[],
	switches: DHCPSwitch[]
): LeaseDraft {
	const value = addressValue(row.ip);
	const onSwitch = (candidate: DHCPRange) =>
		value !== null &&
		switchSubnets(
			switches.find((sw) => sw.key === rangeSwitchKey(candidate)),
			candidate.type
		).some((subnet) => subnet.network <= value && value <= subnet.last);
	const range =
		row.range ??
		ranges.find(
			(candidate) =>
				candidate.type === row.family && rangeMode(candidate) !== 'slaac' && onSwitch(candidate)
		);
	return {
		rangeId: range?.id ?? null,
		hostname: suggestedHostname(row.hostname),
		identity: { value: row.identity },
		ip: { value: row.ip },
		comments: ''
	};
}

export function expiryText(expiry: number, now: number): string {
	if (expiry === 0) return 'Never';
	const seconds = expiry - Math.floor(now / 1000);
	if (seconds <= 0) return 'Expired';
	const minutes = Math.ceil(seconds / 60);
	if (minutes < 60) return `In ${minutes} min`;
	const hours = Math.ceil(seconds / 3600);
	if (hours < 24) return `In ${hours} h`;
	return `In ${Math.ceil(seconds / 86400)} d`;
}

export type SettingsDraft = {
	switches: string[];
	domain: string;
	expandHosts: boolean;
	dnsServers: string[];
};
export type SettingsField = 'switches' | 'domain' | 'dnsServers';

export function settingsDraft(config: DHCPConfig): SettingsDraft {
	return {
		switches: [...enabledSwitchKeys(config)].sort(),
		domain: config.domain,
		expandHosts: config.expandHosts,
		dnsServers: [...config.dnsServers]
	};
}

export function settingsRequest(draft: SettingsDraft): DHCPConfigRequest {
	const ids = (kind: string) =>
		draft.switches
			.filter((key) => key.startsWith(`${kind}:`))
			.map((key) => Number(key.split(':')[1]));
	return {
		standardSwitches: ids('standard'),
		manualSwitches: ids('manual'),
		dnsServers: draft.dnsServers.map((server) => server.trim()),
		domain: draft.domain.trim().toLowerCase(),
		expandHosts: draft.expandHosts
	};
}

const DOMAIN = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)*$/i;

export function dnsServerProblem(value: string): string {
	const host = value.trim();
	const valid = (/^[\d.]+$/.test(host) && Address4.isValid(host)) || Address6.isValid(host);
	return valid && !host.includes('/') ? '' : 'It isn’t an IP address';
}

export function settingsProblems(draft: SettingsDraft): Partial<Record<SettingsField, string>> {
	const domain = draft.domain.trim();
	const problems: Partial<Record<SettingsField, string>> = {};
	if (domain.length > 253) problems.domain = 'Use at most 253 characters';
	else if (domain && !DOMAIN.test(domain)) problems.domain = 'It isn’t a domain name';
	if (draft.dnsServers.length > 16) problems.dnsServers = 'Use at most 16 servers';
	else if (draft.dnsServers.some((server) => dnsServerProblem(server))) {
		problems.dnsServers = 'Remove the entries that aren’t IP addresses';
	}
	if (draft.switches.length > 256) problems.switches = 'Choose at most 256 switches';
	return problems;
}

type FieldError<F> = { field: F; message: string };

const SWITCH_ERRORS: Record<string, string> = {
	dhcp_range_switch_required: 'Required',
	dhcp_standard_switch_not_found: 'It no longer exists',
	dhcp_manual_switch_not_found: 'It no longer exists',
	dhcp_filtered_standard_switch_l2_only: 'It’s layer 2 only; give it a host VLAN',
	dhcp_switch_not_enabled: 'Turn it on in DHCP Settings first',
	dhcp_switch_family_range_exists: 'It already has a range for this family',
	dhcp_container_bridge_reserved: 'It belongs to containers',
	dhcp_switch_has_no_ipv4_address: 'It has no IPv4 address',
	dhcp_switch_has_no_ipv6_address: 'It has no IPv6 address'
};

const RANGE_ERRORS: Record<string, FieldError<RangeField>> = {
	...Object.fromEntries(
		Object.entries(SWITCH_ERRORS).map(([code, message]) => [
			code,
			{ field: 'switch' as const, message }
		])
	),
	invalid_dhcp_ipv4_range: { field: 'pool', message: 'It isn’t a valid range' },
	invalid_dhcp_ipv6_range: { field: 'pool', message: 'It isn’t a valid range' },
	dhcp_range_outside_switch_subnet: { field: 'pool', message: 'It’s outside the switch’s subnet' },
	dhcp_range_includes_switch_address: { field: 'pool', message: 'It includes this node’s address' },
	invalid_dhcp_range_expiry: { field: 'leaseTime', message: 'Use at least 2 minutes' }
};

export function rangeFieldError(response: APIResponse): FieldError<RangeField> | null {
	return RANGE_ERRORS[errorCode(response)] ?? null;
}

const LEASE_ERRORS: Record<string, FieldError<LeaseField>> = {
	dhcp_range_not_found: { field: 'range', message: 'It no longer exists' },
	dhcp_switch_has_no_ipv4_address: { field: 'range', message: 'Its switch has no IPv4 address' },
	dhcp_switch_has_no_ipv6_address: { field: 'range', message: 'Its switch has no IPv6 address' },
	invalid_dhcp_lease_hostname: { field: 'hostname', message: 'Use letters, digits, - and _' },
	dhcp_lease_hostname_reserved: {
		field: 'hostname',
		message: 'dnsmasq reads it as an option, not a name'
	},
	duplicate_hostname: { field: 'hostname', message: 'Another reservation in this range uses it' },
	dhcp_lease_comments_too_long: { field: 'comments', message: 'Use at most 4096 bytes' },
	dhcp_ip_required: { field: 'ip', message: 'Required' },
	invalid_dhcp_lease_ip: { field: 'ip', message: 'It isn’t an IP address' },
	dhcp_ip_family_mismatch: { field: 'ip', message: 'It doesn’t match the range' },
	dhcp_ip_object_family_mismatch: { field: 'ip', message: 'The object doesn’t match the range' },
	dhcp_ip_object_not_found: { field: 'ip', message: 'The object no longer exists' },
	invalid_dhcp_ip_object_type: { field: 'ip', message: 'The object must be a host' },
	dhcp_ip_object_requires_one_value: { field: 'ip', message: 'The object must hold one address' },
	invalid_dhcp_range_id: { field: 'range', message: 'Required' },
	invalid_dhcp_mac_object_type: { field: 'identity', message: 'The object must be a MAC address' },
	invalid_dhcp_duid_object_type: { field: 'identity', message: 'The object must be a DUID' },
	duplicate_ip_in_range: { field: 'ip', message: 'Another reservation uses it' },
	duplicate_ip: { field: 'ip', message: 'A reservation in another range uses it' },
	dhcp_lease_ip_outside_switch_subnet: { field: 'ip', message: 'It’s outside the switch’s subnet' },
	dhcp_lease_ip_is_switch_address: { field: 'ip', message: 'It’s this node’s address' },
	dhcp_ipv4_mac_required: { field: 'identity', message: 'Required' },
	dhcp_ipv6_duid_required: { field: 'identity', message: 'Required' },
	invalid_dhcp_lease_mac: { field: 'identity', message: 'It isn’t a MAC address' },
	invalid_dhcp_lease_duid: { field: 'identity', message: 'It isn’t a DUID' },
	duplicate_mac_in_range: { field: 'identity', message: 'Another reservation uses it' },
	duplicate_duid_in_range: { field: 'identity', message: 'Another reservation uses it' },
	dhcp_mac_object_not_found: { field: 'identity', message: 'The object no longer exists' },
	dhcp_duid_object_not_found: { field: 'identity', message: 'The object no longer exists' },
	dhcp_mac_object_requires_one_value: {
		field: 'identity',
		message: 'The object must hold one value'
	},
	dhcp_duid_object_requires_one_value: {
		field: 'identity',
		message: 'The object must hold one value'
	},
	invalid_dhcp_mac_object_value: { field: 'identity', message: 'The object isn’t a MAC address' },
	invalid_dhcp_duid_object_value: { field: 'identity', message: 'The object isn’t a DUID' }
};

export function leaseFieldError(response: APIResponse): FieldError<LeaseField> | null {
	return LEASE_ERRORS[errorCode(response)] ?? null;
}

const SETTINGS_ERRORS: Record<string, FieldError<SettingsField>> = {
	invalid_dhcp_domain: { field: 'domain', message: 'It isn’t a domain name' },
	dhcp_domain_too_long: { field: 'domain', message: 'Use at most 253 characters' },
	invalid_dhcp_dns_server: {
		field: 'dnsServers',
		message: 'Remove the entries that aren’t IP addresses'
	},
	too_many_dhcp_dns_servers: { field: 'dnsServers', message: 'Use at most 16 servers' },
	dhcp_switch_has_ranges: {
		field: 'switches',
		message: 'A switch you turned off still has a range'
	},
	too_many_dhcp_config_switches: { field: 'switches', message: 'Choose at most 256 switches' },
	dhcp_filtered_standard_switch_l2_only: {
		field: 'switches',
		message: 'A layer 2 only switch can’t serve DHCP'
	},
	dhcp_container_bridge_reserved: {
		field: 'switches',
		message: 'Container switches can’t be used'
	},
	dhcp_standard_switch_not_found: { field: 'switches', message: 'A switch no longer exists' },
	dhcp_manual_switch_not_found: { field: 'switches', message: 'A switch no longer exists' }
};

export function settingsFieldError(response: APIResponse): FieldError<SettingsField> | null {
	return SETTINGS_ERRORS[errorCode(response)] ?? null;
}

export function requestError(response: APIResponse, fallback: string): string {
	if (errorCode(response) === 'dhcp_service_restart_failed') {
		const data = response.data as { reason?: unknown } | null | undefined;
		const reason = typeof data?.reason === 'string' ? data.reason.trim() : '';
		return `dnsmasq couldn’t restart with this change, so it was undone.${reason ? ` It said: ${reason}` : ''}`;
	}
	return getAPIErrorText(response, fallback);
}
