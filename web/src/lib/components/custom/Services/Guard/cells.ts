/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { escapeHTML } from '$lib/utils/string';

export function iconCell(iconClass: string, text: string, tone: string, title = ''): string {
	return `<span title="${escapeHTML(title)}"><span class="${iconClass} ${tone} mr-1 inline-block size-[1em] shrink-0 align-[-0.125em]"></span>${escapeHTML(text)}</span>`;
}
