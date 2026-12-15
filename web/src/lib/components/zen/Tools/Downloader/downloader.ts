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
import {
	DownloadDeleteResultSchema,
	type Download,
	type DownloadStorageChoices,
	type DownloadType
} from '$lib/types/utilities/downloader';
import { formatBytesBinary } from '$lib/utils/bytes';
import { isTarArchiveName } from '$lib/utils/downloader-processing';
import { isValidAbsPath, isValidFileName } from '$lib/utils/string';
import isMagnet from 'validator/lib/isMagnetURI';
import type { Outcome, Tone } from '../../Datacenter/Backups/shared';

export type Kind = DownloadType;
export type Filter = 'all' | Kind;
export type Source = 'http' | 'magnet' | 'path' | '';
export type Phase = 'starting' | 'downloading' | 'processing' | 'paused' | 'done' | 'failed';
export type File = Download['files'][number];

export type Entry = {
	key: string;
	download: Download;
	file: File | null;
	name: string;
	folder: string;
	size: number;
	added: number;
	children?: Entry[];
};

export const KINDS: { value: Kind; label: string; plural: string }[] = [
	{ value: 'uncategorized', label: 'General', plural: 'General' },
	{ value: 'base-rootfs', label: 'Jail Base', plural: 'Jail Bases' },
	{ value: 'cloud-init', label: 'Cloud Image', plural: 'Cloud Images' }
];

export const KIND_HELP =
	'Where Sylve offers it: General for VM install media and other files, Jail Base when creating jails, and Cloud Image for cloud-init VMs.';

export const EXTRACT_HELP =
	'Unpacks tar archives and compressed files (.gz, .xz, .bz2, .zst) when the download finishes. Jail bases need this.';

export const RAW_HELP =
	'Converts disk images such as qcow2, vmdk or vhdx to raw when the download finishes, so VMs can boot from them.';

export const STORAGE_HELP =
	'Where the file is kept. Default is Sylve’s data folder; a pool uses its sylve/downloads dataset.';

export function kindOf(download: Download): Kind {
	return download.uType || 'uncategorized';
}

export function kindLabel(kind: Kind): string {
	return KINDS.find((entry) => entry.value === kind)?.label ?? 'General';
}

export function sourceOf(text: string): Source {
	const value = text.trim();
	if (/^magnet:/i.test(value)) return isMagnet(value) ? 'magnet' : '';
	if (/^https?:\/\//i.test(value)) {
		try {
			return new URL(value).hostname ? 'http' : '';
		} catch {
			return '';
		}
	}
	return isValidAbsPath(value) ? 'path' : '';
}

export const SOURCE_LABELS: Record<Exclude<Source, ''>, string> = {
	http: 'Web',
	magnet: 'Torrent',
	path: 'Local File'
};

export function nameIssue(name: string): string {
	const value = name.trim();
	return isValidFileName(value) && value !== '.' && value !== '..' ? '' : 'Not a valid file name';
}

export function rawBlock(name: string): string {
	return name && isTarArchiveName(name) ? 'Tar archives can’t be converted to RAW' : '';
}

function baseName(path: string): string {
	return path.split('/').filter(Boolean).pop() ?? path;
}

export function fileOnDisk(download: Download): string {
	return baseName(download.path) || download.name;
}

function untitled(download: Download): string {
	if (download.type !== 'torrent') return 'Unnamed Download';
	return download.status === 'pending' || download.status === 'processing'
		? 'Loading Torrent…'
		: 'Unnamed Torrent';
}

export function titleOf(download: Download): string {
	return download.name.trim() || untitled(download);
}

function timeOf(value: string): number {
	const time = new Date(value).getTime();
	return Number.isNaN(time) ? 0 : time;
}

function sharedRoot(files: File[]): number {
	const roots = new Set(files.map((file) => file.name.split('/')[0]));
	return roots.size === 1 && files.every((file) => file.name.includes('/')) ? 1 : 0;
}

export function buildEntries(downloads: Download[]): Entry[] {
	return downloads.map((download) => {
		const added = timeOf(download.createdAt);
		const skip = sharedRoot(download.files);
		const children =
			download.files.length > 1
				? [...download.files]
						.sort((a, b) => a.name.localeCompare(b.name))
						.map((file) => {
							const parts = file.name.split('/').filter(Boolean).slice(skip);
							return {
								key: `${download.id}/${file.id}`,
								download,
								file,
								name: parts.pop() ?? file.name,
								folder: parts.join('/'),
								size: file.size,
								added
							};
						})
				: undefined;
		return {
			key: String(download.id),
			download,
			file: null,
			name: titleOf(download),
			folder: '',
			size: download.size,
			added,
			children
		};
	});
}

export function phaseOf(download: Download): Phase {
	if (download.status === 'done') return 'done';
	if (download.status === 'failed') return 'failed';
	if (download.error) return 'paused';
	if (download.status === 'processing' && download.type !== 'torrent') return 'processing';
	return download.progress > 0 ? 'downloading' : 'starting';
}

export function isActive(download: Download): boolean {
	return download.status === 'pending' || download.status === 'processing';
}

const STORAGE_REASONS: Record<string, string> = {
	download_storage_unavailable: 'Its storage isn’t available',
	download_storage_changed: 'Its storage changed since it was added',
	download_storage_read_only: 'Its storage is read-only',
	download_storage_invalid: 'Its storage can’t hold downloads',
	download_storage_in_use: 'Its storage is busy'
};

const FAILURES: [RegExp, string | ((match: RegExpMatchArray) => string)][] = [
	[/magnet_metadata_timeout/, 'No peer sent the torrent’s details within 15 minutes'],
	[/download_payload_unavailable/, 'The downloaded file went missing'],
	[/invalid_(http|torrent|path)_source/, 'The source isn’t valid'],
	[/download_cleanup_failed/, 'A delete didn’t finish. Delete it again'],
	[/download_queue_unavailable/, 'The download queue isn’t running'],
	[/download_storage_\w+/, (match) => STORAGE_REASONS[match[0]] ?? 'Its storage isn’t available'],
	[/automatic extraction requires/, 'It isn’t an archive Sylve can extract'],
	[/tar archives cannot be converted/, 'Tar archives can’t be converted to RAW'],
	[/certificate|x509/i, 'The server’s certificate couldn’t be verified'],
	[/server returned (\d{3}(?: [^"]*)?)/i, (match) => `The server answered ${match[1].trim()}`],
	[/no such host/i, 'The server couldn’t be found'],
	[/connection refused/i, 'The server refused the connection'],
	[/connection reset/i, 'The server dropped the connection'],
	[/timeout|deadline exceeded/i, 'The server took too long to answer'],
	[/no space left/i, 'The disk is full'],
	[/destination (file )?exists|file exists/i, 'A file with this name is already there']
];

export function problemOf(error: string): string {
	const text = error.trim();
	for (const [pattern, explain] of FAILURES) {
		const match = text.match(pattern);
		if (match) return typeof explain === 'string' ? explain : explain(match);
	}
	return text.split('\n')[0];
}

export type Status = {
	phase: Phase;
	label: string;
	tone: Tone;
	busy: boolean;
	note: string;
	detail: string;
};

function processing(download: Download): string {
	if (download.automaticExtraction && download.automaticRawConversion) {
		return 'Extracting, then converting to RAW';
	}
	if (download.automaticExtraction) return 'Extracting';
	if (download.automaticRawConversion) return 'Converting to RAW';
	return 'Finishing up';
}

function processed(download: Download): string {
	const extracted = download.extractedPath ?? '';
	if (!extracted) return '';
	if (!extracted.endsWith('.raw')) return 'Extracted';
	return download.automaticExtraction ? 'Extracted and converted to RAW' : 'Converted to RAW';
}

export function statusOf(download: Download): Status {
	const phase = phaseOf(download);
	const error = download.error?.trim() ?? '';
	switch (phase) {
		case 'starting':
			return {
				phase,
				label: 'Starting',
				tone: 'muted',
				busy: true,
				note: download.type === 'torrent' ? 'Fetching torrent details' : 'Waiting to start',
				detail: ''
			};
		case 'downloading':
			return {
				phase,
				label: 'Downloading',
				tone: 'muted',
				busy: true,
				note: `${Math.min(99, download.progress)}%`,
				detail: ''
			};
		case 'processing':
			return {
				phase,
				label: 'Processing',
				tone: 'muted',
				busy: true,
				note: processing(download),
				detail: ''
			};
		case 'paused':
			return {
				phase,
				label: 'Paused',
				tone: 'warning',
				busy: false,
				note: problemOf(error),
				detail: error
			};
		case 'failed':
			return {
				phase,
				label: 'Failed',
				tone: 'danger',
				busy: false,
				note: error ? problemOf(error) : 'It stopped without a reason',
				detail: error
			};
		default:
			return {
				phase,
				label: 'Done',
				tone: 'good',
				busy: false,
				note: processed(download),
				detail: ''
			};
	}
}

export function originOf(entry: Entry): string {
	const download = entry.download;
	if (entry.file) return entry.folder;
	if (download.type === 'torrent') {
		return download.files.length > 1 ? `Torrent · ${download.files.length} files` : 'Torrent';
	}
	if (download.type === 'path') return download.isUpload ? 'Uploaded' : download.url;
	try {
		return new URL(download.url).host;
	} catch {
		return download.url;
	}
}

export function sourceText(download: Download): string {
	if (download.type === 'path' && download.isUpload) return 'Uploaded from a browser';
	return download.url;
}

export function sizeText(entry: Entry): string {
	if (entry.size > 0) return formatBytesBinary(entry.size);
	return entry.file || entry.download.status === 'done' ? formatBytesBinary(0) : '—';
}

export function searchText(entry: Entry): string {
	const download = entry.download;
	const status = statusOf(download);
	return [
		entry.name,
		entry.folder,
		entry.file ? download.name : '',
		entry.file ? '' : kindLabel(kindOf(download)),
		entry.file ? '' : `${status.label} ${status.note}`,
		download.storagePool || 'Default',
		download.type === 'path' && download.isUpload ? 'Uploaded' : download.url
	]
		.join(' ')
		.toLocaleLowerCase();
}

export type LinkTarget = { name: string; blocked: string };

export function linkOf(entry: Entry): LinkTarget {
	const download = entry.download;
	if (entry.file) return { name: entry.file.name, blocked: '' };
	if (download.status !== 'done') {
		return {
			name: '',
			blocked: download.status === 'failed' ? 'It didn’t finish' : 'It isn’t finished yet'
		};
	}
	if (download.type !== 'torrent') return { name: download.name, blocked: '' };
	if (download.files.length === 1) return { name: download.files[0].name, blocked: '' };
	if (!download.files.length) return { name: '', blocked: 'This torrent has no files' };
	return { name: '', blocked: 'Expand it to pick a file' };
}

export type StorageChoice = { value: string; label: string; blocked: string };

const CHOICE_REASONS: Record<string, string> = {
	download_storage_unavailable: 'Not available',
	download_storage_changed: 'Changed',
	download_storage_read_only: 'Read-only',
	download_storage_invalid: 'Can’t hold downloads',
	download_storage_in_use: 'Busy'
};

export function storageChoices(choices: DownloadStorageChoices): StorageChoice[] {
	return choices.choices.map((choice) => ({
		value: choice.storagePool,
		label: choice.storagePool ? choice.label : 'Default',
		blocked: choice.available
			? ''
			: (CHOICE_REASONS[choice.reason ?? ''] ?? (choice.reason || 'Not available'))
	}));
}

export const DEFAULT_CHOICES: DownloadStorageChoices = {
	choices: [{ storagePool: '', label: 'Default', available: true }]
};

function codesOf(response: Pick<APIResponse, 'error' | 'message'>): string[] {
	const errors = Array.isArray(response.error) ? response.error : [response.error ?? ''];
	return [...errors, response.message ?? ''].map((code) => code.trim()).filter(Boolean);
}

const REASONS: Record<string, string> = {
	download_conflict:
		'It’s already in the downloader, or another download uses this file name. Delete that one or pick another name.',
	download_request_unprocessable:
		'Sylve can’t use this. Check that the source works and the file name is valid.',
	incompatible_post_processing_options: 'Tar archives can’t be converted to RAW.',
	invalid_download_request: 'Something in the request isn’t valid.',
	invalid_request: 'Something in the request isn’t valid.',
	download_not_found: 'This download isn’t there anymore.',
	download_active: 'It’s busy right now. Try again when it finishes.',
	download_cleanup_failed: 'Some of its files couldn’t be removed.',
	download_queue_unavailable: 'The download queue isn’t running. Try again shortly.',
	utilities_not_ready: 'The downloader is still starting. Try again in a moment.',
	download_storage_invalid: 'This storage can’t hold downloads.',
	download_storage_unavailable: 'This storage isn’t available right now.',
	download_storage_changed: 'This storage changed. Refresh and try again.',
	download_storage_read_only: 'This storage is read-only.',
	download_storage_in_use: 'This storage is busy. Try again in a moment.',
	request_too_large: 'The request is too large.',
	signed_download_not_found: 'This file isn’t there anymore.',
	signed_download_not_ready: 'It isn’t finished yet.',
	invalid_signed_download_request: 'This file can’t be downloaded.',
	forbidden: 'You don’t have permission to do this.'
};

export function downloaderReason(
	response: Pick<APIResponse, 'error' | 'message'>,
	fallback: string
): string {
	for (const code of codesOf(response)) {
		if (REASONS[code]) return REASONS[code];
	}
	return fallback;
}

function names(list: string[]): string {
	if (list.length <= 1) return list[0] ?? '';
	return `${list.slice(0, -1).join(', ')} and ${list[list.length - 1]}`;
}

export function deleteFailure(
	response: APIResponse,
	targets: Download[],
	fallback: string
): Outcome {
	const parsed = DownloadDeleteResultSchema.safeParse(response.data);
	const failed = parsed.success ? parsed.data.failed : [];
	const deleted = parsed.success ? parsed.data.deleted.length : 0;
	const label = (id: number, name: string) =>
		name || titleOf(targets.find((download) => download.id === id) ?? targets[0]);
	const used = failed.filter((item) => item.vmReferences.length);
	if (used.length) {
		const vms = (item: (typeof failed)[number]) =>
			names([...new Set(item.vmReferences.map((ref) => ref.vmName || `VM ${ref.vmRid}`))]);
		if (targets.length === 1) {
			const count = new Set(used[0].vmReferences.map((ref) => ref.vmRid)).size;
			return {
				error: `${vms(used[0])} ${count === 1 ? 'uses' : 'use'} it. Remove it from ${count === 1 ? 'that VM' : 'those VMs'} first.`
			};
		}
		return {
			error: `Nothing was deleted. ${used
				.map((item) => `${label(item.id, item.name)} is used by ${vms(item)}`)
				.join('. ')}. Remove them from the VMs first.`
		};
	}
	const busy = failed.filter((item) => item.code === 'download_active');
	if (busy.length) {
		return {
			error: `${targets.length > 1 ? 'Nothing was deleted. ' : ''}${names(
				busy.map((item) => label(item.id, item.name))
			)} ${busy.length === 1 ? 'is' : 'are'} busy right now. Try again when ${
				busy.length === 1 ? 'it finishes' : 'they finish'
			}.`
		};
	}
	const kept = failed.flatMap((item) => item.retainedPaths);
	if (deleted && failed.length) {
		return {
			error: `${deleted} deleted, but ${names(
				failed.map((item) => label(item.id, item.name))
			)} couldn’t be fully removed.`,
			detail: kept.join('\n')
		};
	}
	return {
		error: downloaderReason(response, fallback),
		detail: kept.join('\n')
	};
}

const UPLOAD_REASONS: Record<string, string> = {
	insufficient_storage: 'There isn’t enough free space',
	upload_capacity_exhausted: 'Too many uploads at once. Retry in a moment',
	invalid_filename: 'This file name isn’t allowed',
	upload_expired: 'The upload expired. Upload it again',
	upload_not_found: 'The upload isn’t there anymore. Upload it again',
	invalid_upload: 'The upload isn’t valid. Upload it again',
	upload_file_unavailable: 'The uploaded file went missing. Upload it again',
	download_destination_exists: 'A download with this file name already exists',
	upload_permission_denied: 'Permission was denied',
	upload_timed_out: 'The upload took too long',
	upload_cancelled: 'The upload was cancelled',
	upload_active: 'It’s still uploading',
	incompatible_post_processing_options: 'Tar archives can’t be converted to RAW',
	download_queue_unavailable: 'The download queue isn’t running. Retry in a moment',
	download_storage_invalid: 'This storage can’t hold downloads',
	download_storage_unavailable: 'This storage isn’t available right now',
	download_storage_changed: 'This storage changed. Close and try again',
	download_storage_read_only: 'This storage is read-only',
	superuser_required: 'Only administrators can upload files'
};

export function uploadReason(code: string, limit = 0): string {
	if ((code === 'file_too_large' || code === 'request_too_large') && limit > 0) {
		return `Larger than the ${formatBytesBinary(limit)} upload limit`;
	}
	return UPLOAD_REASONS[code] ?? 'The upload failed';
}

export function uploadFailure(response: string): string {
	try {
		const parsed = JSON.parse(response) as {
			message?: unknown;
			data?: { code?: unknown; limitBytes?: unknown } | null;
		};
		const code =
			typeof parsed.data?.code === 'string'
				? parsed.data.code
				: typeof parsed.message === 'string'
					? parsed.message
					: '';
		return uploadReason(code, Number(parsed.data?.limitBytes) || 0);
	} catch {
		return 'The upload failed';
	}
}

export function completionFailure(response: APIResponse): string {
	const data = response.data as { code?: unknown; limitBytes?: unknown } | null | undefined;
	const code =
		typeof data?.code === 'string' ? data.code : (codesOf(response)[0] ?? 'upload_failed');
	return uploadReason(code, Number(data?.limitBytes) || 0);
}
