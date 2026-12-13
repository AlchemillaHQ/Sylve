/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { Jail } from '$lib/types/jail/jail';
import { getContext, setContext, type Snippet } from 'svelte';
import type { Live } from '../jails';

export type JailPage = {
	readonly hostname: string;
	readonly ctId: number;
	readonly jail: Jail | null;
	readonly live: Live | null;
	readonly now: number;
	refresh(): Promise<void>;
	setToolbar(toolbar: Snippet): () => void;
	onRefresh(listener: () => unknown): () => void;
};

const KEY = Symbol('zen-jail-page');

export function setJailPage(page: JailPage) {
	setContext(KEY, page);
}

export function getJailPage(): JailPage {
	return getContext<JailPage>(KEY);
}
