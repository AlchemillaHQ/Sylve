/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { FirewallNATRuleUpsertRequest } from '$lib/api/network/firewall';
import type { APIResponse } from '$lib/types/common';
import type { FirewallNATRule } from '$lib/types/network/firewall';
import type { Iface } from '$lib/types/network/iface';
import type { NetworkObject } from '$lib/types/network/object';
import type { SwitchList } from '$lib/types/network/switch';
import { errorCode } from '../../../Shares/shared';
import {
	addressFamily,
	addressIssue,
	bytes,
	DYNAMIC_ADDRESS,
	effectiveFamily,
	firewallRequestError,
	portIssue,
	targetObjectId,
	targetRaw,
	toTarget,
	usesPorts,
	type Family,
	type Protocol,
	type Target
} from '../rules';

export type Rule = FirewallNATRule;
export type Kind = Rule['natType'];

export type NATData = {
	hostname: string;
	rules: Rule[] | APIResponse;
	interfaces: Iface[] | APIResponse;
	switches: SwitchList | APIResponse | null;
	fresh: { rules: boolean; interfaces: boolean; switches: boolean };
};

export const KINDS: { value: Kind; label: string; noun: string; icon: string; empty: string }[] = [
	{
		value: 'dnat',
		label: 'Port Forwards',
		noun: 'Port Forward',
		icon: 'icon-[lucide--arrow-right-to-line]',
		empty: 'There are no port forwards on this node yet.'
	},
	{
		value: 'snat',
		label: 'Outbound',
		noun: 'Outbound Rule',
		icon: 'icon-[lucide--log-out]',
		empty: 'There are no outbound rules on this node yet.'
	},
	{
		value: 'binat',
		label: 'One-to-One',
		noun: 'One-to-One Rule',
		icon: 'icon-[lucide--arrow-left-right]',
		empty: 'There are no one-to-one rules on this node yet.'
	}
];

export function isKind(value: string | null): value is Kind {
	return KINDS.some((kind) => kind.value === value);
}

export type Draft = {
	kind: Kind;
	name: string;
	description: string;
	enabled: boolean;
	log: boolean;
	protocol: Protocol;
	family: Family;
	interfaces: string[];
	source: Target;
	destination: Target;
	destinationPorts: Target;
	target: Target;
	redirectPorts: Target;
	translate: Rule['translateMode'];
	scope: Rule['targetAddressScope'];
	handling: Rule['targetHandling'];
	pass: boolean;
	policyRouting: boolean;
	gateway: string;
	ingress: string[];
};

export type Field =
	| 'name'
	| 'description'
	| 'interfaces'
	| 'family'
	| 'source'
	| 'destination'
	| 'destinationPorts'
	| 'target'
	| 'redirectPorts'
	| 'gateway'
	| 'ingress';

export function interfaceNames(rule: Rule): string[] {
	return rule.natType === 'dnat' ? rule.ingressInterfaces : rule.egressInterfaces;
}

export function translates(draft: Pick<Draft, 'kind' | 'translate'>): boolean {
	return draft.kind === 'dnat' || draft.translate === 'address';
}

export function draftFrom(rule: Rule | undefined, kind: Kind): Draft {
	if (!rule) {
		return {
			kind,
			name: '',
			description: '',
			enabled: true,
			log: false,
			protocol: kind === 'dnat' ? 'tcp' : 'any',
			family: 'any',
			interfaces: [],
			source: { value: '' },
			destination: { value: '' },
			destinationPorts: { value: '' },
			target: { value: '' },
			redirectPorts: { value: '' },
			translate: kind === 'binat' ? 'address' : 'interface',
			scope: 'all',
			handling: 'single',
			pass: false,
			policyRouting: false,
			gateway: '',
			ingress: []
		};
	}
	const dnat = rule.natType === 'dnat';
	return {
		kind: rule.natType,
		name: rule.name,
		description: rule.description,
		enabled: rule.enabled,
		log: rule.log,
		protocol: rule.protocol,
		family: rule.family,
		interfaces: [...interfaceNames(rule)],
		source: toTarget(rule.sourceObjId, rule.sourceRaw),
		destination: toTarget(rule.destObjId, rule.destRaw),
		destinationPorts: toTarget(rule.dstPortObjId, rule.dstPortsRaw),
		target: dnat
			? toTarget(rule.dnatTargetObjId, rule.dnatTargetRaw)
			: toTarget(rule.translateToObjId, rule.translateToRaw),
		redirectPorts: toTarget(rule.redirectPortObjId, rule.redirectPortsRaw),
		translate: dnat ? 'interface' : rule.translateMode,
		scope: rule.targetAddressScope,
		handling: rule.targetHandling,
		pass: dnat && rule.passRedirectedTraffic,
		policyRouting: !dnat && rule.policyRoutingEnabled,
		gateway: dnat ? '' : rule.policyRouteGateway,
		ingress: dnat ? [] : [...rule.ingressInterfaces]
	};
}

export function request(draft: Draft, priority?: number): FirewallNATRuleUpsertRequest {
	const dnat = draft.kind === 'dnat';
	const ports = dnat && usesPorts(draft.protocol);
	const routed = !dnat && draft.policyRouting;
	const translated = translates(draft);
	const objectTarget = translated && 'objectId' in draft.target;
	return {
		name: draft.name.trim(),
		description: draft.description.trim(),
		enabled: draft.enabled,
		log: draft.log,
		...(priority === undefined ? {} : { priority }),
		natType: draft.kind,
		passRedirectedTraffic: dnat && draft.pass,
		targetAddressScope: objectTarget ? draft.scope : 'all',
		targetHandling: objectTarget && draft.kind !== 'binat' ? draft.handling : 'single',
		policyRoutingEnabled: routed,
		policyRouteGateway: routed ? draft.gateway.trim() : '',
		ingressInterfaces: dnat ? [...draft.interfaces] : routed ? [...draft.ingress] : [],
		egressInterfaces: dnat ? [] : [...draft.interfaces],
		family: effectiveFamily(draft),
		protocol: draft.protocol,
		sourceRaw: targetRaw(draft.source),
		sourceObjId: targetObjectId(draft.source),
		destRaw: targetRaw(draft.destination),
		destObjId: targetObjectId(draft.destination),
		...(dnat ? {} : { translateMode: draft.translate }),
		translateToRaw: !dnat && translated ? targetRaw(draft.target) : '',
		translateToObjId: !dnat && translated ? targetObjectId(draft.target) : null,
		dnatTargetRaw: dnat ? targetRaw(draft.target) : '',
		dnatTargetObjId: dnat ? targetObjectId(draft.target) : null,
		dstPortsRaw: ports ? targetRaw(draft.destinationPorts) : '',
		dstPortObjId: ports ? targetObjectId(draft.destinationPorts) : null,
		redirectPortsRaw: ports ? targetRaw(draft.redirectPorts) : '',
		redirectPortObjId: ports ? targetObjectId(draft.redirectPorts) : null
	};
}

function empty(value: Target): boolean {
	return 'value' in value && !value.value.trim();
}

function interfaceIssue(names: string[], required: boolean): string {
	if (required && names.length === 0) return 'Required';
	return names.length > 64 ? 'Pick at most 64' : '';
}

function gatewayIssue(value: string, family: Family): string {
	const text = value.trim();
	if (!text) return 'Required';
	if (text.startsWith('(')) return 'It isn’t an IP address';
	return addressIssue({ value: text }, family, true);
}

function hostIssue(value: Target, family: Family): string {
	if (!('value' in value)) return '';
	const text = value.value.trim();
	if (!text || text.toLowerCase() === 'any') return 'Required';
	const issue = addressIssue(value, family);
	if (issue || !text.includes('/')) return issue;
	const prefix = Number(text.split('/')[1]);
	return prefix === (addressFamily(text) === 'inet' ? 32 : 128) ? '' : 'Use a single address';
}

export function problems(draft: Draft): Partial<Record<Field, string>> {
	const name = draft.name.trim();
	const family = effectiveFamily(draft);
	const dnat = draft.kind === 'dnat';
	const routed = !dnat && draft.policyRouting;
	const issues: Partial<Record<Field, string>> = {
		name: !name ? 'Required' : bytes(name) > 128 ? 'Use at most 128 bytes' : '',
		description: bytes(draft.description.trim()) > 2048 ? 'Use at most 2048 bytes' : '',
		interfaces:
			interfaceIssue(draft.interfaces, true) ||
			(routed && draft.interfaces.length > 1 ? 'Pick one for policy routing' : ''),
		source:
			draft.kind === 'binat' ? hostIssue(draft.source, family) : addressIssue(draft.source, family),
		destination: addressIssue(draft.destination, family)
	};
	if (translates(draft)) {
		issues.target = empty(draft.target) ? 'Required' : addressIssue(draft.target, family, true);
	}
	if (dnat && usesPorts(draft.protocol)) {
		issues.destinationPorts = portIssue(draft.destinationPorts);
		issues.redirectPorts =
			portIssue(draft.redirectPorts, true) ||
			(!empty(draft.redirectPorts) && empty(draft.destinationPorts)
				? 'Set Destination Ports first'
				: '');
	}
	if (routed) {
		issues.family = family === 'any' ? 'Pick IPv4 or IPv6' : '';
		issues.gateway = gatewayIssue(draft.gateway, family);
		issues.ingress = interfaceIssue(draft.ingress, false);
	}
	return issues;
}

export function targetObjects(objects: NetworkObject[], family: Family): NetworkObject[] {
	return objects.filter((object) => {
		if (object.type === 'FQDN') return true;
		const entries = object.entries ?? [];
		if (object.type !== 'Host' || entries.length !== 1) return false;
		return family === 'any' || addressFamily(entries[0].value.trim()) === family;
	});
}

export function withKindOrder(rows: Rule[], kind: Kind, ids: number[]): number[] | null {
	const visible = rows.filter((rule) => rule.visible);
	const current = visible.filter((rule) => rule.natType === kind).map((rule) => rule.id);
	if (current.length !== ids.length || current.some((id) => !ids.includes(id))) return null;
	const queue = [...ids];
	return visible.map((rule) => (rule.natType === kind ? (queue.shift() ?? rule.id) : rule.id));
}

export function fieldLabel(field: Field, kind: Kind): string {
	const labels: Record<Field, string> = {
		name: 'Name',
		description: 'Description',
		interfaces: 'Interfaces',
		family: 'Family',
		source: 'Source',
		destination: 'Destination',
		destinationPorts: 'Destination Ports',
		target: kind === 'dnat' ? 'Forward To' : 'Address',
		redirectPorts: 'Redirect Port',
		gateway: 'Gateway',
		ingress: 'Arrives On'
	};
	return labels[field];
}

const SELECTOR_FIELDS: [string, Field, string][] = [
	['source', 'source', 'Use a Host, Network, FQDN or List object'],
	['destination', 'destination', 'Use a Host, Network, FQDN or List object'],
	['translate_to', 'target', 'Use a Host or FQDN object'],
	['dnat_target', 'target', 'Use a Host or FQDN object'],
	['destination_port', 'destinationPorts', 'Use a Port object'],
	['redirect_port', 'redirectPorts', 'Use a Port object']
];

const RAW_FIELDS: [string, Field, string][] = [
	['source_raw', 'source', 'It isn’t an address or network'],
	['dest_raw', 'destination', 'It isn’t an address or network'],
	['translate_to_raw', 'target', 'It isn’t an IP address'],
	['dnat_target_raw', 'target', 'It isn’t an IP address'],
	['translate_to', 'target', 'It isn’t an IP address'],
	['dnat_target', 'target', 'It isn’t an IP address'],
	['nat_target', 'target', 'It isn’t an IP address']
];

const FIELD_ERRORS: Record<string, { field: Field; message: string }> = {
	invalid_firewall_nat_rule_name: { field: 'name', message: 'Use 1 to 128 bytes' },
	firewall_nat_rule_description_too_long: {
		field: 'description',
		message: 'Use at most 2048 bytes'
	},
	dnat_requires_ingress_interface: { field: 'interfaces', message: 'Required' },
	snat_requires_egress_interface: { field: 'interfaces', message: 'Required' },
	binat_requires_egress_interface: { field: 'interfaces', message: 'Required' },
	policy_routing_requires_exactly_one_egress_interface: {
		field: 'interfaces',
		message: 'Pick one for policy routing'
	},
	snat_ingress_interfaces_require_policy_routing: {
		field: 'ingress',
		message: 'Turn on policy routing to use these'
	},
	binat_ingress_interfaces_require_policy_routing: {
		field: 'ingress',
		message: 'Turn on policy routing to use these'
	},
	policy_route_gateway_required_when_policy_routing_enabled: {
		field: 'gateway',
		message: 'Required'
	},
	policy_route_gateway_requires_explicit_family: {
		field: 'family',
		message: 'Pick IPv4 or IPv6'
	},
	invalid_policy_route_gateway_address: { field: 'gateway', message: 'It isn’t an IP address' },
	policy_route_gateway_must_be_host_address: { field: 'gateway', message: 'Leave out the prefix' },
	incompatible_family_for_policy_route_gateway: {
		field: 'gateway',
		message: 'It doesn’t match the family'
	},
	policy_route_gateway_too_long: { field: 'gateway', message: 'It’s too long' },
	translate_mode_address_requires_translate_target: { field: 'target', message: 'Required' },
	dnat_requires_target_host: { field: 'target', message: 'Required' },
	nat_target_requires_host_or_fqdn_object: {
		field: 'target',
		message: 'Use a Host or FQDN object'
	},
	invalid_nat_target: { field: 'target', message: 'The Host object needs exactly one address' },
	target_scope_and_pool_require_fqdn_object: {
		field: 'target',
		message: 'Only FQDN objects can use these options'
	},
	fqdn_target_has_no_eligible_addresses: {
		field: 'target',
		message: 'None of its addresses fit the family and scope'
	},
	invalid_dst_ports_raw_port_selector: {
		field: 'destinationPorts',
		message: 'Use ports like 443 or 8000:8080'
	},
	invalid_redirect_ports_raw_port_selector: {
		field: 'redirectPorts',
		message: 'Use ports like 443 or 8000:8080'
	},
	redirect_port_requires_destination_port_match: {
		field: 'redirectPorts',
		message: 'Set Destination Ports first'
	},
	redirect_port_requires_single_port_or_range: {
		field: 'redirectPorts',
		message: 'Use one port or one range'
	},
	binat_requires_source_host: { field: 'source', message: 'Required' },
	binat_source_requires_single_address: { field: 'source', message: 'Use a single address' },
	binat_source_has_no_usable_address_combination: {
		field: 'source',
		message: 'It has no address of the rule’s family'
	},
	...Object.fromEntries(
		SELECTOR_FIELDS.flatMap(([code, field, type]) => [
			[`${code}_object_not_found`, { field, message: 'The object no longer exists' }],
			[`invalid_${code}_object_type`, { field, message: type }],
			[`${code}_selector_too_long`, { field, message: 'It’s too long' }],
			[
				`${code}_object_requires_single_address`,
				{ field, message: 'The Host object needs exactly one address' }
			],
			[
				`${code}_fqdn_has_no_eligible_addresses`,
				{ field, message: 'None of its addresses fit the family and scope' }
			]
		])
	),
	...Object.fromEntries(
		RAW_FIELDS.flatMap(([code, field, invalid]) => [
			[`invalid_${code}_address`, { field, message: invalid }],
			[`incompatible_family_for_${code}`, { field, message: 'It doesn’t match the family' }],
			[`${code}_must_be_host_address`, { field, message: 'Leave out the prefix' }],
			[`${code}_interface_unavailable`, { field, message: 'That interface isn’t on this node' }]
		])
	)
};

export function fieldError(
	response: APIResponse,
	draft: Draft,
	objects: Map<number, NetworkObject>,
	layer2: (name: string) => boolean
): { field: Field; message: string } | null {
	const code = errorCode(response);
	switch (code) {
		case 'invalid_ingress_interface':
			return {
				field: draft.kind === 'dnat' ? 'interfaces' : 'ingress',
				message: 'One isn’t an interface name'
			};
		case 'invalid_egress_interface':
			return { field: 'interfaces', message: 'One isn’t an interface name' };
		case 'no_usable_address_combination':
			if (effectiveFamily(draft) !== 'any') {
				return { field: 'family', message: 'The addresses have none of this family' };
			}
			return {
				field: translates(draft) ? 'target' : 'destination',
				message: 'It doesn’t match the family of the other addresses'
			};
		case 'port_object_empty': {
			const id = targetObjectId(draft.destinationPorts);
			const matchEmpty = id !== null && !(objects.get(id)?.entries ?? []).length;
			return {
				field:
					matchEmpty || targetObjectId(draft.redirectPorts) === null
						? 'destinationPorts'
						: 'redirectPorts',
				message: 'The Port object has no ports'
			};
		}
		case 'fqdn_target_requires_single_address':
			return {
				field: 'target',
				message:
					draft.kind === 'binat'
						? 'It must resolve to one address'
						: 'It resolves to several addresses; use Round Robin'
			};
		case 'filtered_standard_switch_l2_only': {
			const message = 'That switch is layer 2 only; use its host VLAN';
			if (draft.interfaces.some(layer2)) return { field: 'interfaces', message };
			if (draft.ingress.some(layer2)) return { field: 'ingress', message };
			const fields: Field[] = ['source', 'destination', 'target'];
			const found = fields.find((field) => {
				const value = draft[field as 'source' | 'destination' | 'target'];
				const dynamic = DYNAMIC_ADDRESS.exec(targetRaw(value));
				return dynamic !== null && layer2(dynamic[1]);
			});
			return found ? { field: found, message } : null;
		}
	}
	return FIELD_ERRORS[code] ?? null;
}

const MESSAGES: Record<string, string> = {
	pf_validation_failed: 'PF rejected the rules.',
	hidden_firewall_rule_managed_by_wireguard: 'Sylve manages this rule, so it can’t be changed.',
	firewall_nat_rule_conflict: 'The rules changed in the meantime. Refresh and try again.',
	firewall_nat_rule_not_found: 'The rule no longer exists.',
	firewall_nat_request_too_large: 'The rule is too large.',
	invalid_firewall_nat_request: 'Some of the values aren’t valid.',
	nat_object_unresolved: 'One of its objects couldn’t be loaded.',
	permission_denied: 'You don’t have permission to change the firewall.'
};

export function requestError(response: APIResponse, fallback: string): string {
	return firewallRequestError(response, fallback, MESSAGES);
}

const SUGGESTION_MESSAGES: Record<string, string> = {
	nat_rule_egress_uses_the_main_routing_table:
		'Its interface uses the main routing table, which already has a way back.',
	no_route_to_nat_source: 'No route back to its source was found.',
	failed_to_derive_route_suggestions_from_nat_source: 'Its source has no addresses to route to.',
	nat_rule_policy_routing_must_be_enabled_for_route_suggestions: 'It doesn’t use policy routing.',
	nat_rule_must_have_exactly_one_egress_interface_for_route_suggestions:
		'It needs exactly one interface.',
	nat_rule_family_must_be_inet_or_inet6_for_route_suggestions: 'Its family must be IPv4 or IPv6.',
	wireguard_client_fib_is_out_of_range:
		'Its WireGuard client uses a routing table this node lacks.',
	wireguard_client_for_egress_interface_not_found: 'Its WireGuard client no longer exists.',
	firewall_nat_rule_not_found: 'The rule no longer exists.',
	permission_denied: 'You don’t have permission to read the routes.'
};

export function suggestionError(response: APIResponse): string {
	return firewallRequestError(
		response,
		'No return route could be worked out.',
		SUGGESTION_MESSAGES
	);
}
