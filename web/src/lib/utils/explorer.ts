/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2025 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { FileNode } from '$lib/types/system/file-explorer';

export type SortBy =
	| 'name-asc'
	| 'name-desc'
	| 'modified-asc'
	| 'modified-desc'
	| 'size-desc'
	| 'type';

export interface BreadcrumbItem {
	name: string;
	path: string;
	isLast: boolean;
}

export function generateBreadcrumbItems(currentPath: string): BreadcrumbItem[] {
	const parts = currentPath.split('/').filter(Boolean);
	const items: BreadcrumbItem[] = [];

	items.push({ name: 'My Files', path: '/', isLast: parts.length === 0 });

	let currentBreadcrumbPath = '';
	for (let i = 0; i < parts.length; i++) {
		currentBreadcrumbPath += '/' + parts[i];
		items.push({
			name: parts[i],
			path: currentBreadcrumbPath,
			isLast: i === parts.length - 1
		});
	}
	return items;
}

export function sortFileItems(items: FileNode[], sortBy: SortBy): FileNode[] {
	const sortedItems = [...items];

	switch (sortBy) {
		case 'name-asc':
			return sortedItems.sort((a, b) => {
				const nameA = (a.id.split('/').pop() || a.id).toLowerCase();
				const nameB = (b.id.split('/').pop() || b.id).toLowerCase();
				return nameA.localeCompare(nameB);
			});
		case 'name-desc':
			return sortedItems.sort((a, b) => {
				const nameA = (a.id.split('/').pop() || a.id).toLowerCase();
				const nameB = (b.id.split('/').pop() || b.id).toLowerCase();
				return nameB.localeCompare(nameA);
			});
		case 'modified-asc':
			return sortedItems.sort((a, b) => a.date.getTime() - b.date.getTime());
		case 'modified-desc':
			return sortedItems.sort((a, b) => b.date.getTime() - a.date.getTime());
		case 'size-desc':
			return sortedItems.sort((a, b) => {
				const sizeA = a.size || 0;
				const sizeB = b.size || 0;
				return sizeB - sizeA;
			});
		case 'type':
			return sortedItems.sort((a, b) => {
				if (a.type !== b.type) {
					return a.type === 'folder' ? -1 : 1;
				}
				const nameA = (a.id.split('/').pop() || a.id).toLowerCase();
				const nameB = (b.id.split('/').pop() || b.id).toLowerCase();
				return nameA.localeCompare(nameB);
			});
		default:
			return sortedItems;
	}
}

export function protectionReason(reason: string | undefined, mount?: string): string {
	switch (reason) {
		case undefined:
		case '':
			return '';
		case 'root':
			return 'The root folder can’t be changed.';
		case 'system_folder':
			return 'Items directly under / belong to the operating system.';
		case 'base_system':
			return 'It’s part of the FreeBSD base system.';
		case 'mount_point':
			return mount ? `${mount} is mounted here.` : 'Another file system is mounted here.';
		case 'contains_mount_point':
			return 'Another file system is mounted inside it.';
		case 'jail_root':
			return 'It’s the root folder of a jail.';
		case 'sylve_data':
			return 'Sylve keeps its own data here.';
		case 'contains_sylve_data':
			return 'Sylve’s own data is inside it.';
		default:
			return 'It’s protected.';
	}
}

export const PERMISSION_CLASSES = [
	{ label: 'Owner', shift: 6 },
	{ label: 'Group', shift: 3 },
	{ label: 'Others', shift: 0 }
] as const;

export const PERMISSION_BITS = [
	{ label: 'Read', bit: 4 },
	{ label: 'Write', bit: 2 },
	{ label: 'Execute', bit: 1 }
] as const;

export const SPECIAL_BITS = [
	{ label: 'Set User ID', bit: 0o4000 },
	{ label: 'Set Group ID', bit: 0o2000 },
	{ label: 'Sticky', bit: 0o1000 }
] as const;

export function parseMode(value: string | undefined): number | null {
	const text = value?.trim() ?? '';
	return /^[0-7]{1,4}$/.test(text) ? parseInt(text, 8) : null;
}

export function formatMode(mode: number): string {
	return mode.toString(8).padStart(4, '0');
}

export function symbolicMode(mode: number, kind: string): string {
	const triplet = (shift: number, special: boolean, mark: string) => {
		const execute = (mode & (1 << shift)) !== 0;
		return (
			(mode & (4 << shift) ? 'r' : '-') +
			(mode & (2 << shift) ? 'w' : '-') +
			(special ? (execute ? mark : mark.toUpperCase()) : execute ? 'x' : '-')
		);
	};
	return (
		kind +
		triplet(6, (mode & 0o4000) !== 0, 's') +
		triplet(3, (mode & 0o2000) !== 0, 's') +
		triplet(0, (mode & 0o1000) !== 0, 't')
	);
}

export function nodeKindChar(node: FileNode): string {
	if (node.type === 'folder') return 'd';
	switch (node.special) {
		case 'fifo':
			return 'p';
		case 'socket':
			return 's';
		case 'device':
			return 'c';
		default:
			return '-';
	}
}
