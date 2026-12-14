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
	NotificationConfig,
	NotificationRule,
	NotificationTransportInput,
	UpdateNotificationRuleInput
} from '$lib/types/notifications';
import { errorText, technicalDetail } from '../../Datacenter/Backups/shared';

export type Transport = NotificationConfig['transports'][number];
export type TransportType = Transport['type'];

const memory = new Map<string, unknown>();

export function recall<T>(key: string): T | null {
	return (memory.get(key) as T | undefined) ?? null;
}

export function remember<T>(key: string, value: T) {
	memory.set(key, value);
}

export type TypeInfo = {
	value: TransportType;
	label: string;
	icon: string;
	color: string;
	summary: string;
};

export const TYPES: TypeInfo[] = [
	{
		value: 'ntfy',
		label: 'ntfy',
		icon: 'icon-[simple-icons--ntfy]',
		color: 'text-emerald-600 dark:text-emerald-400',
		summary: 'Push to phones and desktops through an ntfy topic.'
	},
	{
		value: 'pushover',
		label: 'Pushover',
		icon: 'icon-[tabler--brand-pushover]',
		color: 'text-sky-500',
		summary: 'Push to the Pushover app on your devices.'
	},
	{
		value: 'smtp',
		label: 'Email',
		icon: 'icon-[lucide--mail]',
		color: 'text-muted-foreground',
		summary: 'Send email through an SMTP server.'
	},
	{
		value: 'discord',
		label: 'Discord',
		icon: 'icon-[simple-icons--discord]',
		color: 'text-indigo-500',
		summary: 'Post to a Discord channel through a webhook.'
	}
];

export function typeOf(type: TransportType): TypeInfo {
	return TYPES.find((entry) => entry.value === type) ?? TYPES[0];
}

function hostOf(address: string | undefined): string {
	try {
		return new URL(address ?? '').host;
	} catch {
		return address ?? '';
	}
}

export function sendsTo(transport: Transport): string {
	switch (transport.type) {
		case 'ntfy':
			return `${transport.ntfy?.topic ?? ''} on ${hostOf(transport.ntfy?.baseUrl)}`;
		case 'pushover':
			return transport.pushover?.hasUserKey ? 'Saved user or group key' : 'No user key';
		case 'smtp':
			return (transport.email?.recipients ?? []).join(', ');
		case 'discord':
			return hostOf(transport.discord?.webhookUrl);
	}
}

export function inputOf(
	transport: Transport,
	enabled = transport.enabled
): NotificationTransportInput {
	return {
		name: transport.name,
		type: transport.type,
		enabled,
		ntfy:
			transport.type === 'ntfy'
				? { baseUrl: transport.ntfy?.baseUrl ?? '', topic: transport.ntfy?.topic ?? '' }
				: null,
		pushover: transport.type === 'pushover' ? {} : null,
		email:
			transport.type === 'smtp' && transport.email
				? {
						smtpHost: transport.email.smtpHost,
						smtpPort: transport.email.smtpPort,
						smtpUsername: transport.email.smtpUsername,
						smtpFrom: transport.email.smtpFrom,
						smtpUseTls: transport.email.smtpUseTls,
						recipients: [...transport.email.recipients]
					}
				: null,
		discord:
			transport.type === 'discord' ? { webhookUrl: transport.discord?.webhookUrl ?? '' } : null
	};
}

export function randomTopic(): string {
	const alphabet = 'abcdefghijklmnopqrstuvwxyz0123456789';
	const bytes = crypto.getRandomValues(new Uint8Array(16));
	return `sylve-${Array.from(bytes, (byte) => alphabet[byte % alphabet.length]).join('')}`;
}

export function httpProblem(value: string, secure: boolean): string {
	try {
		const url = new URL(value.trim());
		if (secure && url.protocol !== 'https:') return 'An https:// address';
		if (!secure && url.protocol !== 'https:' && url.protocol !== 'http:') {
			return 'An http:// or https:// address';
		}
		return url.hostname ? '' : 'A full address with a host name';
	} catch {
		return secure ? 'An https:// address' : 'An http:// or https:// address';
	}
}

export const PUSHOVER_KEY = /^[A-Za-z0-9]{30}$/;

export type ChannelKey =
	| 'uiEnabled'
	| 'ntfyEnabled'
	| 'pushoverEnabled'
	| 'emailEnabled'
	| 'discordEnabled';

export type Channel = { key: ChannelKey; label: string; icon: string; type: TransportType | null };

export const CHANNELS: Channel[] = [
	{ key: 'uiEnabled', label: 'In-App', icon: 'icon-[lucide--bell]', type: null },
	{ key: 'ntfyEnabled', label: 'ntfy', icon: typeOf('ntfy').icon, type: 'ntfy' },
	{ key: 'pushoverEnabled', label: 'Pushover', icon: typeOf('pushover').icon, type: 'pushover' },
	{ key: 'emailEnabled', label: 'Email', icon: typeOf('smtp').icon, type: 'smtp' },
	{ key: 'discordEnabled', label: 'Discord', icon: typeOf('discord').icon, type: 'discord' }
];

export function channelBlock(channel: Channel, transports: Transport[] | null): string {
	if (!channel.type || transports === null) return '';
	const ofType = transports.filter((transport) => transport.type === channel.type);
	if (!ofType.length)
		return `Add ${channel.type === 'smtp' ? 'an' : 'a'} ${channel.label} transport first`;
	if (!ofType.some((transport) => transport.enabled)) {
		return `Every ${channel.label} transport is off`;
	}
	return '';
}

export function updateOf(
	rule: NotificationRule,
	changes: Partial<UpdateNotificationRuleInput> = {}
): UpdateNotificationRuleInput {
	return {
		uiEnabled: rule.uiEnabled,
		ntfyEnabled: rule.ntfyEnabled,
		pushoverEnabled: rule.pushoverEnabled,
		emailEnabled: rule.emailEnabled,
		discordEnabled: rule.discordEnabled,
		config: rule.config,
		...changes
	};
}

const TARGET_ICONS: Record<string, string> = {
	pool: 'icon-[bi--hdd-stack-fill]',
	disk: 'icon-[mdi--harddisk]',
	jail: 'icon-[hugeicons--prison]',
	host: 'icon-[lucide--server]'
};

export function targetIcon(targetType: string): string {
	return TARGET_ICONS[targetType] ?? 'icon-[lucide--circle-dot]';
}

export type Threshold = {
	warning: string;
	critical: string;
	unit: string;
	max: number;
	label: string;
};

export const THRESHOLDS: Record<string, Threshold> = {
	'system.disk.smart.temperature': {
		warning: 'warningCelsius',
		critical: 'criticalCelsius',
		unit: '°C',
		max: 200,
		label: 'temperature'
	},
	'system.disk.smart.wearout': {
		warning: 'warningPercent',
		critical: 'criticalPercent',
		unit: '%',
		max: 100,
		label: 'wear-out'
	}
};

export function configNumbers(config: string, fallback: string): Record<string, number> {
	for (const text of [config, fallback]) {
		try {
			const parsed = JSON.parse(text || '{}');
			if (parsed && typeof parsed === 'object' && Object.keys(parsed).length) return parsed;
		} catch {
			continue;
		}
	}
	return {};
}

export const CONDITIONS: Record<string, { key: string; label: string }[]> = {
	'system.updates.available': [{ key: 'host_update_available', label: 'Updates Available' }],
	'system.updates.vulnerabilities': [
		{ key: 'host_vulnerabilities_changed', label: 'Findings Changed' }
	],
	'system.updates.health': [{ key: 'host_check_unavailable', label: 'Monitoring Unavailable' }],
	'system.updates.operation': [{ key: 'host_update_completed', label: 'Update Finished' }],
	'jail.packages.vulnerabilities': [{ key: 'vulnerabilities_changed', label: 'Findings Changed' }],
	'jail.packages.health': [{ key: 'audit_unavailable', label: 'Audit Unavailable' }],
	'container.images.updates': [
		{ key: 'container_image_update_available', label: 'Update Available' }
	],
	'system.disk.smart.temperature': [
		{ key: 'temperature_warning', label: 'Warning (60 °C)' },
		{ key: 'temperature_critical', label: 'Critical (70 °C)' }
	],
	'system.disk.smart.wearout': [
		{ key: 'wearout_warning', label: 'Warning (85%)' },
		{ key: 'wearout_critical', label: 'Critical (95%)' }
	],
	'system.disk.smart.health': [
		{ key: 'health_failed', label: 'Health Check Failed' },
		{ key: 'sector_issues', label: 'Sector Issues' },
		{ key: 'ata_reallocated_sectors', label: 'Reallocated Sectors' },
		{ key: 'scsi_read_uncorrected_errors', label: 'SCSI Read Errors' },
		{ key: 'scsi_write_uncorrected_errors', label: 'SCSI Write Errors' },
		{ key: 'scsi_verify_uncorrected_errors', label: 'SCSI Verify Errors' },
		{ key: 'scsi_non_medium_uncorrected_errors', label: 'SCSI Non-Medium Errors' }
	],
	'system.disk.smart.nvme': [
		{ key: 'nvme_warning', label: 'NVMe Warning' },
		{ key: 'nvme_media_errors', label: 'Media Errors' }
	],
	'system.disk.smart.selftest': [
		{ key: 'self_test_failed', label: 'Self-Test Failed' },
		{ key: 'self_test_passed', label: 'Self-Test Passed' }
	],
	'system.zfs.pool_state': [
		{ key: 'pool_degraded', label: 'Degraded' },
		{ key: 'pool_faulted', label: 'Faulted' }
	],
	'system.zfs.scrub': [
		{ key: 'scrub_failed', label: 'Finished With Errors' },
		{ key: 'scrub_passed', label: 'Finished Cleanly' },
		{ key: 'scrub_started', label: 'Started' },
		{ key: 'scrub_cancelled', label: 'Cancelled' },
		{ key: 'scrub_unknown', label: 'Unknown Result' },
		{ key: 'scrub_missed', label: 'Missed Run' },
		{ key: 'scrub_start_failed', label: 'Couldn’t Start' }
	]
};

export type Field =
	| 'name'
	| 'baseUrl'
	| 'topic'
	| 'token'
	| 'apiToken'
	| 'userKey'
	| 'host'
	| 'port'
	| 'from'
	| 'recipients'
	| 'password'
	| 'webhook';

const FIELDS: Record<string, [Field, string]> = {
	transport_name_required: ['name', 'Required'],
	pushover_api_token_required: ['apiToken', 'Required'],
	invalid_pushover_api_token: ['apiToken', '30 letters and digits'],
	pushover_user_key_required: ['userKey', 'Required'],
	invalid_pushover_user_key: ['userKey', '30 letters and digits'],
	invalid_smtp_from_email: ['from', 'Not a valid email address'],
	invalid_email_recipient: ['recipients', 'One of these isn’t a valid email address'],
	invalid_discord_webhook_url: ['webhook', 'An https:// address'],
	discord_webhook_url_required: ['webhook', 'Required']
};

const GENERAL: Record<string, string> = {
	transport_not_found: 'This transport no longer exists.',
	invalid_transport_type: 'That kind of transport isn’t supported.',
	smtp_auth_not_supported: 'The SMTP server doesn’t accept this way of signing in.',
	smtp_starttls_not_supported: 'The SMTP server doesn’t offer STARTTLS. Turn it off and try again.',
	notification_rule_not_found: 'This rule no longer exists.',
	notification_rule_already_exists: 'There’s already a rule for this.',
	notification_rule_target_not_found: 'That target is no longer on this node.',
	notification_rule_template_not_found: 'That event no longer exists.',
	notification_rule_no_targets: 'This event has nothing to watch on this node yet.',
	invalid_notification_rule_config_json: 'The thresholds couldn’t be read.',
	invalid_notification_rule_temperature_thresholds:
		'Critical has to be above warning, and at most 200 °C.',
	invalid_notification_rule_wearout_thresholds:
		'Critical has to be above warning, and at most 100%.'
};

export type Problem = { field: Field | null; message: string; detail: string };

export function problemOf(response: APIResponse, fallback: string): Problem {
	const codes = errorText(response).split(/[^a-z0-9_]+/);
	const detail = technicalDetail(response);
	const field = codes.find((code) => code in FIELDS);
	if (field) return { field: FIELDS[field][0], message: FIELDS[field][1], detail };
	const general = codes.find((code) => code in GENERAL);
	if (general) return { field: null, message: GENERAL[general], detail };
	if (codes.includes('internal_server_error')) {
		return { field: null, message: `${fallback} Sylve’s log has the details.`, detail: '' };
	}
	return { field: null, message: fallback, detail };
}
