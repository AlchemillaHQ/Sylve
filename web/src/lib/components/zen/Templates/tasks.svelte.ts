/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { getLifecycleTask } from '$lib/api/task/lifecycle';
import type { LifecycleTask } from '$lib/types/task/lifecycle';
import { isAPIResponse } from '$lib/utils/http';
import { toast } from 'svelte-sonner';

export type Pending = {
	id: number;
	hostname: string;
	kind: 'capture' | 'create';
	name: string;
	guestId: number;
	count: number;
	first: string;
};

type Listener = (task: Pending, ok: boolean) => void;
type Explain = (task: LifecycleTask, kind: Pending['kind']) => string;

function same(a: Pending, b: Pending): boolean {
	return a.id === b.id && a.hostname === b.hostname;
}

export function pendingOf(task: LifecycleTask, hostname: string): Pending | null {
	let payload: Record<string, unknown> = {};
	try {
		payload = JSON.parse(task.payload || '{}');
	} catch {
		payload = {};
	}
	if (task.action === 'convert') {
		return {
			id: task.id,
			hostname,
			kind: 'capture',
			name: typeof payload.name === 'string' ? payload.name : 'Template',
			guestId: task.guestId,
			count: 1,
			first: ''
		};
	}
	if (task.action === 'create') {
		const multiple = payload.mode === 'multiple';
		const count = multiple && typeof payload.count === 'number' ? payload.count : 1;
		return {
			id: task.id,
			hostname,
			kind: 'create',
			name: '',
			guestId: task.guestId,
			count,
			first: ''
		};
	}
	return null;
}

export class TemplateTasks {
	list = $state.raw<Pending[]>([]);
	#noun: string;
	#explain: Explain;
	#timer: ReturnType<typeof setInterval> | null = null;
	#polling = false;
	#listeners: Listener[] = [];

	constructor(noun: string, explain: Explain) {
		this.#noun = noun;
		this.#explain = explain;
	}

	add(task: Pending) {
		if (this.list.some((entry) => same(entry, task))) return;
		this.list = [...this.list, task];
		this.#timer ??= setInterval(() => void this.#poll(), 2000);
	}

	on(hostname: string): Pending[] {
		return this.list.filter((task) => task.hostname === hostname);
	}

	listen(listener: Listener): () => void {
		this.#listeners = [...this.#listeners, listener];
		return () => {
			this.#listeners = this.#listeners.filter((entry) => entry !== listener);
		};
	}

	#finished(task: Pending, ok: boolean, reason: string) {
		const position = 'bottom-center' as const;
		if (task.kind === 'capture') {
			if (ok) toast.success(`Template “${task.name}” is ready`, { position });
			else toast.error(`Template “${task.name}” couldn’t be made: ${reason}`, { position });
			return;
		}
		const what =
			task.count === 1 ? task.first || `The ${this.#noun}` : `${task.count} ${this.#noun}s`;
		if (ok) toast.success(`${what} ${task.count === 1 ? 'was' : 'were'} created`, { position });
		else toast.error(`${what} couldn’t be created: ${reason}`, { position });
	}

	async #poll() {
		if (this.#polling) return;
		this.#polling = true;
		try {
			for (const task of this.list) {
				const result = await getLifecycleTask(task.id, task.hostname).catch(() => null);
				if (!result || isAPIResponse(result)) continue;
				if (result.status === 'queued' || result.status === 'running') continue;
				this.list = this.list.filter((entry) => !same(entry, task));
				const ok = result.status === 'success';
				this.#finished(task, ok, ok ? '' : this.#explain(result, task.kind));
				for (const listener of this.#listeners) listener(task, ok);
			}
		} finally {
			this.#polling = false;
			if (!this.list.length && this.#timer) {
				clearInterval(this.#timer);
				this.#timer = null;
			}
		}
	}
}
