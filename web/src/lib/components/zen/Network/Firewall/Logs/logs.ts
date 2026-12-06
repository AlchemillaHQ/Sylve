/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { resolve } from '$app/paths';
import type { FirewallLiveLogsQuery } from '$lib/api/network/firewall';
import type { APIResponse } from '$lib/types/common';
import type { Iface } from '$lib/types/network/iface';
import type { SwitchList } from '$lib/types/network/switch';
import type {
	FirewallLiveHitEvent,
	FirewallNATRule,
	FirewallTrafficRule
} from '$lib/types/network/firewall';

export type Hit = FirewallLiveHitEvent;

export type LogsData = {
	hostname: string;
	rule: string;
	trafficRules: FirewallTrafficRule[] | APIResponse;
	natRules: FirewallNATRule[] | APIResponse;
	interfaces: Iface[] | APIResponse;
	switches: SwitchList | APIResponse | null;
	fresh: { interfaces: boolean; switches: boolean };
};

export const ACTIONS: { value: string; label: string; icon: string; tone: string }[] = [
	{
		value: 'pass',
		label: 'Pass',
		icon: 'icon-[lucide--circle-check]',
		tone: 'text-emerald-600 dark:text-emerald-400'
	},
	{ value: 'block', label: 'Block', icon: 'icon-[lucide--ban]', tone: 'text-destructive' },
	{
		value: 'match',
		label: 'Match',
		icon: 'icon-[lucide--scan]',
		tone: 'text-sky-600 dark:text-sky-400'
	},
	{
		value: 'nat',
		label: 'NAT',
		icon: 'icon-[lucide--arrow-left-right]',
		tone: 'text-violet-600 dark:text-violet-400'
	},
	{
		value: 'rdr',
		label: 'Redirect',
		icon: 'icon-[lucide--split]',
		tone: 'text-violet-600 dark:text-violet-400'
	},
	{
		value: 'binat',
		label: 'BINAT',
		icon: 'icon-[lucide--arrow-left-right]',
		tone: 'text-violet-600 dark:text-violet-400'
	}
];

export function actionOf(hit: Hit) {
	return (
		ACTIONS.find((entry) => entry.value === hit.action) ?? {
			value: hit.action,
			label: hit.action || 'Unknown',
			icon: 'icon-[lucide--activity]',
			tone: 'text-muted-foreground'
		}
	);
}

export const TYPE_LABELS: Record<'traffic' | 'nat', string> = {
	traffic: 'Traffic Rule',
	nat: 'NAT Rule'
};

export function ruleLabel(hit: Hit): string {
	if (hit.ruleType === 'advanced') return 'Advanced Rule';
	return hit.ruleName || `${TYPE_LABELS[hit.ruleType]} ${hit.ruleId}`;
}

export function directionLabel(direction: string): string {
	return direction === 'in' ? 'Inbound' : direction === 'out' ? 'Outbound' : '';
}

export function protocolLabel(protocol: string): string {
	return protocol === 'icmp6' ? 'ICMPv6' : protocol.toUpperCase();
}

export function ruleQuery(rule: string): FirewallLiveLogsQuery {
	const [type, id] = rule.split(':');
	if (type !== 'traffic' && type !== 'nat' && type !== 'advanced') return {};
	const ruleId = Number(id);
	return Number.isInteger(ruleId) && ruleId > 0 && type !== 'advanced'
		? { ruleType: type, ruleId }
		: { ruleType: type };
}

export function ruleUrl(hostname: string, hit: Hit): string {
	if (hit.ruleType === 'advanced') {
		return resolve('/[node]/network/firewall/advanced', { node: hostname });
	}
	const route =
		hit.ruleType === 'nat'
			? resolve('/[node]/network/firewall/nat', { node: hostname })
			: resolve('/[node]/network/firewall/traffic', { node: hostname });
	return `${route}?rule=${hit.ruleId}`;
}

export function logsUrl(hostname: string, rule: string): string {
	const route = resolve('/[node]/network/firewall/logs', { node: hostname });
	return rule === 'all' ? route : `${route}?rule=${rule}`;
}
