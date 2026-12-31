/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { BackupTargetInput } from '$lib/api/cluster/backups';
import type { BackupTarget, BackupTargetNodeReadiness } from '$lib/types/cluster/backups';
import type { APIResponse } from '$lib/types/common';
import { clusterForwardError } from '$lib/utils/cluster';
import { isValidIPv4, isValidIPv6 } from '$lib/utils/string';
import { dateToAgo } from '$lib/utils/time';
import { errorText, type Tone } from '../shared';

export type NodeCheck = {
	nodeId: string;
	node: string;
	tone: Tone;
	label: string;
	detail: string;
	checkedAt: string;
	raw: string;
};

export type Connection = {
	tone: Tone;
	label: string;
	detail: string;
	checks: NodeCheck[];
};

export function endpoint(target: Pick<BackupTarget, 'sshHost' | 'sshPort'>): string {
	const at = target.sshHost.lastIndexOf('@');
	const host = target.sshHost.slice(at + 1);
	const shown = host.includes(':') && !host.startsWith('[') ? `[${host}]` : host;
	return `${target.sshHost.slice(0, at + 1)}${shown}:${target.sshPort || 22}`;
}

function ago(value: string): string {
	const text = dateToAgo(value);
	return text === 'Just now' ? 'just now' : text;
}

function nodeCheck(status: BackupTargetNodeReadiness, node: string): NodeCheck {
	const base = { nodeId: status.nodeId, node, checkedAt: status.lastVerifiedAt ?? '', raw: '' };
	if (!status.lastVerifiedAt) {
		return { ...base, tone: 'muted', label: 'Not Tested', detail: 'Never tested' };
	}
	const when = ago(status.lastVerifiedAt);
	if (!status.configurationCurrent) {
		return {
			...base,
			tone: 'warning',
			label: 'Needs Testing',
			detail: `Tested ${when}, before the settings changed`
		};
	}
	if (!status.validationSucceeded) {
		return {
			...base,
			tone: 'danger',
			label: 'Failing',
			detail: targetError(status.lastError),
			raw: status.lastError.trim()
		};
	}
	return { ...base, tone: 'good', label: 'Connected', detail: `Tested ${when}` };
}

function joined(...parts: string[]): string {
	return parts.filter(Boolean).join(' · ');
}

export function connection(
	target: BackupTarget,
	names: ReadonlyMap<string, string>,
	clustered: boolean
): Connection {
	const checks = target.readiness
		.filter((status) => status.currentVoter)
		.map((status) =>
			nodeCheck(status, clustered ? names.get(status.nodeId) || status.nodeId.slice(0, 8) : '')
		)
		.sort((a, b) => a.node.localeCompare(b.node));
	if (checks.length === 0) {
		return { tone: 'muted', label: 'Not Tested', detail: 'Never tested', checks };
	}
	const total = checks.length;
	const share = (count: number) =>
		clustered ? (count === total ? `all ${total} nodes` : `${count} of ${total} nodes`) : '';
	const failing = checks.filter((check) => check.tone === 'danger');
	if (failing.length > 0) {
		return {
			tone: 'danger',
			label: 'Failing',
			detail: joined(failing[0].detail, share(failing.length)),
			checks
		};
	}
	const stale = checks.filter((check) => check.tone === 'warning');
	if (stale.length > 0) {
		return {
			tone: 'warning',
			label: 'Needs Testing',
			detail: joined('Settings changed since the last test', share(stale.length)),
			checks
		};
	}
	const untested = checks.filter((check) => check.tone === 'muted');
	if (untested.length > 0) {
		return {
			tone: 'muted',
			label: 'Not Tested',
			detail: joined('Never tested', share(untested.length)),
			checks
		};
	}
	const latest = checks.reduce(
		(last, check) => (check.checkedAt > last ? check.checkedAt : last),
		''
	);
	const scope = clustered ? (total === 1 ? '1 node' : `All ${total} nodes`) : '';
	return {
		tone: 'good',
		label: 'Connected',
		detail: joined(scope, `tested ${ago(latest)}`),
		checks
	};
}

const SSH_REASONS: [RegExp, string][] = [
	[/host_key_changed|remote host identification has changed/, 'The host’s SSH key changed'],
	[/host_key_unlearned/, 'The host key isn’t stored yet. Test the connection first.'],
	[/host key verification failed/, 'The host’s SSH key didn’t match'],
	[/permission denied \(|permission denied, please/, 'The host rejected the SSH key'],
	[/incorrect passphrase|passphrase/, 'The SSH key needs a passphrase, which Sylve can’t use'],
	[/timed out|context deadline/, 'The host didn’t answer (timed out)'],
	[/connection refused/, 'The host refused the SSH connection'],
	[
		/could not resolve hostname|name or service not known|no address associated|hostname nor servname/,
		'The host name couldn’t be resolved'
	],
	[/no route to host|network is unreachable|host is down/, 'There’s no network route to the host'],
	[/connection (closed|reset)/, 'The host closed the SSH connection'],
	[/backup_pool_not_found/, 'The backup root’s pool doesn’t exist on the host'],
	[
		/backup_root_not_found|backup_root_provisioning_required/,
		'The backup root doesn’t exist on the host'
	],
	[/root_creation_not_authorized/, 'Sylve isn’t allowed to create the backup root'],
	[/backup_root_create/, 'The backup root couldn’t be created'],
	[/zfs: not found|command not found|zfs_service_not_available/, 'ZFS isn’t available on the host'],
	[
		/not permitted|subcommand not allowed|permission denied/,
		'The host doesn’t allow the ZFS commands Sylve needs'
	],
	[/backup_root_check_failed/, 'The backup root couldn’t be checked'],
	[/ssh_connection_failed|backup_target_unreachable/, 'Sylve couldn’t connect over SSH']
];

export function targetError(text: string): string {
	const raw = text.toLowerCase();
	for (const [pattern, message] of SSH_REASONS) if (pattern.test(raw)) return message;
	return raw.trim() ? 'The connection test failed' : 'The last test failed';
}

const REQUEST_REASONS: [RegExp, string | ((match: RegExpMatchArray) => string)][] = [
	[
		/backup_target_name_conflict|unique constraint failed: backup_targets\.name/,
		'Another target uses this name'
	],
	[
		/endpoint_immutable|root_immutable|create_root_immutable/,
		'The endpoint and backup root can’t change. Create a new target instead.'
	],
	[
		/update_mode_conflict|update_stale|cluster_leadership_changed|host_key_reset_stale|revision_conflict/,
		'It changed in the meantime. Refresh and try again.'
	],
	[/must_be_disabled_for_key_rotation/, 'Disable the target before replacing its key'],
	[/must_be_disabled_before_delete/, 'Disable the target before deleting it'],
	[
		/target_in_use_by_backup_jobs: (\d+)/,
		(match) => `${match[1] === '1' ? '1 backup job uses' : `${match[1]} backup jobs use`} it`
	],
	[/target_in_use_by_restore_operations/, 'A restore from it hasn’t finished yet'],
	[/provision_pending/, 'Its backup root is still being set up'],
	[
		/has_active_operations|host_key_reset_busy/,
		'Wait for its running backups and restores to finish'
	],
	[/managed_ssh_key_required/, 'Paste the SSH private key'],
	[
		/save_ssh_key_failed|ssh_key_materialize_failed|key_unavailable/,
		'Sylve couldn’t store the SSH key'
	],
	[
		/host_key_install_conflict|host_key_already_trusted/,
		'A host key is already stored. Test the connection.'
	],
	[/host_key_state_unavailable/, 'Sylve can’t read the stored host key right now'],
	[/ssh_host_key_file_unavailable/, 'Sylve can’t write its host key file'],
	[/invalid_ssh_host/, 'The SSH host isn’t valid'],
	[/invalid_backup_root/, 'The backup root isn’t a valid dataset'],
	[/invalid_ssh_port/, 'The SSH port isn’t valid'],
	[/backup_target_not_found/, 'This target no longer exists'],
	[
		/validation_node_invalid|not_raft_voter|not_raft_member/,
		'That node can’t test targets right now'
	],
	[
		/backup_target_service_unavailable|target_validation_unavailable|raft|leader_not_available/,
		'The cluster can’t handle this right now. Try again shortly.'
	]
];

export function requestError(
	response: Pick<APIResponse, 'message' | 'error'>,
	fallback: string
): string {
	const raw = errorText(response).toLowerCase();
	const forwarded = clusterForwardError(raw);
	if (forwarded) return forwarded;
	for (const [pattern, message] of REQUEST_REASONS) {
		const match = raw.match(pattern);
		if (match) return typeof message === 'string' ? message : message(match);
	}
	if (/target_validation_failed|ssh|backup_root|backup_pool|host_key/.test(raw)) {
		const reason = targetError(raw);
		return reason === 'The connection test failed' ? fallback : reason;
	}
	return fallback;
}

export function nameIssue(value: string, targets: BackupTarget[], self = 0): string {
	const name = value.trim();
	if (!name) return 'Required';
	if (name.length < 2) return 'Use at least 2 characters';
	if (targets.some((target) => target.id !== self && target.name.trim() === name)) {
		return 'Another target uses this name';
	}
	return '';
}

function dnsHost(value: string): boolean {
	const host = value.endsWith('.') ? value.slice(0, -1) : value;
	if (!host || host.length > 253 || /^[\d.]+$/.test(host)) return false;
	return host
		.split('.')
		.every((label) => /^[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?$/.test(label));
}

export function sshHostIssue(raw: string): string {
	const value = raw.trim();
	if (!value) return 'Required';
	if (/\s/.test(value)) return 'Remove the spaces';
	const at = value.indexOf('@');
	const user = at >= 0 ? value.slice(0, at) : '';
	let host = at >= 0 ? value.slice(at + 1) : value;
	if (at >= 0 && !/^[A-Za-z0-9_][A-Za-z0-9_.-]{0,63}$/.test(user))
		return 'The user name isn’t valid';
	if (!host) return 'Add the host after @';
	if (host.includes('@') || host.startsWith('-')) return 'Use user@host';
	if (host.startsWith('[')) {
		host = host.endsWith(']') ? host.slice(1, -1) : '';
		return isValidIPv6(host) && !host.includes('%') ? '' : 'Use [ ] only around an IPv6 address';
	}
	if (host.includes(':'))
		return isValidIPv6(host) && !host.includes('%') ? '' : 'The IPv6 address isn’t valid';
	if (/^[\d.]+$/.test(host)) return isValidIPv4(host) ? '' : 'The IPv4 address isn’t valid';
	if (value.length < 3) return 'Use at least 3 characters';
	return dnsHost(host) ? '' : 'Use a host name or IP address';
}

export function portIssue(raw: string): string {
	const value = raw.trim();
	if (!value) return 'Required';
	if (!/^\d+$/.test(value)) return 'Digits only';
	const port = Number(value);
	return port >= 1 && port <= 65535 ? '' : 'Use 1 to 65535';
}

export function rootIssue(raw: string): string {
	const value = raw.trim();
	if (!value) return 'Required';
	if (/\s/.test(value)) return 'Remove the spaces';
	if (/[@#]/.test(value)) return 'Use a dataset, not a snapshot';
	const parts = value.split('/');
	if (parts.some((part) => part === '')) return 'Remove the extra slash';
	if (!/^[A-Za-z]/.test(parts[0])) return 'Start with the pool name';
	if (parts.some((part) => part === '.' || part === '..' || !/^[A-Za-z0-9_.:-]+$/.test(part))) {
		return 'Use letters, digits and - _ . : only';
	}
	return value.length < 2 ? 'Use at least 2 characters' : '';
}

function opensshCipher(body: string): string {
	try {
		const bytes = atob(body.replace(/\s+/g, ''));
		const magic = 'openssh-key-v1\0';
		if (!bytes.startsWith(magic)) return '';
		const offset = magic.length;
		const length =
			(bytes.charCodeAt(offset) << 24) |
			(bytes.charCodeAt(offset + 1) << 16) |
			(bytes.charCodeAt(offset + 2) << 8) |
			bytes.charCodeAt(offset + 3);
		return bytes.slice(offset + 4, offset + 4 + length);
	} catch {
		return '';
	}
}

export function keyIssue(raw: string): string {
	const value = raw.trim();
	if (!value) return 'Required';
	if (/^(ssh-(rsa|ed25519|dss)|ecdsa-sha2-|sk-)/.test(value)) {
		return 'That’s a public key. Paste the private key.';
	}
	const block = value.match(
		/-----BEGIN ([A-Z0-9 ]*)PRIVATE KEY-----([\s\S]*?)-----END [A-Z0-9 ]*PRIVATE KEY-----/
	);
	if (!block) return 'Paste the whole key, BEGIN and END lines too';
	const encrypted =
		block[1].includes('ENCRYPTED') ||
		/Proc-Type:\s*4,ENCRYPTED/.test(block[2]) ||
		(block[1] === 'OPENSSH ' && !['', 'none'].includes(opensshCipher(block[2])));
	return encrypted ? 'Use a key without a passphrase' : '';
}

export function updateInput(
	target: BackupTarget,
	change: Partial<Pick<BackupTargetInput, 'name' | 'description' | 'enabled' | 'sshKey'>>
): BackupTargetInput {
	return {
		name: target.name,
		sshHost: target.sshHost,
		sshPort: target.sshPort || 22,
		backupRoot: target.backupRoot,
		createBackupRoot: target.createBackupRoot,
		description: target.description,
		enabled: target.enabled,
		...change
	};
}

export function jobsLabel(count: number): string {
	return count === 1 ? '1 backup job' : `${count} backup jobs`;
}
