/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type {
	FirewallReorderRequest,
	FirewallTrafficRuleUpsertRequest
} from '$lib/api/network/firewall';
import type { APIResponse } from '$lib/types/common';
import type { FirewallTrafficRule } from '$lib/types/network/firewall';
import type { Iface } from '$lib/types/network/iface';
import type { NetworkObject } from '$lib/types/network/object';
import type { SwitchList } from '$lib/types/network/switch';
import { getAPIErrorText } from '$lib/utils/http';
import {
	firewallValidationDetail,
	icmp6TypeOptions,
	icmpTypeOptions
} from '$lib/utils/network/firewall';
import { isValidIPv4, isValidIPv6, isValidUnmappedIPv6 } from '$lib/utils/string';
import { Address4, Address6 } from 'ip-address';
import { errorCode } from '../../../Shares/shared';
import { interfaceKind } from '../../Interfaces/interfaces';
import { addresses } from '../../Objects/objects';
import { interfaceChoices } from '../../Routes/routes';

export type Rule = FirewallTrafficRule;
export type Protocol = Rule['protocol'];
type Family = Rule['family'];
export type Target = { objectId: number } | { value: string };

export type TrafficData = {
	hostname: string;
	rules: Rule[] | APIResponse;
	interfaces: Iface[] | APIResponse;
	switches: SwitchList | APIResponse | null;
	fresh: { rules: boolean; interfaces: boolean; switches: boolean };
};

export type Draft = {
	kind: Rule['kind'];
	name: string;
	description: string;
	enabled: boolean;
	rawPF: string;
	action: 'pass' | 'block';
	state: Rule['statePolicy'];
	response: Rule['blockResponse'];
	direction: Rule['direction'];
	interfaces: string[];
	protocol: Protocol;
	family: Family;
	icmpTypes: string[];
	source: Target;
	sourcePorts: Target;
	destination: Target;
	destinationPorts: Target;
	quick: boolean;
	log: boolean;
};

export type Field =
	| 'name'
	| 'description'
	| 'rawPF'
	| 'interfaces'
	| 'family'
	| 'icmpTypes'
	| 'source'
	| 'sourcePorts'
	| 'destination'
	| 'destinationPorts';

export const DYNAMIC_ADDRESS = /^\(([A-Za-z0-9][A-Za-z0-9_.-]{0,63})\)$/;

export const PROTOCOLS: { value: Protocol; label: string }[] = [
	{ value: 'any', label: 'Any' },
	{ value: 'tcp', label: 'TCP' },
	{ value: 'udp', label: 'UDP' },
	{ value: 'tcp_udp', label: 'TCP + UDP' },
	{ value: 'icmp', label: 'ICMP' },
	{ value: 'icmp6', label: 'ICMPv6' }
];

export const FAMILIES: { value: Family; label: string }[] = [
	{ value: 'any', label: 'IPv4 + IPv6' },
	{ value: 'inet', label: 'IPv4' },
	{ value: 'inet6', label: 'IPv6' }
];

export function protocolLabel(protocol: Protocol): string {
	return PROTOCOLS.find((option) => option.value === protocol)?.label ?? protocol;
}

export function familyLabel(family: Family): string {
	return FAMILIES.find((option) => option.value === family)?.label ?? family;
}

export function protocolText(rule: Pick<Rule, 'protocol' | 'family'>): string {
	if (isICMP(rule.protocol)) return protocolLabel(rule.protocol);
	return [
		rule.family === 'any' ? '' : familyLabel(rule.family),
		rule.protocol === 'any' ? '' : protocolLabel(rule.protocol)
	]
		.filter(Boolean)
		.join(' ');
}

export function usesPorts(protocol: Protocol): boolean {
	return protocol === 'tcp' || protocol === 'udp' || protocol === 'tcp_udp';
}

export function isICMP(protocol: Protocol): boolean {
	return protocol === 'icmp' || protocol === 'icmp6';
}

const ICMP_LABELS: Record<string, string> = {
	echoreq: 'Echo Request',
	echorep: 'Echo Reply',
	unreach: 'Destination Unreachable',
	squench: 'Source Quench',
	redir: 'Redirect',
	althost: 'Alternate Host Address',
	routeradv: 'Router Advertisement',
	routersol: 'Router Solicitation',
	timex: 'Time Exceeded',
	paramprob: 'Parameter Problem',
	timereq: 'Timestamp Request',
	timerep: 'Timestamp Reply',
	inforeq: 'Information Request',
	inforep: 'Information Reply',
	maskreq: 'Address Mask Request',
	maskrep: 'Address Mask Reply',
	trace: 'Traceroute',
	dataconv: 'Conversion Error',
	mobredir: 'Mobile Redirect',
	'ipv6-where': 'IPv6 Where-Are-You',
	'ipv6-here': 'IPv6 I-Am-Here',
	mobregreq: 'Mobile Registration Request',
	mobregrep: 'Mobile Registration Reply',
	skip: 'SKIP',
	photuris: 'Photuris',
	toobig: 'Packet Too Big',
	groupqry: 'Group Membership Query',
	listqry: 'Multicast Listener Query',
	grouprep: 'Group Membership Report',
	listenrep: 'Multicast Listener Report',
	groupterm: 'Group Membership Termination',
	listendone: 'Multicast Listener Done',
	neighbrsol: 'Neighbor Solicitation',
	neighbradv: 'Neighbor Advertisement',
	routrrenum: 'Router Renumbering',
	wrureq: 'Who-Are-You Request',
	wrurep: 'Who-Are-You Reply',
	fqdnreq: 'FQDN Query',
	fqdnrep: 'FQDN Reply',
	niqry: 'Node Information Query',
	nirep: 'Node Information Reply',
	mtraceresp: 'Mtrace Response',
	mtrace: 'Mtrace',
	listenrepv2: 'Multicast Listener Report v2'
};

export function icmpChoices(protocol: Protocol): { value: string; label: string }[] {
	return (protocol === 'icmp6' ? icmp6TypeOptions : icmpTypeOptions).map(({ value }) => ({
		value,
		label: ICMP_LABELS[value] ?? value
	}));
}

export function effectiveFamily(draft: Pick<Draft, 'protocol' | 'family'>): Family {
	if (draft.protocol === 'icmp') return 'inet';
	if (draft.protocol === 'icmp6') return 'inet6';
	return draft.family;
}

function target(objectId: number | null, raw: string): Target {
	if (objectId !== null) return { objectId };
	return { value: raw.trim().toLowerCase() === 'any' ? '' : raw };
}

export function interfaceNames(rule: Rule): string[] {
	return rule.direction === 'out' ? rule.egressInterfaces : rule.ingressInterfaces;
}

export function draftFrom(rule?: Rule): Draft {
	if (!rule) {
		return {
			kind: 'standard',
			name: '',
			description: '',
			enabled: true,
			rawPF: '',
			action: 'pass',
			state: 'default',
			response: 'default',
			direction: 'in',
			interfaces: [],
			protocol: 'any',
			family: 'any',
			icmpTypes: [],
			source: { value: '' },
			sourcePorts: { value: '' },
			destination: { value: '' },
			destinationPorts: { value: '' },
			quick: false,
			log: false
		};
	}
	return {
		kind: rule.kind,
		name: rule.name,
		description: rule.description,
		enabled: rule.enabled,
		rawPF: rule.rawPF,
		action: rule.action === 'block' ? 'block' : 'pass',
		state: rule.statePolicy,
		response: rule.blockResponse,
		direction: rule.direction,
		interfaces: [...interfaceNames(rule)],
		protocol: rule.protocol,
		family: rule.family,
		icmpTypes: [...rule.icmpTypes],
		source: target(rule.sourceObjId, rule.sourceRaw),
		sourcePorts: target(rule.srcPortObjId, rule.srcPortsRaw),
		destination: target(rule.destObjId, rule.destRaw),
		destinationPorts: target(rule.dstPortObjId, rule.dstPortsRaw),
		quick: rule.quick,
		log: rule.log
	};
}

function raw(value: Target): string {
	return 'value' in value ? value.value.trim() : '';
}

function objectId(value: Target): number | null {
	return 'objectId' in value ? value.objectId : null;
}

export function request(draft: Draft, priority?: number): FirewallTrafficRuleUpsertRequest {
	const base = {
		name: draft.name.trim(),
		description: draft.description.trim(),
		enabled: draft.enabled,
		...(priority === undefined ? {} : { priority })
	};
	if (draft.kind === 'advanced') return { ...base, kind: 'advanced', rawPF: draft.rawPF.trim() };
	const ports = usesPorts(draft.protocol);
	return {
		...base,
		kind: 'standard',
		rawPF: '',
		log: draft.log,
		quick: draft.quick,
		action: draft.action,
		statePolicy: draft.action === 'pass' ? draft.state : 'default',
		blockResponse: draft.action === 'block' ? draft.response : 'default',
		direction: draft.direction,
		ingressInterfaces: draft.direction === 'in' ? [...draft.interfaces] : [],
		egressInterfaces: draft.direction === 'out' ? [...draft.interfaces] : [],
		protocol: draft.protocol,
		family: effectiveFamily(draft),
		icmpTypes: isICMP(draft.protocol) ? [...draft.icmpTypes] : [],
		sourceRaw: raw(draft.source),
		sourceObjId: objectId(draft.source),
		destRaw: raw(draft.destination),
		destObjId: objectId(draft.destination),
		srcPortsRaw: ports ? raw(draft.sourcePorts) : '',
		srcPortObjId: ports ? objectId(draft.sourcePorts) : null,
		dstPortsRaw: ports ? raw(draft.destinationPorts) : '',
		dstPortObjId: ports ? objectId(draft.destinationPorts) : null
	};
}

function bytes(value: string): number {
	return new TextEncoder().encode(value).length;
}

function addressFamily(value: string): 'inet' | 'inet6' | null {
	if (isValidIPv4(value) || isValidIPv4(value, true)) return 'inet';
	if (isValidIPv6(value) || isValidIPv6(value, true)) return 'inet6';
	return null;
}

function addressIssue(value: Target, family: Family): string {
	if (!('value' in value)) return '';
	const text = value.value.trim();
	if (!text || text.toLowerCase() === 'any') return '';
	if (bytes(text) > 2048) return 'It’s too long';
	if (text.startsWith('(')) {
		return DYNAMIC_ADDRESS.test(text) ? '' : 'Use an interface name like (igb0)';
	}
	const found = addressFamily(text);
	if (!found) return 'It isn’t an address or network';
	if (family === 'inet' && found === 'inet6') return 'Use an IPv4 address here';
	if (family === 'inet6' && found === 'inet') return 'Use an IPv6 address here';
	return '';
}

function portTokens(value: string): string[] {
	let text = value.trim();
	if (text.startsWith('{') && text.endsWith('}')) text = text.slice(1, -1).trim();
	return text.split(',').map((token) => token.trim());
}

function portRange(token: string): [number, number] | null {
	const match = /^(\d{1,5})(?::(\d{1,5}))?$/.exec(token.trim());
	if (!match) return null;
	const start = Number(match[1]);
	const end = match[2] === undefined ? start : Number(match[2]);
	if (start < 1 || end > 65535 || end < start) return null;
	return [start, end];
}

function portIssue(value: Target): string {
	if (!('value' in value)) return '';
	const text = value.value.trim();
	if (!text) return '';
	if (bytes(text) > 2048) return 'It’s too long';
	const tokens = portTokens(text);
	if (tokens.length > 4096) return 'Use at most 4096 ports';
	return tokens.every((token) => portRange(token)) ? '' : 'Use ports like 443 or 8000:8080';
}

export function problems(draft: Draft): Partial<Record<Field, string>> {
	const name = draft.name.trim();
	const issues: Partial<Record<Field, string>> = {
		name: !name ? 'Required' : bytes(name) > 128 ? 'Use at most 128 bytes' : '',
		description: bytes(draft.description.trim()) > 2048 ? 'Use at most 2048 bytes' : ''
	};
	if (draft.kind === 'advanced') {
		const text = draft.rawPF.trim();
		issues.rawPF = !text
			? 'Required'
			: bytes(text) > 262144
				? 'Use at most 256 KiB'
				: /[\0\r]/.test(text)
					? 'It has characters PF can’t read'
					: '';
		return issues;
	}
	const family = effectiveFamily(draft);
	issues.source = addressIssue(draft.source, family);
	issues.destination = addressIssue(draft.destination, family);
	if (usesPorts(draft.protocol)) {
		issues.sourcePorts = portIssue(draft.sourcePorts);
		issues.destinationPorts = portIssue(draft.destinationPorts);
	}
	return issues;
}

export function addressObjects(objects: NetworkObject[]): NetworkObject[] {
	return objects.filter((object) => ['Host', 'Network', 'FQDN', 'List'].includes(object.type));
}

export function portObjects(objects: NetworkObject[]): NetworkObject[] {
	return objects.filter((object) => object.type === 'Port');
}

function objectValues(object: NetworkObject): string[] {
	if (object.type === 'FQDN' || object.type === 'List') {
		return (object.resolutions ?? [])
			.map((resolution) => (resolution.resolvedValue || resolution.resolvedIp).trim())
			.filter(Boolean);
	}
	return (object.entries ?? []).map((entry) => entry.value.trim()).filter(Boolean);
}

export function objectSummary(object: NetworkObject | undefined): { value: string; note: string } {
	if (!object) return { value: '', note: '' };
	const entries = (object.entries ?? []).map((entry) => entry.value.trim()).filter(Boolean);
	if (object.type === 'FQDN' || object.type === 'List') {
		const count = object.resolvedCount ?? 0;
		return {
			value: object.type === 'FQDN' ? (entries[0] ?? '') : '',
			note: count ? addresses(count) : 'Nothing resolved yet'
		};
	}
	if (entries.length === 0) return { value: '', note: 'Empty' };
	return { value: entries[0], note: entries.length > 1 ? `+${entries.length - 1} more` : '' };
}

export function summaryText(summary: { value: string; note: string }): string {
	return [summary.value, summary.note].filter(Boolean).join(' · ');
}

type InterfaceChoice = { value: string; label: string; detail: string; blocked: string };

export function firewallInterfaceChoices(
	interfaces: Iface[],
	switches: SwitchList | null,
	current: string[]
): InterfaceChoice[] {
	const choices = interfaceChoices(interfaces, switches, []).map((choice) =>
		choice.value === 'wgs0' ? { ...choice, label: 'WireGuard Server', detail: 'wgs0' } : choice
	);
	const known = new Set(choices.map((choice) => choice.value));
	for (const name of current) {
		if (!name || known.has(name)) continue;
		known.add(name);
		const iface = interfaces.find((entry) => entry.name === name);
		choices.push(
			iface
				? {
						value: name,
						label: iface.description || name,
						detail: iface.description ? name : interfaceKind(iface).label,
						blocked: ''
					}
				: { value: name, label: name, detail: 'Not on this node', blocked: '' }
		);
	}
	return choices.sort((a, b) => a.label.localeCompare(b.label, undefined, { numeric: true }));
}

export function ruleSummary(rule: Rule): string {
	if (rule.kind === 'advanced') return 'Advanced PF';
	return [
		rule.action === 'block' ? 'Block' : 'Pass',
		rule.direction === 'out' ? 'Outbound' : 'Inbound',
		rule.quick ? 'Quick' : ''
	]
		.filter(Boolean)
		.join(' · ');
}

export function ordered(rules: Rule[]): Rule[] {
	return [...rules].sort((a, b) => a.priority - b.priority || a.id - b.id);
}

export type Position = 'end' | `before-${number}`;

function positionRule(position: Position, rows: Rule[]): Rule | undefined {
	const id = Number(position.slice('before-'.length));
	return rows.find((rule) => rule.visible && rule.id === id);
}

export function positionPriority(position: Position, rows: Rule[]): number | undefined {
	return positionRule(position, rows)?.priority;
}

export function positionIndex(position: Position, rows: Rule[]): number {
	const rule = positionRule(position, rows);
	return rule ? rows.indexOf(rule) : rows.length;
}

export function positionAfter(rule: Rule, rows: Rule[]): Position {
	const index = rows.findIndex((entry) => entry.id === rule.id);
	const next = rows.slice(index + 1).find((entry) => entry.visible);
	return next ? `before-${next.id}` : 'end';
}

export type Move = 'top' | 'up' | 'down' | 'bottom';

export function moved(rows: Rule[], id: number, move: Move): number[] | null {
	const ids = rows.filter((rule) => rule.visible).map((rule) => rule.id);
	const from = ids.indexOf(id);
	if (from < 0) return null;
	const to =
		move === 'top' ? 0 : move === 'bottom' ? ids.length - 1 : from + (move === 'up' ? -1 : 1);
	if (to < 0 || to >= ids.length || to === from) return null;
	ids.splice(to, 0, ...ids.splice(from, 1));
	return ids;
}

export function reorderRequest(ids: number[]): FirewallReorderRequest[] {
	return ids.map((id, index) => ({ id, priority: index + 1 }));
}

type Connection = { ip: string; family: 'inet' | 'inet6'; port: number; iface: string };

function sameAddress(a: string, b: string, family: 'inet' | 'inet6'): boolean {
	if (family === 'inet') return a === b;
	try {
		return new Address6(a.split('%')[0]).correctForm() === new Address6(b).correctForm();
	} catch {
		return false;
	}
}

export function uiConnection(interfaces: Iface[]): Connection | null {
	const ip = window.location.hostname.replace(/^\[|\]$/g, '');
	const family = isValidIPv4(ip) ? 'inet' : isValidUnmappedIPv6(ip) ? 'inet6' : null;
	if (!family) return null;
	const port = Number(window.location.port) || (window.location.protocol === 'https:' ? 443 : 80);
	const iface = interfaces.find((entry) =>
		family === 'inet'
			? (entry.ipv4 ?? []).some((address) => sameAddress(address.ip, ip, family))
			: (entry.ipv6 ?? []).some((address) => sameAddress(address.ip, ip, family))
	);
	return iface ? { ip, family, port, iface: iface.name } : null;
}

type Match = 'yes' | 'maybe' | 'no';

function combine(...matches: Match[]): Match {
	if (matches.includes('no')) return 'no';
	return matches.includes('maybe') ? 'maybe' : 'yes';
}

function holds(value: string, connection: Connection): boolean {
	try {
		if (connection.family === 'inet') {
			if (addressFamily(value) !== 'inet') return false;
			return new Address4(connection.ip).isInSubnet(new Address4(value));
		}
		if (addressFamily(value) !== 'inet6') return false;
		return new Address6(connection.ip).isInSubnet(new Address6(value));
	} catch {
		return false;
	}
}

function addressMatch(
	value: Target,
	connection: Connection,
	objects: Map<number, NetworkObject>
): Match {
	if ('objectId' in value) {
		const object = objects.get(value.objectId);
		const values = object ? objectValues(object) : [];
		if (values.length === 0) return 'maybe';
		return values.some((entry) => holds(entry, connection)) ? 'yes' : 'no';
	}
	const text = value.value.trim();
	if (!text || text.toLowerCase() === 'any') return 'yes';
	const dynamic = DYNAMIC_ADDRESS.exec(text);
	if (dynamic) return dynamic[1] === connection.iface ? 'yes' : 'no';
	return holds(text, connection) ? 'yes' : 'no';
}

function portMatch(value: Target, port: number, objects: Map<number, NetworkObject>): Match {
	let tokens: string[];
	if ('objectId' in value) {
		const object = objects.get(value.objectId);
		if (!object) return 'maybe';
		tokens = objectValues(object);
	} else {
		if (!value.value.trim()) return 'yes';
		tokens = portTokens(value.value);
	}
	return tokens.some((token) => {
		const range = portRange(token);
		return range !== null && port >= range[0] && port <= range[1];
	})
		? 'yes'
		: 'no';
}

function matches(draft: Draft, connection: Connection, objects: Map<number, NetworkObject>): Match {
	if (draft.kind !== 'standard' || !draft.enabled || draft.direction !== 'in') return 'no';
	if (draft.interfaces.length && !draft.interfaces.includes(connection.iface)) return 'no';
	if (!['any', 'tcp', 'tcp_udp'].includes(draft.protocol)) return 'no';
	const family = effectiveFamily(draft);
	if (family !== 'any' && family !== connection.family) return 'no';
	const source = 'value' in draft.source ? draft.source.value.trim().toLowerCase() : null;
	return combine(
		addressMatch(draft.destination, connection, objects),
		usesPorts(draft.protocol) ? portMatch(draft.destinationPorts, connection.port, objects) : 'yes',
		source === '' || source === 'any' ? 'yes' : 'maybe'
	);
}

function blocked(
	drafts: Draft[],
	connection: Connection,
	objects: Map<number, NetworkObject>,
	focus: number
): { index: number; maybe: boolean } | null {
	let decided: { index: number; maybe: boolean } | null = null;
	for (const [index, draft] of drafts.entries()) {
		const match = matches(draft, connection, objects);
		const maybe = index === focus && match === 'maybe' && draft.action === 'block';
		if (match !== 'yes' && !maybe) continue;
		decided = { index, maybe };
		if (draft.quick) break;
	}
	return decided && drafts[decided.index].action === 'block' ? decided : null;
}

type Lockout = { by: string; self: boolean; sourced: boolean };

export function lockout(
	before: Draft[],
	origin: number,
	after: Draft[],
	focus: number,
	connection: Connection | null,
	objects: Map<number, NetworkObject>
): Lockout | null {
	if (!connection) return null;
	const now = blocked(after, connection, objects, focus);
	if (!now) return null;
	const was = blocked(before, connection, objects, origin);
	if (was && (now.maybe || !was.maybe)) return null;
	return { by: after[now.index].name.trim(), self: now.index === focus, sourced: now.maybe };
}

const FIELD_ERRORS: Record<string, { field: Field; message: string }> = {
	invalid_firewall_traffic_rule_name: { field: 'name', message: 'Use 1 to 128 bytes' },
	firewall_traffic_rule_description_too_long: {
		field: 'description',
		message: 'Use at most 2048 bytes'
	},
	invalid_advanced_pf_text: {
		field: 'rawPF',
		message: 'It’s empty, too long or has characters PF can’t read'
	},
	advanced_pf_filtering_only: {
		field: 'rawPF',
		message: 'Use only pass, block, match or antispoof rules'
	},
	advanced_pf_invalid_statement_separator: {
		field: 'rawPF',
		message: 'Put each rule on its own line instead of using ;'
	},
	advanced_pf_unbalanced_braces: { field: 'rawPF', message: 'A { or } isn’t closed' },
	advanced_pf_unterminated_quote: { field: 'rawPF', message: 'A quote isn’t closed' },
	advanced_pf_requires_complete_filter_rules: {
		field: 'rawPF',
		message: 'Each line must be a whole rule'
	},
	too_many_icmp_types: { field: 'icmpTypes', message: 'Pick at most 256' },
	invalid_or_duplicate_icmp_type: {
		field: 'icmpTypes',
		message: 'One isn’t valid for this protocol'
	},
	too_many_ingress_interfaces: { field: 'interfaces', message: 'Pick at most 64' },
	too_many_egress_interfaces: { field: 'interfaces', message: 'Pick at most 64' },
	invalid_ingress_interface: { field: 'interfaces', message: 'One isn’t an interface name' },
	invalid_egress_interface: { field: 'interfaces', message: 'One isn’t an interface name' },
	source_object_unresolved: { field: 'source', message: 'The object couldn’t be loaded' },
	destination_object_unresolved: { field: 'destination', message: 'The object couldn’t be loaded' },
	invalid_source_raw_address: { field: 'source', message: 'It isn’t an address or network' },
	incompatible_family_for_source_raw: { field: 'source', message: 'It doesn’t match the family' },
	source_raw_interface_unavailable: {
		field: 'source',
		message: 'That interface isn’t on this node'
	},
	invalid_dest_raw_address: { field: 'destination', message: 'It isn’t an address or network' },
	incompatible_family_for_dest_raw: {
		field: 'destination',
		message: 'It doesn’t match the family'
	},
	dest_raw_interface_unavailable: {
		field: 'destination',
		message: 'That interface isn’t on this node'
	},
	invalid_src_ports_raw_port_selector: {
		field: 'sourcePorts',
		message: 'Use ports like 443 or 8000:8080'
	},
	invalid_dst_ports_raw_port_selector: {
		field: 'destinationPorts',
		message: 'Use ports like 443 or 8000:8080'
	},
	source_selector_too_long: { field: 'source', message: 'It’s too long' },
	destination_selector_too_long: { field: 'destination', message: 'It’s too long' },
	source_port_selector_too_long: { field: 'sourcePorts', message: 'It’s too long' },
	destination_port_selector_too_long: { field: 'destinationPorts', message: 'It’s too long' },
	source_object_not_found: { field: 'source', message: 'The object no longer exists' },
	destination_object_not_found: { field: 'destination', message: 'The object no longer exists' },
	source_port_object_not_found: { field: 'sourcePorts', message: 'The object no longer exists' },
	destination_port_object_not_found: {
		field: 'destinationPorts',
		message: 'The object no longer exists'
	},
	invalid_source_object_type: {
		field: 'source',
		message: 'Use a Host, Network, FQDN or List object'
	},
	invalid_destination_object_type: {
		field: 'destination',
		message: 'Use a Host, Network, FQDN or List object'
	},
	invalid_source_port_object_type: { field: 'sourcePorts', message: 'Use a Port object' },
	invalid_destination_port_object_type: { field: 'destinationPorts', message: 'Use a Port object' }
};

export function fieldError(
	response: APIResponse,
	draft: Draft,
	layer2: (name: string) => boolean
): { field: Field; message: string } | null {
	const code = errorCode(response);
	const portField: Field =
		'objectId' in draft.destinationPorts ? 'destinationPorts' : 'sourcePorts';
	switch (code) {
		case 'no_usable_address_combination':
			return effectiveFamily(draft) === 'any'
				? { field: 'destination', message: 'None of its addresses match the source’s family' }
				: { field: 'family', message: 'The source or destination has no address of this family' };
		case 'port_object_empty':
			return { field: portField, message: 'The Port object has no ports' };
		case 'port_object_unresolved':
			return { field: portField, message: 'The object couldn’t be loaded' };
		case 'filtered_standard_switch_l2_only': {
			const message = 'That switch is layer 2 only; use its host VLAN';
			if (draft.interfaces.some(layer2)) return { field: 'interfaces', message };
			const source = DYNAMIC_ADDRESS.exec(raw(draft.source));
			return { field: source && layer2(source[1]) ? 'source' : 'destination', message };
		}
	}
	return FIELD_ERRORS[code] ?? null;
}

const MESSAGES: Record<string, string> = {
	pf_validation_failed: 'PF rejected the rules.',
	hidden_firewall_rule_managed_by_wireguard: 'Sylve manages this rule, so it can’t be changed.',
	firewall_traffic_rule_conflict: 'The rules changed in the meantime. Refresh and try again.',
	firewall_traffic_rule_not_found: 'The rule no longer exists.',
	firewall_traffic_request_too_large: 'The rule is too large.',
	invalid_firewall_traffic_request: 'Some of the values aren’t valid.',
	permission_denied: 'You don’t have permission to change the firewall.'
};

export function requestError(response: APIResponse, fallback: string): string {
	const code = errorCode(response);
	if (MESSAGES[code]) return MESSAGES[code];
	if (/^[a-z0-9_]+$/.test(code)) return fallback;
	return getAPIErrorText(response, fallback);
}

export function validationDetail(response: APIResponse): string {
	return firewallValidationDetail(response.data)?.trim() ?? '';
}
