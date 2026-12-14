/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { ContainerDetail } from '$lib/types/container/container';
import { getContext, setContext, type Snippet } from 'svelte';
import type { Item, Live } from '../containers';

export type ContainerPage = {
	readonly hostname: string;
	readonly ocId: number;
	readonly container: ContainerDetail | null;
	readonly item: Item | null;
	readonly live: Live | null;
	readonly now: number;
	refresh(): Promise<void>;
	setToolbar(toolbar: Snippet): () => void;
	onRefresh(listener: () => unknown): () => void;
};

const KEY = Symbol('zen-container-page');

export function setContainerPage(page: ContainerPage) {
	setContext(KEY, page);
}

export function getContainerPage(): ContainerPage {
	return getContext<ContainerPage>(KEY);
}
