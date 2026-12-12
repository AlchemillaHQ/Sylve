/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { VM } from '$lib/types/vm/vm';
import { getContext, setContext, type Snippet } from 'svelte';

export type VMPage = {
	readonly hostname: string;
	readonly rid: number;
	readonly vm: VM | null;
	readonly now: number;
	refresh(): Promise<void>;
	setToolbar(toolbar: Snippet): () => void;
	onRefresh(listener: () => unknown): () => void;
};

const KEY = Symbol('zen-vm-page');

export function setVMPage(page: VMPage) {
	setContext(KEY, page);
}

export function getVMPage(): VMPage {
	return getContext<VMPage>(KEY);
}
