/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { storage } from '$lib';
import type { TargetSessions } from '$lib/api/iscsi/target';
import type { APIResponse } from '$lib/types/common';
import type { ISCSIConfig } from '$lib/types/iscsi/config';
import type { ISCSIInitiator, ISCSIStatus } from '$lib/types/iscsi/initiator';
import type { ISCSIAuthMethod, ISCSITarget } from '$lib/types/iscsi/target';
import type { Iface } from '$lib/types/network/iface';
import { getAPIErrorText } from '$lib/utils/http';
import { Address4, Address6 } from 'ip-address';
import { plural } from '../shared';

export type TargetsData = {
	hostname: string;
	targets: ISCSITarget[] | APIResponse;
	fresh: boolean;
	sessions: TargetSessions | APIResponse | null;
	sessionsFresh: boolean;
};

export type InitiatorsData = {
	hostname: string;
	initiators: ISCSIInitiator[] | APIResponse;
	fresh: boolean;
	status: ISCSIStatus | APIResponse | null;
	statusFresh: boolean;
};

export type SettingsData = { hostname: string };

export type AddressOption = { value: string; label: string };

type RememberedConfig = { token: string; text: string; config: ISCSIConfig | null };

const rememberedConfigs = new Map<string, RememberedConfig>();

export function rememberedConfig(hostname: string): RememberedConfig | undefined {
	const entry = rememberedConfigs.get(hostname);
	return entry && entry.token === storage.token ? entry : undefined;
}

export function rememberConfig(
	hostname: string,
	value: { text: string; config?: ISCSIConfig | null }
): void {
	const previous = rememberedConfig(hostname);
	rememberedConfigs.set(hostname, {
		token: storage.token ?? '',
		text: value.text,
		config: value.config === undefined ? (previous?.config ?? null) : value.config
	});
}

export type State = { label: string; tone: 'good' | 'muted' | 'warning'; detail?: string };

export const IQN_MAX_LENGTH = 222;
export const SYLVE_VOLUME = /^[^/@]+\/sylve\//;

export function authLabel(method: string): string {
	if (method === 'MutualCHAP') return 'Mutual CHAP';
	return method === 'CHAP' ? 'CHAP' : 'None';
}

export function authMethod(method: string): ISCSIAuthMethod {
	return method === 'CHAP' || method === 'MutualCHAP' ? method : 'None';
}

export function sessionCount(target: ISCSITarget, sessions: TargetSessions | undefined): number {
	return sessions?.[target.targetName.toLowerCase()] ?? 0;
}

export function missingVolumes(target: ISCSITarget): string[] {
	return target.luns.filter((lun) => lun.available === false).map((lun) => lun.zvol);
}

export function targetState(
	target: ISCSITarget,
	sessions: TargetSessions | undefined,
	serviceOn: boolean
): State {
	const missing = missingVolumes(target);
	if (missing.length) {
		return {
			label: 'Volume Missing',
			tone: 'warning',
			detail: `${missing.length === 1 ? `The volume ${missing[0]} is` : `The volumes ${missing.join(', ')} are`} missing or have no device. No target changes can be applied until ${missing.length === 1 ? 'it’s' : 'they’re'} back or removed.`
		};
	}
	if (!serviceOn) {
		return { label: 'Inactive', tone: 'muted', detail: 'The iSCSI service is turned off' };
	}
	if (target.portals.length === 0) {
		return {
			label: 'No Portals',
			tone: 'warning',
			detail: 'Initiators can’t reach it. Add a portal.'
		};
	}
	if (target.luns.length === 0) {
		return { label: 'No Volumes', tone: 'warning', detail: 'It doesn’t share any volumes yet' };
	}
	const count = sessionCount(target, sessions);
	return count
		? { label: plural(count, 'Session'), tone: 'good' }
		: { label: 'Idle', tone: 'muted' };
}

export function initiatorSession(
	initiator: ISCSIInitiator,
	status: ISCSIStatus | undefined
): string {
	return status?.[initiator.targetName] ?? status?.[initiator.targetName.toLowerCase()] ?? '';
}

export function initiatorState(initiator: ISCSIInitiator, status: ISCSIStatus | undefined): State {
	if (!status) return { label: 'Unknown', tone: 'muted' };
	const session = initiatorSession(initiator, status);
	if (!session) return { label: 'Not Connected', tone: 'muted' };
	if (session === 'Connected') return { label: 'Connected', tone: 'good' };
	return {
		label: session,
		tone: 'warning',
		detail:
			'The session isn’t up. FreeBSD keeps retrying; check the address, IQN and CHAP settings.'
	};
}

export function slug(value: string): string {
	return value
		.trim()
		.toLowerCase()
		.replace(/[^a-z0-9.-]+/g, '-')
		.replace(/^[-.]+|[-.]+$/g, '');
}

export function suggestedIQN(hostname: string, name: string, now = new Date()): string {
	const month = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}`;
	return `iqn.${month}.io.sylve:${slug(hostname) || 'node'}.${slug(name)}`;
}

const IQN = /^iqn\.\d{4}-\d{2}\.[a-z0-9-]+(\.[a-z0-9-]+)*(:[a-z0-9.:-]*)?$/i;
const EUI = /^eui\.[0-9a-f]{16}$/i;
const NAA = /^naa\.([0-9a-f]{16}|[0-9a-f]{32})$/i;

export function iqnProblem(value: string, required = true): string {
	const name = value.trim();
	if (!name) return required ? 'Enter an IQN' : '';
	if (name.length > IQN_MAX_LENGTH) return `Use at most ${IQN_MAX_LENGTH} characters`;
	if (!IQN.test(name) && !EUI.test(name) && !NAA.test(name)) {
		return 'Use a name like iqn.2026-11.com.example:disk';
	}
	return '';
}

export function nameProblem(value: string): string {
	const name = slug(value);
	if (!value.trim()) return 'Enter a name';
	return name ? '' : 'Use letters, digits, dots or hyphens';
}

function quotedProblem(value: string, max: number): string {
	if (new TextEncoder().encode(value).length > max) return `Use at most ${max} bytes`;
	return /["\p{Cc}\u2028\u2029]/u.test(value) ? 'Remove quotes and control characters' : '';
}

export function aliasProblem(value: string): string {
	return quotedProblem(value.trim(), 255);
}

export function chapUserProblem(value: string): string {
	if (!value.trim()) return 'Enter a user name';
	return quotedProblem(value.trim(), 255);
}

export function chapSecretProblem(value: string, keepable: boolean): string {
	if (!value) return keepable ? '' : 'Enter a secret';
	if (value.length < 12 || value.length > 16) return 'Use 12 to 16 characters';
	return /^[\x20-\x21\x23-\x7e]+$/.test(value) ? '' : 'Use printable ASCII without quotes';
}

export function portalAddressProblem(value: string): string {
	let address = value.trim();
	if (!address) return 'Enter an address';
	if (address.startsWith('[') && address.endsWith(']')) address = address.slice(1, -1);
	const [ip, zone, extra] = address.split('%');
	if (extra !== undefined || ip.includes('/')) return 'Use a single IP address';
	try {
		if (ip.includes(':')) {
			const parsed = new Address6(ip);
			if (parsed.isMapped4()) return 'Use the plain IPv4 address';
			if (parsed.isLinkLocal() && !zone) return 'Add the interface, like fe80::1%em0';
			if (!parsed.isLinkLocal() && zone !== undefined) {
				return 'Only link-local addresses take an interface';
			}
			return '';
		}
		new Address4(ip);
		return zone === undefined ? '' : 'Only link-local addresses take an interface';
	} catch {
		return 'Use an IP address';
	}
}

export function portProblem(value: string): string {
	const port = Number(value.trim());
	return /^\d+$/.test(value.trim()) && port >= 1 && port <= 65535
		? ''
		: 'Use a port from 1 to 65535';
}

export function portalKey(address: string, port: string | number): string {
	const host = address.trim().replace(/^\[(.*)\]$/, '$1');
	let normalized = host;
	try {
		const [ip, zone] = host.split('%');
		normalized = ip.includes(':') ? new Address6(ip).correctForm() : new Address4(ip).correctForm();
		if (zone) normalized += `%${zone}`;
	} catch {
		normalized = host.toLowerCase();
	}
	return `${normalized}|${Number(port) || 3260}`;
}

export function sharedPortals(targets: ISCSITarget[]): { address: string; port: number }[] {
	const unique = new Map<string, { address: string; port: number }>();
	for (const target of targets) {
		for (const portal of target.portals) {
			unique.set(portalKey(portal.address, portal.port), {
				address: portal.address,
				port: portal.port
			});
		}
	}
	return unique.size ? [...unique.values()] : [{ address: '0.0.0.0', port: 3260 }];
}

export function volumeOwners(targets: ISCSITarget[]): Record<string, string> {
	const owners: Record<string, string> = {};
	for (const target of targets) for (const lun of target.luns) owners[lun.zvol] = target.targetName;
	return owners;
}

export function portalAddressOptions(ifaces: Iface[]): AddressOption[] {
	const options = new Map<string, AddressOption>();
	for (const iface of ifaces) {
		const label = iface.description.trim()
			? `${iface.description.trim()} (${iface.name})`
			: iface.name;
		for (const { ip } of [...(iface.ipv4 ?? []), ...(iface.ipv6 ?? [])]) {
			const address = ip.split('/')[0];
			const value =
				/^fe80:/i.test(address) && !address.includes('%') ? `${address}%${iface.name}` : address;
			if (!portalAddressProblem(value) && !options.has(value)) options.set(value, { value, label });
		}
	}
	return [...options.values()].sort((a, b) => a.label.localeCompare(b.label));
}

export function formatPortal(address: string, port: number): string {
	return `${address.includes(':') && !address.startsWith('[') ? `[${address}]` : address}:${port}`;
}

export function nicknameProblem(value: string): string {
	const name = value.trim();
	if (!name) return 'Enter a nickname';
	if (name.length > 128) return 'Use at most 128 characters';
	return /^[\x21-\x7e]+$/.test(name) && !/[{};#"'\\=]/.test(name)
		? ''
		: 'Remove spaces and { } ; # " \' \\ =';
}

export function targetAddressProblem(value: string): string {
	const address = value.trim();
	if (!address) return 'Enter an address';
	const bracketed = address.match(/^\[([^\]]+)\](?::(\d+))?$/);
	if (bracketed) {
		try {
			new Address6(bracketed[1]);
		} catch {
			return 'Use an IP address or host name, optionally with a port';
		}
		return bracketed[2] === undefined ? '' : portProblem(bracketed[2]);
	}
	const colons = address.split(':').length - 1;
	if (colons > 1) {
		try {
			new Address6(address);
			return '';
		} catch {
			return 'Put IPv6 addresses in brackets, like [2001:db8::10]:3260';
		}
	}
	const [host, port] = address.split(':');
	if (port !== undefined && portProblem(port)) return 'Use a port from 1 to 65535';
	return /^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*\.?$/i.test(host) &&
		host.length <= 253
		? ''
		: 'Use an IP address or host name, optionally with a port';
}

export function pendingApply(response: APIResponse): boolean {
	return response.message === 'iscsi_configuration_saved_apply_pending';
}

export function errorCode(response: Pick<APIResponse, 'message' | 'error'>): string {
	const message = typeof response.message === 'string' ? response.message : '';
	return message.split(':')[0].trim();
}

const CHAP_SECRET = 'Use 12 to 16 characters';
const QUOTED = 'Remove quotes and control characters';
const BARE = 'Remove spaces and { } ; # " \' \\ =';

const FIELD_ERRORS: Record<string, [string, string]> = {
	target_name_required: ['targetName', 'Enter an IQN'],
	target_name_too_long: ['targetName', `Use at most ${IQN_MAX_LENGTH} characters`],
	target_name_contains_invalid_characters: ['targetName', BARE],
	target_with_name_exists: ['targetName', 'Another target uses this IQN'],
	alias_too_long: ['alias', 'Use at most 255 bytes'],
	alias_contains_invalid_characters: ['alias', QUOTED],
	chap_name_and_secret_required_for_chap: ['chapName', 'Enter a user name and secret'],
	chap_name_and_secret_required_for_mutual_chap: ['chapName', 'Enter a user name and secret'],
	mutual_chap_name_and_secret_required_for_mutual_chap: [
		'mutualChapName',
		'Enter a user name and secret'
	],
	tgt_chap_name_and_secret_required_for_mutual_chap: [
		'mutualChapName',
		'Enter a user name and secret'
	],
	chap_name_too_long: ['chapName', 'Use at most 255 bytes'],
	chap_name_contains_invalid_characters: ['chapName', QUOTED],
	mutual_chap_name_too_long: ['mutualChapName', 'Use at most 255 bytes'],
	mutual_chap_name_contains_invalid_characters: ['mutualChapName', QUOTED],
	tgt_chap_name_too_long: ['mutualChapName', 'Use at most 255 bytes'],
	tgt_chap_name_contains_invalid_characters: ['mutualChapName', QUOTED],
	chap_secret_must_be_12_to_16_characters: ['chapSecret', CHAP_SECRET],
	chap_secret_contains_invalid_characters: ['chapSecret', 'Use printable ASCII without quotes'],
	mutual_chap_secret_must_be_12_to_16_characters: ['mutualChapSecret', CHAP_SECRET],
	mutual_chap_secret_contains_invalid_characters: [
		'mutualChapSecret',
		'Use printable ASCII without quotes'
	],
	tgt_chap_secret_must_be_12_to_16_characters: ['mutualChapSecret', CHAP_SECRET],
	tgt_chap_secret_contains_invalid_characters: [
		'mutualChapSecret',
		'Use printable ASCII without quotes'
	],
	invalid_auth_method: ['authMethod', 'Choose None, CHAP or Mutual CHAP'],
	portal_address_required: ['portals', 'Enter an address for each portal'],
	portal_address_must_be_an_ip_address: ['portals', 'Use IP addresses, not host names'],
	portal_ipv4_mapped_ipv6_not_supported: ['portals', 'Use plain IPv4 addresses'],
	portal_port_must_be_between_1_and_65535: ['portals', 'Use ports from 1 to 65535'],
	portal_ipv6_interface_zone_required: ['portals', 'Link-local addresses need an interface'],
	portal_ipv6_interface_zone_unknown: ['portals', 'That interface doesn’t exist on this node'],
	portal_ipv6_zone_not_allowed: ['portals', 'Only link-local addresses take an interface'],
	portal_already_exists: ['portals', 'Each portal can be listed once'],
	portal_group_hash_collision: ['portals', 'Two portals collide internally; change one of them'],
	portal_listener_overlap: [
		'portals',
		'An All Addresses portal can’t share a port with a specific address, on this or another target'
	],
	iscsi_listener_normalization_requires_stop: [
		'portals',
		'Turn off the iSCSI service before changing how this portal is written'
	],
	zvol_required: ['luns', 'Choose a volume for each LUN'],
	zvol_too_long: ['luns', 'A volume name is too long'],
	invalid_zvol: ['luns', 'A volume name isn’t valid'],
	zvol_already_in_use: ['luns', 'Another target already shares one of these volumes'],
	zvol_backing_not_available: ['luns', 'A new volume has no device. Check its volume mode.'],
	lun_number_must_be_non_negative: ['luns', 'Use LUN numbers from 0 to 1023'],
	lun_number_must_be_between_0_and_1023: ['luns', 'Use LUN numbers from 0 to 1023'],
	lun_number_already_in_use: ['luns', 'Each LUN number can be used once'],
	nickname_required: ['nickname', 'Enter a nickname'],
	nickname_too_long: ['nickname', 'Use at most 128 characters'],
	nickname_contains_invalid_characters: ['nickname', BARE],
	initiator_with_nickname_exists: ['nickname', 'Another initiator uses this nickname'],
	target_address_required: ['targetAddress', 'Enter an address'],
	invalid_target_address: ['targetAddress', 'Use an IP address or host name'],
	target_port_must_be_between_1_and_65535: ['targetAddress', 'Use a port from 1 to 65535'],
	initiator_name_too_long: ['initiatorName', `Use at most ${IQN_MAX_LENGTH} characters`],
	initiator_name_contains_invalid_characters: ['initiatorName', BARE]
};

const REQUEST_ERRORS: Record<string, string> = {
	target_not_found: 'The target no longer exists.',
	target_has_active_connections: 'Initiators are connected to it. Disconnect them first.',
	failed_to_check_target_sessions: 'Its sessions couldn’t be checked. Try again.',
	invalid_stored_target_configuration:
		'It conflicts with the saved target configuration. Check Settings.',
	stored_extra_config_conflict: 'It conflicts with the extra target configuration in Settings.',
	invalid_stored_extra_config: 'The extra target configuration in Settings isn’t valid.',
	initiator_not_found: 'The initiator no longer exists.',
	initiator_in_use_by_zfs_pool: 'A ZFS pool uses its disks. Export the pool first.',
	unable_to_verify_initiator_not_in_use:
		'Sylve couldn’t check whether a ZFS pool uses its disks. Try again.',
	failed_to_remove_iscsi_session:
		'Its session couldn’t be closed first. If it isn’t connected, connect it once and try again.',
	failed_to_connect_initiator: 'It couldn’t be connected.'
};

export function fieldError(response: APIResponse): { field: string; message: string } | null {
	const entry = FIELD_ERRORS[errorCode(response)];
	return entry ? { field: entry[0], message: entry[1] } : null;
}

export function requestError(response: APIResponse, fallback: string): string {
	const code = errorCode(response);
	const field = FIELD_ERRORS[code];
	if (field) return `${field[1]}.`;
	return REQUEST_ERRORS[code] ?? getAPIErrorText(response, fallback);
}

const CONFIG_REASONS: Record<string, string> = {
	extra_config_too_large: 'It’s larger than 256 KiB',
	iscsi_request_too_large: 'It’s larger than 256 KiB',
	extra_config_listener_overlap: 'Listeners overlap. Use separate addresses or ports',
	extra_config_invalid_listener:
		'Use a literal IP address and a valid port. Link-local IPv6 needs an interface name',
	extra_config_reserved_group: 'The names default, pg-* and ag-* are reserved for Sylve',
	extra_config_reserved_option: 'This option is managed by Sylve',
	extra_config_target_name_conflict: 'A target with this name is managed by Sylve',
	extra_config_duplicate_name: 'This name is defined twice',
	extra_config_explicit_group_required: 'Each target or controller needs its own listener group',
	extra_config_unknown_listener_group: 'Define the referenced portal or transport group first',
	extra_config_unknown_auth_group: 'Define the referenced auth group first',
	extra_config_unknown_lun: 'Define the referenced LUN first',
	extra_config_invalid_backing: 'Check the backing path, backend, size and block size',
	extra_config_native_field_too_long:
		'Use at most 16 bytes for a serial number and 64 bytes for a device ID',
	extra_config_unobservable_value: 'Sylve can’t check this name, path or option',
	extra_config_unsupported_stanza: 'This section isn’t supported',
	extra_config_unsupported_clause: 'This setting isn’t supported',
	extra_config_native_validation_failed: 'ctld rejected the merged configuration',
	invalid_native_config_token: 'This line has a syntax error',
	invalid_native_config_quote: 'A quote isn’t closed',
	invalid_extra_config_syntax: 'This line has a syntax error',
	iscsi_listener_normalization_requires_stop:
		'Turn off the iSCSI service before changing how an existing listener is written',
	invalid_managed_target_configuration: 'A target managed by Sylve can’t be configured',
	invalid_target_configuration:
		'A target can’t be configured. Check that every target’s volumes exist'
};

export function configProblem(code: string | null, line: number | null): string {
	const reason = configReason(code);
	return line ? `Line ${line}: ${reason}` : reason;
}

export function targetServiceState(config: ISCSIConfig): {
	label: string;
	tone: string;
	detail: string;
} {
	switch (config.applyStatus) {
		case 'checked':
			return {
				label: 'Running',
				tone: 'bg-emerald-500',
				detail: 'ctld is sharing the saved targets.'
			};
		case 'disabled':
			return {
				label: 'Off',
				tone: 'bg-muted-foreground/50',
				detail: 'The iSCSI service is turned off, so no targets are shared. Turn it on in Services.'
			};
		case 'invalid':
			return {
				label: 'Invalid',
				tone: 'bg-destructive',
				detail: `${configProblem(config.reasonCode, config.lineNumber)}.`
			};
	}
	if (config.reasonCode === 'target_service_stopped') {
		return {
			label: 'Not Running',
			tone: 'bg-amber-500',
			detail:
				'ctld isn’t running, so no targets are shared. Saving a target or these settings starts it again.'
		};
	}
	if (config.reasonCode === 'target_stop_pending') {
		return {
			label: 'Still Running',
			tone: 'bg-amber-500',
			detail: 'The iSCSI service is off, but ctld is still running and sharing targets.'
		};
	}
	return {
		label: 'Out of Date',
		tone: 'bg-amber-500',
		detail:
			'ctld isn’t running the saved targets. Saving a target or these settings applies them again.'
	};
}

export function configReason(
	code: string | null | undefined,
	fallback = 'Check the syntax and values'
): string {
	if (!code) return '';
	return CONFIG_REASONS[code] ?? fallback;
}
