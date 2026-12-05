/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { FirewallReorderRequest } from '$lib/api/network/firewall';
import type { APIResponse } from '$lib/types/common';
import type { Iface } from '$lib/types/network/iface';
import type { NetworkObject } from '$lib/types/network/object';
import type { SwitchList } from '$lib/types/network/switch';
import { getAPIErrorText } from '$lib/utils/http';
import { firewallValidationDetail } from '$lib/utils/network/firewall';
import { isValidIPv4, isValidIPv6 } from '$lib/utils/string';
import { errorCode } from '../../Shares/shared';
import { interfaceKind } from '../Interfaces/interfaces';
import { addresses } from '../Objects/objects';
import { interfaceChoices } from '../Routes/routes';

export type Protocol = 'any' | 'tcp' | 'udp' | 'tcp_udp' | 'icmp' | 'icmp6';
export type Family = 'any' | 'inet' | 'inet6';
export type Target = { objectId: number } | { value: string };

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

export function usesPorts(protocol: Protocol): boolean {
	return protocol === 'tcp' || protocol === 'udp' || protocol === 'tcp_udp';
}

export function isICMP(protocol: Protocol): boolean {
	return protocol === 'icmp' || protocol === 'icmp6';
}

export function protocolText(rule: { protocol: Protocol; family: Family }): string {
	if (isICMP(rule.protocol)) return protocolLabel(rule.protocol);
	return [
		rule.family === 'any' ? '' : familyLabel(rule.family),
		rule.protocol === 'any' ? '' : protocolLabel(rule.protocol)
	]
		.filter(Boolean)
		.join(' ');
}

export function effectiveFamily(draft: { protocol: Protocol; family: Family }): Family {
	if (draft.protocol === 'icmp') return 'inet';
	if (draft.protocol === 'icmp6') return 'inet6';
	return draft.family;
}

export function toTarget(objectId: number | null, raw: string): Target {
	if (objectId !== null) return { objectId };
	return { value: raw.trim().toLowerCase() === 'any' ? '' : raw };
}

export function targetRaw(value: Target): string {
	return 'value' in value ? value.value.trim() : '';
}

export function targetObjectId(value: Target): number | null {
	return 'objectId' in value ? value.objectId : null;
}

export function bytes(value: string): number {
	return new TextEncoder().encode(value).length;
}

export function addressFamily(value: string): 'inet' | 'inet6' | null {
	if (isValidIPv4(value) || isValidIPv4(value, true)) return 'inet';
	if (isValidIPv6(value) || isValidIPv6(value, true)) return 'inet6';
	return null;
}

export function addressIssue(value: Target, family: Family, host = false): string {
	if (!('value' in value)) return '';
	const text = value.value.trim();
	if (!text || (!host && text.toLowerCase() === 'any')) return '';
	if (bytes(text) > 2048) return 'It’s too long';
	if (text.startsWith('(')) {
		return DYNAMIC_ADDRESS.test(text) ? '' : 'Use an interface name like (igb0)';
	}
	const found = addressFamily(text);
	if (!found) return host ? 'It isn’t an IP address' : 'It isn’t an address or network';
	if (host && text.includes('/')) return 'Leave out the prefix';
	if (family === 'inet' && found === 'inet6') return 'Use an IPv4 address here';
	if (family === 'inet6' && found === 'inet') return 'Use an IPv6 address here';
	return '';
}

export function portTokens(value: string): string[] {
	let text = value.trim();
	if (text.startsWith('{') && text.endsWith('}')) text = text.slice(1, -1).trim();
	return text.split(',').map((token) => token.trim());
}

export function portRange(token: string): [number, number] | null {
	const match = /^(\d{1,5})(?::(\d{1,5}))?$/.exec(token.trim());
	if (!match) return null;
	const start = Number(match[1]);
	const end = match[2] === undefined ? start : Number(match[2]);
	if (start < 1 || end > 65535 || end < start) return null;
	return [start, end];
}

export function portIssue(value: Target, single = false): string {
	if (!('value' in value)) return '';
	const text = value.value.trim();
	if (!text) return '';
	if (bytes(text) > 2048) return 'It’s too long';
	const tokens = portTokens(text);
	if (single && (tokens.length > 1 || text.startsWith('{'))) return 'Use one port or one range';
	if (tokens.length > 4096) return 'Use at most 4096 ports';
	return tokens.every((token) => portRange(token)) ? '' : 'Use ports like 443 or 8000:8080';
}

export function addressObjects(objects: NetworkObject[], family: Family = 'any'): NetworkObject[] {
	return objects.filter((object) => {
		if (!['Host', 'Network', 'FQDN', 'List'].includes(object.type)) return false;
		if (family === 'any') return true;
		const values = objectValues(object);
		return values.length === 0 || values.some((value) => addressFamily(value) === family);
	});
}

export function portObjects(objects: NetworkObject[]): NetworkObject[] {
	return objects.filter((object) => object.type === 'Port');
}

export function objectValues(object: NetworkObject): string[] {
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

type Ordered = { id: number; priority: number; visible: boolean };

export function ordered<T extends Ordered>(rules: T[]): T[] {
	return [...rules].sort((a, b) => a.priority - b.priority || a.id - b.id);
}

export type Position = 'end' | `before-${number}`;

function positionRule<T extends Ordered>(position: Position, rows: T[]): T | undefined {
	const id = Number(position.slice('before-'.length));
	return rows.find((rule) => rule.visible && rule.id === id);
}

export function positionPriority<T extends Ordered>(
	position: Position,
	rows: T[]
): number | undefined {
	return positionRule(position, rows)?.priority;
}

export function positionIndex<T extends Ordered>(position: Position, rows: T[]): number {
	const rule = positionRule(position, rows);
	return rule ? rows.indexOf(rule) : rows.length;
}

export function positionAfter<T extends Ordered>(rule: T, rows: T[]): Position {
	const index = rows.findIndex((entry) => entry.id === rule.id);
	const next = rows.slice(index + 1).find((entry) => entry.visible);
	return next ? `before-${next.id}` : 'end';
}

export type Move = 'top' | 'up' | 'down' | 'bottom';

export function moved<T extends Ordered>(rows: T[], id: number, move: Move): number[] | null {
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

export function validationDetail(response: APIResponse): string {
	return firewallValidationDetail(response.data)?.trim() ?? '';
}

export function firewallRequestError(
	response: APIResponse,
	fallback: string,
	messages: Record<string, string>
): string {
	const code = errorCode(response);
	if (messages[code]) return messages[code];
	if (/^[a-z0-9_]+$/.test(code)) return fallback;
	return getAPIErrorText(response, fallback);
}
