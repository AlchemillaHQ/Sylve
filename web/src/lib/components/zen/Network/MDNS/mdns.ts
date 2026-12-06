/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { getInterfaces } from '$lib/api/network/iface';
import { getMdnsRecords, getMdnsSettings } from '$lib/api/network/mdns';
import { getSwitches } from '$lib/api/network/switch';
import { canReadHost } from '$lib/stores/permissions.svelte';
import type { APIResponse } from '$lib/types/common';
import { IfaceSchema, type Iface } from '$lib/types/network/iface';
import type { MdnsRecordWithManaged, MdnsSettings } from '$lib/types/network/mdns';
import { SwitchListSchema, type SwitchList } from '$lib/types/network/switch';
import { SEVEN_DAYS } from '$lib/utils';
import { APIRequestError, cachedFetch, getAPIErrorText } from '$lib/utils/http';
import { errorCode } from '../../Shares/shared';
import { firewallInterfaceChoices } from '../Firewall/rules';

export type MdnsData = {
	hostname: string;
	settings: MdnsSettings | APIResponse;
	records: MdnsRecordWithManaged[] | APIResponse | null;
	interfaces: Iface[] | APIResponse | null;
	switches: SwitchList | APIResponse | null;
};

export async function result<T>(request: Promise<T>): Promise<T | APIResponse> {
	try {
		return await request;
	} catch (error) {
		if (error instanceof APIRequestError) return error.response;
		throw error;
	}
}

const DENIED: APIResponse = { status: 'error', message: 'denied', error: 'permission_denied' };

export async function loadMdns(
	node: string,
	withRecords: boolean
): Promise<MdnsData & { zen: true; denied: boolean }> {
	if (!(await canReadHost(node))) {
		return {
			zen: true,
			denied: true,
			hostname: node,
			settings: DENIED,
			records: null,
			interfaces: null,
			switches: null
		};
	}
	const options = { hostname: node };
	const [settings, records, interfaces, switches] = await Promise.all([
		result(getMdnsSettings(options)),
		withRecords ? result(getMdnsRecords(options)) : null,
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
	return { zen: true, denied: false, hostname: node, settings, records, interfaces, switches };
}

export type InterfaceChoice = ReturnType<typeof firewallInterfaceChoices>[number];

export function interfaceChoices(
	interfaces: Iface[],
	switches: SwitchList | null,
	current: string[]
): InterfaceChoice[] {
	const ports = new Set(
		interfaces.flatMap((iface) => (iface.bridgeMembers ?? []).map((member) => member.name))
	);
	return firewallInterfaceChoices(interfaces, switches, current).filter(
		(choice) => !ports.has(choice.value) || current.includes(choice.value)
	);
}

export function splitInterfaces(value: string): string[] {
	return [
		...new Set(
			value
				.split(',')
				.map((name) => name.trim())
				.filter(Boolean)
		)
	];
}

const HOSTNAME = /^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?$/;

export function hostnameIssue(value: string): string {
	const hostname = value.trim();
	if (!hostname) return '';
	if (/\.local\.?$/i.test(hostname)) return 'Leave out .local';
	if (hostname.includes('.')) return 'Use one name without dots';
	return HOSTNAME.test(hostname) ? '' : 'Use letters, digits and hyphens';
}

export function advertisedName(settings: MdnsSettings): string {
	return settings.hostname || settings.systemHostname;
}

export const SERVICE_TYPES = [
	{ type: '_http._tcp', label: 'Website', port: 80 },
	{ type: '_https._tcp', label: 'Secure Website', port: 443 },
	{ type: '_ssh._tcp', label: 'SSH', port: 22 },
	{ type: '_sftp-ssh._tcp', label: 'SFTP', port: 22 },
	{ type: '_smb._tcp', label: 'SMB File Sharing', port: 445 },
	{ type: '_nfs._tcp', label: 'NFS', port: 2049 },
	{ type: '_afpovertcp._tcp', label: 'AFP File Sharing', port: 548 },
	{ type: '_webdav._tcp', label: 'WebDAV', port: 80 },
	{ type: '_ftp._tcp', label: 'FTP', port: 21 },
	{ type: '_ipp._tcp', label: 'Printer (IPP)', port: 631 },
	{ type: '_ipps._tcp', label: 'Secure Printer (IPPS)', port: 631 },
	{ type: '_pdl-datastream._tcp', label: 'Printer (Raw)', port: 9100 },
	{ type: '_printer._tcp', label: 'Printer (LPD)', port: 515 },
	{ type: '_rfb._tcp', label: 'Screen Sharing (VNC)', port: 5900 },
	{ type: '_rdp._tcp', label: 'Remote Desktop', port: 3389 },
	{ type: '_mqtt._tcp', label: 'MQTT', port: 1883 },
	{ type: '_device-info._tcp', label: 'Device Info', port: 9 },
	{ type: '_adisk._tcp', label: 'Time Machine', port: 9 }
];

export function serviceLabel(type: string): string {
	return SERVICE_TYPES.find((entry) => entry.type === type.toLowerCase())?.label ?? '';
}

export type RecordDraft = {
	name: string;
	type: string;
	port: string;
	txt: string;
	interfaces: string[];
};

export type RecordField = 'name' | 'type' | 'port' | 'txt' | 'interfaces';

export function recordDraft(record?: MdnsRecordWithManaged): RecordDraft {
	return {
		name: record?.name ?? '',
		type: record?.type ?? '',
		port: record ? String(record.port) : '',
		txt: txtEntries(record?.txt ?? {}).join('\n'),
		interfaces: record ? splitInterfaces(record.interfaces) : []
	};
}

function txtLines(value: string): string[] {
	return value
		.split('\n')
		.map((line) => line.trim())
		.filter(Boolean);
}

export function txtEntries(txt: Record<string, string>): string[] {
	return Object.entries(txt)
		.sort(([a], [b]) => a.localeCompare(b))
		.map(([key, value]) => `${key}=${value}`);
}

function txtMap(value: string): Record<string, string> {
	const txt: Record<string, string> = {};
	for (const line of txtLines(value)) {
		const index = line.indexOf('=');
		txt[line.slice(0, index).trim()] = line.slice(index + 1).trim();
	}
	return txt;
}

export function recordRequest(draft: RecordDraft) {
	return {
		name: draft.name.trim(),
		type: draft.type.trim().toLowerCase(),
		port: Number(draft.port),
		txt: txtMap(draft.txt),
		interfaces: draft.interfaces.join(',')
	};
}

const encoder = new TextEncoder();
const bytes = (value: string) => encoder.encode(value).length;

function txtIssue(value: string): string {
	const keys = new Set<string>();
	let total = 0;
	for (const line of txtLines(value)) {
		const index = line.indexOf('=');
		const key = index < 0 ? line : line.slice(0, index).trim();
		if (index < 1 || !key) return `${line} isn’t like key=value`;
		if (!/^[\x20-\x3c\x3e-\x7e]+$/.test(key)) return `${key} has characters keys can’t use`;
		if (keys.has(key.toLowerCase())) return `${key} appears twice`;
		keys.add(key.toLowerCase());
		const entry = bytes(`${key}=${line.slice(index + 1).trim()}`);
		if (entry > 255) return `${key} is longer than 255 bytes`;
		total += entry + 1;
	}
	return total > 1300 ? 'Use at most 1300 bytes in total' : '';
}

const SERVICE_TYPE = /^_([a-z0-9](?:[a-z0-9-]{0,13}[a-z0-9])?)\._(tcp|udp)$/;

function typeIssue(value: string): string {
	const type = value.trim().toLowerCase();
	if (!type) return 'Required';
	const match = SERVICE_TYPE.exec(type);
	if (!match) {
		return /^_[^.]{16,}\._(tcp|udp)$/.test(type)
			? 'Use at most 15 characters before ._tcp'
			: 'Use a type like _http._tcp';
	}
	if (match[1].includes('--') || !/[a-z]/.test(match[1])) return 'Use a type like _http._tcp';
	return '';
}

export function recordProblems(
	draft: RecordDraft,
	records: MdnsRecordWithManaged[],
	id?: number
): Partial<Record<RecordField, string>> {
	const name = draft.name.trim();
	const type = draft.type.trim().toLowerCase();
	const port = draft.port.trim();
	const same = records.find(
		(record) =>
			!(record.id === id && !record.managed) &&
			record.name.toLowerCase() === name.toLowerCase() &&
			record.type.toLowerCase() === type
	);
	return {
		name: !name
			? 'Required'
			: /\p{Cc}/u.test(name)
				? 'Use text without control characters'
				: bytes(name) > 63
					? 'Use at most 63 bytes'
					: same?.managed
						? 'Samba already advertises this name and type'
						: same
							? 'Another record has this name and type'
							: '',
		type: typeIssue(type),
		port: !port
			? 'Required'
			: !/^\d+$/.test(port) || Number(port) < 1 || Number(port) > 65535
				? 'Use 1–65535'
				: '',
		txt: txtIssue(draft.txt),
		interfaces: ''
	};
}

export const RECORD_ERRORS: Record<string, { field: RecordField; message: string }> = {
	mdns_record_name_required: { field: 'name', message: 'Required' },
	mdns_record_name_invalid: { field: 'name', message: 'Use text without control characters' },
	mdns_record_name_too_long: { field: 'name', message: 'Use at most 63 bytes' },
	mdns_record_conflict: { field: 'name', message: 'Another record has this name and type' },
	mdns_record_managed_conflict: {
		field: 'name',
		message: 'Samba already advertises this name and type'
	},
	mdns_record_type_invalid: { field: 'type', message: 'Use a type like _http._tcp' },
	mdns_record_port_invalid: { field: 'port', message: 'Use 1–65535' },
	mdns_record_txt_key_invalid: { field: 'txt', message: 'A key has characters keys can’t use' },
	mdns_record_txt_key_duplicate: { field: 'txt', message: 'A key appears twice' },
	mdns_record_txt_entry_too_long: { field: 'txt', message: 'An entry is longer than 255 bytes' },
	mdns_record_txt_too_long: { field: 'txt', message: 'Use at most 1300 bytes in total' },
	mdns_interface_not_found: { field: 'interfaces', message: 'One is no longer on this node' },
	mdns_interface_layer2_only: {
		field: 'interfaces',
		message: 'A layer 2 only switch can’t be used'
	}
};

export type SettingsField = 'hostname' | 'interfaces';

export const SETTINGS_ERRORS: Record<string, { field: SettingsField; message: string }> = {
	mdns_hostname_invalid: { field: 'hostname', message: 'Use letters, digits and hyphens' },
	mdns_interface_not_found: { field: 'interfaces', message: 'One is no longer on this node' },
	mdns_interface_layer2_only: {
		field: 'interfaces',
		message: 'A layer 2 only switch can’t be used'
	}
};

export const NOT_FOUND = 'mdns_record_not_found';

export function requestError(response: APIResponse, fallback: string): string {
	const code = errorCode(response);
	if (code === NOT_FOUND) return 'The record no longer exists.';
	const detail = RECORD_ERRORS[code] ?? SETTINGS_ERRORS[code];
	if (detail) return `${detail.message}.`;
	return getAPIErrorText(response, fallback);
}

export type Tone = 'good' | 'idle' | 'bad' | 'off';

export function recordStatus(
	record: MdnsRecordWithManaged,
	records: MdnsRecordWithManaged[],
	running: boolean
): { label: string; tone: Tone } {
	if (record.active && record.advertisedName) {
		return { label: `Advertised as ${record.advertisedName}`, tone: 'idle' };
	}
	if (record.active && record.missingInterfaces.length) {
		return { label: `${record.missingInterfaces.join(', ')} missing`, tone: 'idle' };
	}
	if (record.active) return { label: 'Advertising', tone: 'good' };
	if (!running) return { label: 'Not Advertising', tone: 'bad' };
	const shadowed = records.some(
		(other) =>
			other !== record &&
			other.active &&
			other.name.toLowerCase() === record.name.toLowerCase() &&
			other.type.toLowerCase() === record.type.toLowerCase()
	);
	return { label: shadowed ? 'Samba Advertises It' : 'Not Advertising', tone: 'off' };
}
