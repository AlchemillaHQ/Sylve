<!--
SPDX-License-Identifier: BSD-2-Clause

Copyright (c) 2026 The FreeBSD Foundation.

This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
under sponsorship from the FreeBSD Foundation.
-->

<script lang="ts">
	import {
		confirmHostInterfaceL3,
		getHostInterfaceL3Pending,
		revertHostInterfaceL3
	} from '$lib/api/network/ifaceL3';
	import * as AlertDialog from '$lib/components/ui/alert-dialog/index.js';
	import { Button } from '$lib/components/ui/button/index.js';
	import type { HostInterfaceL3PendingEntry } from '$lib/types/network/ifaceL3';
	import { isAPIResponse, isRequestCancellation } from '$lib/utils/http';
	import { onDestroy, untrack } from 'svelte';
	import { toast } from 'svelte-sonner';
	import { errorCode } from '../../Shares/shared';
	import { remainingMs, requestError } from './interfaces';

	let {
		hostname,
		entry,
		onDone
	}: {
		hostname: string;
		entry: HostInterfaceL3PendingEntry;
		onDone: () => void;
	} = $props();

	const lifetime = new AbortController();
	const target = untrack(() => entry);
	const removal = target.kind === 'delete';
	const duration = remainingMs(target);
	const endsAt = performance.now() + duration;

	let now = $state(performance.now());
	let busy = $state<'keep' | 'revert' | null>(null);
	let error = $state('');
	let stuck = $state<'failed' | 'unchecked' | null>(null);
	let remaining = $derived(Math.max(0, Math.ceil((endsAt - now) / 1000)));
	let progress = $derived(
		duration ? Math.max(0, Math.min(100, ((endsAt - now) / duration) * 100)) : 0
	);
	let checking = false;
	let expiredAt = 0;

	const timer = setInterval(() => {
		now = performance.now();
		if (remaining === 0 && !busy) void checkRolledBack();
	}, 250);

	onDestroy(() => {
		clearInterval(timer);
		lifetime.abort();
	});

	function finish(message: string, tone: 'success' | 'info') {
		toast[tone](message, { position: 'bottom-center' });
		onDone();
	}

	async function checkRolledBack() {
		if (checking || stuck) return;
		checking = true;
		expiredAt ||= performance.now();
		const pending = await getHostInterfaceL3Pending({ hostname, signal: lifetime.signal }).catch(
			() => null
		);
		checking = false;
		if (lifetime.signal.aborted) return;
		const waited = performance.now() - expiredAt;
		if (!pending || isAPIResponse(pending)) {
			if (waited <= 10_000) return;
			stuck = 'unchecked';
			error =
				!pending || pending.message === 'Request failed'
					? `${hostname} can’t be reached to check that the change was rolled back.`
					: requestError(pending, 'It couldn’t be checked that the change was rolled back.');
		} else if (!pending.some((operation) => operation.id === target.id)) {
			finish(`${target.interface}: the time ran out, so the change was rolled back`, 'info');
		} else if (waited > 5_000) {
			stuck = 'failed';
			error = 'It couldn’t be rolled back on its own. Try reverting it.';
		}
	}

	async function act(action: 'keep' | 'revert') {
		if (busy) return;
		busy = action;
		error = '';
		const fallback = action === 'keep' ? 'It couldn’t be kept.' : 'It couldn’t be undone.';
		try {
			const options = { hostname, signal: lifetime.signal };
			const response =
				action === 'keep'
					? await confirmHostInterfaceL3(target.id, options)
					: await revertHostInterfaceL3(target.id, options);
			if (lifetime.signal.aborted) return;
			const code = errorCode(response);
			if (response.status === 'success') {
				finish(
					action === 'revert'
						? `${target.interface}: the change was undone`
						: removal
							? `${target.interface}: Host IP settings removed`
							: `${target.interface}: new settings kept`,
					'success'
				);
			} else if (
				code === 'host_interface_l3_not_found' ||
				code === 'host_interface_l3_confirmation_expired'
			) {
				finish(`${target.interface}: the time ran out, so the change was rolled back`, 'info');
			} else if (response.message === 'Request failed') {
				error = `${hostname} can’t be reached. If the new settings cut the connection, they’re undone when the time runs out.`;
			} else {
				error = requestError(response, fallback);
			}
		} catch (failure) {
			if (lifetime.signal.aborted || isRequestCancellation(failure)) return;
			error = fallback;
		} finally {
			if (!lifetime.signal.aborted) busy = null;
		}
	}
</script>

<AlertDialog.Root open>
	<AlertDialog.Content escapeKeydownBehavior="ignore" aria-busy={Boolean(busy)}>
		<AlertDialog.Header class="text-left">
			<AlertDialog.Title class="flex items-center gap-2.5 text-base">
				<span
					class="icon-[lucide--timer] text-zen-highlight-foreground size-5 shrink-0"
					aria-hidden="true"
				></span>
				{removal ? 'Keep the Removal?' : 'Keep the New Settings?'}
			</AlertDialog.Title>
			<AlertDialog.Description class="text-pretty">
				<span class="text-foreground font-mono font-semibold">{target.interface}</span>
				{removal
					? 'is no longer managed by Sylve and has its earlier settings back.'
					: 'is using its new Host IP settings.'}
				If you can still reach Sylve, keep {removal ? 'the change' : 'them'}. Otherwise
				{removal ? 'it’s' : 'they’re'} undone automatically.
			</AlertDialog.Description>
		</AlertDialog.Header>
		<div class="space-y-2" role="timer" aria-live="off">
			<div class="flex items-baseline justify-between gap-3 text-sm">
				<span class="text-muted-foreground">
					{remaining > 0
						? 'Undoing in'
						: stuck === 'unchecked'
							? 'Unknown'
							: stuck
								? 'Not undone'
								: 'Undoing…'}
				</span>
				{#if remaining > 0}
					<span class="font-mono text-lg font-semibold tabular-nums">{remaining} s</span>
				{/if}
			</div>
			<div class="bg-muted h-1.5 overflow-hidden rounded-full">
				<div class="bg-primary h-full rounded-full" style:width="{progress}%"></div>
			</div>
		</div>
		{#if error}
			<p class="text-destructive text-sm break-words" role="alert">{error}</p>
		{/if}
		<AlertDialog.Footer>
			{#if stuck}
				<Button variant="outline" class="h-9" disabled={Boolean(busy)} onclick={onDone}>
					Close
				</Button>
			{/if}
			<Button
				variant="outline"
				class="h-9 gap-2"
				disabled={Boolean(busy) || (remaining === 0 && !stuck)}
				onclick={() => void act('revert')}
			>
				{#if busy === 'revert'}
					<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"></span>
				{/if}
				Revert Now
			</Button>
			{#if !stuck}
				<Button
					class="h-9 gap-2"
					disabled={Boolean(busy) || remaining === 0}
					onclick={() => void act('keep')}
				>
					{#if busy === 'keep'}
						<span class="icon-[lucide--loader-circle] size-4 animate-spin" aria-hidden="true"
						></span>
					{/if}
					{removal ? 'Keep Removal' : 'Keep Settings'}
				</Button>
			{/if}
		</AlertDialog.Footer>
	</AlertDialog.Content>
</AlertDialog.Root>
