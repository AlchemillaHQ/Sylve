/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2025 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { Row } from '$lib/types/components/tree-table';
import { formatBytesBinary } from './bytes';
import { escapeHTML } from './string';
import { deepEqual } from 'fast-equals';
import {
	TabulatorFull,
	type CellComponent,
	type RowComponent,
	type Tabulator
} from 'tabulator-tables';

export function deselectAllRows(table: Tabulator | null) {
	if (table) {
		table.getRows().forEach((row) => {
			row.deselect();
		});
	}
}

function rowsBetween(from: RowComponent, to: RowComponent): RowComponent[] {
	if (from === to) return [from];

	for (const step of ['getNextRow', 'getPrevRow'] as const) {
		const rows = [from];
		for (let row = from[step](); row; row = row[step]()) {
			rows.push(row);
			if (row === to) return rows;
		}
	}

	return [];
}

function pageRows(row: RowComponent): RowComponent[] {
	let first = row;
	for (let prev = row.getPrevRow(); prev; prev = prev.getPrevRow()) first = prev;

	const rows = [first];
	for (let next = first.getNextRow(); next; next = next.getNextRow()) rows.push(next);
	return rows;
}

function isTyping(target: EventTarget | null): boolean {
	return (
		target instanceof HTMLElement &&
		(target.isContentEditable || ['INPUT', 'SELECT', 'TEXTAREA'].includes(target.tagName))
	);
}

export function addRowSelectionControls(table: Tabulator, multiple: boolean) {
	let anchor: RowComponent | null = null;
	let cursor: RowComponent | null = null;
	let base: RowComponent[] = [];

	const setAnchor = (row: RowComponent) => {
		anchor = cursor = row;
		base = table.getSelectedRows();
	};

	table.on('dataProcessed', () => {
		anchor = cursor = null;
		base = [];
	});

	table.on('rowClick', (event, row) => {
		if (multiple && event instanceof MouseEvent && event.shiftKey && anchor && anchor !== row) {
			const range = rowsBetween(anchor, row);
			if (range.length) table.selectRow(range);
			window.getSelection()?.removeAllRanges();
			cursor = row;
		} else {
			setAnchor(row);
		}
	});

	table.element.addEventListener('keydown', (event) => {
		if (isTyping(event.target) || event.altKey) return;

		const current = cursor ?? table.getSelectedRows().at(-1) ?? null;
		const ctrl = event.ctrlKey || event.metaKey;

		if (multiple && ctrl && event.key.toLowerCase() === 'a') {
			const start = current ?? table.getRows('visible')[0];
			if (!start) return;
			event.preventDefault();
			table.selectRow(pageRows(start));
			return;
		}

		if (ctrl) return;

		if (event.key === ' ' && current) {
			event.preventDefault();
			current.toggleSelect();
			setAnchor(current);
			return;
		}

		if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
		event.preventDefault();

		const next = current
			? event.key === 'ArrowDown'
				? current.getNextRow()
				: current.getPrevRow()
			: table.getRows('visible')[0];
		if (!next) return;

		if (multiple && event.shiftKey) {
			const start = anchor ?? current ?? next;
			if (!anchor) setAnchor(start);
			const target = new Set([...base, ...rowsBetween(start, next)]);
			table
				.getSelectedRows()
				.filter((row) => !target.has(row))
				.forEach((row) => row.deselect());
			table.selectRow([...target]);
			cursor = next;
		} else {
			table.deselectRow();
			next.select();
			setAnchor(next);
		}

		void table.scrollToRow(next, 'nearest', false);
	});
}

export function getTable(id: string): Tabulator | null {
	const table = TabulatorFull.findTable(`#${id}`);
	if (table) {
		return table[0];
	}

	return null;
}

export const renderWithIcon = (
	iconKey: string | string[],
	suffix: string,
	extraClass?: string,
	title?: string
) => {
	const keys = Array.isArray(iconKey) ? iconKey : [iconKey];

	const icons = keys
		.map((key) => {
			const [set, icon] = key.split(':');
			return `<span class="icon-[${set}--${icon}] shrink-0 h-3.5 w-3.5 ${extraClass || ''}"></span>`;
		})
		.join('');

	return `
		<span class="inline-flex items-center gap-1" title="${escapeHTML(title || '')}">
			${icons}
			<span>${suffix}</span>
		</span>
	`.trim();
};

export function renderBadge(label: string, colorClass: string): string {
	return `<span class="inline-flex items-center rounded border px-1 font-mono text-xs leading-tight ${colorClass}">${escapeHTML(label)}</span>`;
}

export function sizeFormatter(cell: CellComponent) {
	try {
		const value = cell.getValue();
		const num = Number(value);
		if (isNaN(num)) return value;
		return formatBytesBinary(num, { maxDecimals: 1 });
	} catch {
		return cell.getValue();
	}
}

export function addTabulatorFilters() {
	TabulatorFull.extendModule('filter', 'filters', {
		matchAny
	});
}

export function matchAny(data: unknown, filterParams: { query?: unknown }): boolean {
	const query = filterParams.query?.toString().toLowerCase();
	if (!query) return false;

	const searchQuery: string = query;

	function recursiveMatch(obj: unknown): boolean {
		if (obj === null || (typeof obj !== 'object' && typeof obj !== 'function')) {
			return false;
		}

		for (const key in obj) {
			const value = (obj as Record<string, unknown>)[key];

			if (value == null) continue;

			if (typeof value === 'string' || typeof value === 'number' || typeof value === 'boolean') {
				if (value.toString().toLowerCase().includes(searchQuery)) {
					return true;
				}
			}

			if (key === 'children' && Array.isArray(value)) {
				for (const child of value) {
					if (recursiveMatch(child)) return true;
				}
			}

			if (typeof value === 'object' && key !== 'children') {
				if (recursiveMatch(value)) return true;
			}
		}

		return false;
	}

	return recursiveMatch(data);
}

function cleanChildren<T extends { children?: T[] | null }>(row: T): T {
	if (!Array.isArray(row.children)) {
		const { children: _, ...rest } = row;
		return rest as T;
	}

	const children = row.children.map(cleanChildren).filter(Boolean);

	if (children.length === 0) {
		const { children: _, ...rest } = row;
		return rest as T;
	}

	return { ...row, children };
}

export function hasRowsChanged(table: Tabulator | null, newData: Row[]): boolean {
	if (!table) return true;

	const current = table.getData();
	if (current.length !== newData.length) return true;

	for (let i = 0; i < current.length; i++) {
		if (!deepEqual(cleanChildren(current[i]), cleanChildren(newData[i]))) {
			return true;
		}
	}

	return false;
}

export const restoreTreeState = (expandMap: Map<number, boolean>, rows: RowComponent[]) => {
	for (const row of rows) {
		const id = row.getData().id;

		const expanded = expandMap.get(id);
		if (expanded !== undefined) {
			if (expanded) {
				row.treeExpand();
			} else {
				row.treeCollapse();
			}
		}

		const children = row.getTreeChildren();
		if (children.length) {
			restoreTreeState(expandMap, children);
		}
	}
};
