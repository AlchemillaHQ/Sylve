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
import type { Iface } from '$lib/types/network/iface';
import type { NetworkObject } from '$lib/types/network/object';
import type {
	StaticRoute,
	StaticRouteSuggestion,
	StaticRouteUpsertRequest
} from '$lib/types/network/route';
import type { SwitchList } from '$lib/types/network/switch';
import { getAPIErrorText } from '$lib/utils/http';
import { isValidIPv4, isValidUnmappedIPv6 } from '$lib/utils/string';
import { errorCode } from '../../Shares/shared';
import { interfaceKind } from '../Interfaces/interfaces';

export type RoutesData = {
	hostname: string;
	routes: StaticRoute[] | APIResponse;
	interfaces: Iface[] | APIResponse;
	switches: SwitchList | APIResponse | null;
	fresh: { routes: boolean; interfaces: boolean; switches: boolean };
};

type Family = StaticRoute['family'];
export type Target = { objectId: number } | { value: string };

export type Draft = {
	family: Family;
	name: string;
	description: string;
	enabled: boolean;
	fib: number;
	destinationType: StaticRoute['destinationType'];
	destination: Target;
	nextHopMode: StaticRoute['nextHopMode'];
	gateway: Target;
	zone: string;
	iface: string;
};

export type Field = 'name' | 'description' | 'destination' | 'gateway' | 'zone' | 'iface' | 'fib';

function target(objectId: number | null, raw: string, effective: string): Target {
	return objectId !== null ? { objectId } : { value: raw || effective };
}

export function draftFrom(route?: StaticRoute): Draft {
	if (!route) {
		return {
			family: 'inet',
			name: '',
			description: '',
			enabled: true,
			fib: 0,
			destinationType: 'network',
			destination: { value: '' },
			nextHopMode: 'gateway',
			gateway: { value: '' },
			zone: '',
			iface: ''
		};
	}
	return {
		family: route.family,
		name: route.name,
		description: route.description,
		enabled: route.enabled,
		fib: route.fib,
		destinationType: route.destinationType,
		destination: target(route.destinationObjId, route.destinationRaw, route.destination),
		nextHopMode: route.nextHopMode,
		gateway: target(route.gatewayObjId, route.gatewayRaw, route.gateway),
		zone: route.gatewayZone,
		iface: route.interface
	};
}

export function draftFromSuggestion(suggestion: StaticRouteSuggestion): Draft {
	return {
		family: suggestion.family,
		name: suggestion.name,
		description: suggestion.description,
		enabled: suggestion.enabled,
		fib: suggestion.fib,
		destinationType: suggestion.destinationType,
		destination: { value: suggestion.destination },
		nextHopMode: suggestion.nextHopMode,
		gateway: { value: suggestion.gateway },
		zone: suggestion.gatewayZone,
		iface: suggestion.interface
	};
}

export function targetValue(value: Target, objects: Map<number, NetworkObject>): string {
	if ('value' in value) return value.value.trim();
	return objects.get(value.objectId)?.entries?.[0]?.value ?? '';
}

function hostPart(value: string): string {
	return value.split('/')[0] ?? '';
}

export function familyOf(value: string): Family | null {
	const host = hostPart(value.trim());
	if (isValidIPv4(host)) return 'inet';
	if (isValidUnmappedIPv6(host)) return 'inet6';
	return null;
}

export function isLinkLocal(value: string): boolean {
	return /^fe[89ab][0-9a-f]:/i.test(value.trim());
}

export function request(
	draft: Draft,
	objects: Map<number, NetworkObject>
): StaticRouteUpsertRequest {
	const gatewayMode = draft.nextHopMode === 'gateway';
	const destination = targetValue(draft.destination, objects);
	const gateway = targetValue(draft.gateway, objects);
	const family = familyOf(destination) ?? familyOf(gateway) ?? draft.family;
	const destinationRaw = 'value' in draft.destination ? destination : '';
	const gatewayRaw = gatewayMode && 'value' in draft.gateway ? gateway : '';
	const unresolved = 'objectId' in draft.gateway && !gateway;
	return {
		name: draft.name.trim(),
		description: draft.description.trim(),
		enabled: draft.enabled,
		fib: draft.fib,
		destinationType: draft.destinationType,
		destination: destinationRaw,
		destinationRaw,
		destinationObjId: 'objectId' in draft.destination ? draft.destination.objectId : null,
		family,
		nextHopMode: draft.nextHopMode,
		gateway: gatewayRaw,
		gatewayRaw,
		gatewayObjId: gatewayMode && 'objectId' in draft.gateway ? draft.gateway.objectId : null,
		gatewayZone:
			gatewayMode && (unresolved || (family === 'inet6' && isLinkLocal(gateway)))
				? draft.zone.trim()
				: '',
		interface: gatewayMode ? '' : draft.iface.trim()
	};
}

export function routeRequest(route: StaticRoute, enabled: boolean): StaticRouteUpsertRequest {
	const gatewayMode = route.nextHopMode === 'gateway';
	const destinationRaw =
		route.destinationObjId === null ? route.destinationRaw || route.destination : '';
	const gatewayRaw =
		gatewayMode && route.gatewayObjId === null ? route.gatewayRaw || route.gateway : '';
	return {
		name: route.name,
		description: route.description,
		enabled,
		fib: route.fib,
		destinationType: route.destinationType,
		destination: destinationRaw,
		destinationRaw,
		destinationObjId: route.destinationObjId,
		family: route.family,
		nextHopMode: route.nextHopMode,
		gateway: gatewayRaw,
		gatewayRaw,
		gatewayObjId: gatewayMode ? route.gatewayObjId : null,
		gatewayZone: gatewayMode ? route.gatewayZone : '',
		interface: gatewayMode ? '' : route.interface
	};
}

function bytes(value: string): number {
	return new TextEncoder().encode(value).length;
}

export function problems(
	draft: Draft,
	objects: Map<number, NetworkObject>
): Partial<Record<Field, string>> {
	const destination = targetValue(draft.destination, objects);
	const destinationFamily = familyOf(destination);
	const gateway = targetValue(draft.gateway, objects);
	const gatewayMode = draft.nextHopMode === 'gateway';
	const host = draft.destinationType === 'host';
	let destinationIssue = '';
	if ('value' in draft.destination) {
		if (!destination) destinationIssue = 'Required';
		else if (host && destination.includes('/'))
			destinationIssue = 'Leave out the prefix for a host';
		else if (!host && !destination.includes('/'))
			destinationIssue = 'Use CIDR form like 10.0.0.0/24';
		else if (!destinationFamily || (!host && !validPrefix(destination))) {
			destinationIssue = host ? 'It isn’t an IP address' : 'It isn’t a network';
		}
	}
	let gatewayIssue = '';
	if (gatewayMode) {
		const gatewayFamily = familyOf(gateway);
		const typed = 'value' in draft.gateway;
		if (typed && !gateway) gatewayIssue = 'Required';
		else if (typed && (gateway.includes('%') || gateway.includes('/'))) {
			gatewayIssue = gateway.includes('%')
				? 'Pick the scope below instead of %'
				: 'Leave out the prefix';
		} else if (typed && !gatewayFamily) gatewayIssue = 'It isn’t an IP address';
		else if (gatewayFamily && destinationFamily && gatewayFamily !== destinationFamily) {
			gatewayIssue =
				destinationFamily === 'inet' ? 'Use an IPv4 gateway here' : 'Use an IPv6 gateway here';
		}
	}
	const scoped = gatewayMode && familyOf(gateway) === 'inet6' && isLinkLocal(gateway);
	return {
		name: !draft.name.trim()
			? 'Required'
			: bytes(draft.name.trim()) > 128
				? 'Use at most 128 bytes'
				: '',
		description: bytes(draft.description.trim()) > 2048 ? 'Use at most 2048 bytes' : '',
		destination: destinationIssue,
		gateway: gatewayIssue,
		zone: scoped && !draft.zone.trim() ? 'Needed for an fe80:: gateway' : '',
		iface: !gatewayMode && !draft.iface.trim() ? 'Required' : ''
	};
}

function validPrefix(value: string): boolean {
	const [host, bits, ...rest] = value.trim().split('/');
	if (rest.length || bits === undefined || !/^\d{1,3}$/.test(bits)) return false;
	const family = familyOf(host);
	return family !== null && Number(bits) <= (family === 'inet' ? 32 : 128);
}

export function destinationObjects(
	objects: NetworkObject[],
	type: Draft['destinationType']
): NetworkObject[] {
	return objects.filter(
		(object) =>
			object.type === (type === 'host' ? 'Host' : 'Network') &&
			object.entries?.length === 1 &&
			familyOf(object.entries[0].value) !== null
	);
}

export function gatewayObjects(objects: NetworkObject[], family: Family | null): NetworkObject[] {
	return objects.filter(
		(object) =>
			object.type === 'Host' &&
			object.entries?.length === 1 &&
			(family === null
				? familyOf(object.entries[0].value) !== null
				: familyOf(object.entries[0].value) === family)
	);
}

type InterfaceChoice = { value: string; label: string; detail: string; blocked: string };

export function interfaceChoices(
	interfaces: Iface[],
	switches: SwitchList | null,
	current: string[]
): InterfaceChoice[] {
	const byName = new Map(interfaces.map((iface) => [iface.name, iface]));
	const choices = new Map<string, InterfaceChoice>();
	for (const sw of switches?.standard ?? []) {
		if (sw.vlanFiltering) {
			choices.set(sw.bridgeName, {
				value: sw.bridgeName,
				label: sw.name,
				detail: sw.bridgeName,
				blocked:
					sw.hostVlan === null ? 'Layer 2 only' : `Layer 2 only; use host VLAN ${sw.hostVlan}`
			});
			if (sw.hostVlan !== null && byName.has(`${sw.bridgeName}.${sw.hostVlan}`)) {
				const name = `${sw.bridgeName}.${sw.hostVlan}`;
				choices.set(name, {
					value: name,
					label: `${sw.name} · Host VLAN ${sw.hostVlan}`,
					detail: name,
					blocked: ''
				});
			}
		} else {
			choices.set(sw.bridgeName, {
				value: sw.bridgeName,
				label: sw.name,
				detail: sw.bridgeName,
				blocked: ''
			});
		}
	}
	for (const sw of switches?.manual ?? []) {
		if (!choices.has(sw.bridge)) {
			choices.set(sw.bridge, { value: sw.bridge, label: sw.name, detail: sw.bridge, blocked: '' });
		}
	}
	for (const iface of interfaces) {
		if (choices.has(iface.name)) continue;
		const groups = iface.groups ?? [];
		if (groups.includes('svm-vlan') || groups.includes('svm-host-vlan')) continue;
		const kind = interfaceKind(iface);
		const tunnel = ['tun', 'gif', 'gre'].some((group) => groups.includes(group));
		if (!['physical', 'switches', 'vpn'].includes(kind.group) && !tunnel) continue;
		choices.set(iface.name, {
			value: iface.name,
			label: iface.description || iface.name,
			detail: iface.description ? iface.name : kind.label,
			blocked: ''
		});
	}
	for (const name of current) {
		if (name && !choices.has(name)) {
			choices.set(name, { value: name, label: name, detail: 'Not on this node', blocked: '' });
		}
	}
	return [...choices.values()].sort((a, b) =>
		a.label.localeCompare(b.label, undefined, { numeric: true })
	);
}

export type Status = { label: string; detail: string; tone: 'good' | 'warning' | 'muted' };

export function routeStatus(route: StaticRoute): Status {
	if (!route.enabled) return { label: 'Disabled', detail: '', tone: 'muted' };
	switch (route.status) {
		case 'active':
			return { label: 'Active', detail: 'It’s in the routing table', tone: 'good' };
		case 'different':
			return {
				label: 'Overridden',
				detail: 'The routing table sends this destination another way',
				tone: 'warning'
			};
		case 'missing':
			return {
				label: 'Not in Table',
				detail:
					'The routing table has no route to it, maybe because its interface is gone. Disable and enable it to apply it again.',
				tone: 'warning'
			};
		default:
			return { label: 'Enabled', detail: 'The routing table couldn’t be checked', tone: 'muted' };
	}
}

export function isDefaultRoute(route: Pick<StaticRoute, 'destination'>): boolean {
	return route.destination === '0.0.0.0/0' || route.destination === '::/0';
}

const FIELD_ERRORS: Record<string, { field: Field; message: string }> = {
	route_name_required: { field: 'name', message: 'Required' },
	route_name_too_long: { field: 'name', message: 'Use at most 128 bytes' },
	route_description_too_long: { field: 'description', message: 'Use at most 2048 bytes' },
	invalid_route_fib: { field: 'fib', message: 'This node doesn’t have that table' },
	route_destination_required: { field: 'destination', message: 'Required' },
	route_destination_too_long: { field: 'destination', message: 'It’s too long' },
	host_destination_must_not_contain_cidr: {
		field: 'destination',
		message: 'Leave out the prefix for a host'
	},
	invalid_host_destination: { field: 'destination', message: 'It isn’t an IP address' },
	invalid_network_destination: { field: 'destination', message: 'It isn’t a network' },
	destination_family_mismatch: { field: 'destination', message: 'It doesn’t match the family' },
	invalid_destination_object_id: { field: 'destination', message: 'The object no longer exists' },
	destination_object_requires_exactly_one_entry: {
		field: 'destination',
		message: 'The object must hold one address'
	},
	invalid_destination_object_type: {
		field: 'destination',
		message: 'The object is the wrong type'
	},
	route_gateway_required_for_next_hop_mode_gateway: { field: 'gateway', message: 'Required' },
	route_gateway_too_long: { field: 'gateway', message: 'It’s too long' },
	route_gateway_must_not_include_zone: {
		field: 'gateway',
		message: 'Pick the scope below instead of %'
	},
	invalid_route_gateway: { field: 'gateway', message: 'It isn’t an IP address' },
	gateway_family_mismatch: { field: 'gateway', message: 'It doesn’t match the destination' },
	invalid_gateway_object_id: { field: 'gateway', message: 'The object no longer exists' },
	invalid_gateway_object_type: { field: 'gateway', message: 'The object must be a host' },
	gateway_object_requires_exactly_one_entry: {
		field: 'gateway',
		message: 'The object must hold one address'
	},
	gateway_zone_required_for_link_local: { field: 'zone', message: 'Needed for an fe80:: gateway' },
	route_gateway_zone_too_long: { field: 'zone', message: 'It’s too long' },
	invalid_route_gateway_zone: { field: 'zone', message: 'It isn’t an interface name' },
	route_interface_required_for_next_hop_mode_interface: { field: 'iface', message: 'Required' },
	route_interface_too_long: { field: 'iface', message: 'It’s too long' },
	invalid_route_interface: { field: 'iface', message: 'It isn’t an interface name' },
	filtered_standard_switch_l2_only: {
		field: 'iface',
		message: 'That switch is layer 2 only; use its host VLAN'
	},
	static_route_conflict: { field: 'destination', message: 'This table already has a route to it' }
};

export function fieldError(
	response: APIResponse,
	mode: Draft['nextHopMode']
): { field: Field; message: string } | null {
	const detail = FIELD_ERRORS[errorCode(response)];
	if (detail?.field === 'iface' && mode === 'gateway') return { ...detail, field: 'zone' };
	return detail ?? null;
}

export function requestError(response: APIResponse, fallback: string): string {
	const code = errorCode(response);
	if (code === 'static_route_operation_failed') {
		return 'The routing table refused it. Check that the gateway is reachable and the interface exists.';
	}
	if (code === 'static_route_conflict') return 'The routing table already has a route to it.';
	return getAPIErrorText(response, fallback);
}
