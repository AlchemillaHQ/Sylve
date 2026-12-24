/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { Need } from '$lib/stores/permissions.svelte';

export interface NavigationItem {
	id: string;
	label: string;
	icon?: string;
	href?: string;
	need?: Need;
	children?: NavigationItem[];
	defaultOpen?: boolean;
}

export function matches(href: string, pathname: string): boolean {
	return pathname === href || pathname.startsWith(`${href}/`);
}

export function currentHref(items: NavigationItem[], pathname: string): string | null {
	let best: string | null = null;
	for (const item of items) {
		if (item.href && matches(item.href, pathname) && item.href.length > (best?.length ?? -1)) {
			best = item.href;
		}
		const nested = item.children ? currentHref(item.children, pathname) : null;
		if (nested && nested.length > (best?.length ?? -1)) best = nested;
	}
	return best;
}

export function isCurrent(item: NavigationItem, current: string | null): boolean {
	return Boolean(item.href && item.href === current);
}

export function containsCurrent(item: NavigationItem, current: string | null): boolean {
	return (
		isCurrent(item, current) ||
		Boolean(item.children?.some((child) => containsCurrent(child, current)))
	);
}

export function activeAncestors(items: NavigationItem[], current: string | null): string[] {
	return items.flatMap((item) =>
		item.children && containsCurrent(item, current)
			? [item.id, ...activeAncestors(item.children, current)]
			: []
	);
}

export function groupIds(items: NavigationItem[]): string[] {
	return items.flatMap((item) =>
		item.children?.length ? [item.id, ...groupIds(item.children)] : []
	);
}

export function filterNavigation(items: NavigationItem[], query: string): NavigationItem[] {
	const words = query.toLocaleLowerCase().split(/\s+/).filter(Boolean);
	if (words.length === 0) return items;
	const visit = (list: NavigationItem[], trail: string): NavigationItem[] =>
		list.flatMap((item) => {
			const path = `${trail} ${item.label.toLocaleLowerCase()}`;
			if (item.children?.length) {
				const children = visit(item.children, path);
				return children.length > 0 ? [{ ...item, children }] : [];
			}
			return words.every((word) => path.includes(word)) ? [item] : [];
		});
	return visit(items, '');
}
