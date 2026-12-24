/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { browser } from '$app/environment';
import { storage } from '$lib';
import { sleep } from '$lib/utils';
import { MediaQuery } from 'svelte/reactivity';

const mobile = browser && window.matchMedia('(max-width: 767px), (pointer: coarse)').matches;
const moreContrast = new MediaQuery('(prefers-contrast: more)');

export const ui = {
	get zen() {
		return (storage.interface ?? (mobile || __SYLVE_DEMO__ ? 'zen' : 'classic')) === 'zen';
	},
	get highContrast() {
		return storage.highContrast ?? moreContrast.current;
	}
};

export function toggleHighContrast() {
	const next = !ui.highContrast;
	storage.highContrast = next === moreContrast.current ? null : next;
}

export const alerts = $state({ count: 0, open: false });
export const entering = $state({ zen: false, classic: false });

export function homePath(): string {
	return ui.zen ? `/${storage.localHostname || storage.hostname}/summary` : '/datacenter/summary';
}

export async function setInterface(value: 'zen' | 'classic') {
	if (value === 'classic') {
		entering.classic = true;
		await sleep(350);
		storage.interface = value;
		await sleep(1400);
		entering.classic = false;
		return;
	}

	entering.zen = true;
	await sleep(350);
	storage.interface = value;
	await sleep(1400);
	entering.zen = false;
}
