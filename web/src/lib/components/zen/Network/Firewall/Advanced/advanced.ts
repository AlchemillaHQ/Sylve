/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { FirewallAdvancedRequest } from '$lib/api/network/firewall';
import type { APIResponse } from '$lib/types/common';
import {
	FirewallAdvancedSettingsSchema,
	type FirewallAdvancedPending,
	type FirewallAdvancedSettings
} from '$lib/types/network/firewall';
import { errorCode } from '../../../Shares/shared';
import { bytes, firewallRequestError } from '../rules';

export type AdvancedData = {
	hostname: string;
	settings: FirewallAdvancedSettings | APIResponse;
	pending: FirewallAdvancedPending | null | APIResponse;
	fresh: { settings: boolean };
};

export type SectionKey =
	| 'preRules'
	| 'preNatDecl'
	| 'postNatDecl'
	| 'preTrafficAnchor'
	| 'postTrafficAnchor'
	| 'postRules';

export type Draft = Record<SectionKey, string>;

export type Section = { key: SectionKey; api: string; label: string; icon: string; help: string };

export const SECTIONS: Section[] = [
	{
		key: 'preRules',
		api: 'pre_rules',
		label: 'Options & Tables',
		icon: 'icon-[lucide--sliders-horizontal]',
		help: 'The top of pf.conf, before Sylve’s tables. Use it for macros, tables, options (set), scrub and queues. NAT rules work here too; filter rules don’t. For example: set block-policy drop'
	},
	{
		key: 'preNatDecl',
		api: 'pre_nat_decl',
		label: 'Early NAT',
		icon: 'icon-[lucide--arrow-left-right]',
		help: 'After Sylve’s tables and before its NAT Rules. Options, scrub and NAT rules go here. PF uses the first NAT rule that matches, so these win over Sylve’s. For example: no nat on igb0 from 192.0.2.10 to any'
	},
	{
		key: 'postNatDecl',
		api: 'post_nat_decl',
		label: 'Late NAT',
		icon: 'icon-[lucide--arrow-left-right]',
		help: 'After Sylve’s NAT Rules. NAT rules here only apply when none of Sylve’s matched. Filter rules can start here; options and scrub can’t. For example: match in on igb0 proto tcp to port 443 tag WEB'
	},
	{
		key: 'preTrafficAnchor',
		api: 'pre_traffic_anchor',
		label: 'Early Rules',
		icon: 'icon-[lucide--shield]',
		help: 'Filter rules PF checks before Sylve’s Traffic Rules. A matching quick rule decides at once. For example: block in quick on igb0 from 198.51.100.0/24 to any'
	},
	{
		key: 'postTrafficAnchor',
		api: 'post_traffic_anchor',
		label: 'Late Rules',
		icon: 'icon-[lucide--shield]',
		help: 'Filter rules PF checks after Sylve’s Traffic Rules. Without quick, the last matching rule decides, so these can override them. For example: pass out on igb0 proto udp to port 123'
	},
	{
		key: 'postRules',
		api: 'post_rules',
		label: 'Final Rules',
		icon: 'icon-[lucide--flag]',
		help: 'The last filter rules in pf.conf. Without quick, a match here overrides everything above, so a block here can cut off access to Sylve. For example: block in log on igb0 proto tcp to port 23'
	}
];

export function isSettings(value: unknown): value is FirewallAdvancedSettings {
	return FirewallAdvancedSettingsSchema.safeParse(value).success;
}

export function draftFrom(settings: FirewallAdvancedSettings): Draft {
	return {
		preRules: settings.preRules,
		preNatDecl: settings.preNatDecl,
		postNatDecl: settings.postNatDecl,
		preTrafficAnchor: settings.preTrafficAnchor,
		postTrafficAnchor: settings.postTrafficAnchor,
		postRules: settings.postRules
	};
}

export function request(draft: Draft, autoRevert = false): FirewallAdvancedRequest {
	return {
		preRules: draft.preRules.trim(),
		preNatDecl: draft.preNatDecl.trim(),
		postNatDecl: draft.postNatDecl.trim(),
		preTrafficAnchor: draft.preTrafficAnchor.trim(),
		postTrafficAnchor: draft.postTrafficAnchor.trim(),
		postRules: draft.postRules.trim(),
		autoRevert
	};
}

export function problems(draft: Draft): Partial<Record<SectionKey, string>> {
	return Object.fromEntries(
		SECTIONS.map(({ key }) => [key, bytes(draft[key].trim()) > 262144 ? 'Use at most 256 KiB' : ''])
	);
}

const SECTION_ERRORS: Record<string, string> = {
	advanced_filter_rules_not_allowed_here: 'Filter rules can’t go here; use Late NAT or later',
	advanced_options_not_allowed_here:
		'Options, scrub and queues go in Options & Tables or Early NAT',
	advanced_translation_not_allowed_here: 'NAT rules go in Late NAT or earlier',
	advanced_section_reads_files: 'include, file and load can’t be used here',
	advanced_section_uses_reserved_anchor: 'That anchor name belongs to Sylve',
	advanced_section_unbalanced_braces: 'A { or } isn’t closed',
	advanced_section_unterminated_quote: 'A quote isn’t closed',
	advanced_section_incomplete_statement: 'It ends with \\, so the rule isn’t finished',
	advanced_section_has_invalid_characters: 'It has characters PF can’t read',
	pf_validation_failed: 'PF rejected it'
};

export function sectionError(
	response: APIResponse
): { key: SectionKey; line: number; message: string } | null {
	const data = response.data;
	if (typeof data !== 'object' || data === null || !('section' in data)) return null;
	const section = SECTIONS.find((entry) => entry.api === data.section);
	if (!section) return null;
	const code = errorCode(response);
	const line = 'line' in data && typeof data.line === 'number' ? data.line : 0;
	const message =
		code === `${section.api}_too_large`
			? 'Use at most 256 KiB'
			: (SECTION_ERRORS[code] ?? 'It couldn’t be saved');
	return { key: section.key, line, message: line > 0 ? `Line ${line}: ${message}` : message };
}

const MESSAGES: Record<string, string> = {
	pf_validation_failed: 'PF rejected the configuration.',
	firewall_advanced_change_not_pending: 'There’s no change waiting to be kept.',
	firewall_advanced_request_too_large: 'The text is too large.',
	invalid_firewall_advanced_request: 'Some of the values aren’t valid.',
	permission_denied: 'You don’t have permission to change the firewall.'
};

export function requestError(response: APIResponse, fallback: string): string {
	return firewallRequestError(response, fallback, MESSAGES);
}
