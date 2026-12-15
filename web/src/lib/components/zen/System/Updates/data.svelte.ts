/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { page } from '$app/state';
import { storage } from '$lib';
import { getHostUpdateJob, getHostUpdates, startHostUpdate } from '$lib/api/system/updates';
import { isSuperuser } from '$lib/stores/permissions.svelte';
import {
	hostUpdateReason,
	type HostUpdateAction,
	type HostUpdateJob,
	type HostUpdateRequest,
	type HostUpdates
} from '$lib/types/system/updates';
import { isAPIResponse, isRequestCancellation } from '$lib/utils/http';
import { useInterval, watch } from 'runed';
import { onDestroy } from 'svelte';
import { toast } from 'svelte-sonner';
import { isRunning, reasonOf, recallUpdates, rememberUpdates, SUPERUSER_ONLY } from './updates';

export class UpdatesData {
	readonly hostname: string;
	readonly lifetime = new AbortController();
	view = $state.raw<HostUpdates | null>(null);
	loadError = $state('');
	loading = $state(false);
	starting = $state(false);
	task = $state(0);
	#polled = $state.raw<HostUpdateJob | null>(null);
	#generation = 0;

	canChange = $derived(isSuperuser());
	active = $derived(
		this.view?.activeJob
			? this.#polled?.id === this.view.activeJob.id
				? this.#polled
				: this.view.activeJob
			: null
	);
	block = $derived(
		!this.view
			? this.loadError || 'Loading…'
			: this.loadError
				? this.loadError
				: this.starting || this.view.activeJob
					? 'Wait for the current update job to finish'
					: ''
	);
	changeBlock = $derived(this.canChange ? this.block : SUPERUSER_ONLY);
	packageBlock = $derived(
		this.changeBlock ||
			(this.view && !this.view.ready
				? hostUpdateReason(this.view.reason || 'package_database_unavailable')
				: '')
	);

	constructor(hostname: string) {
		this.hostname = hostname;
		this.view = recallUpdates(hostname);
	}

	load = async (): Promise<HostUpdates | null> => {
		const mine = ++this.#generation;
		const signal = this.lifetime.signal;
		this.loading = true;
		try {
			const result = await getHostUpdates({ hostname: this.hostname, signal });
			if (signal.aborted || mine !== this.#generation) return null;
			if (isAPIResponse(result)) {
				this.loadError = reasonOf(result.message, 'The update status isn’t available.');
				return null;
			}
			this.view = result;
			this.#polled = null;
			this.loadError = '';
			rememberUpdates(this.hostname, result);
			return result;
		} catch (error) {
			if (!signal.aborted && !isRequestCancellation(error) && mine === this.#generation) {
				this.loadError = 'The update status isn’t available.';
			}
			return null;
		} finally {
			if (!signal.aborted && mine === this.#generation) this.loading = false;
		}
	};

	run = async (action: HostUpdateAction, request: HostUpdateRequest = {}): Promise<boolean> => {
		if (this.starting) return false;
		const signal = this.lifetime.signal;
		this.starting = true;
		try {
			const result = await startHostUpdate(action, request, { hostname: this.hostname, signal });
			if (signal.aborted) return false;
			if (isAPIResponse(result)) {
				toast.error(reasonOf(result.message, 'The update job couldn’t be started.'), {
					position: 'bottom-center'
				});
				if (result.message === 'host_update_in_progress') {
					const fresh = await this.load();
					if (fresh?.activeJob) this.task = fresh.activeJob.id;
				}
				return false;
			}
			this.task = result.id;
			void this.load();
			return true;
		} catch (error) {
			if (!signal.aborted && !isRequestCancellation(error)) {
				toast.error('The update job couldn’t be started.', { position: 'bottom-center' });
			}
			return false;
		} finally {
			if (!signal.aborted) this.starting = false;
		}
	};

	async poll() {
		const current = this.view?.activeJob;
		if (!current || this.task || this.loading || !storage.visible) return;
		const result = await getHostUpdateJob(current.id, {
			hostname: this.hostname,
			signal: this.lifetime.signal
		}).catch(() => null);
		if (this.lifetime.signal.aborted || !result || isAPIResponse(result)) return;
		if (this.view?.activeJob?.id !== current.id) return;
		this.#polled = result;
		if (!isRunning(result)) void this.load();
	}
}

export function useUpdatesData(
	hostname: string,
	paused: () => boolean = () => false
): { data: UpdatesData; first: Promise<HostUpdates | null> } {
	const data = new UpdatesData(hostname);
	const quiet = () => {
		if (storage.visible && !data.task && !data.starting && !data.loading && !paused()) {
			void data.load();
		}
	};
	const first = data.load();
	void first.then((result) => {
		const job = page.url.searchParams.get('job');
		const id = job === 'active' ? ((result ?? data.view)?.activeJob?.id ?? 0) : Number(job);
		if (Number.isSafeInteger(id) && id > 0) data.task = id;
	});
	useInterval(60_000, { callback: quiet });
	useInterval(3000, { callback: () => void data.poll() });
	watch(
		() => storage.visible,
		(visible) => {
			if (visible) quiet();
		},
		{ lazy: true }
	);
	onDestroy(() => data.lifetime.abort());
	return { data, first };
}
