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
import { isAPIResponse } from '$lib/utils/http';
import { toast } from 'svelte-sonner';
import { taskError, type Pending } from './templates';

type Listener = (task: Pending, ok: boolean) => void;

function same(a: Pending, b: Pending): boolean {
	return a.id === b.id && a.hostname === b.hostname;
}

function finished(task: Pending, ok: boolean, reason: string) {
	const position = 'bottom-center' as const;
	if (task.kind === 'capture') {
		if (ok) toast.success(`Template “${task.name}” is ready`, { position });
		else toast.error(`Template “${task.name}” couldn’t be made: ${reason}`, { position });
		return;
	}
	const what = task.count === 1 ? task.first || 'The VM' : `${task.count} VMs`;
	if (ok) toast.success(`${what} ${task.count === 1 ? 'was' : 'were'} created`, { position });
	else toast.error(`${what} couldn’t be created: ${reason}`, { position });
}

class TemplateTasks {
	list = $state.raw<Pending[]>([]);
	#timer: ReturnType<typeof setInterval> | null = null;
	#polling = false;
	#listeners = new Set<Listener>();

	add(task: Pending) {
		if (this.list.some((entry) => same(entry, task))) return;
		this.list = [...this.list, task];
		this.#timer ??= setInterval(() => void this.#poll(), 2000);
	}

	on(hostname: string): Pending[] {
		return this.list.filter((task) => task.hostname === hostname);
	}

	listen(listener: Listener): () => void {
		this.#listeners.add(listener);
		return () => this.#listeners.delete(listener);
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
				finished(task, ok, ok ? '' : taskError(result, task.kind));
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

export const templateTasks = new TemplateTasks();
