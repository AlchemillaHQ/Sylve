/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import {
	containerTitle,
	type ContainerImage,
	type ContainerListItem
} from '$lib/types/container/container';

export type Row = ContainerImage & { pool: string; key: string };
export type Memory = { pools: string[]; rows: Row[]; containers: ContainerListItem[] };

const memory = new Map<string, Memory>();

export function recallImages(hostname: string): Memory | null {
	return memory.get(hostname) ?? null;
}

export function rememberImages(hostname: string, value: Memory) {
	memory.set(hostname, value);
}

export function rowsOf(pool: string, images: ContainerImage[]): Row[] {
	return images.map((image) => ({ ...image, pool, key: `${pool}/${image.id}` }));
}

export function referenceOf(image: string): { path: string; name: string; tag: string } {
	const at = image.indexOf('@');
	const base = at < 0 ? image : image.slice(0, at);
	const slash = base.lastIndexOf('/');
	const colon = base.lastIndexOf(':');
	const path = colon > slash ? base.slice(0, colon) : base;
	const tag = at >= 0 ? image.slice(at + 1, at + 20) : colon > slash ? base.slice(colon + 1) : '';
	return { path, name: path.slice(path.lastIndexOf('/') + 1), tag };
}

export function nameOf(row: Row): string {
	return row.names[0] ?? row.previous;
}

export function untagged(row: Row): boolean {
	return row.names.length === 0;
}

export function osLabel(os: string): string {
	return os === 'freebsd' ? 'FreeBSD' : os === 'linux' ? 'Linux' : os || '—';
}

export function usersOf(
	row: Row,
	containers: ContainerListItem[]
): { known: ContainerListItem[]; others: number } {
	const known = row.containers
		.map((ocId) => containers.find((container) => container.ocId === ocId))
		.filter((container): container is ContainerListItem => Boolean(container))
		.sort((a, b) => containerTitle(a).localeCompare(containerTitle(b)));
	return { known, others: row.containers.length - known.length };
}

export function unusedImage(row: Row): boolean {
	return row.containers.length === 0 && row.snapshots.length === 0;
}

export function snapshotLabels(row: Row, containers: ContainerListItem[]): string[] {
	return row.snapshots.map((snapshot) => {
		const owner = containers.find((container) => container.ocId === snapshot.ocId);
		const origin = snapshot.stack || (owner ? containerTitle(owner) : `Container ${snapshot.ocId}`);
		return `${snapshot.name} · ${origin}`;
	});
}

export function newerBuild(row: Row, containers: ContainerListItem[]): boolean {
	if (untagged(row)) return false;
	return containers.some(
		(container) => row.containers.includes(container.ocId) && Boolean(container.updateDigest)
	);
}

export function containerStem(image: string): string {
	return (
		referenceOf(image)
			.name.replace(/[^A-Za-z0-9-]+/g, '-')
			.replace(/^-+|-+$/g, '')
			.slice(0, 60) || 'container'
	);
}

export function count(value: number, one: string, many: string): string {
	return `${value} ${value === 1 ? one : many}`;
}
