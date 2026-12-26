/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

export function targetPoolFor(
	pool: string,
	targetPools: Record<string, string>,
	targetNodePools: string[]
): string {
	return targetPools[pool] ?? (targetNodePools.includes(pool) ? pool : '');
}

export function needsPoolMapping(
	guestPools: string[],
	targetNodePools: string[],
	targetPools: Record<string, string>
): boolean {
	return (
		guestPools.length > 0 &&
		targetNodePools.length > 0 &&
		(Object.keys(targetPools).length > 0 ||
			guestPools.some((pool) => !targetNodePools.includes(pool)))
	);
}

export function fillMissingPools(
	guestPools: string[],
	targetNodePools: string[],
	targetPools: Record<string, string>
): Record<string, string> | null {
	const used = guestPools
		.map((pool) => targetPoolFor(pool, targetPools, targetNodePools))
		.filter(Boolean);
	const next = { ...targetPools };
	let changed = false;
	for (const pool of guestPools) {
		if (targetPoolFor(pool, targetPools, targetNodePools)) continue;
		const free = targetNodePools.find((target) => !used.includes(target)) ?? targetNodePools[0];
		if (!free) continue;
		next[pool] = free;
		used.push(free);
		changed = true;
	}
	return changed ? next : null;
}
